package middleware_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/0xJacky/Nginx-UI/api/audit"
	snippetapi "github.com/0xJacky/Nginx-UI/api/snippet"
	templateapi "github.com/0xJacky/Nginx-UI/api/template"
	"github.com/0xJacky/Nginx-UI/internal/middleware"
	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// Callers that may read secret files get every snippet, and the audit record of
// the read leaves out the secret ones. A relayed read is judged by its content,
// because the directives that name a file are on the other node.
func TestSnippetReadAuditRecordsLeaveOutSecretFiles(t *testing.T) {
	state := setupSnippetReadEndpoints(t)
	audits := recordAudits(t)

	audited := gin.New()
	audited.Use(audit.LoggingMiddleware())
	group := audited.Group("/api", middleware.AuthRequired(), middleware.Proxy())
	snippetapi.InitRouter(group)
	templateapi.InitRouter(group)

	send := func(t *testing.T, method, path, token string, nodeID uint64) (response *httptest.ResponseRecorder, record map[string]string) {
		// The reverse proxy needs a cancelable context, see storedSecretRequest.
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		request := httptest.NewRequest(method, path, nil).WithContext(ctx)
		request.Header.Set("Authorization", "Bearer "+token)
		if nodeID != 0 {
			request.Header.Set("X-Node-ID", strconv.FormatUint(nodeID, 10))
		}
		response = httptest.NewRecorder()
		audited.ServeHTTP(response, request)
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		return response, audits.next(t)
	}
	requireLeftOut := func(t *testing.T, record map[string]string, secret string) {
		for field, value := range record {
			require.NotContains(t, value, secret, field)
		}
	}

	callers := []struct{ name, token string }{
		{"api:write token", state.writeToken},
		{"interactive administrator", state.adminToken},
	}
	for _, caller := range callers {
		for _, target := range []struct {
			name   string
			nodeID uint64
		}{
			{"local", 0},
			{"relayed", state.nodeID},
		} {
			for _, tc := range state.cases() {
				if target.nodeID != 0 && tc.file == "relay.conf" {
					continue
				}
				for route, path := range tc.reads() {
					methods := []string{http.MethodGet}
					if route == "template" {
						methods = append(methods, http.MethodPost)
					}
					for _, method := range methods {
						t.Run(strings.Join([]string{caller.name, target.name, method, route, tc.name}, "/"), func(t *testing.T) {
							response, record := send(t, method, path, caller.token, target.nodeID)
							require.Contains(t, response.Body.String(), tc.body)
							if !tc.withheld {
								require.Equal(t, response.Body.String(), record["resp_body"])
								return
							}
							requireLeftOut(t, record, tc.body)
							if tc.header != "" {
								requireLeftOut(t, record, tc.header)
							}
						})
					}
				}
			}
		}

		for _, path := range []string{builtinReadPath, builtinOriginPath} {
			response, record := send(t, http.MethodGet, path, caller.token, 0)
			require.Equal(t, response.Body.String(), record["resp_body"])
		}
		for _, path := range []string{snippetListPath, templateListPath} {
			t.Run(caller.name+"/list "+path, func(t *testing.T) {
				response, record := send(t, http.MethodGet, path, caller.token, 0)
				require.Contains(t, response.Body.String(), snippetPassphraseName)
				requireLeftOut(t, record, snippetPassphraseName)
			})
		}
	}

	// The lists are recorded when no snippet is secret, and when there is none.
	for _, name := range []string{"relay.conf", "malformed.conf", "tls.conf", "key-variable.conf"} {
		require.NoError(t, os.Remove(filepath.Join(nginx.GetConfPath(), "snippets", name)))
	}
	for _, path := range []string{snippetListPath, templateListPath} {
		response, record := send(t, http.MethodGet, path, state.adminToken, 0)
		require.Contains(t, response.Body.String(), ordinarySnippetName)
		requireRecordedStart(t, response.Body.String(), record["resp_body"])
	}
	require.NoError(t, os.RemoveAll(filepath.Join(nginx.GetConfPath(), "snippets")))
	response, record := send(t, http.MethodGet, templateListPath, state.adminToken, 0)
	requireRecordedStart(t, response.Body.String(), record["resp_body"])
}

// requireRecordedStart checks that a record holds the answer, up to where long
// answers are cut off.
func requireRecordedStart(t *testing.T, answer, recorded string) {
	t.Helper()
	recorded, _ = strings.CutSuffix(recorded, " [truncated]")
	require.NotEmpty(t, recorded)
	require.True(t, strings.HasPrefix(answer, recorded), recorded)
}

// The answer to a list does not always show that one of its snippets is
// secret: a directive may name the file, or the lines that mark a private key
// are in the body, which a list leaves out.
func TestSnippetListAuditRecordsLeaveOutHeadersOfSecretFiles(t *testing.T) {
	const keyText = "snippet-marker-in-split-key"
	state := setupSnippetReadEndpoints(t)
	directory := filepath.Join(nginx.GetConfPath(), "snippets")
	for _, name := range []string{"malformed.conf", "tls.conf", "key-variable.conf"} {
		require.NoError(t, os.Remove(filepath.Join(directory, name)))
	}
	splitKey := "# Nginx UI Template Start\n# [variables.body]\n# type = \"string\"\n# value = \"" + keyText + "\"\n# Nginx UI Template End\n\n" +
		"ssl_certificate_key \"data:-----BEGIN PRIVATE KEY-----\n{{ .body }}\n-----END PRIVATE KEY-----\";\n"
	audits := recordAudits(t)

	audited := gin.New()
	audited.Use(audit.LoggingMiddleware())
	group := audited.Group("/api", middleware.AuthRequired())
	snippetapi.InitRouter(group)
	templateapi.InitRouter(group)
	check := func(name, secret string) {
		for _, path := range []string{snippetListPath, templateListPath} {
			t.Run(name+path, func(t *testing.T) {
				response := storedSecretRequest(audited, path, state.adminToken, 0)
				record := audits.next(t)
				require.Contains(t, response.Body.String(), secret)
				require.NotContains(t, record["resp_body"], secret)
			})
		}
	}
	check("file a directive names", snippetPassphraseName)
	require.NoError(t, os.Remove(filepath.Join(directory, "relay.conf")))
	require.NoError(t, os.WriteFile(filepath.Join(directory, "split.conf"), []byte(splitKey), 0o600))
	check("key marked in the body", keyText)

	// A snippet is judged again once it has changed.
	ordinary := strings.ReplaceAll(splitKey, "PRIVATE KEY", "CERTIFICATE")
	require.NoError(t, os.WriteFile(filepath.Join(directory, "split.conf"), []byte(ordinary), 0o600))
	storedSecretRequest(audited, snippetListPath, state.adminToken, 0)
	require.Contains(t, audits.next(t)["resp_body"], keyText)
	require.NoError(t, os.WriteFile(filepath.Join(directory, "split.conf"), []byte(splitKey), 0o600))
	check("key added later", keyText)
}
