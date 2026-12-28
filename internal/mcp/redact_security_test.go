package mcp

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/require"
)

func TestRedactURLCredentials(t *testing.T) {
	placeholder := settings.RedactedSensitiveValue
	for _, tt := range []struct {
		name string
		in   string
		want string
	}{
		{"empty", "", ""},
		{"plain URL", "https://example.com/health", "https://example.com/health"},
		{"password", "https://probe:secret@example.com/health", "https://probe:" + placeholder + "@example.com/health"},
		{"bare userinfo token", "https://secret@example.com/", "https://" + placeholder + "@example.com/"},
		{"query values", "https://example.com/health?token=secret&mode=full", "https://example.com/health?mode=" + placeholder + "&token=" + placeholder},
		{"query without a key", "https://example.com/up?secret", "https://example.com/up?" + placeholder},
		{"padded value without a key", "https://example.com/up?secret==", "https://example.com/up?" + placeholder},
		{"semicolon in the query", "https://example.com/up?secret;a=1", "https://example.com/up?" + placeholder},
		{"broken query key", "https://example.com/up?%zz=secret&a=1", "https://example.com/up?" + placeholder + "&a=" + placeholder},
		{"fragment", "https://example.com/cb#access_token=secret", "https://example.com/cb#" + placeholder},
		{"unparseable", "https://exa mple.com/%zz?token=secret", placeholder},
		{"invalid port", "http://user:pa/secret@proxy.example:3128", placeholder},
		{"invalid escape in the password", "http://user:%zzsecret@proxy.example:3128", placeholder},
		{"escaped password", "http://user:s%40cr%2Fet%3A@proxy.example:3128", "http://user:" + placeholder + "@proxy.example:3128"},
		{"unescaped at sign", "http://user:sec@ret@proxy.example:3128", "http://user:" + placeholder + "@proxy.example:3128"},
		{"no scheme", "user:secret@proxy.example:3128", placeholder},
		{"no scheme and a slash", "user:secret@pa/ss@proxy.example:3128", placeholder},
		{"no scheme and a user url.Parse refuses", "user_1:secret@proxy.example:3128", placeholder},
		{"no scheme and only a token", "secret@proxy.example", placeholder},
		{"no scheme but slashes", "//user:secret@proxy.example:3128", "//user:" + placeholder + "@proxy.example:3128"},
		{"one slash after the scheme", "http:/user:secret@proxy.example", placeholder},
		{"three slashes", "http:///user:secret@proxy.example", "http:///user:" + placeholder + "@proxy.example"},
		{"SOCKS proxy", "socks5://user:secret@proxy.example:1080", "socks5://user:" + placeholder + "@proxy.example:1080"},
		{"token and port", "https://secret@mirror.example:8443/a", "https://" + placeholder + "@mirror.example:8443/a"},
		{"token and port without a scheme", "secret@mirror.example:8443", placeholder},
		{"password and query", "https://user:secret@example.com/?key=secret", "https://user:" + placeholder + "@example.com/?key=" + placeholder},
		{"token as the user name", "https://secret:@api.example/v1", "https://" + placeholder + "@api.example/v1"},
		{"password net/http has hidden", "https://secret:***@api.example/v1", "https://" + placeholder + "@api.example/v1"},
		{"escaped behind a mirror", "https://m.example/https%3A%2F%2Fu%3Asecret%40h.example%2Fi.json?a=secret", "https://m.example/https%3A%2F%2F" + placeholder + "?a=" + placeholder},
		{"partly escaped behind a mirror", "https://m.example/https:%2F%2Fu:secret@h.example/x", "https://m.example/https:%2F%2F" + placeholder},
		{"IP address and port", "10.0.0.5:9000", "10.0.0.5:9000"},
		{"IPv6 address and port", "[::1]:3128", "[::1]:3128"},
		{"password without a host", "http://user:secret", placeholder},
		{"port", "http://proxy.example:3128", "http://proxy.example:3128"},
		{"host and port", "proxy.example:3128", "proxy.example:3128"},
		{"IPv6 address", "http://[::1]:3128/a@b", "http://[::1]:3128/a@b"},
		{"port and at sign in the path", "http://10.0.0.5:3000/@admin/health", "http://10.0.0.5:3000/@admin/health"},
		{"password and at sign in the path", "https://user:secret@forge.example/@alice/a", "https://user:" + placeholder + "@forge.example/@alice/a"},
		{"behind a mirror", "https://mirror.example/https://secret@raw.example/o/r", "https://mirror.example/https://" + placeholder + "@raw.example/o/r"},
		{"behind a mirror with a port and a password", "https://user:secret@mirror.example:8443/https://user:secret@raw.example/o/r?token=secret",
			"https://user:" + placeholder + "@mirror.example:8443/https://user:" + placeholder + "@raw.example/o/r?token=" + placeholder},
		{"behind a mirror without a secret", "https://mirror.example/https://raw.example/@o/r", "https://mirror.example/https://raw.example/@o/r"},
		{"several levels of mirrors", "https://a.example/https://b.example/https://user:secret@c.example/x", "https://a.example/" + placeholder},
		{"several levels and an escaped at sign", "https://a.example/https://b.example/https://user:secret%40c.example", "https://a.example/" + placeholder},
		{"several levels without a secret", "https://a.example/https://b.example/https://c.example/x", "https://a.example/https://b.example/https://c.example/x"},
		{"at sign in the path", "https://cdn.example/npm/@scope/pkg@1:2/index.json", "https://cdn.example/npm/@scope/pkg@1:2/index.json"},
		{"path only", "/icon@2x.png", "/icon@2x.png"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := RedactURLCredentials(tt.in)
			require.Equal(t, tt.want, got)
			require.Equal(t, got, RedactURLCredentials(got), "redacting twice changes nothing more")
		})
	}
}

// A monitored site chooses the address of its icon and of a redirect.
func TestRedactLongNestedURL(t *testing.T) {
	long := "http://site.example/" + strings.Repeat("x:/", 1<<17)
	started := time.Now()
	require.Equal(t, long, RedactURLCredentials(long))
	require.Contains(t, RedactURLsInText(`Get "`+long+`": EOF`), "EOF")
	require.Less(t, time.Since(started), 30*time.Second)
}

func TestRedactURLsInText(t *testing.T) {
	const monitor = "https://status.example.com/up?token=s3cret"
	for _, tt := range []struct {
		name, in string
		known    []string
		keep     []string
	}{
		{"failed request", `Get "https://status.example.com/up?token=s3cret": dial tcp 10.0.0.1:443: connect: connection refused`, nil,
			[]string{"Get", "status.example.com/up?token=", "dial tcp 10.0.0.1:443: connect: connection refused"}},
		{"user information", `Get "https://probe:s3cret@example.com/": EOF`, nil, []string{"probe", "example.com", ": EOF"}},
		{"bare user", `Get "https://s3cret@example.com/": EOF`, nil, []string{"example.com", ": EOF"}},
		{"space in the quoted query", `Get "https://example.com/?token=a s3cret": EOF`, nil, []string{"example.com", ": EOF"}},
		{"quote in the quoted query", `Get "https://example.com/?token=a\"s3cret": EOF`, nil, []string{"example.com", ": EOF"}},
		{"reason of a parse error", `parse "https://user:s3cret/x@minio.example": invalid port ":s3cret" after host`, nil, []string{"parse", "invalid port", "after host"}},
		{"reason of a parse error that ends before a hash", `parse "http://user:s3cret": invalid port ":s3cret" after host`, nil, []string{"parse", "invalid port", "after host"}},
		{"behind a mirror", `Get "http://localhost/https://s3cret@raw.example/o/r": EOF`, nil, []string{"http://localhost/https://", "@raw.example/o/r", ": EOF"}},
		{"address without a scheme", `parse "user_1:s3cret@proxy.example:3128": first path segment in URL cannot contain colon`, nil,
			[]string{"parse", "first path segment in URL cannot contain colon"}},
		{"relative redirect", `failed to parse Location header "/%zz?token=s3cret": invalid URL escape "%zz"`, nil,
			[]string{"failed to parse Location header", "invalid URL escape"}},
		{"unquoted", "checked https://example.com/?token=s3cret: refused", nil, []string{"checked https://example.com/?token=", ": refused"}},
		{"unquoted after a label", "target:https://probe:s3cret@example.com/?token=s3cret failed", nil, []string{"target:https://probe:", "failed"}},
		{"unquoted path", "GET /up?token=s3cret failed", nil, []string{"GET /up?token=", "failed"}},
		{"unquoted path with a URL in the query", "GET /login?token=s3cret&next=https://x.y failed", nil, []string{"GET /login?", "failed"}},
		{"redirect without a scheme", `failed to parse Location header "//u:s3cret@example.com/%zz"`, nil, []string{"failed to parse Location header"}},
		{"redirect fragment", `Get "http://example.com/cb#access_token=s3cret": EOF`, nil, []string{"example.com/cb#", ": EOF"}},
		{"relative redirect fragment", `Get "/cb#access_token=s3cret": stopped after 3 redirects`, nil, []string{`"/cb#`, "stopped after 3 redirects"}},
		{"relative redirect without a key", `Get "/login?s3cret": stopped after 3 redirects`, nil, []string{`"/login?`, "stopped after 3 redirects"}},
		{"URL within quoted text", `desc = "upstream https://example.com/?token=s3cret refused: quota exceeded"`, nil,
			[]string{"upstream https://example.com/?token=", "refused: quota exceeded"}},
		{"bare URL", monitor, nil, []string{"https://status.example.com/up?token="}},
		{"known URL with a space", "checked https://example.com/?token=a s3cret failed", []string{"", "https://example.com/?token=a s3cret"},
			[]string{"checked https://example.com/?token=", "failed"}},
		{"known URL that starts another", "checked https://example.com/?a=1&b=x s3cret failed",
			[]string{"https://example.com/?a=1", "https://example.com/?a=1&b=x s3cret"}, []string{"checked https://example.com/?a=", "failed"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := RedactURLsInText(tt.in, tt.known...)
			require.NotContains(t, got, "s3cret")
			require.Contains(t, got, settings.RedactedSensitiveValue)
			for _, keep := range tt.keep {
				require.Contains(t, got, keep)
			}
			require.Equal(t, got, RedactURLsInText(got, tt.known...), "redacting twice changes nothing more")
		})
	}

	for _, text := range []string{
		"",
		"Unexpected status code: 502",
		`Get "https://example.com/health": dial tcp: lookup example.com: no such host`,
		"Connection refused - server may not be running on example.com:443",
		`Ready? "Yes?" 1 + 1 = 2`,
		`desc = "upstream https://a.example refused: quota exceeded"`,
	} {
		require.Equal(t, text, RedactURLsInText(text, "", "https://example.com/health"))
	}
}

func TestRedactNotificationDetails(t *testing.T) {
	const quoted = `get directory at 'https://u:s3cret@ca.example/dir': EOF`
	details := map[string]any{"name": "a", "count": 1, "url": "https://ui.example/#/certificates", "error": quoted, "text": quoted,
		"response": map[string]any{"message": quoted, "params": []any{quoted}}, "none": nil}
	RedactNotificationDetails(details)
	encoded, err := json.Marshal(details)
	require.NoError(t, err)
	require.NotContains(t, string(encoded), "s3cret")
	require.Equal(t, "https://ui.example/#/certificates", details["url"])

	alert := map[string]any{"target": "http://10.0.0.5:3000/@admin/health", "error": `Get "http://10.0.0.5:3000/@admin/health": EOF`}
	RedactNotificationDetails(alert)
	require.Equal(t, map[string]any{"target": "http://10.0.0.5:3000/@admin/health", "error": `Get "http://10.0.0.5:3000/@admin/health": EOF`}, alert)
	RedactNotificationDetails(nil)
}

func TestRedactRequestPath(t *testing.T) {
	require.Equal(t, "/health", RedactRequestPath("/health"))
	require.Equal(t, "health:check", RedactRequestPath("health:check"))
	require.Equal(t, "/health?token="+settings.RedactedSensitiveValue, RedactRequestPath("/health?token=secret"))
	require.Equal(t, "&sig="+settings.RedactedSensitiveValue, RedactRequestPath("&sig=secret"))
	require.Equal(t, "/this&that", RedactRequestPath("/this&that"))
	for _, path := range []string{"/a&b?secret", "/a#b?secret", "/a#secret", "&sig=secret?x", "/a?b&sig=secret", "/a&sig=x&b=secret"} {
		require.NotContains(t, RedactRequestPath(path), "secret", path)
	}
}
