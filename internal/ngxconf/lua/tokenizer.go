package lua

import (
	"errors"
	"strings"
)

// ErrSyntax is returned by Format when the Lua input contains malformed or
// unclosed syntax (such as an unterminated string or long bracket, unmatched
// delimiters, or unbalanced block keywords).
var ErrSyntax = errors.New("lua syntax error")

// ErrMaxDepthExceeded is returned by Format when the Lua input exceeds the
// configured nesting depth limit (Options.MaxDepth or DefaultMaxDepth).
var ErrMaxDepthExceeded = errors.New("maximum lua nesting depth exceeded")

type tokKind uint8

const (
	tokIdent tokKind = iota + 1
	tokKeyword
	tokNumber
	tokString
	tokLongString
	tokComment
	tokLongComment
	tokOp
)

type token struct {
	kind           tokKind
	raw            string
	start          int
	end            int
	line           int // 1-based starting line
	endLine        int // 1-based ending line
	newlinesBefore int // number of '\n' bytes in whitespace preceding this token
}

var luaKeywords = map[string]struct{}{
	"and":      {},
	"break":    {},
	"do":       {},
	"else":     {},
	"elseif":   {},
	"end":      {},
	"false":    {},
	"for":      {},
	"function": {},
	"goto":     {},
	"if":       {},
	"in":       {},
	"local":    {},
	"nil":      {},
	"not":      {},
	"or":       {},
	"repeat":   {},
	"return":   {},
	"then":     {},
	"true":     {},
	"until":    {},
	"while":    {},
}

func tokenize(src string) ([]token, error) {
	var tokens []token
	pos := 0
	line := 1
	n := len(src)

	for pos < n {
		// Consume whitespace and count line breaks before the next token.
		newlines := 0
		for pos < n && isLuaSpace(src[pos]) {
			if src[pos] == '\n' {
				line++
				newlines++
			}
			pos++
		}
		if pos >= n {
			break
		}

		start := pos
		startLine := line
		c := src[pos]

		// Comments: -- or --[=*[...]=*]
		if c == '-' && pos+1 < n && src[pos+1] == '-' {
			pos += 2
			if level, isLong := longBracketLevel(src, pos); isLong {
				end, closed := scanLongBracket(src, pos, level)
				if !closed {
					return nil, ErrSyntax
				}
				line += strings.Count(src[pos:end], "\n")
				pos = end
				tokens = append(tokens, token{
					kind:           tokLongComment,
					raw:            src[start:pos],
					start:          start,
					end:            pos,
					line:           startLine,
					endLine:        line,
					newlinesBefore: newlines,
				})
				continue
			}
			for pos < n && src[pos] != '\n' {
				pos++
			}
			raw := strings.TrimRight(src[start:pos], "\r")
			tokens = append(tokens, token{
				kind:           tokComment,
				raw:            raw,
				start:          start,
				end:            pos,
				line:           startLine,
				endLine:        startLine,
				newlinesBefore: newlines,
			})
			continue
		}

		// Long string literal: [=*[...]=*]
		if c == '[' {
			if level, isLong := longBracketLevel(src, pos); isLong {
				end, closed := scanLongBracket(src, pos, level)
				if !closed {
					return nil, ErrSyntax
				}
				line += strings.Count(src[pos:end], "\n")
				pos = end
				tokens = append(tokens, token{
					kind:           tokLongString,
					raw:            src[start:pos],
					start:          start,
					end:            pos,
					line:           startLine,
					endLine:        line,
					newlinesBefore: newlines,
				})
				continue
			}
		}

		// Quoted string literal: '...' or "..."
		if c == '"' || c == '\'' {
			end, linesAdded, ok := scanQuotedString(src, pos)
			if !ok {
				return nil, ErrSyntax
			}
			line += linesAdded
			pos = end
			tokens = append(tokens, token{
				kind:           tokString,
				raw:            src[start:pos],
				start:          start,
				end:            pos,
				line:           startLine,
				endLine:        line,
				newlinesBefore: newlines,
			})
			continue
		}

		// Numeric literal: decimal, float, hex, LuaJIT LL/ULL/imaginary.
		if isDigit(c) || (c == '.' && pos+1 < n && isDigit(src[pos+1])) {
			end, ok := scanNumber(src, pos)
			if !ok {
				return nil, ErrSyntax
			}
			pos = end
			tokens = append(tokens, token{
				kind:           tokNumber,
				raw:            src[start:pos],
				start:          start,
				end:            pos,
				line:           startLine,
				endLine:        startLine,
				newlinesBefore: newlines,
			})
			continue
		}

		// Identifier or keyword.
		if isIdentStart(c) {
			pos++
			for pos < n && isIdentPart(src[pos]) {
				pos++
			}
			raw := src[start:pos]
			kind := tokIdent
			if _, isKW := luaKeywords[raw]; isKW {
				kind = tokKeyword
			}
			tokens = append(tokens, token{
				kind:           kind,
				raw:            raw,
				start:          start,
				end:            pos,
				line:           startLine,
				endLine:        startLine,
				newlinesBefore: newlines,
			})
			continue
		}

		// Operators and punctuation (3-char, 2-char, then 1-char).
		opLen := scanOperator(src, pos)
		if opLen == 0 {
			return nil, ErrSyntax
		}
		pos += opLen
		tokens = append(tokens, token{
			kind:           tokOp,
			raw:            src[start:pos],
			start:          start,
			end:            pos,
			line:           startLine,
			endLine:        startLine,
			newlinesBefore: newlines,
		})
	}

	return tokens, nil
}

func scanQuotedString(src string, pos int) (end int, linesAdded int, ok bool) {
	quote := src[pos]
	n := len(src)
	i := pos + 1
	for i < n {
		c := src[i]
		if c == quote {
			return i + 1, linesAdded, true
		}
		if c == '\n' {
			return 0, 0, false
		}
		if c == '\\' {
			i++
			if i >= n {
				return 0, 0, false
			}
			switch src[i] {
			case '\n':
				linesAdded++
				i++
			case '\r':
				i++
				if i < n && src[i] == '\n' {
					linesAdded++
					i++
				}
			case 'z':
				// Lua 5.2 / LuaJIT \z skips following whitespace including newlines.
				i++
				for i < n && isLuaSpace(src[i]) {
					if src[i] == '\n' {
						linesAdded++
					}
					i++
				}
			default:
				i++
			}
			continue
		}
		i++
	}
	return 0, 0, false
}

func scanNumber(src string, pos int) (int, bool) {
	n := len(src)
	i := pos

	if i+1 < n && src[i] == '0' && (src[i+1] == 'x' || src[i+1] == 'X') {
		i += 2
		digits := 0
		for i < n && isHexDigit(src[i]) {
			i++
			digits++
		}
		if i < n && src[i] == '.' && !(i+1 < n && src[i+1] == '.') {
			i++
			for i < n && isHexDigit(src[i]) {
				i++
				digits++
			}
		}
		if digits == 0 {
			return 0, false
		}
		if i < n && (src[i] == 'p' || src[i] == 'P') {
			i++
			if i < n && (src[i] == '+' || src[i] == '-') {
				i++
			}
			expDigits := 0
			for i < n && isDigit(src[i]) {
				i++
				expDigits++
			}
			if expDigits == 0 {
				return 0, false
			}
		}
	} else {
		for i < n && isDigit(src[i]) {
			i++
		}
		if i < n && src[i] == '.' && !(i+1 < n && src[i+1] == '.') {
			i++
			for i < n && isDigit(src[i]) {
				i++
			}
		}
		if i < n && (src[i] == 'e' || src[i] == 'E') {
			i++
			if i < n && (src[i] == '+' || src[i] == '-') {
				i++
			}
			expDigits := 0
			for i < n && isDigit(src[i]) {
				i++
				expDigits++
			}
			if expDigits == 0 {
				return 0, false
			}
		}
	}

	// LuaJIT 64-bit cdata suffixes (LL / ULL) and imaginary suffix (i / I).
	if i+2 < n && (src[i] == 'u' || src[i] == 'U') &&
		(src[i+1] == 'l' || src[i+1] == 'L') &&
		(src[i+2] == 'l' || src[i+2] == 'L') {
		i += 3
	} else if i+1 < n &&
		(src[i] == 'l' || src[i] == 'L') &&
		(src[i+1] == 'l' || src[i+1] == 'L') {
		i += 2
	} else if i < n && (src[i] == 'i' || src[i] == 'I') {
		i++
	}

	// Reject malformed trailing identifier characters glued to a number (e.g. "123abc").
	if i < n && isIdentPart(src[i]) {
		return 0, false
	}
	return i, true
}

func scanOperator(src string, pos int) int {
	n := len(src)
	c := src[pos]

	if c == '.' && pos+2 < n && src[pos+1] == '.' && src[pos+2] == '.' {
		return 3
	}

	if pos+1 < n {
		c2 := src[pos+1]
		switch c {
		case '.':
			if c2 == '.' {
				return 2
			}
		case '=':
			if c2 == '=' {
				return 2
			}
		case '~':
			if c2 == '=' {
				return 2
			}
		case '<':
			if c2 == '=' || c2 == '<' {
				return 2
			}
		case '>':
			if c2 == '=' || c2 == '>' {
				return 2
			}
		case '/':
			if c2 == '/' {
				return 2
			}
		case ':':
			if c2 == ':' {
				return 2
			}
		}
	}

	switch c {
	case '+', '-', '*', '/', '%', '^', '#', '&', '~', '|',
		'<', '>', '=', '(', ')', '{', '}', '[', ']', ';', ':', ',', '.':
		return 1
	}
	return 0
}

func isLuaSpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\r' || b == '\n' || b == '\f' || b == '\v'
}

func isDigit(b byte) bool {
	return b >= '0' && b <= '9'
}

func isHexDigit(b byte) bool {
	return (b >= '0' && b <= '9') || (b >= 'a' && b <= 'f') || (b >= 'A' && b <= 'F')
}

func isIdentStart(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || b == '_' || b >= 0x80
}

func isIdentPart(b byte) bool {
	return isIdentStart(b) || isDigit(b)
}
