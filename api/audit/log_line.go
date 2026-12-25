package audit

import (
	"slices"
	"strings"

	"github.com/0xJacky/Nginx-UI/internal/sso"
)

// maxLogEncodingDepth bounds how many layers of encoding are looked through. A
// URL inside a parameter of another URL has two, its form in a JSON log three.
const maxLogEncodingDepth = 6

// logByte is one decoded byte of a log line, with the part of the line it was
// written as and the number of encoding layers around it.
type logByte struct {
	value      byte
	depth      int
	start, end int
}

// RedactLogLine replaces the values of credential parameters in a line of an
// Nginx log. It uses the names RedactRequestURI uses, in any letter case, and
// finds them wherever the log format puts them: in the request, the Referer,
// the query alone, a URL inside another parameter, or the member of a JSON log.
// Percent encoding and the escapes Nginx and JSON use in a log are looked
// through. A value that is cut off by the end of the line counts as one, so a
// truncated line is covered too. The code and state of a login are replaced at
// any path the identity provider returns to, see isLoginReturnLine. A value that
// a log format writes without its name cannot be told from other text. The rest
// of the line stays as it is.
func RedactLogLine(line string) string {
	decoded := decodeLogLine(line)
	loginReturn := isLoginReturnLine(decoded)

	var redacted strings.Builder
	written := 0
	// quoted is set inside a field the log format puts in quotes.
	quoted := false
	for i := 0; i < len(decoded); i++ {
		if decoded[i].value == '"' && decoded[i].depth == 0 {
			quoted = !quoted
			continue
		}
		var name string
		var findValue func(text []logByte, separator int, quoted bool) (start, end int)
		switch decoded[i].value {
		case '=':
			name, findValue = logParamName(decoded[:i]), logParamValue
		case ':':
			name, findValue = logMemberName(decoded[:i]), logMemberValue
		default:
			continue
		}
		if !isCredentialLogName(name) {
			param := loginReturnLogParam(name)
			if param == "" {
				continue
			}
			// The beginning of the value is enough to decide. Looking for its end
			// each time would make the work grow with the square of the line.
			beginning := decoded[:min(len(decoded), i+1+maxLoginReturnPrefix)]
			if !loginReturn && opensNestedLogValue(beginning, i) {
				continue
			}
			start, end := findValue(beginning, i, quoted)
			if !isLoginReturnCredential(loginReturn, param, logText(beginning[start:end])) {
				continue
			}
		}
		start, end := findValue(decoded, i, quoted)
		if start == end {
			continue
		}
		redacted.WriteString(line[written:decoded[start].start])
		redacted.WriteString(redactedValue)
		written = decoded[end-1].end
		for i++; i < end; i++ {
			if decoded[i].value == '"' && decoded[i].depth == 0 {
				quoted = !quoted
			}
		}
		i--
	}
	if written == 0 {
		return line
	}
	redacted.WriteString(line[written:])
	return redacted.String()
}

// isCredentialLogName reports whether name is that of a credential. A log format
// can put text in front of the parameters that looks like a part of the name, as
// in [$args] or $uri-$args, so it is enough that the name ends with one.
func isCredentialLogName(name string) bool {
	if name == "" {
		return false
	}
	endsWith := func(param string) bool {
		return endsWithLogName(name, param, "[]$._-")
	}
	return isCredentialParamName(name) || slices.ContainsFunc(credentialQueryParams, endsWith) ||
		slices.ContainsFunc(loginCookieNames, endsWith)
}

// loginCookieNames are the cookies that hold the secret of a login, which a log
// format with $http_cookie writes.
var loginCookieNames = []string{sso.OIDCCookieName, sso.CasdoorCookieName}

// maxLoginReturnPrefix is how much of a value decides whether it is a credential
// of a login.
const maxLoginReturnPrefix = 256

// loginReturnLogParam returns which of loginReturnParams name stands for, or
// nothing. status_code and upstream_state stand for none.
func loginReturnLogParam(name string) string {
	for _, param := range loginReturnParams {
		if endsWithLogName(name, param, "[]$.-") {
			return param
		}
	}
	return ""
}

// endsWithLogName reports whether text ends with name, in any letter case, and
// one of separators stands in front of it, unless it is all of text.
func endsWithLogName(text, name, separators string) bool {
	start := len(text) - len(name)
	return start >= 0 && strings.EqualFold(text[start:], name) &&
		(start == 0 || strings.IndexByte(separators, text[start-1]) >= 0)
}

// isLoginReturnLine reports whether a line is about the end of a login at Nginx
// UI, whose code and state are credentials: it names the callback or, as the
// identity provider can return to any path, holds the state of such a login.
func isLoginReturnLine(decoded []logByte) bool {
	text := strings.ToLower(logText(decoded))
	return strings.Contains(text, "oidc_callback") || strings.Contains(text, "casdoor_callback") || hasLoginState(text)
}

// opensNestedLogValue reports whether the value after separator is a JSON list
// or object, which is no code or state.
func opensNestedLogValue(text []logByte, separator int) bool {
	if text[separator].value != ':' {
		return false
	}
	for _, char := range text[separator+1:] {
		if !isLogSpace(char.value) {
			return char.value == '[' || char.value == '{'
		}
	}
	return false
}

// decodeLogLine undoes the encoding of a line layer by layer.
func decodeLogLine(line string) []logByte {
	decoded := make([]logByte, len(line))
	for i := range len(line) {
		decoded[i] = logByte{value: line[i], start: i, end: i + 1}
	}
	if !strings.ContainsAny(line, `%\`) {
		return decoded
	}
	for range maxLogEncodingDepth {
		read, write := 0, 0
		for read < len(decoded) {
			value, width := decodeLogEscape(decoded[read:])
			char := decoded[read]
			if width > 1 {
				char.value = value
				for _, part := range decoded[read : read+width] {
					char.depth = max(char.depth, part.depth)
				}
				char.depth++
				char.end = decoded[read+width-1].end
			}
			// Never ahead of read, so nothing unread is overwritten.
			decoded[write] = char
			read += width
			write++
		}
		if read == write {
			break
		}
		decoded = decoded[:write]
	}
	return decoded
}

// decodeLogEscape decodes the escape text starts with and returns how many
// bytes it takes, 1 when there is none: %3D, \x3D, \u003D or a backslash in
// front of a quote, slash or backslash.
func decodeLogEscape(text []logByte) (value byte, width int) {
	hexAt := func(at int) (byte, bool) {
		if len(text) < at+2 {
			return 0, false
		}
		high, highOK := hexDigit(text[at].value)
		low, lowOK := hexDigit(text[at+1].value)
		return high<<4 | low, highOK && lowOK
	}
	switch text[0].value {
	case '%':
		if value, ok := hexAt(1); ok {
			return value, 3
		}
	case '\\':
		if len(text) < 2 {
			break
		}
		switch text[1].value {
		case 'x', 'X':
			if value, ok := hexAt(2); ok {
				return value, 4
			}
		case 'u', 'U':
			if high, ok := hexAt(2); ok && high == 0 {
				if value, ok := hexAt(4); ok {
					return value, 6
				}
			}
		case '"', '\'', '/', '\\':
			return text[1].value, 2
		}
	}
	return text[0].value, 1
}

func hexDigit(char byte) (byte, bool) {
	switch {
	case char >= '0' && char <= '9':
		return char - '0', true
	case char >= 'a' && char <= 'f':
		return char - 'a' + 10, true
	case char >= 'A' && char <= 'F':
		return char - 'A' + 10, true
	}
	return 0, false
}

func isLogSpace(char byte) bool {
	return char == ' ' || char >= '\t' && char <= '\r'
}

func isLogNameByte(char byte) bool {
	return char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z' || char >= '0' && char <= '9' ||
		strings.IndexByte("_-.[]$", char) >= 0
}

// logParamName returns the parameter name that text ends with.
func logParamName(text []logByte) string {
	start := len(text)
	for start > 0 && isLogNameByte(text[start-1].value) {
		start--
	}
	return logText(text[start:])
}

// logMemberName returns the name of the JSON member whose colon follows text.
func logMemberName(text []logByte) string {
	end := len(text)
	for end > 0 && isLogSpace(text[end-1].value) {
		end--
	}
	if end == 0 || text[end-1].value != '"' {
		return ""
	}
	text = text[:end-1]
	name := logParamName(text)
	if name == "" || len(text) == len(name) || text[len(text)-len(name)-1].value != '"' {
		return ""
	}
	return name
}

func logText(text []logByte) string {
	name := make([]byte, len(text))
	for i, char := range text {
		name[i] = char.value
	}
	return string(name)
}

// logParamValue returns where the value after the equals sign at separator
// begins and ends. A character ends it only when it is written with no more
// encoding than the equals sign: %26 in token=a%26b belongs to the value, while
// in next=%2Fa%3Ftoken%3Db%26c it does not. Characters that only some log
// formats use between fields do not end it, as a value may contain them. quoted
// tells whether the parameter is inside a quoted field, which a quote can close.
func logParamValue(text []logByte, separator int, quoted bool) (start, end int) {
	depth := text[separator].depth
	start = separator + 1
	if start+1 < len(text) && text[start].value == '"' && text[start].depth <= depth && !(quoted && endsLogField(text[start+1].value)) {
		return quotedLogValue(text, start)
	}
	end = start
	for end < len(text) {
		char := text[end]
		if char.depth <= depth && (char.value == '&' || char.value == '"' || isLogSpace(char.value)) {
			break
		}
		end++
	}
	return start, end
}

// endsLogField reports whether char after a quote shows that the quote closes a
// field, rather than opens the value of a parameter.
func endsLogField(char byte) bool {
	return isLogSpace(char) || strings.IndexByte(`,}];|"`, char) >= 0
}

// logMemberValue returns where the value of the JSON member whose colon is at
// separator begins and ends, without the quotes of a string.
func logMemberValue(text []logByte, separator int, _ bool) (start, end int) {
	start = separator + 1
	for start < len(text) && isLogSpace(text[start].value) {
		start++
	}
	if start < len(text) && text[start].value == '"' {
		return quotedLogValue(text, start)
	}
	if start < len(text) && (text[start].value == '[' || text[start].value == '{') {
		return nestedLogValue(text, start)
	}
	end = start
	for end < len(text) && text[end].value != ',' && text[end].value != '}' && !isLogSpace(text[end].value) {
		end++
	}
	return start, end
}

// nestedLogValue returns the list or object that opens at open up to its closing
// bracket, or the end of a truncated line. Brackets inside strings do not count.
func nestedLogValue(text []logByte, open int) (start, end int) {
	nesting := 0
	for end = open; end < len(text); end++ {
		switch text[end].value {
		case '"':
			_, end = quotedLogValue(text, end)
		case '[', '{':
			nesting++
		case ']', '}':
			nesting--
			if nesting == 0 {
				return open, end + 1
			}
		}
	}
	return open, len(text)
}

// quotedLogValue returns the text between the quote at open and the one that
// closes it, or the end of a truncated line.
func quotedLogValue(text []logByte, open int) (start, end int) {
	start = open + 1
	end = start
	for end < len(text) && (text[end].value != '"' || text[end].depth > text[open].depth) {
		end++
	}
	return start, end
}
