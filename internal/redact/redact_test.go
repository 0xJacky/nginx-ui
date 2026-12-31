package redact

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	redacted = "__NGINX_UI_REDACTED__"
	hidden   = "[hidden]"
)

func TestOfConfig(t *testing.T) {
	fields := []Field{{Key: "bucket"}, {Key: "endpoint"}, {Key: "key", Secret: true}}
	const key = "wJalrXUtn/FEMI+K7"
	for name, test := range map[string]struct {
		config     map[string]string
		text, want string
	}{
		"secret field":          {map[string]string{"key": key}, "bad key " + key, "bad key " + redacted},
		"encoded secret":        {map[string]string{"key": key}, "bad key " + url.QueryEscape(key), "bad key " + redacted},
		"secret in base64":      {map[string]string{"key": key}, "Basic " + base64.StdEncoding.EncodeToString([]byte("abcd:"+key)), hidden},
		"short secret":          {map[string]string{"key": "ab"}, "bad key ab", hidden},
		"declared value":        {map[string]string{"bucket": "backups-2024"}, "no bucket backups-2024", "no bucket backups-2024"},
		"undeclared value":      {map[string]string{"old_key": "abcdefgh12"}, "bad abcdefgh12", "bad " + redacted},
		"undeclared short word": {map[string]string{"old_mode": "role", "old_ttl": "60"}, "role after 60 s", "role after 60 s"},
		"undeclared list": {
			map[string]string{"old_levels": `["a","warn","abcdefgh12"]`}, "bad gateway, warn abcdefgh12", "bad gateway, warn " + redacted,
		},
		"login in an address": {
			map[string]string{"endpoint": "https://me:pa55word@s3.example.com/x"}, `Get "https://me:pa55word@s3.example.com/x": 403`,
			`Get "https://s3.example.com": 403`,
		},
		"words of a path": {
			map[string]string{"endpoint": "https://nexus.example.com/repository/backups"}, "Repository backups not found", "Repository backups not found",
		},
		"keys of an address": {
			map[string]string{"endpoint": "https://a.example.com/T0k3nInPath42?sig=onlyletters"}, "bad T0k3nInPath42, bad onlyletters",
			"bad " + redacted + ", bad " + redacted,
		},
		"no address in the text": {map[string]string{"endpoint": "https://s3.example.com"}, "s3.example.com:443 refused", "s3.example.com:443 refused"},
		"nothing configured":     {nil, "plain reason 503", "plain reason 503"},
	} {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, test.want, OfConfig(fields, test.config).Text(test.text, hidden, 1000))
		})
	}
}

func TestCutKeepsTheRest(t *testing.T) {
	secrets := OfConfig([]Field{{Key: "key", Secret: true}}, map[string]string{"key": "s3cr3tToken"})
	require.Equal(t, "a\n  "+redacted+" https://example.com/path", secrets.Cut("a\n  s3cr3tToken https://example.com/path", hidden))
	require.Equal(t, hidden, secrets.Cut("a S3CR3TTOKEN", hidden))
	require.Equal(t, hidden, secrets.Cut(strings.Repeat("a", maxCheckedText+1), hidden))
	require.Equal(t, "", secrets.Cut("", hidden))
}

func TestJoinCoversEveryConfiguration(t *testing.T) {
	fields := []Field{{Key: "key", Secret: true}}
	joined := Join(OfConfig(fields, map[string]string{"key": "abcd1234"}), OfConfig(fields, map[string]string{"key": "abcd1234efgh"}))
	require.Equal(t, redacted+" "+redacted, joined.Text("abcd1234efgh abcd1234", hidden, 1000))
	require.Equal(t, "abcde...", joined.Text("abcdefgh", hidden, 5))
}

func TestOfPrivateKey(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	der, err := x509.MarshalPKCS8PrivateKey(key)
	require.NoError(t, err)
	text := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
	lines := strings.Split(text, "\n")
	secrets := OfPrivateKey(text)
	for name, quoted := range map[string]string{
		"as it is": text, "escaped": strconv.Quote(text), "a line": lines[2], "the end": strings.Join(lines[2:], "\n"),
		"base64 of the PEM": base64.StdEncoding.EncodeToString([]byte(text)), "form": url.QueryEscape(text), "path": url.PathEscape(text),
		"the body": base64.StdEncoding.EncodeToString(der), "hex": strings.ToUpper(hex.EncodeToString(der)),
		"unicode escapes": strings.ReplaceAll(strconv.Quote(text), "-", `\u002d`),
	} {
		t.Run(name, func(t *testing.T) {
			got := secrets.Text("rejected "+quoted, hidden, 1000)
			for _, part := range []string{lines[1][:20], lines[2][:20], url.QueryEscape(lines[2])[:20], base64.StdEncoding.EncodeToString([]byte(text))[60:90], hex.EncodeToString(der)[80:110]} {
				require.NotContains(t, strings.ToLower(got), strings.ToLower(part))
			}
		})
	}
	parameters := string(pem.EncodeToMemory(&pem.Block{Type: "EC PARAMETERS", Bytes: []byte("curve")}))
	require.Equal(t, "bad "+redacted, OfPrivateKey(parameters+text).Text("bad "+hex.EncodeToString(der), hidden, 1000))
	const reason = "the KEY of the PRIVATE KEY does not match, 400"
	require.Equal(t, reason, secrets.Text(reason, hidden, 1000))
	require.Equal(t, "KEY", OfPrivateKey("KEY").Text("KEY", hidden, 1000))
}
