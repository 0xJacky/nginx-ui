package middleware_test

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"
)

const proxyPluginServiceTokenCode = 40306

func requirePluginServiceTokenRefused(t *testing.T, status int, body []byte) {
	t.Helper()
	require.Equal(t, http.StatusForbidden, status, string(body))
	var refusal struct {
		Scope   string `json:"scope"`
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	require.NoError(t, json.Unmarshal(body, &refusal), string(body))
	require.Equal(t, "middleware", refusal.Scope)
	require.Equal(t, proxyPluginServiceTokenCode, refusal.Code)
	require.Contains(t, refusal.Message, "Call that node directly")
}

// A service token calls the HTTP endpoints of a plugin on the node that issued
// it. The controller answers 403 before it contacts the selected node or reads
// the body, however the node is named. An administrator is relayed.
func TestProxyRelaysPluginHTTPForUsersOnly(t *testing.T) {
	f := setupCanonicalPathFixture(t)
	const target = "/api/plugins/demo/http/actions/run"

	send := func(method, token string, nodeID uint64, byQuery bool) (*httptest.ResponseRecorder, *trackedBody) {
		body := &trackedBody{reader: strings.NewReader(`{"ok":true}`)}
		path := target
		if byQuery {
			path += "?x_node_id=" + strconv.FormatUint(nodeID, 10)
		}
		req := httptest.NewRequest(method, path, body).WithContext(t.Context())
		req.Header.Set("Authorization", "Bearer "+token)
		if !byQuery {
			req.Header.Set("X-Node-ID", strconv.FormatUint(nodeID, 10))
		}
		res := httptest.NewRecorder()
		f.controller.ServeHTTP(res, req)
		return res, body
	}
	// A client other than a browser may send the token and the node as headers.
	dialWithHeaders := func(token string, nodeID uint64) (*websocket.Conn, *http.Response, error) {
		return websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(f.server.URL, "http")+target, http.Header{
			"Origin":        {f.server.URL},
			"Authorization": {"Bearer " + token},
			"X-Node-ID":     {strconv.FormatUint(nodeID, 10)},
		})
	}

	readMethods := []string{http.MethodGet, http.MethodHead, http.MethodOptions}
	allMethods := append([]string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodConnect, http.MethodTrace}, readMethods...)

	for _, node := range []struct {
		name string
		id   uint64
	}{{"legacy node", f.legacyNodeID}, {"paired node", f.pairedNodeID}} {
		for _, byQuery := range []bool{false, true} {
			name := node.name + " by header"
			if byQuery {
				name = node.name + " by query"
			}
			t.Run(name, func(t *testing.T) {
				for _, token := range []struct {
					name, value string
					methods     []string
				}{{"api:read", f.readToken, readMethods}, {"api:write", f.writeToken, allMethods}} {
					for _, method := range token.methods {
						t.Run(token.name+" "+method, func(t *testing.T) {
							f.resetChild()
							res, body := send(method, token.value, node.id, byQuery)
							requirePluginServiceTokenRefused(t, res.Code, res.Body.Bytes())
							require.False(t, body.read.Load(), "the request body was read")
							require.Empty(t, f.childSeen(), "the request reached the remote node")
						})
					}
				}
				for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
					t.Run("administrator "+method, func(t *testing.T) {
						f.resetChild()
						res, _ := send(method, f.jwt, node.id, byQuery)
						require.Equal(t, http.StatusOK, res.Code, res.Body.String())
						require.Equal(t, []string{target}, f.childSeen())
					})
				}

				dial := func(token string) (*websocket.Conn, *http.Response, error) {
					if byQuery {
						return f.dialWebSocket(t, target, token, node.id)
					}
					return dialWithHeaders(token, node.id)
				}
				t.Run("api:write websocket", func(t *testing.T) {
					f.resetChild()
					conn, res, err := dial(f.writeToken)
					if conn != nil {
						conn.Close()
					}
					require.ErrorIs(t, err, websocket.ErrBadHandshake)
					defer res.Body.Close()
					body, err := io.ReadAll(res.Body)
					require.NoError(t, err)
					requirePluginServiceTokenRefused(t, res.StatusCode, body)
					require.Empty(t, f.childSeen(), "the upgrade reached the remote node")
				})
				t.Run("administrator websocket", func(t *testing.T) {
					conn, _, err := dial(f.jwt)
					require.NoError(t, err)
					defer conn.Close()
					var seen childRequest
					require.NoError(t, conn.ReadJSON(&seen))
					require.Equal(t, target, seen.Path)
				})
			})
		}
	}

	// The token in the query of an upgrade is read the same way.
	t.Run("token and node in the query with a header node", func(t *testing.T) {
		f.resetChild()
		query := url.Values{"token": {base64.RawURLEncoding.EncodeToString([]byte(f.writeToken))}, "x_node_id": {"0"}}
		conn, res, err := websocket.DefaultDialer.Dial(
			"ws"+strings.TrimPrefix(f.server.URL, "http")+target+"?"+query.Encode(),
			http.Header{"Origin": {f.server.URL}, "X-Node-ID": {strconv.FormatUint(f.pairedNodeID, 10)}})
		if conn != nil {
			conn.Close()
		}
		require.ErrorIs(t, err, websocket.ErrBadHandshake)
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		requirePluginServiceTokenRefused(t, res.StatusCode, body)
		require.Empty(t, f.childSeen())
	})
}

// The other routes keep relaying a service token, without its credentials.
func TestProxyRelaysOtherRoutesForServiceTokens(t *testing.T) {
	f := setupProxyCredentialFixture(t, (*recordingChild).handler)
	for name, nodeID := range map[string]uint64{"legacy node": f.legacyNodeID, "paired node": f.pairedNodeID} {
		t.Run(name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/sites/example.com.conf", nil).WithContext(t.Context())
			req.Header.Set("Authorization", "Bearer "+f.writeToken)
			req.Header.Set("X-Node-ID", strconv.FormatUint(nodeID, 10))
			res := httptest.NewRecorder()
			f.controller.ServeHTTP(res, req)
			require.Equal(t, http.StatusOK, res.Code, res.Body.String())
			seen := f.child.last(t)
			require.Equal(t, "/api/sites/example.com.conf", seen.Path)
			requireNoCallerCredentials(t, seen, false)

			f.dial(t, "/api/analytic", url.Values{
				"token":     {base64.RawURLEncoding.EncodeToString([]byte(f.writeToken))},
				"x_node_id": {strconv.FormatUint(nodeID, 10)},
			}, nil)
			seen = f.child.last(t)
			require.Equal(t, "/api/analytic", seen.Path)
			requireNoCallerCredentials(t, seen, true)
		})
	}
}

// A service token is relayed only when the path names one route, however often
// a proxy in front of the node decodes it. Other escapes stay as they are.
func TestProxyRelaysServiceTokensToOneRoute(t *testing.T) {
	f := setupCanonicalPathFixture(t)
	for _, tc := range []struct{ method, target string }{
		{http.MethodGet, "/api/plugins/demo%252fhttp%252fprivate/logs"},
		{http.MethodGet, "/api/plugins/demo%252Fhttp%252Fprivate%253fq=1%2523/settings"},
		{http.MethodGet, "/api/plugins/demo%25252fhttp%25252fprivate/usage"},
		{http.MethodDelete, "/api/plugins/demo%252fhttp%252fitems%252f5"},
		{http.MethodPost, "/api/plugins/demo%252fhttp%252fitems/disable"},
		{http.MethodGet, "/api/plugins/%252e%252e%252fsites/logs"},
		{http.MethodGet, "/api/plugins/a%255cb/logs"},
		{http.MethodGet, "/api/plugins/a%" + strings.Repeat("25", 10) + "/logs"},
		{http.MethodGet, "/api/sites/a%" + strings.Repeat("25", 10)},
		{http.MethodGet, "/api/sites/%252e%252e%252fplugins%252fdemo%252fhttp%252fx"},
	} {
		t.Run(tc.method+" "+tc.target, func(t *testing.T) {
			f.resetChild()
			requireProxyPathRefused(t, f.send(t, tc.method, tc.target, f.writeToken, "", f.legacyNodeID, "{}"))
			require.Empty(t, f.childSeen())
		})
	}
	for _, name := range []string{"100%25", "100%2525", "a%20b", "caf%C3%A9", "a%3Fb", "a..b", "a%252Fb"} {
		t.Run("site "+name, func(t *testing.T) {
			f.resetChild()
			res := f.send(t, http.MethodGet, "/api/sites/"+name, f.writeToken, "", f.pairedNodeID, "")
			require.NotContains(t, res.Body.String(), proxyPathNotCanonicalCode)
			require.Len(t, f.childSeen(), 1)
		})
	}
}
