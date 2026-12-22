package audit

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	syntheticFileSecret = "synthetic-file-secret"
	syntheticPEMKey     = "-----BEGIN PRIVATE KEY-----\\nc3ludGhldGlj\\n-----END PRIVATE KEY-----\\n"
)

// useTempNginxConf points the configuration root at a temporary directory
// whose site configuration names ssl/site.der as a certificate key, so the
// file is secret only through that reference.
func useTempNginxConf(t *testing.T) {
	t.Helper()
	root := t.TempDir()
	original := settings.NginxSettings.ConfigDir
	settings.NginxSettings.ConfigDir = root
	t.Cleanup(func() { settings.NginxSettings.ConfigDir = original })
	for name, content := range map[string]string{
		"ssl/site.der":                 "\x30\x82binary",
		"conf.d/site.conf":             "server {\n    ssl_certificate_key ssl/site.der;\n}\n",
		"conf.d/auth.conf":             "auth_basic_user_file sites-available/shop.users;\nssl_password_file streams-available/relay.pass;\n",
		"sites-available/shop.users":   "admin:hash\n",
		"sites-available/shop.conf":    "server { listen 80; }\n",
		"streams-available/relay.pass": "passphrase\n",
		"streams-available/relay.conf": "server { listen 9000; }\n",
		"conf.d/public.conf":           "server { listen 80; }\n",
	} {
		path := filepath.Join(root, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	}
}

// respondWith returns a handler that consumes the request body and answers
// with body, optionally as if a remote node had answered through the proxy.
func respondWith(body string, proxied bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		if proxied {
			c.Set("ProxyNodeID", uint64(7))
		}
		var payload map[string]any
		_ = c.ShouldBindJSON(&payload)
		c.Data(http.StatusOK, "application/json", []byte(body))
	}
}

type configAuditCase struct {
	name     string
	method   string
	route    string
	target   string
	reqBody  string
	respBody string
	proxied  bool
	// redacted is true when the request reads or writes a secret file.
	redacted bool
}

func TestAuditLogRedactsSecretConfigurationFiles(t *testing.T) {
	useTempNginxConf(t)

	cases := []configAuditCase{
		{
			name: "read password file", method: http.MethodGet, route: "/api/config", target: "/api/config?path=auth/users.htpasswd",
			respBody: `{"name":"users.htpasswd","content":"admin:` + syntheticFileSecret + `","filepath":"/etc/nginx/auth/users.htpasswd"}`, redacted: true,
		},
		{
			name: "read key referenced by a directive", method: http.MethodGet, route: "/api/config", target: "/api/config?path=ssl/site.der",
			respBody: `{"name":"site.der","content":"` + syntheticFileSecret + `","filepath":"ssl/site.der"}`, redacted: true,
		},
		{
			name: "proxied read of a private key", method: http.MethodGet, route: "/api/config", target: "/api/config?path=ssl/remote.pem",
			respBody: `{"name":"remote.pem","content":"` + syntheticPEMKey + syntheticFileSecret + `","filepath":"/etc/nginx/ssl/remote.pem"}`, proxied: true, redacted: true,
		},
		{
			name: "proxied read of a key file", method: http.MethodGet, route: "/api/config", target: "/api/config?path=ssl/remote.key",
			respBody: `{"name":"remote.key","content":"` + syntheticFileSecret + `"}`, proxied: true, redacted: true,
		},
		{
			name: "edit key referenced by a directive", method: http.MethodPost, route: "/api/config", target: "/api/config",
			reqBody: `{"path":"ssl/site.der","content":"` + syntheticFileSecret + `"}`, respBody: `{"content":"` + syntheticFileSecret + `"}`, redacted: true,
		},
		{
			name: "create key file", method: http.MethodPost, route: "/api/configs", target: "/api/configs",
			reqBody: `{"name":"new.key","base_dir":"ssl","content":"` + syntheticFileSecret + `"}`, respBody: `{"content":"` + syntheticFileSecret + `"}`, redacted: true,
		},
		{
			name: "history of a key file", method: http.MethodGet, route: "/api/config_histories", target: "/api/config_histories?filepath=/etc/nginx/ssl/site.key",
			respBody: `{"data":[{"filepath":"/etc/nginx/ssl/site.key","content":"` + syntheticFileSecret + `"}]}`, redacted: true,
		},
		{
			name: "MCP read of a key file", method: http.MethodPost, route: "/mcp", target: "/mcp",
			reqBody:  `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"nginx_config_get","arguments":{"relative_path":"ssl/site.key"}}}`,
			respBody: `{"jsonrpc":"2.0","id":1,"result":{"content":[{"type":"text","text":"` + syntheticFileSecret + `"}]}}`, redacted: true,
		},
		{
			name: "MCP edit of a key referenced by a directive", method: http.MethodPost, route: "/mcp", target: "/mcp",
			reqBody:  `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"nginx_config_modify","arguments":{"relative_path":"ssl/site.der","content":"` + syntheticFileSecret + `"}}}`,
			respBody: `{"jsonrpc":"2.0","id":1,"result":{}}`, redacted: true,
		},
		{
			name: "cluster sync of a password file", method: http.MethodPost, route: "/api/config_sync_batch", target: "/api/config_sync_batch",
			reqBody:  `{"files":[{"base_dir":"conf.d","name":"public.conf","content":"server { listen 80; }"},{"base_dir":"auth","name":"users.htpasswd","content":"admin:` + syntheticFileSecret + `"}]}`,
			respBody: `{"message":"ok"}`, redacted: true,
		},
		{
			name: "cluster sync of a key referenced by a directive", method: http.MethodPost, route: "/api/config_sync_batch", target: "/api/config_sync_batch",
			reqBody:  `{"files":[{"base_dir":"ssl","name":"site.der","content":"` + syntheticFileSecret + `"}]}`,
			respBody: `{"message":"ok"}`, redacted: true,
		},
		{
			name: "read site password file", method: http.MethodGet, route: "/api/sites/:name", target: "/api/sites/shop.htpasswd",
			respBody: `{"name":"shop.htpasswd","config":"admin:` + syntheticFileSecret + `"}`, redacted: true,
		},
		{
			name: "read site file named with escapes", method: http.MethodGet, route: "/api/sites/:name", target: "/api/sites/shop%252Eusers",
			respBody: `{"config":"admin:` + syntheticFileSecret + `"}`, redacted: true,
		},
		{
			// The body is cut before the filepath member.
			name: "read long site file referenced by a directive", method: http.MethodGet, route: "/api/sites/:name", target: "/api/sites/shop.users",
			respBody: `{"name":"shop.users","config":"admin:` + syntheticFileSecret + strings.Repeat("x", 70<<10) + `","filepath":"shop.users"}`, redacted: true,
		},
		{
			name: "proxied read of a site key file", method: http.MethodGet, route: "/api/sites/:name", target: "/api/sites/remote.key",
			respBody: `{"config":"` + syntheticFileSecret + `"}`, proxied: true, redacted: true,
		},
		{
			name: "proxied read of a name with a trailing space", method: http.MethodGet, route: "/api/sites/:name", target: "/api/sites/remote.htpasswd%20",
			respBody: `{"config":"` + syntheticFileSecret + `"}`, proxied: true, redacted: true,
		},
		{
			name: "proxied read of a name with a trailing slash", method: http.MethodGet, route: "/api/streams/:name", target: "/api/streams/remote.key%252F",
			respBody: `{"config":"` + syntheticFileSecret + `"}`, proxied: true, redacted: true,
		},
		{
			name: "proxied read of a name with a trailing slash and space", method: http.MethodGet, route: "/api/streams/:name", target: "/api/streams/remote.key%252F%20",
			respBody: `{"config":"` + syntheticFileSecret + `"}`, proxied: true, redacted: true,
		},
		{
			name: "proxied read of a name with a trailing dot segment", method: http.MethodGet, route: "/api/sites/:name", target: "/api/sites/remote.key%252F.",
			respBody: `{"config":"` + syntheticFileSecret + `"}`, proxied: true, redacted: true,
		},
		{
			name: "save site file referenced by a directive", method: http.MethodPost, route: "/api/sites/:name", target: "/api/sites/shop.users",
			reqBody: `{"content":"admin:` + syntheticFileSecret + `"}`, respBody: `{"config":"admin:` + syntheticFileSecret + `"}`, redacted: true,
		},
		{
			name: "read stream file referenced by a directive", method: http.MethodGet, route: "/api/streams/:name", target: "/api/streams/relay.pass",
			respBody: `{"name":"relay.pass","config":"` + syntheticFileSecret + `"}`, redacted: true,
		},
		{
			name: "save stream key file", method: http.MethodPost, route: "/api/streams/:name", target: "/api/streams/relay.key",
			reqBody: `{"content":"` + syntheticFileSecret + `"}`, respBody: `{"config":"` + syntheticFileSecret + `"}`, redacted: true,
		},
		{
			name: "proxied save of a stream key file", method: http.MethodPost, route: "/api/streams/:name", target: "/api/streams/remote.key",
			reqBody: `{"content":"` + syntheticFileSecret + `"}`, respBody: `{"config":"` + syntheticFileSecret + `"}`, proxied: true, redacted: true,
		},
		{
			name: "private key in any body", method: http.MethodPost, route: "/api/unlisted", target: "/api/unlisted",
			reqBody: `{"note":"` + syntheticPEMKey + syntheticFileSecret + `"}`, respBody: `{"echo":"` + syntheticPEMKey + syntheticFileSecret + `"}`, redacted: true,
		},
		{
			name: "read ordinary configuration", method: http.MethodGet, route: "/api/config", target: "/api/config?path=conf.d/public.conf",
			respBody: `{"name":"public.conf","content":"server { listen 80; } ` + syntheticFileSecret + `","filepath":"conf.d/public.conf"}`,
		},
		{
			name: "edit ordinary configuration", method: http.MethodPost, route: "/api/config", target: "/api/config",
			reqBody: `{"path":"conf.d/public.conf","content":"server { listen 80; } ` + syntheticFileSecret + `"}`, respBody: `{"message":"ok"}`,
		},
		{
			name: "cluster sync of ordinary configuration", method: http.MethodPost, route: "/api/config_sync_batch", target: "/api/config_sync_batch",
			reqBody:  `{"files":[{"base_dir":"conf.d","name":"public.conf","content":"server { listen 80; } ` + syntheticFileSecret + `"}]}`,
			respBody: `{"message":"ok"}`,
		},
		{
			// The names in the body belong to other objects.
			name: "read ordinary site", method: http.MethodGet, route: "/api/sites/:name", target: "/api/sites/shop.conf",
			respBody: `{"namespace":{"name":"team.key"},"name":"shop.conf","config":"server { listen 80; } ` + syntheticFileSecret + `"}`,
		},
		{
			name: "save ordinary site", method: http.MethodPost, route: "/api/sites/:name", target: "/api/sites/shop.conf",
			reqBody: `{"content":"server { listen 80; } ` + syntheticFileSecret + `"}`, respBody: `{"config":"server { listen 80; }"}`,
		},
		{
			// Local directives say nothing about a file on another node.
			name: "proxied read of a name referenced here", method: http.MethodGet, route: "/api/sites/:name", target: "/api/sites/shop.users",
			respBody: `{"name":"shop.users","config":"` + syntheticFileSecret + `"}`, proxied: true,
		},
		{
			name: "read ordinary stream", method: http.MethodGet, route: "/api/streams/:name", target: "/api/streams/relay.conf",
			respBody: `{"name":"relay.conf","config":"server { listen 9000; } ` + syntheticFileSecret + `"}`,
		},
		{
			name: "save ordinary stream", method: http.MethodPost, route: "/api/streams/:name", target: "/api/streams/relay.conf",
			reqBody: `{"content":"server { listen 9000; } ` + syntheticFileSecret + `"}`, respBody: `{"config":"server { listen 9000; }"}`,
		},
		{
			name: "other MCP tool", method: http.MethodPost, route: "/mcp", target: "/mcp",
			reqBody:  `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"nginx_site_list","arguments":{"filter":"` + syntheticFileSecret + `"}}}`,
			respBody: `{"jsonrpc":"2.0","id":1,"result":{}}`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := newAuditedServer(t, func(engine *gin.Engine) {
				engine.Handle(tc.method, tc.route, respondWith(tc.respBody, tc.proxied))
			})
			server.send(t, tc.method, tc.target, tc.reqBody)
			entry := server.waitForLogs(t, 1)[0]
			if tc.redacted {
				assert.NotContains(t, entry["req_body"], syntheticFileSecret)
				assert.NotContains(t, entry["resp_body"], syntheticFileSecret)
				assert.NotContains(t, entry["session_logs"], syntheticFileSecret)
				return
			}
			assert.Equal(t, tc.respBody, entry["resp_body"])
			if tc.reqBody != "" {
				assert.Equal(t, tc.reqBody, entry["req_body"])
			}
		})
	}
}

// While a remote target is unreachable a site or stream name does not resolve,
// and the save fails with the content already in the request.
func TestAuditLogRedactsSiteAndStreamSavesDuringTargetOutage(t *testing.T) {
	original := *settings.NginxSettings
	t.Cleanup(func() { *settings.NginxSettings = original })
	t.Cleanup(nginx.UseRootedTargetFilesystemForTesting(t.TempDir()))
	const root = "/nginx-ui-audit-remote/nginx"
	settings.NginxSettings.ConfigDir = root
	settings.NginxSettings.ConfigPath = root + "/nginx.conf"
	for _, dir := range []string{"sites-available", "streams-available"} {
		require.NoError(t, nginx.MkdirAll(root+"/"+dir, 0o755))
	}
	require.NoError(t, nginx.WriteFile(root+"/nginx.conf", []byte("events {}\n"), 0o600))
	t.Cleanup(nginx.FailTargetFilesystemForTesting(func(string, string) error {
		return errors.New("connection lost")
	}))

	for _, kind := range []string{"sites", "streams"} {
		t.Run(kind, func(t *testing.T) {
			server := newAuditedServer(t, func(engine *gin.Engine) {
				engine.POST("/api/"+kind+"/:name", respondWith(`{"message":"failed"}`, false))
			})
			server.send(t, http.MethodPost, "/api/"+kind+"/shop.pass", `{"content":"`+syntheticFileSecret+`"}`)
			entry := server.waitForLogs(t, 1)[0]
			assert.Equal(t, redactedRequestBody, entry["req_body"])
			assert.Equal(t, redactedSessionLogs, entry["session_logs"])
		})
	}
}

func TestAuditLogRedactsDNSDomainCredentials(t *testing.T) {
	for _, route := range []string{"/api/dns/domains", "/api/dns/domains/:id"} {
		t.Run(route, func(t *testing.T) {
			body := `{"id":1,"domain":"example.com","dns_credential":{"config":{"configuration":{"credentials":{"X":"` + syntheticFileSecret + `"}}}}}`
			server := newAuditedServer(t, func(engine *gin.Engine) {
				engine.GET(route, respondWith(body, false))
			})
			server.send(t, http.MethodGet, strings.Replace(route, ":id", "1", 1), "")
			entry := server.waitForLogs(t, 1)[0]
			assert.NotContains(t, entry["resp_body"], syntheticFileSecret)
		})
	}
}

// TestAuditLogRedactsLegacyMCPEventStream covers the legacy MCP SSE transport:
// POST /mcp_message only answers 202, and the nginx_config_get result, file
// content included, arrives later on the long-lived GET /mcp stream, whose
// request names no file.
func TestAuditLogRedactsLegacyMCPEventStream(t *testing.T) {
	server := newAuditedServer(t, func(engine *gin.Engine) {
		engine.GET("/mcp", func(c *gin.Context) {
			c.Header("Content-Type", "text/event-stream")
			// The SSE server writes with fmt.Fprintf, which cosy captures.
			_, _ = fmt.Fprint(c.Writer, "event: endpoint\ndata: /mcp_message?sessionId=s\n\n")
			c.Writer.Flush()
			_, _ = fmt.Fprint(c.Writer, `event: message`+"\n"+`data: {"jsonrpc":"2.0","id":1,"result":{"content":[{"type":"text","text":"admin:`+syntheticFileSecret+`"}]}}`+"\n\n")
			c.Writer.Flush()
		})
	})
	server.send(t, http.MethodGet, "/mcp", "")
	entry := server.waitForLogs(t, 1)[0]
	assert.NotContains(t, entry["resp_body"], syntheticFileSecret)
	assert.NotContains(t, entry["session_logs"], syntheticFileSecret)
}
