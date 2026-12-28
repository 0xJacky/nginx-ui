package certreplace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	newCert = "/etc/nginx/ssl/new/fullchain.cer"
	newKey  = "/etc/nginx/ssl/new/private.key"
)

// useConfDir points the Nginx configuration directory at an empty one.
func useConfDir(t *testing.T) string {
	t.Helper()
	confDir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	original := *settings.NginxSettings
	t.Cleanup(func() { *settings.NginxSettings = original })
	settings.NginxSettings.ConfigDir = confDir
	settings.NginxSettings.ConfigPath = filepath.Join(confDir, "nginx.conf")
	return confDir
}

func values(pairs []scannedPair) [][2]string {
	result := make([][2]string, 0, len(pairs))
	for _, pair := range pairs {
		key := ""
		if pair.key != nil {
			key = pair.key.value
		}
		result = append(result, [2]string{pair.certificate.value, key})
	}
	return result
}

func TestScanPairsInSeveralServers(t *testing.T) {
	useConfDir(t)
	pairs, err := scanPairs(`
server { listen 80; server_name a.example.com; return 301 https://$host$request_uri; }
server {
    listen 443 ssl;
    server_name a.example.com www.example.com;
    # ssl_certificate commented.cer;
    ssl_certificate ec.cer;
    ssl_certificate rsa.cer;
    ssl_certificate_key ec.key;
    ssl_certificate_key "rsa.key";
    location / { return 200 "ssl_certificate quoted.cer;"; }
}
server { server_name b.example.com; ssl_certificate_key b.key; ssl_certificate b.cer; }
`)
	require.NoError(t, err)
	assert.Equal(t, [][2]string{{"ec.cer", "ec.key"}, {"rsa.cer", "rsa.key"}, {"b.cer", "b.key"}}, values(pairs))
	assert.Equal(t, 1, pairs[0].server)
	assert.Equal(t, 1, pairs[1].server)
	assert.Equal(t, 2, pairs[2].server)
	assert.Equal(t, []string{"a.example.com", "www.example.com"}, pairs[0].serverNames)
}

// Nginx counts the directives of an included file in, so a certificate in a
// snippet shifts which key belongs to the certificates behind it.
func TestScanPairsCountsIncludedDirectives(t *testing.T) {
	confDir := useConfDir(t)
	require.NoError(t, os.MkdirAll(filepath.Join(confDir, "snippets"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(confDir, "snippets", "ec.conf"),
		[]byte("ssl_certificate ec.cer;\nssl_certificate_key ec.key;\nserver_name inc.example.com;\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(confDir, "snippets", "key.conf"),
		[]byte("ssl_certificate_key only.key;\n"), 0o644))

	pairs, err := scanPairs("server { include snippets/ec.conf; ssl_certificate rsa.cer; ssl_certificate_key rsa.key; }\n" +
		"server { ssl_certificate c.cer; include snippets/key.conf; }\n" +
		"include snippets/ec.conf;\n")
	require.NoError(t, err)
	reasons := map[string]Reason{}
	for _, pair := range pairs {
		reasons[pair.certificate.value+"@"+string(rune('0'+pair.server+1))] = blockedReason(pair)
	}
	assert.Equal(t, map[string]Reason{
		"ec.cer@0":  ReasonInclude,
		"ec.cer@1":  ReasonInclude,
		"rsa.cer@1": "",
		"c.cer@2":   ReasonInclude,
	}, reasons)
	for _, pair := range pairs {
		if pair.certificate.value == "rsa.cer" {
			assert.Equal(t, "rsa.key", pair.key.value)
			assert.Contains(t, pair.serverNames, "inc.example.com")
		}
	}
}

func TestBlockedReasons(t *testing.T) {
	useConfDir(t)
	for config, want := range map[string]Reason{
		"server { ssl_certificate a.cer; ssl_certificate_key a.key; }":                          "",
		"server { ssl_certificate ssl/$ssl_server_name.cer; ssl_certificate_key a.key; }":       ReasonVariable,
		"server { ssl_certificate a.cer; ssl_certificate_key ssl/$ssl_server_name.key; }":       ReasonVariable,
		"server { ssl_certificate data:$pem; ssl_certificate_key data:$pem; }":                  ReasonVariable,
		"server { ssl_certificate a.cer; ssl_certificate_key engine:pkcs11:key; }":              ReasonNotAFile,
		"server { ssl_certificate a.cer; ssl_certificate_key store:key; }":                      ReasonNotAFile,
		"server { ssl_certificate a.cer; }":                                                     ReasonMissingKey,
		"ssl_certificate a.cer; ssl_certificate_key a.key; server { listen 443 ssl; }":          ReasonOutsideServer,
		"http { ssl_certificate a.cer; ssl_certificate_key a.key; server { listen 443 ssl; } }": ReasonOutsideServer,
		"stream { server { ssl_certificate a.cer; ssl_certificate_key a.key; } }":               "",
	} {
		pairs, err := scanPairs(config)
		require.NoError(t, err, config)
		require.Len(t, pairs, 1, config)
		assert.Equal(t, want, blockedReason(pairs[0]), config)
	}
}

func TestRewritePairsChangesOnlyTheChosenPair(t *testing.T) {
	useConfDir(t)
	source := "# head\r\nserver {\r\n\tlisten 443 ssl;\r\n" +
		"\tssl_certificate   /old/ec.cer;   # ec\r\n" +
		"\tssl_certificate_key\t'/old/ec.key';\r\n" +
		"\tssl_certificate /old/rsa.cer; ssl_certificate_key \"/old/rsa.key\" ;\r\n" +
		"\tssl_trusted_certificate /old/ec.cer;\r\n" +
		"\tset $note 'ssl_certificate /old/ec.cer;';\r\n}\r\n" +
		"server { ssl_certificate /old/ec.cer; ssl_certificate_key /old/ec.key; }"
	pairs, err := scanPairs(source)
	require.NoError(t, err)
	require.Len(t, pairs, 3)

	got, err := rewritePairs(source, pairs, map[int]bool{0: true}, newCert, newKey)
	require.NoError(t, err)
	want := strings.Replace(source, "ssl_certificate   /old/ec.cer;", "ssl_certificate   "+newCert+";", 1)
	want = strings.Replace(want, "'/old/ec.key'", "'"+newKey+"'", 1)
	assert.Equal(t, want, got)

	got, err = rewritePairs(source, pairs, map[int]bool{1: true, 2: true}, newCert, newKey)
	require.NoError(t, err)
	want = strings.Replace(source, "/old/rsa.cer", newCert, 1)
	want = strings.Replace(want, "/old/rsa.key", newKey, 1)
	want = strings.Replace(want, "server { ssl_certificate /old/ec.cer; ssl_certificate_key /old/ec.key; }",
		"server { ssl_certificate "+newCert+"; ssl_certificate_key "+newKey+"; }", 1)
	assert.Equal(t, want, got)
}

func TestRewritePairsQuotesAndComments(t *testing.T) {
	useConfDir(t)
	source := "server { ssl_certificate # /old/a.cer\n /old/a.cer; ssl_certificate_key /old/a.key; }"
	pairs, err := scanPairs(source)
	require.NoError(t, err)
	got, err := rewritePairs(source, pairs, map[int]bool{0: true}, "/ssl/a b/c.cer", "/ssl/a;b/c.key")
	require.NoError(t, err)
	assert.Equal(t, "server { ssl_certificate # /old/a.cer\n \"/ssl/a b/c.cer\"; ssl_certificate_key \"/ssl/a;b/c.key\"; }", got)
}

func TestRewritePairsRefusesPairsOfIncludedFiles(t *testing.T) {
	useConfDir(t)
	source := "server { ssl_certificate /old/a.cer; ssl_certificate_key /old/a.key; }"
	pairs, err := scanPairs(source)
	require.NoError(t, err)
	pairs[0].key.statement = nil
	_, err = rewritePairs(source, pairs, map[int]bool{0: true}, newCert, newKey)
	require.Error(t, err)
}

func TestScanPairsRejectsBrokenFiles(t *testing.T) {
	_, err := scanPairs("server { ssl_certificate a.cer;")
	require.Error(t, err)
}
