package edit

import (
	"sort"
	"strings"
)

// Span is a 0-based half-open byte range [Start, End) of the source text.
type Span struct {
	Start int
	End   int
}

// RemoveSpans deletes the given ranges. A range that is the only thing on its
// line takes the whole line (including its line ending) with it, so removing a
// directive does not leave a blank line behind.
func RemoveSpans(src string, spans []Span) string {
	raw := mergeSpans(src, spans)
	if len(raw) == 0 {
		return src
	}
	expanded := make([]Span, 0, len(raw))
	for _, s := range raw {
		expanded = append(expanded, expandToLine(src, s))
	}
	merged := mergeSpans(src, expanded)
	for i, s := range merged {
		if s.End == 0 || src[s.End-1] != '\n' {
			merged[i] = expandToLine(src, s)
		}
	}
	merged = mergeSpans(src, merged)

	for i := len(merged) - 1; i >= 0; i-- {
		s := merged[i]
		src = src[:s.Start] + src[s.End:]
	}
	return src
}

func mergeSpans(src string, spans []Span) []Span {
	n := len(src)
	sorted := make([]Span, 0, len(spans))
	for _, s := range spans {
		if s.Start < 0 {
			s.Start = 0
		}
		if s.End > n {
			s.End = n
		}
		if s.Start < s.End {
			sorted = append(sorted, s)
		}
	}
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].Start != sorted[j].Start {
			return sorted[i].Start < sorted[j].Start
		}
		return sorted[i].End < sorted[j].End
	})
	merged := make([]Span, 0, len(sorted))
	for _, s := range sorted {
		if m := len(merged); m > 0 && s.Start <= merged[m-1].End {
			if s.End > merged[m-1].End {
				merged[m-1].End = s.End
			}
			continue
		}
		merged = append(merged, s)
	}
	return merged
}

func expandToLine(src string, s Span) Span {
	lineStart := strings.LastIndexByte(src[:s.Start], '\n') + 1
	lineEnd := strings.IndexByte(src[s.End:], '\n')
	if lineEnd < 0 {
		lineEnd = len(src)
	} else {
		lineEnd += s.End
	}

	prefixBlank := strings.TrimSpace(src[lineStart:s.Start]) == ""
	suffixBlank := strings.TrimSpace(src[s.End:lineEnd]) == ""
	switch {
	case prefixBlank && suffixBlank:
		end := lineEnd
		if end < len(src) {
			end++
		}
		return Span{Start: lineStart, End: end}
	case suffixBlank:
		// Keep the rest of the line, drop trailing spaces before the line ending.
		start := s.Start
		for start > lineStart && (src[start-1] == ' ' || src[start-1] == '\t') {
			start--
		}
		end := lineEnd
		if end > start && src[end-1] == '\r' {
			end--
		}
		return Span{Start: start, End: end}
	default:
		end := s.End
		for end < lineEnd && (src[end] == ' ' || src[end] == '\t') {
			end++
		}
		return Span{Start: s.Start, End: end}
	}
}

// InsertLines adds lines to a block. With a nil anchor they become the first
// lines of the body, otherwise they follow the line of the anchor directive.
// When a directive on that line continues on the next one, they follow the line
// it ends on. root marks the whole text as the body, which is how a location
// body is kept by the basic mode editor. Inserted lines match the source's line
// ending (CRLF or LF).
func InsertLines(src string, block *Statement, root bool, anchor *Statement, lines []string) string {
	if !root && block == nil {
		return src
	}
	indent := childIndent(src, block, root)
	eol := lineEnding(src)

	if root && anchor == nil {
		var b strings.Builder
		for _, line := range lines {
			b.WriteString(line)
			b.WriteString(eol)
		}
		return b.String() + src
	}

	var pos, bodyEnd int
	if root {
		bodyEnd = len(src)
	} else {
		pos = block.BodyStart
		bodyEnd = block.BodyEnd
	}
	if anchor != nil {
		pos = anchor.End
	}

	var children []*Statement
	if block != nil {
		children = block.Children
	} else if roots, err := Parse(src); err == nil {
		children = roots
	}
	if nl := lineBreakBetween(src, children, pos, bodyEnd); nl >= 0 {
		at := nl + 1
		var b strings.Builder
		for _, line := range lines {
			b.WriteString(indent)
			b.WriteString(line)
			b.WriteString(eol)
		}
		return src[:at] + b.String() + src[at:]
	}

	// The block continues on the same line, for example "server { listen 80; }".
	if root {
		prefix := eol
		if src == "" || strings.HasSuffix(src, "\n") {
			prefix = ""
		}
		return src + prefix + strings.Join(lines, eol) + eol
	}
	if containsComment(lines) {
		parentIndent, _ := lineIndent(src, block.Start)
		var b strings.Builder
		b.WriteString(eol)
		for _, line := range lines {
			b.WriteString(indent)
			b.WriteString(line)
			b.WriteString(eol)
		}
		if rest := strings.TrimSpace(src[pos:bodyEnd]); rest != "" {
			b.WriteString(indent)
			b.WriteString(rest)
			b.WriteString(eol)
		}
		b.WriteString(parentIndent)
		return src[:pos] + b.String() + src[bodyEnd:]
	}
	// Same spacing as InsertBefore, so RemoveSpans restores the original text.
	pos += len(leadingWhitespace(src[pos:]))
	return src[:pos] + strings.Join(lines, " ") + " " + src[pos:]
}

// lineBreakBetween returns the offset of the first line break in src[pos:end]
// that lies outside the given sibling statements, or -1 when there is none. A
// break inside a statement belongs to a quoted value, to wrapped arguments or
// to a nested block, and a line added there would become part of it.
func lineBreakBetween(src string, siblings []*Statement, pos, end int) int {
	for _, st := range siblings {
		if st.Start < pos {
			continue
		}
		if nl := strings.IndexByte(src[pos:st.Start], '\n'); nl >= 0 {
			return pos + nl
		}
		pos = st.End
	}
	if nl := strings.IndexByte(src[pos:end], '\n'); nl >= 0 {
		return pos + nl
	}
	return -1
}

// InsertBefore adds lines in front of the directive st, above the comments
// attached to it. When st starts its own line the new lines take its indent
// and the line ending of its line; when it shares a line with other text, as
// in "server { deny all; }", they are put on that line unless one of the
// inserted lines contains a comment that would swallow the rest of the line.
func InsertBefore(src string, st *Statement, lines []string) string {
	if st == nil {
		return src
	}
	pos := st.Start
	if len(st.Comments) > 0 {
		pos = st.Comments[0].Start
	}

	indent, ownLine := lineIndent(src, pos)
	if !ownLine {
		if containsComment(lines) {
			eol := lineEnding(src)
			lineStart := strings.LastIndexByte(src[:pos], '\n') + 1
			child := leadingWhitespace(src[lineStart:pos]) + indentUnit(src)
			var b strings.Builder
			b.WriteString(eol)
			for _, line := range lines {
				b.WriteString(child)
				b.WriteString(line)
				b.WriteString(eol)
			}
			b.WriteString(child)
			prefix := strings.TrimRight(src[:pos], " \t")
			return prefix + b.String() + src[pos:]
		}
		return src[:pos] + strings.Join(lines, " ") + " " + src[pos:]
	}

	eol := lineEnding(src)
	if nl := strings.IndexByte(src[pos:], '\n'); nl >= 0 {
		eol = "\n"
		if nl > 0 && src[pos+nl-1] == '\r' {
			eol = "\r\n"
		}
	}
	var b strings.Builder
	for _, line := range lines {
		b.WriteString(indent)
		b.WriteString(line)
		b.WriteString(eol)
	}
	lineStart := pos - len(indent)
	return src[:lineStart] + b.String() + src[lineStart:]
}

func lineEnding(src string) string {
	if strings.Contains(src, "\r\n") {
		return "\r\n"
	}
	return "\n"
}

// childIndent guesses the indentation of a new directive inside block.
func childIndent(src string, block *Statement, root bool) string {
	if block != nil && len(block.Children) > 0 {
		if indent, ok := lineIndent(src, block.Children[0].Start); ok {
			return indent
		}
	}
	if root {
		return ""
	}
	parent, _ := lineIndent(src, block.Start)
	return parent + indentUnit(src)
}

// lineIndent returns the whitespace in front of offset when nothing else
// precedes it on its line.
func lineIndent(src string, offset int) (string, bool) {
	lineStart := strings.LastIndexByte(src[:offset], '\n') + 1
	prefix := src[lineStart:offset]
	if strings.TrimSpace(prefix) != "" {
		return "", false
	}
	return prefix, true
}

func indentUnit(src string) string {
	if strings.Contains(src, "\n\t") {
		return "\t"
	}
	return "    "
}

func containsComment(lines []string) bool {
	for _, line := range lines {
		if strings.ContainsRune(line, '#') {
			return true
		}
	}
	return false
}

func leadingWhitespace(s string) string {
	i := 0
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	return s[:i]
}
