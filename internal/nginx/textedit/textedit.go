package textedit

import "github.com/0xJacky/Nginx-UI/internal/ngxconf/edit"

// Span is a half-open byte range of the source text.
type Span = edit.Span

// RemoveSpans deletes the given ranges. A range that is the only thing on its
// line takes the whole line (including its line ending) with it, so removing a
// directive does not leave a blank line behind.
func RemoveSpans(src string, spans []Span) string {
	return edit.RemoveSpans(src, spans)
}

// InsertLines adds lines to a block. With a nil anchor they become the first
// lines of the body, otherwise they follow the line of the anchor directive.
// When a directive on that line continues on the next one, they follow the line
// it ends on.
func InsertLines(src string, block *Statement, root bool, anchor *Statement, lines []string) string {
	return edit.InsertLines(src, block, root, anchor, lines)
}

// InsertBefore adds lines in front of the directive st, above the comments
// attached to it.
func InsertBefore(src string, st *Statement, lines []string) string {
	return edit.InsertBefore(src, st, lines)
}
