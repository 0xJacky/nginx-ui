package mcp

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/testaddress"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/require"
)

func TestRedactAddress(t *testing.T) {
	const hidden = settings.RedactedSensitiveValue
	for _, tt := range []struct{ name, in, want string }{
		{"password", "http://user:secret@proxy.example:3128", "http://proxy.example:3128"},
		{"password and path", "https://user:secret@ca.example/acme/dir", "https://ca.example"},
		{"token", "https://secret@mirror.example", "https://mirror.example"},
		{"token with a fixed password", "https://secret:x-oauth-basic@github.com/a", "https://github.com"},
		{"SOCKS proxy", "socks5://user:secret@proxy.example:1080", "socks5://proxy.example:1080"},
		{"IPv4 address", "http://user:secret@10.0.0.5:3128", "http://10.0.0.5:3128"},
		{"IPv6 address", "http://user:secret@[2001:db8::1]:3128", "http://[2001:db8::1]:3128"},
		{"query", "https://llm.example/v1?api-key=secret", "https://llm.example"},
		{"fragment", "https://llm.example:8443/v1#secret", "https://llm.example:8443"},
		{"empty user information", "https://@llm.example/v1", "https://llm.example"},
		{"escaped at sign", "http://user:sec%40ret@proxy.example", "http://proxy.example"},
		{"unescaped at sign", "http://user:sec@ret@proxy.example", "http://proxy.example"},
		{"unescaped slash", "http://user:12/secret@proxy.example:3128", hidden},
		{"unescaped question mark", "http://user:12?secret@proxy.example:3128", hidden},
		{"unescaped hash", "http://user:12#secret@proxy.example:3128", hidden},
		{"at sign and slash", "http://user:a@b/secret@proxy.example:3128", hidden},
		{"token with a slash", "https://sec/ret@mirror.example", hidden},
		{"token with a dot and a slash", "https://sec.ret/@mirror.example", hidden},
		{"token with a slash and an IPv4 address", "https://sec.ret/x@10.0.0.5/x", hidden},
		{"at sign behind the host", "https://user:secret@cdn.example/npm/@acme/index.json", hidden},
		{"at sign in the query", "https://llm.example:8443?user=me@corp.example&key=secret", hidden},
		{"behind a mirror", "https://mirror.example/https://secret@raw.example/o/r", hidden},
		{"escaped behind a mirror", "https://mirror.example/https%3A%2F%2Fu%3Asecret%40raw.example%2Fi.json", "https://mirror.example"},
		{"escaped query behind a mirror", "https://mirror.example/https%3A%2F%2Fraw.example%2Fi.json%3Ftoken%3Dsecret", "https://mirror.example"},
		{"behind a mirror without a scheme", "https://mirror.example/user:secret@raw.example/x", hidden},
		{"no scheme", "user:secret@proxy.example:3128", hidden},
		{"no scheme and a token", "secret@proxy.example", hidden},
		{"no scheme but slashes", "//user:secret@proxy.example:3128", hidden},
		{"one slash", "http:/user:secret@proxy.example", hidden},
		{"three slashes", "http:///user:secret@proxy.example", hidden},
		{"unknown scheme", "secret://pass@proxy.example", hidden},
		{"space", "http://user:my secret@proxy.example", hidden},
		{"space in front", " http://user:secret@proxy.example", hidden},
		{"control character", "http://user:sec\x01ret@proxy.example", hidden},
		{"backslash", `http://user:sec\ret@proxy.example`, hidden},
		{"no host", "http://user:secret", hidden},
		{"escaped host", "http://secret%40proxy.example/", hidden},
		{"IPv6 zone", "http://user:secret@[fe80::1%25eth0]:80", hidden},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := RedactAddress(tt.in)
			require.Equal(t, tt.want, got)
			require.Equal(t, got, RedactAddress(got), "redacting twice changes nothing more")
		})
	}

	for _, address := range []string{
		"", hidden, "http://proxy.example:3128", "http://proxy.example:3128/", "https://mirror.example/path/to", "proxy.example", "proxy.example:3128",
		"my_minio:9000", "10.0.0.5:9000", "[::1]:3128", "http://[::1]:3128", "https://ca.example/acme/my%20dir", "https://例え.example/x",
		"https://mirror.example/https://raw.example/o/r", "https://cdn.example/npm/@acme/catalog@1.2.0/index.json",
		"https://cdn.example/gh/acme/catalog@main/index.json", "https://cdn.example/gh/acme/catalog@3f2c1ab/index.json",
		"https://cdn.example/gh/acme/catalog@v1.2.3-beta.1/index.json", "http://localhost:3000/v1",
	} {
		require.Equal(t, address, RedactAddress(address), "an address with nothing to hide is shown in full")
	}
}

func awkwardAddresses(mark string) []string {
	ends := []string{"proxy.example:3128", "proxy.example", "[::1]:3128", "10.0.0.5", "proxy.example/npm/@acme/a@1.2.0/i.json", "proxy.example/x?mail=a@b.example#c"}
	var addresses []string
	for _, password := range testaddress.Passwords(mark) {
		for _, userInfo := range testaddress.UserInfos(mark, password) {
			for _, start := range testaddress.Starts() {
				// The ends take turns, which keeps the number of addresses down.
				addresses = append(addresses, start+userInfo+"@"+ends[len(addresses)%len(ends)])
			}
		}
	}
	return addresses
}

// Whatever a password looks like, nothing of it is left in the address, in an
// error that quotes it, or in an answer that holds either.
func TestAwkwardPasswordsNeverShow(t *testing.T) {
	const mark = "MARK"
	for _, address := range awkwardAddresses(mark) {
		view := RedactAddress(address)
		require.NotContains(t, view, mark, "%q", address)
		require.Equal(t, view, RedactAddress(view), "%q", address)
		require.NotContains(t, CatalogSourceView(address), mark, "%q", address)

		endpoint, lastError := RedactBackupEndpoint(address, "Endpoint: "+strings.TrimPrefix(address, "https://")+" is not valid")
		require.NotContains(t, endpoint+lastError, mark, "%q", address)
		text := fmt.Sprintf("failed for %s, twice", address)
		require.NotContains(t, RedactAddressesInText(text, address), mark, "%q", address)

		for _, message := range testaddress.Errors(address) {
			got := RedactAddressesInText(message)
			require.NotContains(t, got, mark, "%q", message)
			require.Equal(t, got, RedactAddressesInText(got), "%q", message)
			encoded, err := json.Marshal(map[string]string{"message": message})
			require.NoError(t, err)
			log := string(encoded) + "\n2026-01-01 00:00:00 [Error] " + message
			require.NotContains(t, RedactCertificateLog(log), mark, "%q", log)
		}
	}
}

// The host is known exactly here, so the only allowed results are the address
// without everything in front of the host, and the placeholder.
func FuzzRedactAddress(f *testing.F) {
	for _, password := range testaddress.Passwords("MARK") {
		f.Add("user", password)
		f.Add("j.doe", password)
	}
	f.Fuzz(func(t *testing.T, user, password string) {
		for _, host := range []string{"proxy.example:3128", "[2001:db8::1]"} {
			for _, scheme := range []string{"http://", "socks5://", ""} {
				for _, path := range []string{"", "/index.json", "/@acme/a@1.2.0"} {
					got := RedactAddress(scheme + user + ":" + password + "@" + host + path)
					if got != settings.RedactedSensitiveValue && (scheme == "" || got != scheme+host) {
						t.Fatalf("%q %q: %q", user, password, got)
					}
				}
			}
		}
	})
}

func TestRedactAddressesInText(t *testing.T) {
	for _, tt := range []struct{ in, want string }{
		{"", ""},
		{"connection refused", "connection refused"},
		{`Get "https://ca.example/dir": dial tcp 10.0.0.1:443: i/o timeout`, `Get "https://ca.example/dir": dial tcp 10.0.0.1:443: i/o timeout`},
		{"contact admin@example.com", "contact admin@example.com"},
		{`get directory at 'https://u:secret@ca.example/dir': Get "https://u:***@ca.example/dir": EOF`,
			`get directory at 'https://ca.example': Get "https://ca.example": EOF`},
		{"proxy: parse \"http://u:sec\": invalid port \":sec\" after host", invalidAddressText},
		{`{"message":"parse \"http://u:sec\": invalid port"`, invalidAddressText},
		{"see https://letsencrypt.org/docs/rate-limits/.", "see https://letsencrypt.org/docs/rate-limits/."},
		{"dial 'u:secret@ca.example': EOF", "dial '" + settings.RedactedSensitiveValue + "': EOF"},
	} {
		require.Equal(t, tt.want, RedactAddressesInText(tt.in))
	}
}

func TestRedactCertificateLog(t *testing.T) {
	const entry = `{"message":"[Nginx UI] Issuing for %{0}","args":{"0":"example.com"}}`
	got := RedactCertificateLog(entry + "\n2026-01-01 [Error] get 'https://u:secret@ca.example/dir': EOF\n")
	lines := strings.Split(got, "\n")
	require.JSONEq(t, entry, lines[0])
	require.Equal(t, []string{"2026-01-01 [Error] get 'https://ca.example': EOF", ""}, lines[1:])

	got = RedactCertificateLog(entry + "\n2026-01-01 [Error] get 'https://u:sec\nret@h': parse \"https://u:sec\\nret@h\": invalid")
	lines = strings.Split(got, "\n")
	require.JSONEq(t, entry, lines[0])
	require.Equal(t, []string{invalidAddressText}, lines[1:])
	require.Empty(t, RedactCertificateLog(""))
}
