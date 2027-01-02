package middleware

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httputil"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const detailReadTestKey = "-----BEGIN PRIVATE KEY-----\nMIGHAgEAMBMGByqGSM49AgEGCCqGSM49AwEHBG0wawIBAQQg\n-----END PRIVATE KEY-----\n"

// detailReadProxyCase is a child's answer to a site or stream
// read for a read-only caller.
type detailReadProxyCase struct {
	name  string
	route string
	body  string
}

func modifyDetailReadResponse(t *testing.T, route, body string, readOnly, confirmed bool) (int, map[string]any, string) {
	t.Helper()
	proxy := &httputil.ReverseProxy{}
	configureProxyResponse(proxy, 42, route, true, readOnly, nil)
	response := newProxyTestResponse(body)
	if confirmed {
		response.Header.Set(secretFilesWithheldHeader, "?1")
	}
	require.NoError(t, proxy.ModifyResponse(response))
	assert.Empty(t, response.Header.Get(secretFilesWithheldHeader))
	relayed, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	var payload map[string]any
	require.NoError(t, json.Unmarshal(relayed, &payload), string(relayed))
	return response.StatusCode, payload, string(relayed)
}

// A child that does not confirm withholding its secret files may return any
// of them, so the controller refuses its site and stream reads to a read-only
// caller, as it refuses a file read.
func TestConfigureProxyResponseRefusesDetailReadsFromUnconfirmedChild(t *testing.T) {
	for _, tt := range []detailReadProxyCase{
		{"site", "/api/sites/:name", `{"name":"shop.users","filepath":"/etc/nginx/sites-available/shop.users","config":"shop:site-secret","advanced":true}`},
		{"ordinary site", "/api/sites/:name", `{"name":"shop.conf","filepath":"/etc/nginx/sites-available/shop.conf","config":"server {}"}`},
		{"stream", "/api/streams/:name", `{"name":"relay.pass","filepath":"/etc/nginx/streams-available/relay.pass","config":"stream-secret;"}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			status, payload, relayed := modifyDetailReadResponse(t, tt.route, tt.body, true, false)
			assert.Equal(t, http.StatusForbidden, status)
			assert.NotContains(t, relayed, "secret")
			assert.NotContains(t, relayed, "server {}")
			assert.Equal(t, "middleware", payload["scope"])
			assert.EqualValues(t, 40304, payload["code"])
		})
	}
}

// A confirming child classified its own files; the controller still refuses
// what its extension or content marks as secret, as it does for a file read,
// and relays everything else unchanged.
func TestConfigureProxyResponseChecksConfirmedDetailReads(t *testing.T) {
	key, err := json.Marshal(detailReadTestKey)
	require.NoError(t, err)
	for _, tt := range []struct {
		detailReadProxyCase
		refused bool
	}{
		{detailReadProxyCase{"site key", "/api/sites/:name", `{"filepath":"/etc/nginx/sites-available/tls.pem","config":` + string(key) + `}`}, true},
		{detailReadProxyCase{"site password file", "/api/sites/:name", `{"filepath":"/etc/nginx/sites-available/shop.htpasswd","config":"shop:x"}`}, true},
		{detailReadProxyCase{"stream key", "/api/streams/:name", `{"filepath":"/etc/nginx/streams-available/relay.key","config":"relay-key"}`}, true},
		{detailReadProxyCase{"ordinary site", "/api/sites/:name", `{"filepath":"/etc/nginx/sites-available/shop.conf","config":"server {}"}`}, false},
		{detailReadProxyCase{"ordinary stream", "/api/streams/:name", `{"filepath":"/etc/nginx/streams-available/relay.conf","config":"server {}"}`}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			status, payload, relayed := modifyDetailReadResponse(t, tt.route, tt.body, true, true)
			if !tt.refused {
				assert.Equal(t, http.StatusOK, status)
				assert.JSONEq(t, tt.body, relayed)
				return
			}
			assert.Equal(t, http.StatusForbidden, status)
			assert.NotContains(t, relayed, "PRIVATE KEY")
			assert.Equal(t, "config", payload["scope"])
			assert.EqualValues(t, 40019, payload["code"])
		})
	}
}

// api:write tokens and administrators get the child's answer unchanged, also
// from a child that does not confirm anything.
func TestConfigureProxyResponseRelaysDetailReadsToManagementCallers(t *testing.T) {
	key, err := json.Marshal(detailReadTestKey)
	require.NoError(t, err)
	for _, tt := range []detailReadProxyCase{
		{"site", "/api/sites/:name", `{"filepath":"/etc/nginx/sites-available/tls.pem","config":` + string(key) + `}`},
		{"stream", "/api/streams/:name", `{"filepath":"/etc/nginx/streams-available/relay.key","config":"relay-key"}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			status, _, relayed := modifyDetailReadResponse(t, tt.route, tt.body, false, false)
			assert.Equal(t, http.StatusOK, status)
			assert.JSONEq(t, tt.body, relayed)
		})
	}
}

// The child's own refusal of a site or stream read reaches a read-only
// caller as the 403 the local handler returns.
func TestConfigureProxyResponseRelaysConfirmedDetailReadRefusal(t *testing.T) {
	refusal := `{"scope":"config","code":40019,"message":"secret files are hidden from read-only service tokens"}`
	for _, route := range []string{"/api/sites/:name", "/api/streams/:name"} {
		t.Run(route, func(t *testing.T) {
			proxy := &httputil.ReverseProxy{}
			configureProxyResponse(proxy, 42, route, true, true, nil)
			response := newProxyTestResponse(refusal)
			response.StatusCode = http.StatusForbidden
			response.Header.Set(secretFilesWithheldHeader, "?1")

			require.NoError(t, proxy.ModifyResponse(response))
			assert.Equal(t, http.StatusForbidden, response.StatusCode)
			body, err := io.ReadAll(response.Body)
			require.NoError(t, err)
			assert.JSONEq(t, refusal, string(body))
		})
	}
}

// The controller asks the child for an uncompressed answer on these routes,
// since it has to read it before relaying it to a service token caller.
func TestDetailReadsRequireIdentityEncodingForReadOnlyCallers(t *testing.T) {
	for _, route := range []string{"/api/sites/:name", "/api/streams/:name"} {
		assert.True(t, proxyRequiresIdentityEncoding(route, true, true), route)
		assert.True(t, proxyRequiresIdentityEncoding(route, true, false), route)
		assert.False(t, proxyRequiresIdentityEncoding(route, false, false), route)
	}
}
