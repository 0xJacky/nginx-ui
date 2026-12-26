package inspect

import (
	"net/url"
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
		"sid": true, "sig": true, "jwt": true, "otp": true,
	}
	sensitiveMarkers = []string{
		"password", "passwd", "secret", "token", "apikey", "api_key", "api-key",
		"session", "signature", "credential", "private", "authorization",
		"access_key", "access-key",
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
	return false
}

// Redact removes credentials from an event before it is stored: values of
// sensitive query and form parameters, of sensitive headers and of cookies.
// Detection runs before, on the values nginx sent.
func Redact(ev *Event) {
	ev.Query = RedactQuery(ev.Query)
	ev.Referer = redactURL(ev.Referer)
	for name, v := range ev.RequestHeaders {
		switch {
		case name == "cookie":
			ev.RequestHeaders[name] = redactCookie(v)
		case IsSensitive(name):
			ev.RequestHeaders[name] = Redacted
		case name == "referer" || name == "origin":
			ev.RequestHeaders[name] = redactURL(v)
		}
	}
	if ev.Body != "" {
		ev.Body = redactBody(ev.Body, ev.RequestHeaders["content-type"])
	}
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
		key, _, hasValue := strings.Cut(pair, "=")
		name, err := url.QueryUnescape(key)
		if err != nil {
			name = key
		}
		if hasValue && IsSensitive(name) {
			b.WriteString(key)
			b.WriteString("=")
			b.WriteString(Redacted)
			continue
		}
		b.WriteString(pair)
	}
	return b.String()
}

func redactURL(raw string) string {
	path, query, ok := strings.Cut(raw, "?")
	if !ok {
		return raw
	}
	return path + "?" + RedactQuery(query)
}

// redactCookie keeps the cookie names and the length of each value, which is
// enough to see what a client sends without storing sessions.
func redactCookie(header string) string {
	parts := strings.Split(header, ";")
	for i, part := range parts {
		name, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok {
			continue
		}
		parts[i] = name + "=[" + strconv.Itoa(len(v)) + " bytes]"
	}
	return strings.Join(parts, "; ")
}

var jsonSensitive = regexp.MustCompile(`"([A-Za-z0-9_\-]{1,64})"\s*:\s*"(?:[^"\\]|\\.)*"`)

func redactBody(body, contentType string) string {
	contentType = strings.ToLower(contentType)
	switch {
	case strings.Contains(contentType, "application/x-www-form-urlencoded"):
		return RedactQuery(body)
	case strings.Contains(contentType, "json"):
		return jsonSensitive.ReplaceAllStringFunc(body, func(m string) string {
			name := jsonSensitive.FindStringSubmatch(m)[1]
			if !IsSensitive(name) {
				return m
			}
			return `"` + name + `":"` + Redacted + `"`
		})
	}
	return body
}
