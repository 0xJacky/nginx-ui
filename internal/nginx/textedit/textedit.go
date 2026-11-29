package textedit

import (
	"sort"
	"strings"
)

// Span is a half-open byte range of the source text.
type Span struct {
	Start int
	End   int
}

// RemoveSpans deletes the given ranges. A range that is the only thing on its
// line takes the whole line (including its line ending) with it, so removing a
// directive does not leave a blank line behind.
func RemoveSpans(src string, spans []Span) string {
	expanded := make([]Span, 0, len(spans))
	for _, s := range spans {
		expanded = append(expanded, expandToLine(src, s))
	}
	sort.Slice(expanded, func(i, j int) bool { return expanded[i].Start > expanded[j].Start })

	for i, s := range expanded {
		// Overlapping ranges can only come from the same line; skip the inner one.
		if i > 0 && s.End > expanded[i-1].Start {
			continue
		}
		src = src[:s.Start] + src[s.End:]
	}
	return src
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
		// Keep the rest of the line, drop the trailing spaces before the line ending.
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
// root marks the whole text as the body, which is how a location body is kept
// by the basic mode editor. Inserted lines match the source's line ending
// (CRLF or LF).
func InsertLines(src string, block *Statement, root bool, anchor *Statement, lines []string) string {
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

	pos := block.BodyStart
	bodyEnd := block.BodyEnd
	if root {
		bodyEnd = len(src)
	}
	if anchor != nil {
		pos = anchor.End
	}

	nl := strings.IndexByte(src[pos:], '\n')
	if nl >= 0 && pos+nl < bodyEnd {
		at := pos + nl + 1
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
	return src[:pos] + " " + strings.Join(lines, " ") + src[pos:]
}

// InsertBefore adds lines in front of the directive st, above the comments
// attached to it. When st starts its own line the new lines take its indent
// and the line ending of its line; when it shares a line with other text, as
// in "server { deny all; }", they are put on that line.
func InsertBefore(src string, st *Statement, lines []string) string {
	pos := st.Start
	if len(st.Comments) > 0 {
		pos = st.Comments[0].Start
	}

	indent, ownLine := lineIndent(src, pos)
	if !ownLine {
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
	if len(block.Children) > 0 {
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
