// Package lua provides an OpenResty-compatible Lua block scanner and a
// zero-dependency Lua 5.1 / LuaJIT code formatter and reindenter.
package lua

import "strings"

// ScanBlock scans the body of an OpenResty *_by_lua_block directive starting
// at pos (the byte offset immediately after the opening '{').
//
// Its scanning rules match OpenResty's C ngx_http_lua_conf_lua_block_parse:
//   - Brace depth starts at 1; unquoted '{' increments depth and '}' decrements it.
//   - "--" followed immediately by a Lua long bracket ("[=*[") skips to the
//     matching "]=*]" (or EOF if unclosed).
//   - Any other "--" skips to LF ('\n') or EOF.
//   - A long bracket "[=*[" outside comments/strings skips to "]=*]" (or EOF).
//   - Single or double quotes only form a string when closed on the same line
//     (before '\n' or EOF), with '\' escaping any single byte except '\n' or
//     EOF. Otherwise the opening quote is treated as an ordinary byte and
//     scanning resumes at pos+1 so a '}' later on that line still closes the
//     block.
//   - '#' is the Lua length operator, never a comment starter.
//
// When the matching closing '}' is found, bodyEnd is its byte offset, nextPos
// is bodyEnd+1, and ok is true. Otherwise bodyEnd and nextPos are len(src) and
// ok is false.
func ScanBlock(src string, pos int) (bodyEnd int, nextPos int, ok bool) {
	if pos < 0 {
		pos = 0
	}
	if pos >= len(src) {
		return len(src), len(src), false
	}

	depth := 1
	for pos < len(src) {
		c := src[pos]
		switch {
		case c == '-' && pos+1 < len(src) && src[pos+1] == '-':
			pos += 2
			if level, isLong := longBracketLevel(src, pos); isLong {
				pos = skipLongBracket(src, pos, level)
				continue
			}
			for pos < len(src) && src[pos] != '\n' {
				pos++
			}
		case c == '"' || c == '\'':
			pos = luaStringEnd(src, pos)
		case c == '[':
			if level, isLong := longBracketLevel(src, pos); isLong {
				pos = skipLongBracket(src, pos, level)
				continue
			}
			pos++
		case c == '{':
			depth++
			pos++
		case c == '}':
			depth--
			if depth == 0 {
				return pos, pos + 1, true
			}
			pos++
		default:
			pos++
		}
	}

	return len(src), len(src), false
}

// luaStringEnd returns the byte offset after the Lua quoted string opened at
// pos. Matching ngx_http_lua_conf_lua_block_parse, a quoted string is only
// recognized when its closing quote appears on the same line, with '\' escaping
// any byte other than '\n' or EOF. If no closing quote is found on that line,
// pos+1 is returned so subsequent characters (including '}') remain active.
func luaStringEnd(src string, pos int) int {
	quote := src[pos]
	for i := pos + 1; i < len(src); i++ {
		switch src[i] {
		case quote:
			return i + 1
		case '\n':
			return pos + 1
		case '\\':
			i++
			if i >= len(src) || src[i] == '\n' {
				return pos + 1
			}
		}
	}
	return pos + 1
}

// longBracketLevel reports whether a Lua long bracket ("[[" or "[==[") starts
// at pos and returns the number of '=' characters between the '[' brackets.
func longBracketLevel(src string, pos int) (int, bool) {
	if pos >= len(src) || src[pos] != '[' {
		return 0, false
	}
	level := 0
	i := pos + 1
	for i < len(src) && src[i] == '=' {
		level++
		i++
	}
	if i < len(src) && src[i] == '[' {
		return level, true
	}
	return 0, false
}

// skipLongBracket advances past a Lua long bracket starting at pos with the
// given '=' level, returning the offset immediately after its closing "]=*]"
// or len(src) if unclosed. Runs in O(N) time with zero allocations.
func skipLongBracket(src string, pos, level int) int {
	end, _ := scanLongBracket(src, pos, level)
	return end
}

// scanLongBracket advances past a Lua long bracket starting at pos with the
// given '=' level, returning the offset after its closing "]=*]" and whether
// the closing bracket was found.
func scanLongBracket(src string, pos, level int) (int, bool) {
	pos += level + 2
	for pos < len(src) {
		idx := strings.IndexByte(src[pos:], ']')
		if idx < 0 {
			return len(src), false
		}
		pos += idx + 1
		if pos+level >= len(src) {
			return len(src), false
		}
		matched := true
		for k := 0; k < level; k++ {
			if src[pos+k] != '=' {
				matched = false
				if src[pos+k] == ']' {
					pos += k
				} else {
					pos += k + 1
				}
				break
			}
		}
		if !matched {
			continue
		}
		if src[pos+level] == ']' {
			return pos + level + 1, true
		}
		pos += level + 1
	}
	return len(src), false
}
