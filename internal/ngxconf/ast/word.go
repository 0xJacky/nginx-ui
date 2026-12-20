package ast

import "strings"

// FormatWord formats an Nginx directive name or parameter value so that
// re-lexing it with lexer produces the exact same semantic Value.
//
// It returns value unquoted when value is non-empty and safe as an unquoted
// Nginx word (no ASCII whitespace, no ';', quotes, or backslashes, no leading
// '#', and only balanced "${...}" braces). Otherwise it wraps value in double
// quotes and escapes backslashes, double quotes, tabs, carriage returns, and
// newlines according to Nginx's ngx_conf_read_token rules.
func FormatWord(value string) string {
	if !needsQuoting(value) {
		return value
	}
	var b strings.Builder
	b.Grow(len(value) + 2)
	b.WriteByte('"')
	for i := 0; i < len(value); i++ {
		switch c := value[i]; c {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '\t':
			b.WriteString(`\t`)
		case '\r':
			b.WriteString(`\r`)
		case '\n':
			b.WriteString(`\n`)
		default:
			b.WriteByte(c)
		}
	}
	b.WriteByte('"')
	return b.String()
}

func needsQuoting(value string) bool {
	if value == "" {
		return true
	}
	if value[0] == '#' {
		return true
	}
	inVar := false
	for i := 0; i < len(value); i++ {
		c := value[i]
		switch c {
		case ' ', '\t', '\r', '\n', ';', '"', '\'', '\\':
			return true
		case '{':
			if !inVar && i > 0 && value[i-1] == '$' {
				inVar = true
				continue
			}
			return true
		case '}':
			if inVar {
				inVar = false
				continue
			}
			return true
		}
	}
	return inVar
}

func quoteByteOf(raw string) byte {
	if len(raw) >= 2 && (raw[0] == '"' || raw[0] == '\'') && raw[len(raw)-1] == raw[0] {
		return raw[0]
	}
	return 0
}
