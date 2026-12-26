package mcp

import (
	"context"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
)

// IsServiceTokenRequest reports whether the current request was authenticated
// with a service token. Handlers can use this to remove credentials from
// otherwise readable resources without changing interactive administrator
// responses.
func IsServiceTokenRequest(c *gin.Context) bool {
	_, ok := serviceTokenPrincipal(c)
	return ok
}

// IsReadOnlyServiceTokenRequest reports whether the current request was
// authenticated with a service token that lacks api:write. api:read is a
// read-only role: it keeps every non-secret field but must never receive a
// stored secret. Interactive administrators and api:write management tokens
// are unaffected.
func IsReadOnlyServiceTokenRequest(c *gin.Context) bool {
	principal, ok := serviceTokenPrincipal(c)
	return ok && !principal.HasScope(model.APITokenScopeWrite)
}

func serviceTokenPrincipal(c *gin.Context) (*ServiceTokenPrincipal, bool) {
	value, ok := c.Get(ServiceTokenPrincipalKey)
	if !ok {
		return nil, false
	}

	principal, ok := value.(*ServiceTokenPrincipal)
	return principal, ok && principal != nil
}

type readOnlyServiceTokenContextKey struct{}

// WithReadOnlyServiceToken marks a request context as serving a service token
// that lacks mcp:write. MCP tool handlers only receive the request context, not
// the Gin context that holds the principal, so the MCP router records the
// decision here before the request reaches the MCP server.
func WithReadOnlyServiceToken(ctx context.Context) context.Context {
	return context.WithValue(ctx, readOnlyServiceTokenContextKey{}, true)
}

// IsReadOnlyServiceTokenContext reports whether WithReadOnlyServiceToken
// marked ctx, in which case MCP tools must hide stored secrets.
func IsReadOnlyServiceTokenContext(ctx context.Context) bool {
	readOnly, _ := ctx.Value(readOnlyServiceTokenContextKey{}).(bool)
	return readOnly
}

// RedactValues returns a copy of values with every value replaced by the
// shared redaction placeholder. The keys stay, so a read-only client still sees
// which options or headers are configured without learning their values.
func RedactValues(values map[string]string) map[string]string {
	if values == nil {
		return nil
	}

	redacted := make(map[string]string, len(values))
	for key := range values {
		redacted[key] = settings.RedactedSensitiveValue
	}
	return redacted
}

// RedactURLCredentials hides the secrets a URL can carry: the userinfo password,
// every query value and the fragment. The scheme, host, path and query keys stay
// readable.
// A value that does not parse as a URL but looks like it carries credentials is
// replaced entirely.
func RedactURLCredentials(rawURL string) string {
	if rawURL == "" {
		return rawURL
	}
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return settings.RedactedSensitiveValue
	}
	changed := false
	if parsed.User != nil {
		if _, hasPassword := parsed.User.Password(); hasPassword {
			parsed.User = url.UserPassword(parsed.User.Username(), settings.RedactedSensitiveValue)
		} else {
			parsed.User = url.User(settings.RedactedSensitiveValue)
		}
		changed = true
	}
	if parsed.RawQuery != "" {
		parsed.RawQuery = redactQuery(parsed.RawQuery)
		changed = true
	}
	if parsed.Fragment != "" {
		parsed.Fragment, parsed.RawFragment = settings.RedactedSensitiveValue, ""
		changed = true
	}
	if !changed {
		return rawURL
	}
	return parsed.String()
}

// redactQuery hides every value of a query. A part without a key is a value.
func redactQuery(rawQuery string) string {
	var parts []string
	for part := range strings.SplitSeq(rawQuery, "&") {
		if part == "" {
			continue
		}
		// Trailing equal signs can be the padding of an encoded value.
		rawKey, value, _ := strings.Cut(part, "=")
		key, err := url.QueryUnescape(rawKey)
		if strings.Trim(value, "=") == "" || err != nil || strings.Contains(key, ";") {
			parts = append(parts, settings.RedactedSensitiveValue)
			continue
		}
		parts = append(parts, url.QueryEscape(key)+"="+settings.RedactedSensitiveValue)
	}
	slices.Sort(parts)
	return strings.Join(parts, "&")
}

var (
	goQuotedText = regexp.MustCompile(`"(?:[^"\\]|\\.)*"`)
	absoluteURL  = regexp.MustCompile(`[A-Za-z][A-Za-z0-9+.-]*://[^\s"]+`)
	queryWord    = regexp.MustCompile(`[^\s"]*\?[^\s"]*=[^\s"]*`)
	// quotedURL matches quoted text that is a URL as a whole: one with a host,
	// or a path with a query or a fragment.
	quotedURL = regexp.MustCompile(`^(?:[A-Za-z][A-Za-z0-9+.-]*:)?//|^[^\s?]*\?.*=|^[^\s?#]*/[^\s?#]*[?#]\S`)
)

// RedactURLsInText applies RedactURLCredentials to the URLs a message quotes,
// such as the error of a failed request, and leaves the rest readable. The
// URLs the message is about can be passed as known, so that they are found
// whatever characters they contain.
func RedactURLsInText(text string, known ...string) string {
	if text == "" {
		return text
	}
	known = slices.Clone(known)
	// One URL can be the start of another, so the longest goes first.
	slices.SortFunc(known, func(a, b string) int { return len(b) - len(a) })
	for _, rawURL := range known {
		if rawURL = strings.TrimSpace(rawURL); rawURL != "" {
			text = strings.ReplaceAll(text, rawURL, RedactURLCredentials(rawURL))
		}
	}
	// net/http and net/url quote URLs like %q does. The quotes delimit a URL
	// that contains spaces.
	text = goQuotedText.ReplaceAllStringFunc(text, func(quoted string) string {
		content, err := strconv.Unquote(quoted)
		if err != nil || !quotedURL.MatchString(content) {
			return quoted
		}
		redacted := RedactURLCredentials(content)
		if redacted == content {
			return quoted
		}
		return strconv.Quote(redacted)
	})
	text = absoluteURL.ReplaceAllStringFunc(text, func(match string) string {
		rawURL := strings.TrimRight(match, ".,:;)]}'")
		return RedactURLCredentials(rawURL) + match[len(rawURL):]
	})
	// What is left are URLs without a host, such as a redirect location.
	return queryWord.ReplaceAllStringFunc(text, func(word string) string {
		if path, _, _ := strings.Cut(word, "?"); strings.Contains(path, "://") {
			return word
		}
		return RedactURLCredentials(word)
	})
}

// RedactRequestPath hides the query values of a request path. The path is
// appended to a URL that can have a query already, so it can also continue one.
func RedactRequestPath(path string) string {
	i := strings.IndexAny(path, "?#")
	if before, _, _ := strings.Cut(path, "="); len(before) < len(path) {
		if j := strings.Index(before, "&"); j >= 0 && (i < 0 || j < i) {
			i = j
		}
	}
	if i < 0 {
		return path
	}
	return path[:i+1] + redactQuery(path[i+1:])
}

// RedactNotificationDetails hides the secrets of the URLs in the target and the
// error of a notification.
func RedactNotificationDetails(details map[string]any) {
	target, _ := details["target"].(string)
	for _, field := range []string{"target", "error"} {
		if text, ok := details[field].(string); ok {
			details[field] = RedactURLsInText(text, target)
		}
	}
}

// Caller is who sent an MCP request, for tools that record who acted or must
// not act against the caller, such as a block of the caller's own address.
type Caller struct {
	// Address is the client address of the request, as Gin resolves it.
	Address string
	// Name names the user or service token that authenticated it.
	Name string
	// ReadOnlyUser marks a read-only user, or a token one created: it reaches
	// no more than such a user does through the API.
	ReadOnlyUser bool
}

type callerContextKey struct{}

// WithCaller records the caller of a request in its context. MCP tool
// handlers only receive the request context, so the MCP router records it
// there.
func WithCaller(ctx context.Context, caller Caller) context.Context {
	return context.WithValue(ctx, callerContextKey{}, caller)
}

// CallerOf returns the caller WithCaller recorded, or a zero Caller.
func CallerOf(ctx context.Context) Caller {
	caller, _ := ctx.Value(callerContextKey{}).(Caller)
	return caller
}
