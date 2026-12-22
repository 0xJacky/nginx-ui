package middleware

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// relaySnippetAnswer passes a child's answer to target through the controller
// for a read-only service token. An empty target leaves the request out.
func relaySnippetAnswer(t *testing.T, route, target, body string, confirmed bool) (int, map[string]any, string) {
	t.Helper()
	proxy := &httputil.ReverseProxy{}
	configureProxyResponse(proxy, 42, route, true, true, nil)
	response := newProxyTestResponse(body)
	if target != "" {
		response.Request = httptest.NewRequest(http.MethodGet, target, nil)
	}
	if confirmed {
		response.Header.Set(secretFilesWithheldHeader, "?1")
	}
	require.NoError(t, proxy.ModifyResponse(response))
	relayed, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	var payload map[string]any
	require.NoError(t, json.Unmarshal(relayed, &payload), string(relayed))
	return response.StatusCode, payload, string(relayed)
}

// The request decides whether a child without the exchange rendered a snippet;
// its answer may not say so. An answer that names a snippet is refused as well.
func TestUnconfirmedTemplateAnswersAreRefusedForSnippets(t *testing.T) {
	const builtin = `{"filename":"hsts.conf","origin":"builtin","custom":"x"}`
	for _, tt := range []struct {
		name, target, body string
		refused            bool
	}{
		{"snippet", "/api/templates/block/a.conf?origin=custom", `{"filename":"a.conf","origin":"custom","custom":"x"}`, true},
		{"snippet without an origin in the answer", "/api/templates/block/a.conf?origin=custom", `{"filename":"a.conf","custom":"x"}`, true},
		{"snippet with a built-in origin in the answer", "/api/templates/block/a.conf?origin=custom", builtin, true},
		{"repeated origin", "/api/templates/block/a.conf?origin=builtin&origin=custom", builtin, true},
		{"snippet in the answer only", "/api/templates/block/a.conf", `{"filename":"a.conf","origin":"custom","custom":"x"}`, true},
		{"unknown request", "", builtin, true},
		{"built-in template", "/api/templates/block/hsts.conf", builtin, false},
		{"built-in template without an origin in the answer", "/api/templates/block/hsts.conf", `{"filename":"hsts.conf","custom":"x"}`, false},
		{"plugin template", "/api/templates/block/p.conf?plugin_id=a.b", `{"filename":"p.conf","origin":"plugin","custom":"x"}`, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			status, payload, relayed := relaySnippetAnswer(t, templateBlockProxyRoute, tt.target, tt.body, false)
			if !tt.refused {
				assert.Equal(t, http.StatusOK, status)
				assert.JSONEq(t, tt.body, relayed)
				return
			}
			assert.Equal(t, http.StatusForbidden, status)
			assert.EqualValues(t, 40304, payload["code"])
			assert.NotContains(t, relayed, "custom")
		})
	}
}

// The controller still checks what a confirming child returns, wherever in a
// snippet the key is, and relays everything else unchanged.
func TestConfirmedSnippetAnswersAreChecked(t *testing.T) {
	const (
		snippetRoute  = "/api/snippets/:file"
		snippetTarget = "/api/snippets/a.conf"
		customTarget  = "/api/templates/block/a.conf?origin=custom"
	)
	for _, tt := range []struct {
		name, route, target, body string
		refused                   bool
	}{
		{"key in the content", snippetRoute, snippetTarget, `{"file":"a.conf","content":"` + proxyTestPrivateKey + `"}`, true},
		{"key in the header", snippetRoute, snippetTarget, `{"file":"a.conf","variables":{"k":{"value":"` + proxyTestPrivateKey + `"}}}`, true},
		{"ordinary snippet", snippetRoute, snippetTarget, `{"file":"a.conf","content":"gzip on;"}`, false},
		{"key in a rendered directive", templateBlockProxyRoute, customTarget,
			`{"origin":"custom","directives":[{"directive":"ssl_certificate_key","params":"data:` + proxyTestPrivateKey + `"}]}`, true},
		{"ordinary rendered snippet", templateBlockProxyRoute, customTarget, `{"origin":"custom","directives":[{"directive":"gzip","params":"on"}]}`, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			status, payload, relayed := relaySnippetAnswer(t, tt.route, tt.target, tt.body, true)
			if !tt.refused {
				assert.Equal(t, http.StatusOK, status)
				assert.JSONEq(t, tt.body, relayed)
				return
			}
			assert.Equal(t, http.StatusForbidden, status)
			assert.EqualValues(t, 40019, payload["code"])
			assert.NotContains(t, relayed, "PRIVATE KEY")
		})
	}
}

func TestConfirmedSnippetListsAreChecked(t *testing.T) {
	const body = `{"data":[` +
		`{"file":"a.conf","filename":"a.conf","origin":"custom","name":"A","variables":{"k":{"value":"` + proxyTestPrivateKey + `"}}},` +
		`{"file":"b.conf","filename":"b.conf","origin":"custom","name":"B","variables":{"k":{"value":"1"}}}]}`
	for _, route := range []string{"/api/snippets", "/api/templates/blocks"} {
		status, payload, relayed := relaySnippetAnswer(t, route, route, body, true)
		assert.Equal(t, http.StatusOK, status)
		assert.NotContains(t, relayed, "PRIVATE KEY")
		items := payload["data"].([]any)
		assert.Equal(t, "a", items[0].(map[string]any)["name"])
		assert.Equal(t, "B", items[1].(map[string]any)["name"])
		assert.NotEmpty(t, items[1].(map[string]any)["variables"])
	}
}

// A status that turns the request away before it reaches the handler says
// nothing about the snippet, and neither does an error for another template.
func TestUnconfirmedSnippetErrorsAreRefused(t *testing.T) {
	const custom = "/api/templates/block/a.conf?origin=custom"
	for _, tt := range []struct {
		name, route, target string
		upstream, status    int
	}{
		{"snippet error", snippetProxyRoute, "/api/snippets/a.conf", http.StatusInternalServerError, http.StatusForbidden},
		{"missing snippet", snippetProxyRoute, "/api/snippets/a.conf", http.StatusNotFound, http.StatusForbidden},
		{"render error", templateBlockProxyRoute, custom, http.StatusInternalServerError, http.StatusForbidden},
		{"built-in template error", templateBlockProxyRoute, "/api/templates/block/a.conf", http.StatusInternalServerError, http.StatusInternalServerError},
		{"unauthorized", snippetProxyRoute, "/api/snippets/a.conf", http.StatusUnauthorized, http.StatusUnauthorized},
		{"forbidden", snippetProxyRoute, "/api/snippets/a.conf", http.StatusForbidden, http.StatusServiceUnavailable},
		{"rate limited", templateBlockProxyRoute, custom, http.StatusTooManyRequests, http.StatusTooManyRequests},
	} {
		t.Run(tt.name, func(t *testing.T) {
			proxy := &httputil.ReverseProxy{}
			configureProxyResponse(proxy, 42, tt.route, true, true, nil)
			response := newProxyTestResponse(`{"message":"quoted text"}`)
			response.StatusCode = tt.upstream
			response.Request = httptest.NewRequest(http.MethodGet, tt.target, nil)
			require.NoError(t, proxy.ModifyResponse(response))
			assert.Equal(t, tt.status, response.StatusCode)
			body, err := io.ReadAll(response.Body)
			require.NoError(t, err)
			if tt.status == http.StatusForbidden {
				assert.Contains(t, string(body), "40304")
				assert.NotContains(t, string(body), "quoted text")
			} else {
				assert.Contains(t, string(body), "quoted text")
			}
		})
	}
}
