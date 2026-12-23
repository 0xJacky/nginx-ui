package mcp

import (
	"testing"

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
	} {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, RedactURLCredentials(tt.in))
		})
	}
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
