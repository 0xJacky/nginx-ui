package middleware

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httputil"
	"strings"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/testaddress"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The controller hides the credentials of URLs itself, so the answers of a node
// with an older version are covered too.
func TestRelayedAddressesForReadOnlyCallers(t *testing.T) {
	const source = `"https://u:MARK@c.example/index.json"`
	for route, body := range map[string]string{
		"/api/settings":                    `{"http":{"http_proxy":"http://u:MARK@p.example:3128","github_proxy":"u:MARK@p.example"},"openai":{"base_url":"https://u:MARK@l.example","proxy":"http://u:MARK@p.example"},"plugin":{"marketplace_sources":[` + source + `]}}`,
		"/api/acme_users":                  `{"data":[{"id":1,"proxy":"http://u:MARK@p.example:3128","ca_dir":"https://u:MARK@ca.example"}]}`,
		"/api/acme_users/:id":              `{"id":1,"proxy":"http://u:MARK@p.example:3128","ca_dir":"https://u:MARK@ca.example"}`,
		"/api/auto_backup":                 `{"data":[{"id":1,"s3_endpoint":"https://u:MARK@s.example","last_backup_error":"Endpoint: u:MARK@s.example is not valid"}]}`,
		"/api/auto_backup/:id":             `{"id":1,"s3_endpoint":"https://u:MARK@s.example"}`,
		"/api/cert_advisories":             `{"findings":[{"cert_id":1,"details":{"ca_dir":"https://u:MARK@ca.example"}}],"rules":[]}`,
		"/api/certs":                       `{"data":[{"id":1,"advisories":[{"details":{"ca_dir":"https://u:MARK@ca.example"}}],"last_error":"at 'https://u:MARK@ca.example'","last_renewal_error":"at 'https://u:MARK@ca.example'"}]}`,
		"/api/certs/:id":                   `{"id":1,"last_error":"at 'https://u:MARK@ca.example'","log":"at 'https://u:MARK@ca.example'"}`,
		"/api/ingresses":                   `{"data":[{"id":1,"status":{"conditions":[{"message":"at 'https://u:MARK@ca.example'"}]}}]}`,
		"/api/ingresses/:name":             `{"id":1,"status":{"conditions":[{"message":"at 'https://u:MARK@ca.example'"}]}}`,
		"/api/notifications":               `{"data":[{"id":1,"details":{"updates":[{"source":` + source + `}]}}]}`,
		"/api/notifications/:id":           `{"id":1,"details":{"error":"at 'https://u:MARK@ca.example'","response":{"code":50010,"params":["at 'https://u:1/MARK@ca.example'"]},"updates":[{"source":` + source + `}]}}`,
		"/api/plugins/marketplace":         `{"plugins":[{"id":"a","source":` + source + `}],"sources":[{"url":` + source + `}],"delisted":[{"id":"b","source":` + source + `}]}`,
		"/api/plugins/marketplace/:id":     `{"plugin":{"id":"a","source":` + source + `},"readme":""}`,
		"/api/plugins/marketplace/consent": `{"state":"accepted","sources":[` + source + `]}`,
		"/api/plugins/marketplace/sources": `{"sources":[{"url":` + source + `}],"default":"https://o.example"}`,
		"/api/plugins/updates":             `[{"id":"a","source":` + source + `,"release":{"download_url":"https://u:MARK@c.example/a.zip"}}]`,
	} {
		relay := func(readOnly bool) string {
			proxy := &httputil.ReverseProxy{}
			configureProxyResponse(proxy, 42, route, readOnly, readOnly, nil)
			response := newConfirmedChildResponse(body)
			require.NoError(t, proxy.ModifyResponse(response), route)
			relayed, err := io.ReadAll(response.Body)
			require.NoError(t, err)
			return string(relayed)
		}
		redacted := relay(true)
		assert.NotContains(t, redacted, "MARK", route)
		assert.Contains(t, redacted, ".example", route)
		assert.Equal(t, body[0], redacted[0], "%s keeps its shape", route)
		assert.Equal(t, body, relay(false), "%s for an administrator", route)
		assert.True(t, proxyRequiresIdentityEncoding(route, true, true), route)
	}
}

// Passwords that are hard to tell from the rest of an address do not reach the
// caller either, in no field and in no error.
func TestRelayedAwkwardAddressesForReadOnlyCallers(t *testing.T) {
	const mark = "MARK"
	relay := func(route string, status int, answer any) {
		body, err := json.Marshal(answer)
		require.NoError(t, err)
		proxy := &httputil.ReverseProxy{}
		configureProxyResponse(proxy, 42, route, true, true, nil)
		response := newConfirmedChildResponse(string(body))
		response.StatusCode = status
		require.NoError(t, proxy.ModifyResponse(response), route)
		relayed, err := io.ReadAll(response.Body)
		require.NoError(t, err)
		require.NotContains(t, string(relayed), mark, "%s: %s", route, body)
	}
	type object = map[string]any
	starts := testaddress.Starts()
	for i, password := range testaddress.Passwords(mark) {
		for j, userInfo := range testaddress.UserInfos(mark, password) {
			for _, start := range []string{"http://", starts[(i+j)%len(starts)]} {
				address := start + userInfo + "@host.example:3128/x"
				texts := testaddress.Errors(address)
				source := []any{object{"source": address, "release": object{"download_url": address, "downloads": object{"any": object{"url": address}}}}}
				acme := object{"proxy": address, "ca_dir": address}
				backup := object{"s3_endpoint": address, "last_backup_error": "Endpoint: " + address + " is not valid"}
				finding := object{"details": object{"ca_dir": address}}
				for route, answer := range map[string]any{
					"/api/settings": object{"http": object{"http_proxy": address, "github_proxy": address}, "openai": object{"base_url": address, "proxy": address},
						"cert": object{"ca_dir": address}, "plugin": object{"marketplace_sources": []string{address}}},
					"/api/acme_users":                  object{"data": []any{acme}},
					"/api/acme_users/:id":              acme,
					"/api/auto_backup":                 object{"data": []any{backup}},
					"/api/auto_backup/:id":             backup,
					"/api/cert_advisories":             object{"findings": []any{finding}},
					"/api/plugins/marketplace":         object{"plugins": source, "delisted": source, "sources": []any{object{"url": address}}},
					"/api/plugins/marketplace/:id":     object{"plugin": source[0]},
					"/api/plugins/marketplace/consent": object{"sources": []string{address}},
					"/api/plugins/marketplace/sources": object{"sources": []any{object{"url": address}}, "default": address},
					"/api/plugins/updates":             source,
				} {
					relay(route, http.StatusOK, answer)
				}
				for _, text := range texts {
					record := object{"last_error": text, "last_renewal_error": text, "log": "{\"message\":\"a\"}\n[Error] " + text, "advisories": []any{finding}}
					ingress := object{"status": object{"conditions": []any{object{"message": text}}}}
					notification := object{"details": object{"error": text, "response": object{"params": []any{text}}, "updates": source}}
					for route, answer := range map[string]any{
						"/api/certs":             object{"data": []any{record}},
						"/api/certs/:id":         record,
						"/api/ingresses":         object{"data": []any{ingress}},
						"/api/ingresses/:name":   ingress,
						"/api/notifications":     object{"data": []any{notification}},
						"/api/notifications/:id": notification,
					} {
						relay(route, http.StatusOK, answer)
					}
					for route := range readOnlyServiceTokenErrorRoutes {
						relay(route, http.StatusInternalServerError, object{"code": 1, "message": text, "params": []any{text}})
					}
					for _, data := range []any{notification, object{"message": text}} {
						frame, err := json.Marshal(object{"event": "e", "data": data})
						require.NoError(t, err)
						redacted, err := redactWSMessage(websocket.TextMessage, frame, readOnlyServiceTokenRedactedProxyWebSockets["/api/events"])
						require.NoError(t, err)
						require.NotContains(t, string(redacted), mark, "%s", frame)
					}
				}
			}
		}
	}
}

func TestRelayedUpdatesRefuseAnotherShape(t *testing.T) {
	for _, body := range []string{`{"source":"https://u:MARK@c.example"}`, `["https://u:MARK@c.example"]`, `not JSON`} {
		proxy := &httputil.ReverseProxy{}
		configureProxyResponse(proxy, 42, pluginUpdatesProxyRoute, true, true, nil)
		response := newConfirmedChildResponse(body)
		err := proxy.ModifyResponse(response)
		if err == nil {
			relayed, readErr := io.ReadAll(response.Body)
			require.NoError(t, readErr)
			assert.NotContains(t, string(relayed), "MARK", body)
		}
	}
}

func TestRelayedCatalogErrorsHideCredentials(t *testing.T) {
	const body = `{"scope":"plugin","code":55102,"message":"unavailable: {0}","params":["Get \"https://MARK@c.example/index.json\": EOF"]}`
	assert.Equal(t, body, relayError(t, body, false))
	for name, tc := range map[string]string{
		"object": body,
		"array":  `["Get \"https://MARK@c.example/index.json\": EOF"]`,
		"string": `"Get https://MARK@c.example/index.json"`,
		"nested": `{"message":"Get \"http://localhost/https://MARK@c.example/index.json\": EOF"}`,
		"text":   `<p>https://MARK@c.example/index.json</p>`,
	} {
		redacted := relayError(t, tc, true)
		assert.NotContains(t, redacted, "MARK", name)
		if name != "nested" {
			assert.Contains(t, redacted, "https://c.example", name)
		}
		assert.Equal(t, strings.Contains(tc, `"code":55102`), strings.Contains(redacted, `"code":55102`), name)
	}
	assert.Empty(t, relayError(t, "", true))
	assert.True(t, proxyRequiresIdentityEncoding("/api/upgrade/release", true, true))

	proxy := &httputil.ReverseProxy{}
	configureProxyResponse(proxy, 42, marketplaceProxyRoute, true, true, nil)
	response := newProxyTestResponse(body)
	response.StatusCode = http.StatusInternalServerError
	response.Header.Set("Content-Encoding", "gzip")
	assert.Error(t, proxy.ModifyResponse(response), "an encoded answer cannot be checked")
}

func relayError(t *testing.T, body string, readOnly bool) string {
	t.Helper()
	proxy := &httputil.ReverseProxy{}
	configureProxyResponse(proxy, 42, marketplaceProxyRoute, readOnly, readOnly, nil)
	response := newProxyTestResponse(body)
	response.StatusCode = http.StatusInternalServerError
	require.NoError(t, proxy.ModifyResponse(response))
	relayed, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	return string(relayed)
}
