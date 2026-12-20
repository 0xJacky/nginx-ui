// Package lexer implements an Nginx configuration lexer compatible with
// Nginx's C ngx_conf_read_token and OpenResty's *_by_lua_block scanner.
package lexer

import (
	"errors"
	"fmt"
	"strings"
)

// Kind identifies the lexical category of an Nginx configuration token.
type Kind uint8

const (
	EOF Kind = iota
	Word
	Semicolon  // ;
	BlockStart // {
	BlockEnd   // }
	Comment    // #... up to (not including) '\n'
	LuaCode    // raw body of *_by_lua_block between '{' and '}'
)

// String returns a human-readable name for k.
func (k Kind) String() string {
	switch k {
	case EOF:
		return "EOF"
	case Word:
		return "Word"
	case Semicolon:
		return "Semicolon"
	case BlockStart:
		return "BlockStart"
	case BlockEnd:
		return "BlockEnd"
	case Comment:
		return "Comment"
	case LuaCode:
		return "LuaCode"
	default:
		return fmt.Sprintf("Kind(%d)", k)
	}
}

// Sentinel syntax errors returned by the lexer in strict mode.
var (
	ErrUnterminatedQuote    = errors.New("unterminated quoted string")
	ErrUnterminatedLuaBlock = errors.New("unterminated lua block")
)

// SyntaxError describes a lexical error along with its exact source position.
type SyntaxError struct {
	Err    error
	Offset int // 0-based byte offset in source
	Line   int // 1-based line number (incremented on '\n')
	Column int // 1-based byte column from the start of Line
}

// Error implements the error interface.
func (e *SyntaxError) Error() string {
	return fmt.Sprintf("%s at line %d, column %d (offset %d)", e.Err.Error(), e.Line, e.Column, e.Offset)
}

// Unwrap returns the underlying sentinel error for errors.Is / errors.As.
func (e *SyntaxError) Unwrap() error {
	return e.Err
}

// Token represents a single token produced by Lexer.
type Token struct {
	Kind   Kind
	Raw    string // Exact slice src[Start:End]
	Value  string // Unquoted & unescaped per Nginx ngx_conf_read_token rules
	Quote  byte   // 0, '"', or '\'' (set when Kind == Word and opened by a quote)
	Start  int    // 0-based start byte offset in src
	End    int    // 0-based end byte offset in src (exclusive)
	Line   int    // 1-based line number at Start (incremented only on '\n')
	Column int    // 1-based byte column from the last '\n' (first byte on a line is 1)
}

// StrictValue returns the word value with backslashes stripped before every
// escaped byte (matching defense-in-depth denylist normalization where
// `\l\o\a\d` becomes `load` and `a\;b` becomes `a;b`), whereas Token.Value
// follows exact Nginx ngx_conf_read_token escape decoding.
//
// For non-Word tokens, StrictValue returns t.Value.
func (t Token) StrictValue() string {
	if t.Kind != Word {
		return t.Value
	}
	raw := t.Raw
	if t.Quote != 0 {
		if len(raw) == 0 {
			return ""
		}
		var b strings.Builder
		b.Grow(len(raw))
		for i := 1; i < len(raw); i++ {
			c := raw[i]
			if c == t.Quote {
				break
			}
			if c == '\\' && i+1 < len(raw) {
				i++
				b.WriteByte(raw[i])
				continue
			}
			b.WriteByte(c)
		}
		return b.String()
	}

	var b strings.Builder
	b.Grow(len(raw))
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if c == '\\' && i+1 < len(raw) {
			i++
			b.WriteByte(raw[i])
			continue
		}
		b.WriteByte(c)
	}
	return b.String()
}

// IsLuaBlockDirective reports whether name is an OpenResty *_by_lua_block
// directive (case-insensitive suffix match).
func IsLuaBlockDirective(name string) bool {
	const suffix = "_by_lua_block"
	if len(name) < len(suffix) {
		return false
	}
	return strings.EqualFold(name[len(name)-len(suffix):], suffix)
}
