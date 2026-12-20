// Package dumper renders Nginx and OpenResty ast.Config trees into clean,
// deterministic Nginx configuration text with automatic Lua block formatting.
package dumper

import (
	"sort"
	"strings"

	"github.com/0xJacky/Nginx-UI/internal/ngxconf/ast"
	"github.com/0xJacky/Nginx-UI/internal/ngxconf/lua"
)

// Style controls formatting of dumped Nginx configurations.
type Style struct {
	// Indent is one indentation level (default "    ", 4 spaces).
	Indent string
	// StartIndent is the prefix prepended to top-level lines (default "").
	StartIndent string
	// SpaceBeforeBlocks inserts a blank line before block directives.
	SpaceBeforeBlocks bool
	// SortDirectives stably sorts directives alphabetically by Name within each block.
	SortDirectives bool
	// DisableLuaFormatting disables AST-level Lua formatting via lua.Format and
	// falls back to whitespace-only lua.Reindent. Default is false (auto-format).
	DisableLuaFormatting bool
	// LuaIndent is the indentation unit inside Lua blocks. Defaults to Style.Indent
	// (or four spaces when Style.Indent is empty).
	LuaIndent string
}

// IndentedStyle uses four spaces per indentation level and auto-formats Lua blocks.
var IndentedStyle = &Style{
	Indent: "    ",
}

// TabStyle uses one tab per indentation level and auto-formats Lua blocks.
var TabStyle = &Style{
	Indent: "\t",
}

// Iterate returns a copy of s with StartIndent increased by one Indent level.
// The receiver is never mutated.
func (s *Style) Iterate() *Style {
	base := resolveStyle(s)
	next := *base
	next.StartIndent = base.StartIndent + base.Indent
	return &next
}

func resolveStyle(s *Style) *Style {
	if s == nil {
		return IndentedStyle
	}
	return s
}

// DumpConfig renders c into Nginx configuration text using style.
// If style is nil, IndentedStyle is used.
func DumpConfig(c *ast.Config, style *Style) string {
	if c == nil || c.Block == nil {
		return ""
	}
	return DumpBlock(c.Block, style)
}

// DumpBlock renders b into Nginx configuration text using style.
// If style is nil, IndentedStyle is used.
func DumpBlock(b *ast.Block, style *Style) string {
	if b == nil {
		return ""
	}
	st := resolveStyle(style)
	if b.IsLuaBlock {
		return DumpLuaCode(b.LuaCode, st)
	}
	var buf strings.Builder
	writeBlock(&buf, b, st)
	return buf.String()
}

// DumpDirective renders a single directive (including its leading comments,
// wrapped parameters, inline comments, and nested or Lua block) using style.
func DumpDirective(d *ast.Directive, style *Style) string {
	if d == nil {
		return ""
	}
	st := resolveStyle(style)
	var buf strings.Builder
	writeDirective(&buf, d, st)
	return buf.String()
}

func directiveHasContent(d *ast.Directive, st *Style) bool {
	if d == nil {
		return false
	}
	if d.SourceName() != "" || len(d.Parameters) > 0 || d.Block != nil {
		return true
	}
	if len(d.LeadingComments) == 0 {
		return false
	}
	if st.StartIndent != "" {
		return true
	}
	for _, c := range d.LeadingComments {
		if c.Raw != "" {
			return true
		}
	}
	return false
}

func writeBlock(buf *strings.Builder, b *ast.Block, st *Style) bool {
	if b == nil {
		return false
	}
	if b.IsLuaBlock {
		body := DumpLuaCode(b.LuaCode, st)
		if body == "" {
			return false
		}
		buf.WriteString(body)
		return true
	}

	directives := b.Directives
	if st.SortDirectives && len(directives) > 1 {
		directives = make([]*ast.Directive, len(b.Directives))
		copy(directives, b.Directives)
		sort.SliceStable(directives, func(i, j int) bool {
			if directives[i] == nil || directives[j] == nil {
				return directives[i] != nil
			}
			return directives[i].Name < directives[j].Name
		})
	}

	wrote := false
	for _, d := range directives {
		if !directiveHasContent(d, st) {
			continue
		}
		if wrote {
			buf.WriteByte('\n')
			if st.SpaceBeforeBlocks && d.Block != nil {
				buf.WriteByte('\n')
			}
		}
		if writeDirective(buf, d, st) {
			wrote = true
		}
	}

	if len(b.TrailingComments) > 0 {
		if wrote {
			buf.WriteByte('\n')
		}
		for i, c := range b.TrailingComments {
			buf.WriteString(st.StartIndent)
			buf.WriteString(c.Raw)
			if i < len(b.TrailingComments)-1 {
				buf.WriteByte('\n')
				if c.BlankLineAfter {
					buf.WriteByte('\n')
				}
			}
		}
		wrote = true
	}

	return wrote
}

func writeDirective(buf *strings.Builder, d *ast.Directive, st *Style) bool {
	if d == nil {
		return false
	}

	name := d.SourceName()
	if name == "" && len(d.Parameters) == 0 && d.Block == nil {
		if len(d.LeadingComments) == 0 {
			return false
		}
		startLen := buf.Len()
		for i, c := range d.LeadingComments {
			buf.WriteString(st.StartIndent)
			buf.WriteString(c.Raw)
			if i < len(d.LeadingComments)-1 {
				buf.WriteByte('\n')
				if c.BlankLineAfter {
					buf.WriteByte('\n')
				}
			}
		}
		return buf.Len() > startLen
	}

	for _, c := range d.LeadingComments {
		buf.WriteString(st.StartIndent)
		buf.WriteString(c.Raw)
		buf.WriteByte('\n')
		if c.BlankLineAfter {
			buf.WriteByte('\n')
		}
	}

	buf.WriteString(st.StartIndent)
	buf.WriteString(name)

	var preComments, postComments []ast.InlineComment
	if len(d.InlineComments) > 0 {
		for _, c := range d.InlineComments {
			if c.AfterSemicolon {
				postComments = append(postComments, c)
			} else {
				preComments = append(preComments, c)
			}
		}
		preComments = sortedInlineComments(preComments)
	}

	icIdx := 0
	currentRelLine := 0
	paramIndent := st.StartIndent + st.Indent

	for _, p := range d.Parameters {
		targetLine := p.RelativeLine
		if targetLine < currentRelLine {
			targetLine = currentRelLine
		}

		if targetLine > currentRelLine {
			// Flush pre-semicolon comments attached to currentRelLine before breaking the line.
			wroteOnCurrent := false
			for icIdx < len(preComments) && preComments[icIdx].RelativeLine <= currentRelLine {
				if !wroteOnCurrent {
					buf.WriteByte(' ')
					buf.WriteString(preComments[icIdx].Raw)
					wroteOnCurrent = true
				} else {
					buf.WriteByte('\n')
					buf.WriteString(paramIndent)
					buf.WriteString(preComments[icIdx].Raw)
				}
				icIdx++
			}
			// Emit any full-line comments strictly between currentRelLine and targetLine.
			for icIdx < len(preComments) && preComments[icIdx].RelativeLine < targetLine {
				buf.WriteByte('\n')
				buf.WriteString(paramIndent)
				buf.WriteString(preComments[icIdx].Raw)
				icIdx++
			}
			buf.WriteByte('\n')
			buf.WriteString(paramIndent)
			buf.WriteString(p.SourceText())
			currentRelLine = targetLine
		} else {
			buf.WriteByte(' ')
			buf.WriteString(p.SourceText())
		}
	}

	remainingPre := preComments[icIdx:]

	if d.Block == nil {
		hasLaterPre := false
		for _, c := range remainingPre {
			if c.RelativeLine > currentRelLine {
				hasLaterPre = true
				break
			}
		}

		if len(remainingPre) == 0 {
			if name != "" {
				buf.WriteByte(';')
			}
			writePostSemicolonComments(buf, postComments, st.StartIndent)
		} else if len(remainingPre) == 1 && !hasLaterPre && len(postComments) == 0 {
			if name != "" {
				buf.WriteByte(';')
			}
			buf.WriteByte(' ')
			buf.WriteString(remainingPre[0].Raw)
		} else {
			wroteOnCurrent := false
			for _, c := range remainingPre {
				if c.RelativeLine <= currentRelLine && !wroteOnCurrent {
					buf.WriteByte(' ')
					buf.WriteString(c.Raw)
					wroteOnCurrent = true
				} else {
					buf.WriteByte('\n')
					buf.WriteString(paramIndent)
					buf.WriteString(c.Raw)
				}
			}
			if name != "" {
				buf.WriteByte('\n')
				buf.WriteString(paramIndent)
				buf.WriteByte(';')
				writePostSemicolonComments(buf, postComments, st.StartIndent)
			}
		}
		return true
	}

	// Block directive.
	headerComment := d.Block.HeaderComment
	if d.Block.IsLuaBlock && headerComment != "" {
		// OpenResty treats every byte immediately after '{' in a *_by_lua_block
		// as Lua source, so move any synthetic HeaderComment ahead of '{'.
		moved := make([]ast.InlineComment, len(remainingPre)+1)
		copy(moved, remainingPre)
		moved[len(remainingPre)] = ast.InlineComment{
			Raw:          headerComment,
			RelativeLine: currentRelLine,
		}
		remainingPre = moved
		headerComment = ""
	}

	if len(remainingPre) == 0 {
		buf.WriteString(" {")
		if headerComment != "" {
			buf.WriteByte(' ')
			buf.WriteString(headerComment)
		}
		buf.WriteByte('\n')
	} else if !d.Block.IsLuaBlock && len(remainingPre) == 1 && remainingPre[0].RelativeLine <= currentRelLine && headerComment == "" {
		buf.WriteString(" { ")
		buf.WriteString(remainingPre[0].Raw)
		buf.WriteByte('\n')
	} else {
		wroteOnCurrent := false
		for _, c := range remainingPre {
			if c.RelativeLine <= currentRelLine && !wroteOnCurrent {
				buf.WriteByte(' ')
				buf.WriteString(c.Raw)
				wroteOnCurrent = true
			} else {
				buf.WriteByte('\n')
				buf.WriteString(paramIndent)
				buf.WriteString(c.Raw)
			}
		}
		buf.WriteByte('\n')
		buf.WriteString(st.StartIndent)
		buf.WriteByte('{')
		if headerComment != "" {
			buf.WriteByte(' ')
			buf.WriteString(headerComment)
		}
		buf.WriteByte('\n')
	}

	childStyle := st.Iterate()
	startLen := buf.Len()
	if d.Block.IsLuaBlock {
		if body := DumpLuaCode(d.Block.LuaCode, childStyle); body != "" {
			buf.WriteString(body)
		}
	} else {
		writeBlock(buf, d.Block, childStyle)
	}
	if buf.Len() > startLen {
		buf.WriteByte('\n')
	}

	buf.WriteString(st.StartIndent)
	buf.WriteByte('}')
	if d.Block.FooterComment != "" {
		buf.WriteByte(' ')
		buf.WriteString(d.Block.FooterComment)
	}
	return true
}

func writePostSemicolonComments(buf *strings.Builder, postComments []ast.InlineComment, indent string) {
	for i, c := range postComments {
		if i == 0 {
			buf.WriteByte(' ')
			buf.WriteString(c.Raw)
		} else {
			buf.WriteByte('\n')
			buf.WriteString(indent)
			buf.WriteString(c.Raw)
		}
	}
}

// DumpLuaCode formats or reindents raw Lua code according to style.
// By default (style.DisableLuaFormatting == false), it formats code with
// lua.Format (which automatically falls back to lua.Reindent on syntax errors).
func DumpLuaCode(code string, style *Style) string {
	st := resolveStyle(style)
	if st.DisableLuaFormatting {
		return lua.Reindent(code, st.StartIndent, "")
	}
	luaIndent := st.LuaIndent
	if luaIndent == "" {
		luaIndent = st.Indent
	}
	formatted, _ := lua.Format(code, lua.Options{
		StartIndent: st.StartIndent,
		Indent:      luaIndent,
	})
	return formatted
}

func sortedInlineComments(in []ast.InlineComment) []ast.InlineComment {
	if len(in) <= 1 {
		return in
	}
	alreadySorted := true
	for i := 1; i < len(in); i++ {
		if in[i].RelativeLine < in[i-1].RelativeLine {
			alreadySorted = false
			break
		}
	}
	if alreadySorted {
		return in
	}
	out := make([]ast.InlineComment, len(in))
	copy(out, in)
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].RelativeLine < out[j].RelativeLine
	})
	return out
}
