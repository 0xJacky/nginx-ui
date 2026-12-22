package middleware_test

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	snippetapi "github.com/0xJacky/Nginx-UI/api/snippet"
	templateapi "github.com/0xJacky/Nginx-UI/api/template"
	"github.com/0xJacky/Nginx-UI/internal/middleware"
	"github.com/0xJacky/Nginx-UI/internal/nginx"
	appsettings "github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

const (
	snippetPassphrase     = "snippet-marker-in-passphrase"
	snippetPassphraseName = "snippet-marker-in-passphrase-header"
	malformedSnippetValue = "snippetMarkerInMalformedHeader"
	ordinarySnippetBody   = "snippet-marker-in-ordinary-body"
	ordinarySnippetName   = "snippet-marker-in-ordinary-header"
)

type snippetReadState struct {
	storedSecretReadState
	reads       http.Handler
	controller  http.Handler
	nodeID      uint64
	olderNodeID uint64
}

// snippetReadCase is a snippet in the test tree. body is text its content
// holds and header text its header holds, if it has one.
type snippetReadCase struct {
	name, file, body, header string
	withheld                 bool
}

// setupSnippetReadEndpoints adds snippets to the stored secret fixture: an
// ordinary one, one a secret directive names, and two that hold a private
// key, in the body and in the default value of a variable.
func setupSnippetReadEndpoints(t *testing.T) snippetReadState {
	t.Helper()
	state := setupStoredSecretReadEndpoints(t)
	writeSnippetFiles(t, nginx.GetConfPath(), state.keyPEM, os.MkdirAll, os.WriteFile)

	register := func(group *gin.RouterGroup) {
		snippetapi.InitRouter(group)
		templateapi.InitRouter(group)
	}
	reads := gin.New()
	register(reads.Group("/api", middleware.AuthRequired()))
	controller := gin.New()
	register(controller.Group("/api", middleware.AuthRequired(), middleware.Proxy()))
	older := gin.New()
	register(older.Group("/api", func(c *gin.Context) {
		values := c.Request.URL.Query()
		values.Del(middleware.ProxyReadOnlyServiceTokenQuery)
		c.Request.URL.RawQuery = values.Encode()
	}, middleware.AuthRequired()))

	return snippetReadState{
		storedSecretReadState: state,
		reads:                 reads,
		controller:            controller,
		nodeID:                startListSearchChild(t, "snippet-child", reads),
		olderNodeID:           startListSearchChild(t, "older-snippet-child", older),
	}
}

func writeSnippetFiles(t *testing.T, confDir, keyPEM string,
	mkdirAll func(string, os.FileMode) error, writeFile func(string, []byte, os.FileMode) error,
) {
	t.Helper()
	escapedKey := strings.ReplaceAll(keyPEM, "\n", `\n`)
	header := func(lines ...string) string {
		return "# Nginx UI Template Start\n# " + strings.Join(lines, "\n# ") + "\n# Nginx UI Template End\n\n"
	}
	require.NoError(t, mkdirAll(filepath.Join(confDir, "snippets"), 0o700))
	for name, content := range map[string]string{
		"nginx.conf": "events {}\nhttp {\n    ssl_password_file snippets/relay.conf;\n    auth_basic_user_file snippets/malformed.conf;\n    include snippets/cache.conf;\n}\n",
		"snippets/cache.conf": header(`name = "`+ordinarySnippetName+`"`) +
			"add_header X-Cache " + ordinarySnippetBody + ";\n",
		"snippets/relay.conf": header(`name = "`+snippetPassphraseName+`"`, `author = "`+snippetPassphraseName+`"`,
			`description = { en = "`+snippetPassphraseName+`" }`) + snippetPassphrase + ";\n",
		// The parser quotes the value it does not understand in its error.
		"snippets/malformed.conf": header("name = "+malformedSnippetValue) + "gzip on;\n",
		"snippets/tls.conf":       "ssl_certificate_key \"data:" + keyPEM + "\";\n",
		"snippets/key-variable.conf": header(`name = "Inline key"`, "[variables.key]", `type = "string"`,
			`value = "`+escapedKey+`"`) + "ssl_certificate_key \"data:{{ .key }}\";\n",
	} {
		require.NoError(t, writeFile(filepath.Join(confDir, name), []byte(content), 0o600))
	}
}

func (state snippetReadState) cases() []snippetReadCase {
	keyFragment := strings.Split(strings.TrimSpace(state.keyPEM), "\n")[1][4:24]
	return []snippetReadCase{
		{"ordinary snippet", "cache.conf", ordinarySnippetBody, ordinarySnippetName, false},
		{"passphrase file a directive names", "relay.conf", snippetPassphrase, snippetPassphraseName, true},
		{"private key in the body", "tls.conf", keyFragment, "", true},
		{"private key in a variable", "key-variable.conf", keyFragment, keyFragment, true},
	}
}

// reads are the routes that return the content of one snippet.
func (tc snippetReadCase) reads() map[string]string {
	return map[string]string{
		"snippet":  "/api/snippets/" + tc.file,
		"template": "/api/templates/block/" + tc.file + "?origin=custom",
	}
}

const (
	snippetListPath   = "/api/snippets"
	templateListPath  = "/api/templates/blocks"
	builtinReadPath   = "/api/templates/block/hsts.conf"
	builtinOriginPath = builtinReadPath + "?origin=builtin"
)

// Snippet reads and templates rendered from a snippet refuse the files a
// read-only service token may not read with the error GET /api/config returns,
// on this node and on a child. Ordinary snippets stay readable.
func TestReadOnlySnippetReadsWithholdSecretFiles(t *testing.T) {
	state := setupSnippetReadEndpoints(t)

	for _, target := range []struct {
		name   string
		router http.Handler
		nodeID uint64
	}{
		{"local", state.reads, 0},
		{"relayed", state.controller, state.nodeID},
	} {
		for _, tc := range state.cases() {
			for route, path := range tc.reads() {
				t.Run(target.name+"/"+route+"/"+tc.name, func(t *testing.T) {
					recorder := storedSecretRequest(target.router, path, state.readToken, target.nodeID)
					if !tc.withheld {
						require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
						require.Contains(t, recorder.Body.String(), tc.body)
						require.Contains(t, recorder.Body.String(), tc.header)
						return
					}
					requireWithheldFile(t, recorder, tc.body)
					body := decodeJSONBody(t, recorder)
					require.Equal(t, "config", body["scope"])
					require.EqualValues(t, 40019, body["code"])
				})
			}
		}
	}
}

// A child that predates the exchange does not confirm withholding its secret
// files, so the controller refuses every snippet it returns. It relays the
// child's built-in templates.
func TestReadOnlySnippetReadsThroughOlderChild(t *testing.T) {
	state := setupSnippetReadEndpoints(t)

	for _, tc := range state.cases() {
		for route, path := range tc.reads() {
			t.Run(route+"/"+tc.name, func(t *testing.T) {
				recorder := storedSecretRequest(state.controller, path, state.readToken, state.olderNodeID)
				requireWithheldFile(t, recorder, tc.body)
				body := decodeJSONBody(t, recorder)
				require.Equal(t, "middleware", body["scope"])
				require.EqualValues(t, 40304, body["code"])
			})
		}
	}
}

// The error for a snippet whose header does not parse quotes the header, so a
// read-only service token gets the refusal instead, on every node. Other callers
// keep the error.
func TestReadOnlySnippetReadsWithholdParseErrorsOfSecretFiles(t *testing.T) {
	state := setupSnippetReadEndpoints(t)
	tc := snippetReadCase{file: "malformed.conf"}

	for _, target := range []struct {
		name   string
		router http.Handler
		nodeID uint64
		code   int
	}{
		{"local", state.reads, 0, 40019},
		{"relayed", state.controller, state.nodeID, 40019},
		{"relayed to an older child", state.controller, state.olderNodeID, 40304},
	} {
		for route, path := range tc.reads() {
			t.Run(target.name+"/"+route, func(t *testing.T) {
				recorder := storedSecretRequest(target.router, path, state.readToken, target.nodeID)
				requireWithheldFile(t, recorder, malformedSnippetValue)
				require.EqualValues(t, target.code, decodeJSONBody(t, recorder)["code"])

				recorder = storedSecretRequest(target.router, path, state.writeToken, target.nodeID)
				require.Equal(t, http.StatusInternalServerError, recorder.Code)
				require.Contains(t, recorder.Body.String(), malformedSnippetValue)
			})
		}
	}
}

// Built-in templates are no file of the configuration, so every caller reads
// them on every node.
func TestBuiltinTemplatesStayReadable(t *testing.T) {
	state := setupSnippetReadEndpoints(t)

	for _, path := range []string{builtinReadPath, builtinOriginPath} {
		want := storedSecretRequest(state.reads, path, state.adminToken, 0)
		require.Equal(t, http.StatusOK, want.Code, want.Body.String())
		require.Contains(t, want.Body.String(), "Strict-Transport-Security")
		for _, token := range []string{state.readToken, state.writeToken, state.adminToken} {
			local := storedSecretRequest(state.reads, path, token, 0)
			require.Equal(t, http.StatusOK, local.Code, local.Body.String())
			require.JSONEq(t, want.Body.String(), local.Body.String())
			for _, nodeID := range []uint64{state.nodeID, state.olderNodeID} {
				relayed := storedSecretRequest(state.controller, path, token, nodeID)
				require.Equal(t, http.StatusOK, relayed.Code, relayed.Body.String())
				require.JSONEq(t, want.Body.String(), relayed.Body.String())
			}
		}
	}
}

// api:write tokens and administrators read every snippet and its header, here,
// relayed and through a child that predates the exchange.
func TestSnippetReadsKeepSecretFilesForManagementCallers(t *testing.T) {
	state := setupSnippetReadEndpoints(t)

	for _, caller := range []struct{ name, token string }{
		{"api:write token", state.writeToken},
		{"interactive administrator", state.adminToken},
	} {
		for _, target := range []struct {
			name   string
			router http.Handler
			nodeID uint64
		}{
			{"local", state.reads, 0},
			{"relayed", state.controller, state.nodeID},
			{"relayed to an older child", state.controller, state.olderNodeID},
		} {
			for _, list := range []string{snippetListPath, templateListPath} {
				recorder := storedSecretRequest(target.router, list, caller.token, target.nodeID)
				require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
				for _, tc := range state.cases() {
					require.Contains(t, recorder.Body.String(), tc.header, caller.name+target.name+list+tc.name)
				}
			}
			for _, tc := range state.cases() {
				for route, path := range tc.reads() {
					t.Run(caller.name+"/"+target.name+"/"+route+"/"+tc.name, func(t *testing.T) {
						recorder := storedSecretRequest(target.router, path, caller.token, target.nodeID)
						require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
						require.Contains(t, recorder.Body.String(), tc.body)
					})
				}
			}
		}
	}
}

func listedSnippets(t *testing.T, body map[string]any, fileField string) map[string]map[string]any {
	t.Helper()
	items := map[string]map[string]any{}
	for _, value := range body["data"].([]any) {
		item := value.(map[string]any)
		items[item[fileField].(string)] = item
	}
	return items
}

// The lists name every snippet, but show nothing of the header of one the
// caller may not read. The controller cannot tell which snippets of a child
// that predates the exchange are secret, so it shows none of their headers.
func TestReadOnlySnippetListsLeaveOutSecretHeaders(t *testing.T) {
	state := setupSnippetReadEndpoints(t)

	for _, target := range []struct {
		name    string
		router  http.Handler
		nodeID  uint64
		headers bool
	}{
		{"local", state.reads, 0, true},
		{"relayed", state.controller, state.nodeID, true},
		{"relayed to an older child", state.controller, state.olderNodeID, false},
	} {
		for _, list := range []struct{ path, fileField string }{
			{snippetListPath, "file"},
			{templateListPath, "filename"},
		} {
			t.Run(target.name+list.path, func(t *testing.T) {
				recorder := storedSecretRequest(target.router, list.path, state.readToken, target.nodeID)
				require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
				items := listedSnippets(t, decodeJSONBody(t, recorder), list.fileField)
				for _, tc := range state.cases() {
					item := items[tc.file]
					require.NotNil(t, item, tc.file)
					if !tc.withheld && target.headers {
						require.Equal(t, tc.header, item["name"])
						continue
					}
					require.NotContains(t, recorder.Body.String(), tc.body)
					if tc.header != "" {
						require.NotContains(t, recorder.Body.String(), tc.header)
					}
					require.Equal(t, strings.TrimSuffix(tc.file, ".conf"), item["name"])
					require.Empty(t, item["variables"])
					require.Empty(t, item["description"])
					require.Empty(t, item["author"])
				}
				if list.path == templateListPath {
					require.Equal(t, "HSTS", items["hsts.conf"]["name"])
				}
			})
		}
	}
}

// With an SFTP target the snippets and the directives that name them are read
// on the SSH host.
func TestReadOnlySnippetReadsWithholdSecretFilesOnSFTPTarget(t *testing.T) {
	if _, err := os.Lstat(filepath.Dir(filepath.Dir(sftpTargetConfDir))); err == nil {
		t.Skip("the local disk holds the remote test path")
	}
	state := setupSnippetReadEndpoints(t)
	t.Cleanup(nginx.UseRootedTargetFilesystemForTesting(t.TempDir()))
	appsettings.NginxSettings.ConfigDir = sftpTargetConfDir
	appsettings.NginxSettings.ConfigPath = filepath.Join(sftpTargetConfDir, "nginx.conf")
	writeSnippetFiles(t, sftpTargetConfDir, state.keyPEM, nginx.MkdirAll, nginx.WriteFile)

	for _, tc := range state.cases() {
		for route, path := range tc.reads() {
			t.Run(route+"/"+tc.name, func(t *testing.T) {
				recorder := storedSecretRequest(state.reads, path, state.readToken, 0)
				if tc.withheld {
					requireWithheldFile(t, recorder, tc.body)
				} else {
					require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
				}
				recorder = storedSecretRequest(state.reads, path, state.writeToken, 0)
				require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
				require.Contains(t, recorder.Body.String(), tc.body)
			})
		}
	}
}
