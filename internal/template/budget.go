package template

import (
	"fmt"
	"net/url"
	"reflect"
	"text/template"
	"text/template/parse"

	"github.com/pkg/errors"
)

const (
	// maxRenderSteps bounds the loop iterations and template calls of one
	// execution.
	maxRenderSteps = 100000
	// maxBuiltSize bounds the text the string functions of one execution
	// build in total, so no value held in a variable outgrows it.
	maxBuiltSize = 4 << 20
	// maxFormatPadding bounds the width and precision of one printf verb.
	maxFormatPadding = 4096
	// stepFunc is called at the start of every loop body and template.
	stepFunc = "__step"
)

// The functions that build text grow by at most these factors over their
// arguments: printf quoting and hex verbs, and the escaping functions.
const (
	printGrowth  = 1
	formatGrowth = 6
	escapeGrowth = 6
)

// budget is what one template execution may still use. An execution has no
// other limit: it cannot be cancelled, and only its output is written
// through a writer.
type budget struct {
	steps int
	built int
}

func newBudget() *budget {
	return &budget{steps: maxRenderSteps, built: maxBuiltSize}
}

// step counts one loop iteration or template call.
func (b *budget) step() (string, error) {
	b.steps--
	if b.steps < 0 {
		return "", errors.Errorf("the template runs more than %d loop iterations and template calls", maxRenderSteps)
	}
	return "", nil
}

// reserve fails when a function is about to build more than size bytes over
// what is left. It runs before the text is built.
func (b *budget) reserve(size int) error {
	if size > b.built {
		return errors.Errorf("the template builds more than %d bytes of text", maxBuiltSize)
	}
	return nil
}

// spend takes the text a function built out of the budget.
func (b *budget) spend(text string) (string, error) {
	if err := b.reserve(len(text)); err != nil {
		return "", err
	}
	b.built -= len(text)
	return text, nil
}

// funcs replaces the functions that build text with bounded ones and adds
// the step counter.
func (b *budget) funcs() template.FuncMap {
	sprint := func(growth int, args []any) (string, error) {
		if err := b.reserve(argumentsSize(args) * growth); err != nil {
			return "", err
		}
		return fmt.Sprint(args...), nil
	}
	escape := func(escaper func(string) string) func(args ...any) (string, error) {
		return func(args ...any) (string, error) {
			text, err := sprint(escapeGrowth, args)
			if err != nil {
				return "", err
			}
			return b.spend(escaper(text))
		}
	}
	return template.FuncMap{
		stepFunc: b.step,
		"print": func(args ...any) (string, error) {
			text, err := sprint(printGrowth, args)
			if err != nil {
				return "", err
			}
			return b.spend(text)
		},
		"println": func(args ...any) (string, error) {
			if err := b.reserve(argumentsSize(args)*printGrowth + 1); err != nil {
				return "", err
			}
			return b.spend(fmt.Sprintln(args...))
		},
		"printf": func(format string, args ...any) (string, error) {
			padding, ok := formatPadding(format)
			if !ok {
				return "", errors.Errorf("printf width and precision must be numbers up to %d", maxFormatPadding)
			}
			if err := b.reserve(len(format) + padding + argumentsSize(args)*formatGrowth); err != nil {
				return "", err
			}
			return b.spend(fmt.Sprintf(format, args...))
		},
		"html":     escape(template.HTMLEscapeString),
		"js":       escape(template.JSEscapeString),
		"urlquery": escape(url.QueryEscape),
	}
}

// argumentsSize is an upper bound of what fmt.Sprint writes for args.
func argumentsSize(args []any) int {
	size := len(args)
	for _, arg := range args {
		size += argumentSize(arg)
	}
	return size
}

// scalarSize covers any number or boolean, the longest being a float
// printed without an exponent.
const scalarSize = 512

func argumentSize(arg any) int {
	value := reflect.ValueOf(arg)
	for value.IsValid() && (value.Kind() == reflect.Pointer || value.Kind() == reflect.Interface) {
		if value.IsNil() {
			return scalarSize
		}
		value = value.Elem()
	}
	if !value.IsValid() {
		return scalarSize
	}
	switch value.Kind() {
	case reflect.String:
		return value.Len()
	case reflect.Slice, reflect.Array, reflect.Map, reflect.Struct:
		// Composite values come from the request, which bounds them.
		return len(fmt.Sprint(arg)) + scalarSize
	default:
		return scalarSize
	}
}

// formatPadding sums the widths and precisions of a printf format, which
// fmt pads to whatever the arguments are. It reports false for one above
// maxFormatPadding or taken from an argument.
func formatPadding(format string) (padding int, ok bool) {
	for i := 0; i < len(format); i++ {
		if format[i] != '%' {
			continue
		}
		number, digits := 0, false
		flush := func() bool {
			if digits && number > maxFormatPadding {
				return false
			}
			padding += number
			number, digits = 0, false
			return true
		}
		for i++; i < len(format); i++ {
			c := format[i]
			switch {
			case c >= '0' && c <= '9':
				if number <= maxFormatPadding {
					number = number*10 + int(c-'0')
				}
				digits = true
				continue
			case c == '*':
				return 0, false
			case c == '.' || c == '+' || c == '-' || c == '#' || c == ' ':
				if !flush() {
					return 0, false
				}
				continue
			case c == '[':
				// An argument index is not a width.
				number, digits = 0, false
				for i < len(format) && format[i] != ']' {
					i++
				}
				continue
			}
			break
		}
		if !flush() {
			return 0, false
		}
	}
	return padding, true
}

// stepAction is the action that calls stepFunc.
func stepAction() *parse.ActionNode {
	t := template.Must(template.New(stepFunc).Funcs(newBudget().funcs()).Parse("{{" + stepFunc + "}}"))
	return t.Root.Nodes[0].(*parse.ActionNode)
}

// bind gives the template and the templates it defines a fresh budget: the
// bounded functions, and a step at the start of every loop body and
// template, which is what a loop or a recursion has to pass through.
func bind(t *template.Template) {
	t.Funcs(newBudget().funcs())
	step := stepAction()
	for _, defined := range t.Templates() {
		if defined.Tree == nil || defined.Root == nil {
			continue
		}
		addSteps(defined.Root, step)
		prependStep(defined.Root, step)
	}
}

func prependStep(list *parse.ListNode, step *parse.ActionNode) {
	list.Nodes = append([]parse.Node{step.Copy()}, list.Nodes...)
}

func addSteps(node parse.Node, step *parse.ActionNode) {
	switch n := node.(type) {
	case *parse.ListNode:
		if n == nil {
			return
		}
		for _, child := range n.Nodes {
			addSteps(child, step)
		}
	case *parse.IfNode:
		addSteps(n.List, step)
		addSteps(n.ElseList, step)
	case *parse.WithNode:
		addSteps(n.List, step)
		addSteps(n.ElseList, step)
	case *parse.RangeNode:
		addSteps(n.List, step)
		addSteps(n.ElseList, step)
		if n.List != nil {
			prependStep(n.List, step)
		}
	}
}
