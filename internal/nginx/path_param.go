package nginx

import (
	"regexp"
	"strings"

	"github.com/0xJacky/Nginx-UI/internal/ngxconf/lexer"
)

// pathDirectives are the directives whose only parameter is a file-system
// path. Their value can be rewritten as a whole without changing its meaning.
var pathDirectives = map[string]struct{}{
	"include":                           {},
	"root":                              {},
	"alias":                             {},
	"auth_basic_user_file":              {},
	"ssl_certificate":                   {},
	"ssl_certificate_key":               {},
	"ssl_trusted_certificate":           {},
	"ssl_client_certificate":            {},
	"ssl_crl":                           {},
	"ssl_dhparam":                       {},
	"ssl_password_file":                 {},
	"ssl_session_ticket_key":            {},
	"ssl_stapling_file":                 {},
	"ssl_ech_file":                      {},
	"proxy_ssl_certificate":             {},
	"proxy_ssl_certificate_key":         {},
	"proxy_ssl_trusted_certificate":     {},
	"proxy_ssl_crl":                     {},
	"proxy_ssl_password_file":           {},
	"grpc_ssl_certificate":              {},
	"grpc_ssl_certificate_key":          {},
	"grpc_ssl_trusted_certificate":      {},
	"grpc_ssl_crl":                      {},
	"grpc_ssl_password_file":            {},
	"uwsgi_ssl_certificate":             {},
	"uwsgi_ssl_certificate_key":         {},
	"uwsgi_ssl_trusted_certificate":     {},
	"uwsgi_ssl_crl":                     {},
	"uwsgi_ssl_password_file":           {},
	"zone_sync_ssl_certificate":         {},
	"zone_sync_ssl_certificate_key":     {},
	"zone_sync_ssl_trusted_certificate": {},
	"zone_sync_ssl_crl":                 {},
	"zone_sync_ssl_password_file":       {},
}

// nonFilePrefixes start a certificate or key value that nginx does not open as
// a file: inline PEM, a key of an OpenSSL engine and one of an OpenSSL store.
var nonFilePrefixes = []string{"data:", "engine:", "store:"}

// bracedVariable is a "${name}" reference, whose braces nginx keeps in an
// unquoted parameter.
var bracedVariable = regexp.MustCompile(`\$\{\w+\}`)

// nextToken matches the start of a quoted parameter or a comment. Inside a word
// nginx reads both characters as they are, as in "C:\Users\O'Brien\c#".
var nextToken = regexp.MustCompile(`(^|\s)['#]`)

// isPathDirective reports whether the only parameter of directive is a
// file-system path.
func isPathDirective(directive string) bool {
	_, ok := pathDirectives[strings.ToLower(strings.TrimSpace(directive))]
	return ok
}

// PathParam writes a file-system path of the machine that runs nginx as one
// nginx directive parameter. See pathParamFor.
func PathParam(path string) string {
	return pathParamFor(targetGOOS(), path)
}

// PathParamFor is PathParam for a target running goos. See pathParamFor.
func PathParamFor(goos, path string) string {
	return pathParamFor(goos, path)
}

// pathParamFor writes path as one nginx parameter for a target running goos.
// The path is either one the OS spells, such as the result of filepath.Join,
// or a parameter as the configuration has it.
//
// Only a Windows target is changed. Nginx reads a backslash as an escape in
// every parameter, so "C:\nginx\conf" holds a line break, and an unquoted
// space splits "C:\Program Files\nginx" into two parameters. On Windows the
// backslashes become forward slashes, which nginx for Windows accepts, and a
// value with whitespace is quoted. A value that is already quoted keeps its
// quotes. Whatever is not certainly one plain path is left as it is, and other
// targets get every value back unchanged.
func pathParamFor(goos, path string) string {
	if goos != "windows" {
		return path
	}

	value := strings.TrimSpace(path)
	quote := ""
	if n := len(value); n >= 2 && (value[0] == '"' || value[0] == '\'') && value[n-1] == value[0] {
		quote, value = value[:1], value[1:n-1]
	}
	if !isPlainPath(value) {
		return path
	}

	// Nginx drops the backslash of an escaped quote, whichever quotes enclose
	// the value, so it is not a separator.
	if strings.Contains(value, `\'`) || strings.Contains(value, `\"`) {
		return path
	}

	if quote != "" {
		// A quote inside ends the first of several values.
		if strings.Contains(value, quote) {
			return path
		}
	} else if strings.ContainsAny(bracedVariable.ReplaceAllString(value, ""), "\";{}\r\n") ||
		nextToken.MatchString(value) || hasEscapedWhitespace(path) {
		// Not a single plain path. A backslash before whitespace is an escaped
		// space that nginx already keeps in the parameter.
		return path
	}

	value, ok := slashPath(value)
	if !ok {
		return path
	}
	if quote == "" && strings.ContainsAny(value, " \t") {
		quote = `"`
	}
	return quote + value + quote
}

// isPlainPath reports whether value, without its quotes, names a file. A value
// that starts with a variable may evaluate to inline PEM, so it does not count.
func isPlainPath(value string) bool {
	if value == "" || value[0] == '$' {
		return false
	}
	for _, prefix := range nonFilePrefixes {
		if strings.HasPrefix(value, prefix) {
			return false
		}
	}
	return true
}

// slashPath writes the backslashes of a Windows path, escaped or not, as
// forward slashes. It returns false for a path that starts with backslashes
// but is not certainly a UNC path: "\\nginx\\a.cer" may be the escaped form
// of "\nginx\a.cer". It also returns false for a relative path such as
// ".\a.cer": nginx for Windows takes a name whose second character is "/" as
// absolute, so "./a.cer" would no longer be looked up below conf.
func slashPath(value string) (string, bool) {
	if len(value) > 1 && value[0] != '\\' && value[1] == '\\' {
		return "", false
	}
	rest := strings.TrimLeft(value, `\`)
	prefix := ""
	switch leading := len(value) - len(rest); {
	case leading == 0:
	case leading == 4, leading == 2 && !strings.Contains(rest, `\\`):
		prefix = "//"
	default:
		return "", false
	}
	rest = strings.ReplaceAll(rest, `\\`, "/")
	return prefix + strings.ReplaceAll(rest, `\`, "/"), true
}

func hasEscapedWhitespace(value string) bool {
	for i := 0; i+1 < len(value); i++ {
		if value[i] == '\\' && strings.ContainsRune(" \t\r\n", rune(value[i+1])) {
			return true
		}
	}
	return false
}

// ParamPath returns the path held by a directive parameter written as param.
// It is the counterpart of PathParam: a single quoted parameter comes back
// without its quotes and escapes, and any other text as it is.
func ParamPath(param string) string {
	tokens, err := lexer.ScanAll(strings.TrimSpace(param))
	if err != nil || len(tokens) != 1 || tokens[0].Quote == 0 {
		return param
	}
	return tokens[0].Value
}
