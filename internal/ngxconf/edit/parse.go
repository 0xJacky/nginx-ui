// Package edit provides a lossless byte-span Nginx configuration parser and
// surgical text editor that preserves every untouched byte, comment, blank
// line, and CRLF/LF line ending.
package edit

import (
	"errors"
	"fmt"
	"strings"

	"github.com/0xJacky/Nginx-UI/internal/ngxconf/lexer"
)

// DefaultMaxDepth is the maximum block nesting depth accepted by Parse.
const DefaultMaxDepth = 128

// ErrSyntax is returned when an Nginx configuration cannot be tokenized or
// balanced into statements.
var ErrSyntax = errors.New("nginx configuration syntax error")

// Comment is a single comment line directly preceding a statement.
type Comment struct {
	Text  string
	Start int
	End   int
}

// Statement is one directive of an Nginx configuration together with the byte
// offsets it occupies in the source text. Offsets let the text editing helpers
// insert and remove single directives while leaving every other byte of the
// file untouched.
type Statement struct {
	Name    string
	RawName string
	Args    []string
	RawArgs []string
	// Start is the offset of the directive name, End the offset right after
	// the terminating ';' or '}'.
	Start int
	End   int
	// BodyStart is the offset right after '{' and BodyEnd the offset of the
	// matching '}'. Both are -1 for simple directives.
	BodyStart int
	BodyEnd   int
	// Comments are the contiguous comment lines directly above the directive
	// (with no intervening blank line and excluding inline comments on previous
	// directives).
	Comments []Comment
	Children []*Statement
}

// HasBody reports whether the statement is a block directive.
func (s *Statement) HasBody() bool {
	return s != nil && s.BodyStart >= 0
}

// Arg returns the i-th argument of the statement, or the empty string when out
// of bounds.
func (s *Statement) Arg(i int) string {
	if s != nil && i >= 0 && i < len(s.Args) {
		return s.Args[i]
	}
	return ""
}

// Parse parses src into a statement tree whose byte offsets are relative to src.
func Parse(src string) ([]*Statement, error) {
	p := &stmtParser{
		src: src,
		lex: lexer.New(src),
	}
	children, closed, err := p.parseBlock(0, 0)
	if err != nil {
		return nil, err
	}
	if closed >= 0 {
		return nil, ErrSyntax
	}
	return children, nil
}

// Walk calls fn for every statement in roots and their descendants in
// pre-order.
func Walk(roots []*Statement, fn func(*Statement)) {
	for _, st := range roots {
		if st == nil {
			continue
		}
		fn(st)
		if st.HasBody() {
			Walk(st.Children, fn)
		}
	}
}

// ServerBlocks returns the server blocks of a site or stream file. Server
// blocks usually sit at the top level, but a file may also wrap them in an
// http or stream block.
func ServerBlocks(roots []*Statement) []*Statement {
	var servers []*Statement
	for _, st := range roots {
		if st == nil {
			continue
		}
		switch st.Name {
		case "server":
			if st.HasBody() {
				servers = append(servers, st)
			}
		case "http", "stream":
			servers = append(servers, ServerBlocks(st.Children)...)
		}
	}
	return servers
}

// LocationBlocks returns the location blocks directly inside a server.
func LocationBlocks(server *Statement) []*Statement {
	if server == nil {
		return nil
	}
	var locations []*Statement
	for _, st := range server.Children {
		if st != nil && st.Name == "location" && st.HasBody() {
			locations = append(locations, st)
		}
	}
	return locations
}

// LocationPath joins the modifier and URI of a location the way the site
// editor displays them.
func LocationPath(location *Statement) string {
	if location == nil {
		return ""
	}
	return strings.Join(location.Args, " ")
}

type stmtParser struct {
	src string
	lex *lexer.Lexer
}

func (p *stmtParser) parseBlock(initialLastEnd int, depth int) ([]*Statement, int, error) {
	var (
		children []*Statement
		pending  []Comment
		current  *Statement
	)
	inBlock := depth > 0
	lastEnd := initialLastEnd

	for {
		tok, err := p.lex.Next()
		if err != nil {
			return nil, 0, fmt.Errorf("%w: %v", ErrSyntax, err)
		}

		switch tok.Kind {
		case lexer.EOF:
			if current != nil || inBlock {
				return nil, 0, ErrSyntax
			}
			return children, -1, nil

		case lexer.Comment:
			if current != nil {
				// Inline comments inside a directive are not attached to anything.
				continue
			}
			// A blank line or another directive/opening brace on the same line
			// separates a comment from the directive below it.
			if len(pending) > 0 && strings.Count(p.src[pending[len(pending)-1].End:tok.Start], "\n") > 1 {
				pending = nil
			}
			if len(pending) == 0 && lastEnd > 0 && !strings.Contains(p.src[lastEnd:tok.Start], "\n") {
				continue
			}
			pending = append(pending, Comment{
				Text:  strings.TrimRight(tok.Raw, "\r"),
				Start: tok.Start,
				End:   tok.End,
			})

		case lexer.Word:
			if current == nil {
				if len(pending) > 0 && strings.Count(p.src[pending[len(pending)-1].End:tok.Start], "\n") > 1 {
					pending = nil
				}
				current = &Statement{
					Name:      tok.Value,
					RawName:   tok.Raw,
					Start:     tok.Start,
					BodyStart: -1,
					BodyEnd:   -1,
					Comments:  pending,
				}
				pending = nil
				continue
			}
			current.Args = append(current.Args, tok.Value)
			current.RawArgs = append(current.RawArgs, tok.Raw)

		case lexer.Semicolon:
			if current == nil {
				return nil, 0, ErrSyntax
			}
			current.End = tok.End
			children = append(children, current)
			lastEnd = current.End
			current = nil

		case lexer.BlockStart:
			if current == nil {
				return nil, 0, ErrSyntax
			}
			if depth+1 > DefaultMaxDepth {
				return nil, 0, fmt.Errorf("%w: maximum block nesting depth (%d) exceeded", ErrSyntax, DefaultMaxDepth)
			}
			current.BodyStart = tok.End
			if lexer.IsLuaBlockDirective(current.Name) {
				luaTok, err := p.lex.Next()
				if err != nil || luaTok.Kind != lexer.LuaCode {
					return nil, 0, ErrSyntax
				}
				closeTok, err := p.lex.Next()
				if err != nil || closeTok.Kind != lexer.BlockEnd {
					return nil, 0, ErrSyntax
				}
				current.BodyEnd = closeTok.Start
				current.End = closeTok.End
			} else {
				body, end, err := p.parseBlock(tok.End, depth+1)
				if err != nil {
					return nil, 0, err
				}
				if end < 0 {
					return nil, 0, ErrSyntax
				}
				current.Children = body
				current.BodyEnd = end
				current.End = end + 1
			}
			children = append(children, current)
			lastEnd = current.End
			current = nil

		case lexer.BlockEnd:
			if current != nil || !inBlock {
				return nil, 0, ErrSyntax
			}
			return children, tok.Start, nil

		default:
			return nil, 0, ErrSyntax
		}
	}
}
