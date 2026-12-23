package nginx

import "strings"

// pathDirectives are the directives whose only parameter is a file-system
// path. Their value can be rewritten as a whole without changing its meaning.
var pathDirectives = map[string]struct{}{
	"include":                       {},
	"root":                          {},
	"alias":                         {},
	"auth_basic_user_file":          {},
	"ssl_certificate":               {},
	"ssl_certificate_key":           {},
	"ssl_trusted_certificate":       {},
	"ssl_client_certificate":        {},
	"ssl_crl":                       {},
	"ssl_dhparam":                   {},
	"ssl_password_file":             {},
	"ssl_session_ticket_key":        {},
	"ssl_stapling_file":             {},
	"proxy_ssl_certificate":         {},
	"proxy_ssl_certificate_key":     {},
	"proxy_ssl_trusted_certificate": {},
	"proxy_ssl_crl":                 {},
	"grpc_ssl_certificate":          {},
	"grpc_ssl_certificate_key":      {},
	"grpc_ssl_trusted_certificate":  {},
	"grpc_ssl_crl":                  {},
	"uwsgi_ssl_certificate":         {},
	"uwsgi_ssl_certificate_key":     {},
	"uwsgi_ssl_trusted_certificate": {},
	"uwsgi_ssl_crl":                 {},
}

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

// pathParamFor writes path as one nginx parameter for a target running goos.
//
// Only a Windows target is changed. Nginx reads a backslash as an escape in
// every parameter, so "C:\nginx\conf" holds a line break, and an unquoted
// space splits "C:\Program Files\nginx" into two parameters. On Windows the
// backslashes become forward slashes, which nginx for Windows accepts, and a
// value with whitespace is quoted. A value that is already quoted keeps its
// quotes. Other targets get the value back as it is.
func pathParamFor(goos, path string) string {
	if goos != "windows" {
		return path
	}

	value := strings.TrimSpace(path)
	if value == "" || strings.HasPrefix(value, "data:") {
		return path
	}

	if n := len(value); n >= 2 && (value[0] == '"' || value[0] == '\'') && value[n-1] == value[0] {
		quote := value[:1]
		inner := value[1 : n-1]
		// An escaped quote means the value is not a plain path; leave it.
		if strings.Contains(inner, `\`+quote) {
			return path
		}
		inner = strings.ReplaceAll(inner, `\\`, "/")
		inner = strings.ReplaceAll(inner, `\`, "/")
		return quote + inner + quote
	}

	// Quotes inside, or syntax such as a trailing comment, mean this is not a
	// single plain path. A backslash before whitespace is an escaped space
	// that nginx already keeps in the parameter.
	if strings.ContainsAny(value, "\"'#;{}") || hasEscapedWhitespace(value) {
		return path
	}

	value = strings.ReplaceAll(value, `\`, "/")
	if strings.ContainsAny(value, " \t\r\n") {
		return `"` + value + `"`
	}
	return value
}

func hasEscapedWhitespace(value string) bool {
	for i := 0; i+1 < len(value); i++ {
		if value[i] == '\\' && strings.ContainsRune(" \t\r\n", rune(value[i+1])) {
			return true
		}
	}
	return false
}
