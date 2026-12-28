package inspect

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
)

// Redacted replaces a credential value.
const Redacted = "[redacted]"

// sensitiveNames are parameter and header names whose values are credentials.
// A name counts when it equals one of them or contains one of the markers.
var (
	sensitiveNames = map[string]bool{
		"auth": true, "code": true, "key": true, "pass": true, "pwd": true,
		"sid": true, "sig": true, "jwt": true, "otp": true, "pin": true,
		"ticket": true, "code_verifier": true, "oauth_verifier": true,
		"device_code": true, "pass1": true, "pass2": true,
	}
	// sensitiveWords make a name sensitive as one of its words, such as
	// user[pass] or x-auth. The other names are too common for that:
	// country_code and sort_key are no credentials.
	sensitiveWords = map[string]bool{
		"auth": true, "pass": true, "pwd": true, "sid": true, "otp": true, "jwt": true,
	}
	sensitiveMarkers = []string{
		"password", "passwd", "passphrase", "passcode", "secret", "token",
		"apikey", "api_key", "api-key", "authkey", "auth_key", "auth-key",
		"session", "signature", "credential", "private", "authorization",
		"access_key", "access-key", "subscription-key", "assertion", "sessid",
		"samlresponse", "samlrequest", "csrf", "xsrf",
	}
)

// IsSensitive reports whether a parameter or header name carries a credential.
func IsSensitive(name string) bool {
	name = strings.ToLower(strings.TrimSpace(name))
	if sensitiveNames[name] {
		return true
	}
	for _, marker := range sensitiveMarkers {
		if strings.Contains(name, marker) {
			return true
		}
	}
	for _, word := range strings.FieldsFunc(name, func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9')
	}) {
		if sensitiveWords[word] {
			return true
		}
	}
	return false
}

// Redact removes credentials from an event before it is stored: values of
// sensitive query, path and body parameters, also in the URLs of headers, of
// sensitive request and response headers and of cookies.
// Detection runs before, on the values nginx sent.
func Redact(ev *Event) {
	// The body is read first: its format is in a header.
	if ev.Body != "" {
		ev.Body = redactBody(ev.Body, ev.RequestHeaders["content-type"])
	}
	// The path is decoded, so an encoded question mark reads as a query.
	ev.URI = redactURL(ev.URI)
	ev.Query = RedactQuery(ev.Query)
	ev.Referer = redactURL(ev.Referer)
	for name, v := range ev.RequestHeaders {
		ev.RequestHeaders[name] = redactHeader(name, v)
	}
	for name, v := range ev.ResponseHeaders {
		ev.ResponseHeaders[name] = redactHeader(name, v)
	}
}

// urlHeaders hold a URL, which can also be a relative one.
var urlHeaders = map[string]bool{
	"referer": true, "origin": true, "location": true, "content-location": true, "refresh": true,
}

// redactHeader redacts the value of one header, by its lowercase name.
func redactHeader(name, v string) string {
	switch {
	case name == "cookie":
		return redactCookie(v)
	case name == "set-cookie":
		return redactSetCookie(v)
	case IsSensitive(name):
		return Redacted
	case name == "link":
		return redactLink(v)
	case urlHeaders[name], strings.HasPrefix(v, "/"), strings.Contains(v, "://"):
		// A redirect can carry an authorization code or a token, and so can
		// any header a proxy passes a URL in, such as X-Original-URL.
		return redactURL(v)
	}
	return v
}

// RedactQuery replaces the values of sensitive parameters of a raw query and
// leaves every other byte as it was, so payloads stay visible.
func RedactQuery(query string) string {
	if query == "" {
		return query
	}
	var b strings.Builder
	b.Grow(len(query))
	for i, pair := range strings.Split(query, "&") {
		if i > 0 {
			b.WriteByte('&')
		}
		key, v, hasValue := strings.Cut(pair, "=")
		name := unescape(strings.ReplaceAll(key, "+", " "))
		if hasValue && (IsSensitive(name) || nestedCredential(v)) {
			b.WriteString(key)
			b.WriteString("=")
			b.WriteString(Redacted)
			continue
		}
		b.WriteString(pair)
	}
	return b.String()
}

var (
	// nestedParameter matches the name of a parameter of a URL.
	nestedParameter = regexp.MustCompile(`[?&#;]([^=?&#;]{1,128})=`)
	// userInfo matches the user and password of a URL.
	userInfo = regexp.MustCompile(`([A-Za-z][A-Za-z0-9+.\-]*://)[^/?#\s]*@`)
	// pathParameter matches a parameter of a path, such as ;jsessionid=.
	pathParameter = regexp.MustCompile(`;([^=;/?#]{1,128})=[^;/?#]*`)
	// linkTarget matches a URL of a Link header, also one that was cut off.
	linkTarget = regexp.MustCompile(`<[^<>]*(?:>|$)`)
)

// nestedCredential reports whether a value carries a credential itself: a URL,
// such as the page to return to after a login, or a JSON document.
func nestedCredential(v string) bool {
	v = decode(v)
	if jsonMember.MatchString(v) && redactJSON(v) != v {
		return true
	}
	for _, m := range nestedParameter.FindAllStringSubmatch(v, -1) {
		if IsSensitive(m[1]) {
			return true
		}
	}
	return userInfo.MatchString(v)
}

// redactPathParams redacts the parameters some servers keep in the path when
// the client takes no cookies.
func redactPathParams(path string) string {
	return pathParameter.ReplaceAllStringFunc(path, func(m string) string {
		name, _, _ := strings.Cut(m[1:], "=")
		if !IsSensitive(name) {
			return m
		}
		return ";" + name + "=" + Redacted
	})
}

// redactURL redacts the user, the path parameters and the query of a URL and
// its fragment, where a token of the OAuth implicit flow travels.
func redactURL(raw string) string {
	base, fragment, hasFragment := strings.Cut(raw, "#")
	path, query, hasQuery := strings.Cut(base, "?")
	base = redactPathParams(userInfo.ReplaceAllString(path, "${1}"+Redacted+"@"))
	if hasQuery {
		base += "?" + RedactQuery(query)
	}
	switch {
	case !hasFragment:
		return base
	case strings.Contains(fragment, "?"):
		// The route of a page that keeps its own query there.
		return base + "#" + redactURL(fragment)
	default:
		return base + "#" + RedactQuery(fragment)
	}
}

// redactLink redacts every URL of a Link header, which can name several.
func redactLink(header string) string {
	if !strings.Contains(header, "<") {
		return redactURL(header)
	}
	return linkTarget.ReplaceAllStringFunc(header, func(m string) string {
		target, closed := strings.CutSuffix(m[1:], ">")
		if closed {
			return "<" + redactURL(target) + ">"
		}
		return "<" + redactURL(target)
	})
}

func byteCount(v string) string { return "[" + strconv.Itoa(len(v)) + " bytes]" }

// redactCookie keeps the cookie names and the length of each value, which is
// enough to see what a client sends without storing sessions.
func redactCookie(header string) string {
	parts := strings.Split(header, ";")
	for i, part := range parts {
		part = strings.TrimSpace(part)
		name, v, ok := strings.Cut(part, "=")
		switch {
		case ok:
			parts[i] = name + "=" + byteCount(v)
		case part != "":
			// A cookie without a name is a value.
			parts[i] = byteCount(part)
		default:
			parts[i] = ""
		}
	}
	return strings.Join(parts, "; ")
}

// cookieAttributes are the attributes of a Set-Cookie header with a value,
// cookieFlags the ones without.
var (
	cookieAttributes = map[string]bool{
		"expires": true, "max-age": true, "domain": true, "path": true,
		"samesite": true, "priority": true,
	}
	cookieFlags = map[string]bool{"secure": true, "httponly": true, "partitioned": true}
	// nextCookie matches where another cookie starts in joined headers. The
	// comma of an Expires date is followed by a day, not by a name and "=".
	nextCookie = regexp.MustCompile(`,\s*[^\s=;,]+=`)
)

// redactSetCookie keeps the names of the cookies, the length of each value
// and the attributes, which say how a cookie is protected. Nginx joins the
// headers of several cookies with commas.
func redactSetCookie(header string) string {
	var b strings.Builder
	start := 0
	for _, loc := range nextCookie.FindAllStringIndex(header, -1) {
		b.WriteString(redactOneSetCookie(header[start:loc[0]]))
		b.WriteByte(',')
		start = loc[0] + 1
	}
	b.WriteString(redactOneSetCookie(header[start:]))
	return b.String()
}

// redactOneSetCookie redacts one cookie: the first pair is the cookie whatever
// its name, and what follows is kept only when it is a known attribute.
func redactOneSetCookie(cookie string) string {
	parts := strings.Split(cookie, ";")
	for i, part := range parts {
		trimmed := strings.TrimSpace(part)
		lead := part[:len(part)-len(strings.TrimLeft(part, " "))]
		name, v, ok := strings.Cut(trimmed, "=")
		lower := strings.ToLower(name)
		switch {
		case trimmed == "", i > 0 && !ok && cookieFlags[lower]:
		case i > 0 && ok && cookieAttributes[lower]:
			// A cookie without a name can follow the comma.
			kept, rest, joined := v, "", false
			if lower == "expires" {
				if day, date, found := strings.Cut(v, ","); found {
					date, rest, joined = strings.Cut(date, ",")
					kept = day + "," + date
				}
			} else {
				kept, rest, joined = strings.Cut(v, ",")
			}
			if joined {
				parts[i] = lead + name + "=" + kept + ", " + byteCount(strings.TrimSpace(rest))
			}
		case ok:
			parts[i] = lead + name + "=" + byteCount(v)
		default:
			parts[i] = lead + byteCount(trimmed)
		}
	}
	return strings.Join(parts, ";")
}

var (
	// jsonStart matches a body that is JSON whatever its content type says:
	// many clients send JSON as a form or name no type at all.
	jsonStart = regexp.MustCompile(`^\s*(?:\{\s*["}]|\[\s*["\[{\]])`)
	// jsonMember matches the name of a member anywhere, as in a message of a
	// protocol that puts something in front of the JSON.
	jsonMember = regexp.MustCompile(`"\s*:\s*["{\[\-0-9]`)
	// xmlTag matches the start of an element, xmlAttribute an attribute.
	xmlTag       = regexp.MustCompile(`<([\w:.\-]{1,128})(?:\s[^<>]*)?>`)
	xmlAttribute = regexp.MustCompile(`([\w:.\-]{1,128})(\s*=\s*)("[^"]*"?|'[^']*'?)`)
	// multipartField matches a named part of a multipart form: its headers
	// and its value, up to the next boundary or the end of a body cut off.
	multipartField = regexp.MustCompile(`(?is)(content-disposition:[^\r\n]*?\bname="?([^"\r\n;]*)"?[^\r\n]*(?:\r?\n[^\r\n]+)*\r?\n\r?\n)(.*?)(\r?\n--|$)`)
)

// redactBody redacts a request body. The content type only tells a multipart
// form; every other format is told by the body itself, since clients declare
// the wrong type or none.
func redactBody(body, contentType string) string {
	if strings.Contains(strings.ToLower(contentType), "multipart/") && multipartField.MatchString(body) {
		return multipartField.ReplaceAllStringFunc(body, func(m string) string {
			parts := multipartField.FindStringSubmatch(m)
			switch {
			case IsSensitive(parts[2]):
				return parts[1] + Redacted + parts[4]
			case jsonMember.MatchString(parts[3]):
				return parts[1] + redactJSON(parts[3]) + parts[4]
			}
			return m
		})
	}
	switch {
	case jsonStart.MatchString(body):
		return redactJSON(body)
	case strings.HasPrefix(strings.TrimSpace(body), "<"):
		return redactXML(body)
	case jsonMember.MatchString(body):
		body = redactJSON(body)
	}
	return RedactQuery(body)
}

// redactXML redacts the sensitive elements of an XML document up to their end
// tag, and the sensitive attributes. In an XML-RPC call the values have no
// name of their own, so all of them go.
func redactXML(body string) string {
	call := strings.Contains(body, "<methodCall")
	var b strings.Builder
	copied := 0
	for copied < len(body) {
		loc := xmlTag.FindStringSubmatchIndex(body[copied:])
		if loc == nil {
			break
		}
		name, end := body[copied+loc[2]:copied+loc[3]], copied+loc[1]
		b.WriteString(body[copied:end])
		copied = end
		if body[end-2] == '/' || !IsSensitive(name) && !(call && name == "value") {
			continue
		}
		stop := len(body)
		if n := xmlEnd(body[end:], name); n >= 0 {
			stop = end + n
		}
		if strings.TrimSpace(body[end:stop]) != "" {
			b.WriteString(Redacted)
		}
		copied = stop
	}
	b.WriteString(body[copied:])
	return xmlAttribute.ReplaceAllStringFunc(b.String(), func(m string) string {
		parts := xmlAttribute.FindStringSubmatch(m)
		if !IsSensitive(parts[1]) {
			return m
		}
		return parts[1] + parts[2] + `"` + Redacted + `"`
	})
}

// xmlEnd returns where the end tag of an element starts, -1 without one. The
// end tag of an element whose name only starts the same is another one.
func xmlEnd(s, name string) int {
	tag := "</" + name
	for from := 0; ; {
		n := strings.Index(s[from:], tag)
		if n < 0 {
			return -1
		}
		from += n
		after := from + len(tag)
		if after == len(s) || strings.IndexByte("> \t\r\n", s[after]) >= 0 {
			return from
		}
		from = after
	}
}

// redactJSON replaces the values of the sensitive members of a JSON document,
// also whole arrays and objects, and leaves every other byte as it was. The
// document may end anywhere: a body cut to the capture limit inside a
// password still has the start of the password.
func redactJSON(body string) string {
	var b strings.Builder
	copied := 0
	for i := 0; i < len(body); {
		if body[i] != '"' {
			i++
			continue
		}
		end := jsonStringEnd(body, i)
		colon := skipJSONSpace(body, end)
		if colon >= len(body) || body[colon] != ':' {
			i = end
			continue
		}
		start := skipJSONSpace(body, colon+1)
		if start >= len(body) {
			break
		}
		sensitive := IsSensitive(jsonText(body[i:end]))
		if !sensitive && body[start] != '"' {
			// The members of an object are looked at one by one.
			i = start
			continue
		}
		stop := jsonValueEnd(body, start)
		value := body[start:stop]
		i = stop
		if value == "null" || value == "true" || value == "false" ||
			!sensitive && !nestedCredential(jsonText(value)) {
			continue
		}
		b.WriteString(body[copied:start])
		b.WriteString(`"` + Redacted + `"`)
		copied = stop
	}
	b.WriteString(body[copied:])
	return b.String()
}

// jsonEscapes undoes the escapes that matter in a string that is cut off.
var jsonEscapes = strings.NewReplacer(`\\`, `\`, `\"`, `"`, `\/`, `/`, `\u0026`, `&`, `\u003d`, `=`, `\u003D`, `=`)

// jsonText decodes a quoted string.
func jsonText(quoted string) string {
	var text string
	if json.Unmarshal([]byte(quoted), &text) != nil {
		return jsonEscapes.Replace(strings.Trim(quoted, `"`))
	}
	return text
}

func skipJSONSpace(s string, i int) int {
	for i < len(s) && (s[i] == ' ' || s[i] == '\t' || s[i] == '\r' || s[i] == '\n') {
		i++
	}
	return i
}

// jsonStringEnd returns the end of the string that starts at i, after its
// closing quote.
func jsonStringEnd(s string, i int) int {
	for i++; i < len(s); i++ {
		switch s[i] {
		case '\\':
			i++
		case '"':
			return i + 1
		}
	}
	return len(s)
}

// jsonValueEnd returns the end of the value that starts at i.
func jsonValueEnd(s string, i int) int {
	switch s[i] {
	case '"':
		return jsonStringEnd(s, i)
	case '{', '[':
		depth := 0
		for i < len(s) {
			switch s[i] {
			case '"':
				i = jsonStringEnd(s, i)
				continue
			case '{', '[':
				depth++
			case '}', ']':
				depth--
			}
			i++
			if depth == 0 {
				return i
			}
		}
		return len(s)
	}
	if n := strings.IndexAny(s[i:], ",]} \t\r\n"); n >= 0 {
		return i + n
	}
	return len(s)
}
