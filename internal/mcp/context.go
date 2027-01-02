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
type serviceTokenContextKey struct{}

// WithServiceToken marks a request context as serving any service token
// (read or write), so MCP tool handlers and outbound sync helpers can enforce
// service-token-only restrictions.
func WithServiceToken(ctx context.Context) context.Context {
	return context.WithValue(ctx, serviceTokenContextKey{}, true)
}

// IsServiceTokenContext reports whether WithServiceToken marked ctx.
func IsServiceTokenContext(ctx context.Context) bool {
	isToken, _ := ctx.Value(serviceTokenContextKey{}).(bool)
	return isToken
}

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
// readable, which the URL of a site needs. See RedactAddress for an address of
// the settings.
// A value that does not parse as a URL but looks like it carries credentials is
// replaced entirely.
func RedactURLCredentials(rawURL string) string {
	redacted := redactUserInfo(rawURL)
	if addressHost.MatchString(redacted) {
		// url.Parse refuses an IP address and a port without a scheme.
		return redacted
	}
	parsed, err := url.Parse(redacted)
	if err != nil {
		return settings.RedactedSensitiveValue
	}
	if parsed.RawQuery == "" && parsed.Fragment == "" {
		return redacted
	}
	if parsed.RawQuery != "" {
		parsed.RawQuery = redactQuery(parsed.RawQuery)
	}
	if parsed.Fragment != "" {
		parsed.Fragment, parsed.RawFragment = settings.RedactedSensitiveValue, ""
	}
	return parsed.String()
}

var (
	// urlStart matches what comes before the authority of a URL.
	urlStart = regexp.MustCompile(`^(?:[A-Za-z][A-Za-z0-9+.-]*:)?/+`)
	// nestedURL matches the start of a URL in the path of another one, which is
	// how a mirror is asked for a file.
	nestedURL = regexp.MustCompile(`/[A-Za-z][A-Za-z0-9+.-]*:/`)
	// encodedURL matches such a URL with escaped separators and user information.
	encodedURL = regexp.MustCompile(`(/[A-Za-z][A-Za-z0-9+.-]*(?i:%3A/|:%2F|%3A%2F)(?i:/|%2F)*)[^?#]*(?i:@|%40)[^?#]*`)
)

// redactUserInfo hides the user information of a URL, and of a URL in its path,
// and leaves the query alone, for a link the browser has to open. User
// information without a password is a token and hidden as a whole. A value that
// does not parse, or has user information where url.Parse finds none, is
// replaced entirely.
func redactUserInfo(rawURL string) string {
	if addressHost.MatchString(rawURL) {
		return rawURL
	}
	if _, err := url.Parse(rawURL); err != nil {
		return settings.RedactedSensitiveValue
	}
	nested := ""
	if at := nestedURL.FindStringIndex(rawURL); at != nil && !strings.ContainsAny(rawURL[:at[0]], "?#") {
		rawURL, nested = rawURL[:at[0]+1], rawURL[at[0]+1:]
		if nestedURL.MatchString(nested) {
			// No mirror asks another one. A check for each level would make a long
			// path of them expensive.
			if strings.Contains(nested, "@") || strings.Contains(nested, "%40") {
				nested = settings.RedactedSensitiveValue
			}
		} else {
			nested = redactUserInfo(nested)
		}
	}
	start := urlStart.FindString(rawURL)
	rest := rawURL[len(start):]
	rest = encodedURL.ReplaceAllString(rest, "${1}"+settings.RedactedSensitiveValue)

	authority, _ := cutAuthority(rest)
	at := strings.LastIndex(authority, "@")
	switch {
	case at < 0 || start == "/":
		return start + rest + nested
	case !strings.HasSuffix(start, "//"):
		// An address without a scheme, such as user:password@host:3128.
		return settings.RedactedSensitiveValue
	}
	user, password, _ := strings.Cut(authority[:at], ":")
	switch password {
	case "", "x-oauth-basic", "***", "xxxxx":
		// The user name can be the token: it is often sent without a password or
		// with a fixed one, or net/http and net/url have hidden the password.
		return start + settings.RedactedSensitiveValue + rest[at:] + nested
	}
	return start + user + ":" + settings.RedactedSensitiveValue + rest[at:] + nested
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

// urlPunctuation can follow a URL in a text without being a part of it.
const urlPunctuation = `.,:;)]}>'\`

var (
	goQuotedText = regexp.MustCompile(`"(?:[^"\\]|\\.)*"`)
	absoluteURL  = regexp.MustCompile(`[A-Za-z][A-Za-z0-9+.-]*://[^\s"]+`)
	queryWord    = regexp.MustCompile(`[^\s"]*\?[^\s"]*=[^\s"]*`)
	// quotedURL matches quoted text that is a URL as a whole: one with a host,
	// user information in front of a host, or a path with a query or a
	// fragment.
	quotedURL = regexp.MustCompile(`^(?:[A-Za-z][A-Za-z0-9+.-]*:)?//|^[^\s?]*\?.*=|^[^\s?#]*/[^\s?#]*[?#]\S|^[^\s/@:]+:\S.*@`)
	// parseError matches the error of url.Parse. Its reason quotes the part that
	// did not parse, which can be the start of a password. The quoted URL need
	// not show that: it ends before a "#", and so before the "@".
	parseError = regexp.MustCompile(`parse "(?:[^"\\]|\\.)*"(: [^"\n]*)"(?:[^"\\]|\\.)*"`)
)

// hideParseReason hides both the URL and the reason in an error of url.Parse, see
// parseError.
func hideParseReason(text string) string {
	hidden := strconv.Quote(settings.RedactedSensitiveValue)
	return parseError.ReplaceAllString(text, "parse "+hidden+"${1}"+hidden)
}

// RedactURLsInText applies RedactURLCredentials to the URLs a message quotes,
// such as the error of a failed request, and leaves the rest readable. The
// URLs the message is about can be passed as known, so that they are found
// whatever characters they contain.
func RedactURLsInText(text string, known ...string) string {
	text = redactKnownURLs(hideParseReason(text), RedactURLCredentials, known)
	return redactURLsInText(text, RedactURLCredentials)
}

// redactKnownURLs redacts the URLs a message is about.
func redactKnownURLs(text string, redactURL func(string) string, known []string) string {
	known = slices.Clone(known)
	// One URL can be the start of another, so the longest goes first.
	slices.SortFunc(known, func(a, b string) int { return len(b) - len(a) })
	for _, rawURL := range known {
		if rawURL = strings.TrimSpace(rawURL); rawURL != "" {
			text = strings.ReplaceAll(text, rawURL, redactURL(rawURL))
		}
	}
	return text
}

// redactURLsInText redacts the URLs it finds in a message.
func redactURLsInText(text string, redactURL func(string) string) string {
	// net/http and net/url quote URLs like %q does. The quotes delimit a URL
	// that contains spaces.
	text = goQuotedText.ReplaceAllStringFunc(text, func(quoted string) string {
		content, err := strconv.Unquote(quoted)
		if err != nil || !quotedURL.MatchString(content) {
			return quoted
		}
		redacted := redactURL(content)
		if redacted == content {
			return quoted
		}
		return strconv.Quote(redacted)
	})
	text = absoluteURL.ReplaceAllStringFunc(text, func(match string) string {
		rawURL := strings.TrimRight(match, urlPunctuation)
		return redactURL(rawURL) + match[len(rawURL):]
	})
	// What is left are URLs without a host, such as a redirect location.
	return queryWord.ReplaceAllStringFunc(text, func(word string) string {
		if path, _, _ := strings.Cut(word, "?"); strings.Contains(path, "://") {
			return word
		}
		return redactURL(word)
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

// RedactNotificationDetails hides the secrets of the URLs in every text of a
// notification, such as an error, the response it repeats and the catalogs of a
// list of plugin updates. The link of the notification itself stays.
func RedactNotificationDetails(details map[string]any) {
	RedactCatalog(details["updates"])
	redactText := func(text string) string { return RedactAddressesInText(text) }
	if target, ok := details["target"].(string); ok {
		// A site alert is about the URL of a site, which can have any path.
		redactText = func(text string) string { return RedactURLsInText(text, target) }
	}
	for key, value := range details {
		switch text, isText := value.(string); {
		case key == "url" || key == "updates":
		case isText:
			details[key] = redactText(text)
		default:
			redactStrings(value, key, func(_, text string) string { return redactText(text) })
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
