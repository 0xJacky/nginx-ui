package middleware

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A searched configuration, site or stream list from a child that did not
// confirm withholding its secret or data files is refused to a service token.
// A list without a search, a confirming child and interactive administrators
// are relayed as they are.
func TestConfigureProxyResponseRefusesSearchedListFromUnconfirmedChild(t *testing.T) {
	const listed = `{"data":[{"name":"site.key"},{"name":"app.conf"}]}`
	for _, route := range []string{"/api/configs", "/api/sites", "/api/streams"} {
		for _, tt := range []struct {
			name           string
			query          string
			isServiceToken bool
			readOnly       bool
			confirmed      bool
			refused        bool
		}{
			{"read-only search from unconfirmed child", "?search=marker", true, true, false, true},
			{"read-only repeated search from unconfirmed child", "?search=&search=marker", true, true, false, true},
			{"read-only list from unconfirmed child", "?dir=ssl", true, true, false, false},
			{"read-only empty search from unconfirmed child", "?search=", true, true, false, false},
			{"read-only search from confirming child", "?search=marker", true, true, true, false},
			{"write token search from unconfirmed child", "?search=marker", true, false, false, true},
			{"write token search from confirming child", "?search=marker", true, false, true, false},
			{"administrator search from unconfirmed child", "?search=marker", false, false, false, false},
		} {
			t.Run(route+"/"+tt.name, func(t *testing.T) {
				proxy := &httputil.ReverseProxy{}
				configureProxyResponse(proxy, 42, route, tt.isServiceToken, tt.readOnly, nil)
				response := newProxyTestResponse(listed)
				response.Request = httptest.NewRequest(http.MethodGet, "https://node.example.com"+route+tt.query, nil)
				if tt.confirmed {
					if tt.readOnly {
						response.Header.Set(secretFilesWithheldHeader, "?1")
					} else {
						response.Header.Set(dataFilesWithheldHeader, "?1")
					}
				}

				require.NoError(t, proxy.ModifyResponse(response))
				body, err := io.ReadAll(response.Body)
				require.NoError(t, err)
				assert.Empty(t, response.Header.Get(secretFilesWithheldHeader))
				if !tt.refused {
					assert.Equal(t, http.StatusOK, response.StatusCode)
					assert.JSONEq(t, listed, string(body))
					return
				}
				assert.Equal(t, http.StatusForbidden, response.StatusCode)
				assert.NotContains(t, string(body), "site.key")
				var payload map[string]any
				require.NoError(t, json.Unmarshal(body, &payload))
				assert.Equal(t, "middleware", payload["scope"])
				assert.EqualValues(t, 40304, payload["code"])
			})
		}
	}
}

// The refusal replaces a compressed answer as well, and a response that does
// not carry its request counts as searched.
func TestConfigureProxyResponseRefusesSearchedListWhateverItsEncoding(t *testing.T) {
	var compressed bytes.Buffer
	writer := gzip.NewWriter(&compressed)
	_, err := writer.Write([]byte(`{"data":[{"name":"site.key"}]}`))
	require.NoError(t, err)
	require.NoError(t, writer.Close())

	proxy := &httputil.ReverseProxy{}
	configureProxyResponse(proxy, 42, "/api/configs", true, true, nil)
	response := newProxyTestResponse(compressed.String())
	response.Header.Set("Content-Encoding", "gzip")

	require.NoError(t, proxy.ModifyResponse(response))
	assert.Equal(t, http.StatusForbidden, response.StatusCode)
	assert.Empty(t, response.Header.Get("Content-Encoding"))
	body, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	var payload map[string]any
	require.NoError(t, json.Unmarshal(body, &payload))
	assert.EqualValues(t, 40304, payload["code"])
}
