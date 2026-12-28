package middleware_test

import (
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/middleware"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/router"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"
)

// decodingFrontProxy stands in for a reverse proxy in front of a child node
// that hands on the path it decoded, as nginx does with
// `proxy_pass http://127.0.0.1:9000$uri;`.
func decodingFrontProxy(t *testing.T, upstream string) string {
	t.Helper()
	target, err := url.Parse(upstream)
	require.NoError(t, err)
	forward := &httputil.ReverseProxy{Rewrite: func(r *httputil.ProxyRequest) {
		path, query, _ := strings.Cut(r.In.URL.Path, "?")
		r.Out.URL = &url.URL{Scheme: target.Scheme, Host: target.Host, Opaque: "//" + target.Host + path, RawQuery: query}
	}}
	front := httptest.NewServer(forward)
	t.Cleanup(front.Close)
	return front.URL
}

// setupDecodingPathFixture replaces the child by one that only records the
// paths it receives. The legacy node reaches it through decodingFrontProxy.
func setupDecodingPathFixture(t *testing.T) *canonicalPathFixture {
	t.Helper()
	f := setupCanonicalPathFixture(t)
	child := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.seen = append(f.seen, r.URL.Path)
		f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(child.Close)
	for nodeID, target := range map[uint64]string{f.legacyNodeID: decodingFrontProxy(t, child.URL), f.pairedNodeID: child.URL} {
		require.NoError(t, f.db.Model(&model.Node{}).Where("id = ?", nodeID).Update("url", target).Error)
	}
	useProductionRoutes(t)
	return f
}

// useProductionRoutes hands the node proxy the routes InitRouter registers
// behind it. Only their paths are used.
func useProductionRoutes(t *testing.T) {
	t.Helper()
	engine := gin.New()
	group := engine.Group("/api")
	for _, routers := range [][]func(*gin.RouterGroup){router.ProxiedRouters, router.ProxiedWebSocketRouters} {
		for _, register := range routers {
			register(group)
		}
	}
	middleware.UseRegisteredRoutes(engine.Routes())
	t.Cleanup(middleware.ResetRegisteredRoutes)
}

// The settings sections a service token may not change on a node are
// recognized however often their name is escaped.
func TestProxyReadsTheSettingsSectionFullyDecoded(t *testing.T) {
	f := setupDecodingPathFixture(t)
	for _, tc := range []struct{ target, body string }{
		{"/api/settings/plugin", `{"developer_mode":true}`},
		{"/api/settings/%70lugin", `{"developer_mode":true}`},
		{"/api/settings/%2570lugin", `{"developer_mode":true}`},
		{"/api/settings/%252550LUGIN", `{"developer_mode":true}`},
		{"/api/settings/%2568ttp", `{"github_proxy":"https://mirror.example"}`},
	} {
		t.Run(tc.target, func(t *testing.T) {
			f.resetChild()
			res := f.send(t, http.MethodPost, tc.target, f.writeToken, "", f.legacyNodeID, tc.body)
			require.Equal(t, http.StatusForbidden, res.Code, res.Body.String())
			require.Contains(t, res.Body.String(), "cannot change the plugin settings")
			require.Empty(t, f.childSeen())
		})
	}
	for _, target := range []string{
		"/api/settings/plugin%3fa=b",
		"/api/settings/plugin%3F",
		"/api/settings/%2570lugin%23a",
		"/api/settings/http%3Fa",
		"/api/settings/plugin%253fa=b",
		"/api/settings/plugin%252f",
		"/api/settings/nginx%252fcontrol",
		"/api/settings/nginx%25252fcontrol",
	} {
		t.Run(target, func(t *testing.T) {
			f.resetChild()
			requireProxyPathRefused(t, f.send(t, http.MethodPost, target, f.writeToken, "", f.legacyNodeID, `{"a":"b"}`))
			require.Empty(t, f.childSeen())
		})
	}
	for _, tc := range []struct{ target, body string }{
		{"/api/settings/openai", `{"model":"example"}`},
		{"/api/settings/%6fpenai", `{"model":"example"}`},
		{"/api/settings/http", `{"http_proxy":"http://proxy.example:3128"}`},
		{"/api/settings/%2568ttp", `{"http_proxy":"http://proxy.example:3128"}`},
	} {
		t.Run("relayed "+tc.target, func(t *testing.T) {
			f.resetChild()
			res := f.send(t, http.MethodPost, tc.target, f.writeToken, "", f.pairedNodeID, tc.body)
			require.Equal(t, http.StatusOK, res.Code, res.Body.String())
			require.Len(t, f.childSeen(), 1)
		})
	}
}

// A route with an ID is relayed for a service token only when the ID holds no
// separator, escaped or not. Names on the same routes may hold one.
func TestProxyRelaysServiceTokensWithAPlainID(t *testing.T) {
	f := setupDecodingPathFixture(t)
	for _, tc := range []struct{ method, target, token string }{
		{http.MethodGet, "/api/certs/1%252frevoke", f.readToken},
		{http.MethodGet, "/api/certs/1%252Frevoke", f.readToken},
		{http.MethodGet, "/api/certs/1%25252frevoke", f.readToken},
		{http.MethodGet, "/api/certs/1%255crevoke", f.readToken},
		{http.MethodGet, "/api/acme_users/1%252feab", f.writeToken},
		{http.MethodGet, "/api/certs/1%3Fa=b", f.writeToken},
		{http.MethodPost, "/api/certs/1%3F/auto_renewal", f.writeToken},
		{http.MethodPost, "/api/certs/1%23/auto_renewal", f.writeToken},
		{http.MethodPost, "/api/plugins/demo%3F/disable", f.writeToken},
		{http.MethodGet, "/api/certs/1%253fa=b", f.writeToken},
		{http.MethodGet, "/api/certs/1%2523", f.writeToken},
		{http.MethodPost, "/api/certs/1%252fauto_renewal", f.writeToken},
		{http.MethodDelete, "/api/dns/domains/1%252frecords%252f2", f.writeToken},
		{http.MethodDelete, "/api/dns/domains/1%252fddns/records/2", f.writeToken},
	} {
		t.Run(tc.method+" "+tc.target, func(t *testing.T) {
			f.resetChild()
			requireProxyPathRefused(t, f.send(t, tc.method, tc.target, tc.token, "", f.legacyNodeID, "{}"))
			require.Empty(t, f.childSeen())
		})
	}
	for _, tc := range []struct{ method, target, token string }{
		{http.MethodGet, "/api/certs/1", f.readToken},
		{http.MethodGet, "/api/certs/%31", f.readToken},
		{http.MethodGet, "/api/certs/1?q=a%252fb", f.readToken},
		{http.MethodGet, "/api/certs/1/deploy_targets", f.readToken},
		{http.MethodGet, "/api/cluster/sync_tasks/0f8fad5b-d9cb-469f-a165-70867728950e", f.readToken},
		{http.MethodDelete, "/api/dns/domains/1/records/a%252Fb", f.writeToken},
		{http.MethodPut, "/api/basic_auth_files/1/users/a%252Fb", f.writeToken},
		{http.MethodGet, "/api/sites/a%252Fb", f.writeToken},
		{http.MethodGet, "/api/sites/a%3Fb", f.writeToken},
		{http.MethodPost, "/api/plugins/com.example.demo/disable", f.writeToken},
	} {
		t.Run("relayed "+tc.method+" "+tc.target, func(t *testing.T) {
			f.resetChild()
			res := f.send(t, tc.method, tc.target, tc.token, "", f.pairedNodeID, "{}")
			require.Equal(t, http.StatusOK, res.Code, res.Body.String())
			require.Len(t, f.childSeen(), 1)
		})
	}
}

// The path rules for service tokens do not apply to signed in administrators.
func TestProxyRelaysEscapedPathsForAdministrators(t *testing.T) {
	f := setupDecodingPathFixture(t)
	for _, tc := range []struct{ method, target, seen string }{
		{http.MethodPost, "/api/settings/%2570lugin", "/api/settings/%70lugin"},
		{http.MethodPost, "/api/settings/plugin", "/api/settings/plugin"},
		{http.MethodGet, "/api/certs/1%252frevoke", "/api/certs/1%2frevoke"},
		{http.MethodGet, "/api/certs/1", "/api/certs/1"},
	} {
		t.Run(tc.method+" "+tc.target, func(t *testing.T) {
			f.resetChild()
			res := f.send(t, tc.method, tc.target, f.jwt, f.secureSession, f.pairedNodeID, `{"developer_mode":true}`)
			require.Equal(t, http.StatusOK, res.Code, res.Body.String())
			require.Equal(t, []string{tc.seen}, f.childSeen())
		})
	}
}

// A read-only token is not relayed with a name that another server may read as
// another route. Every other name is relayed, however unusual.
func TestProxyRelaysReadOnlyTokensWithNamesOfTheirRoute(t *testing.T) {
	f := setupDecodingPathFixture(t)
	for _, target := range []string{
		"/api/sites/a%252fhttps",
		"/api/sites/a%252Fhttps",
		"/api/sites/a%25252fhttps",
		"/api/sites/a%255chttps",
		"/api/sites/a%252f%252fhttps",
		"/api/sites/a%252f%2568ttps",
		"/api/sites/a%252fhttps%252f",
		"/api/sites/a%252fhttps%3Fb",
		"/api/sites/a%252fhttps%2523b",
		"/api/sites/a%252flogs",
		"/api/sites/a%253fb%252fhttps",
		"/api/sites/a%2523b%252fhttps",
		"/api/sites/a%255cb%252fhttps",
		"/api/sites/%252fhttps",
		"/api/sites/a%253fb%252fhttps%3fc",
		"/api/sites/a%253fb%252fhttps%2523c",
		// A line break may end the request line on the way.
		"/api/sites/a%0a",
		"/api/sites/a%252fhttps%2520HTTP%252f1.1%250d%250aX-A:%2520b",
		"/api/sites/a%25" + strings.Repeat("a", 8<<10),
		// Cut at the question mark, this is the site itself.
		"/api/sites/a%3Fb/logs",
		"/api/external_notifies/%2563hannels",
	} {
		t.Run(target, func(t *testing.T) {
			f.resetChild()
			requireProxyPathRefused(t, f.send(t, http.MethodGet, target, f.readToken, "", f.legacyNodeID, ""))
			require.Empty(t, f.childSeen())
		})
	}
	for _, target := range []string{
		"/api/sites/example.com",
		"/api/sites/example.com/logs",
		"/api/sites/https",
		"/api/sites/a%20b",
		"/api/sites/a%2520b/logs",
		"/api/sites/100%25",
		"/api/sites/a%2520b",
		"/api/sites/a%252Fb",
		"/api/sites/a%252fhttps-old",
		"/api/sites/a%3Fb",
		"/api/sites/a%23b",
		"/api/sites/%E4%B8%AD%E6%96%87",
		"/api/streams/a%252fhttps",
		"/api/snippets/a%252fb.conf",
		"/api/upstream/socket/127.0.0.1:80",
		"/api/upstream/socket/unix:%252frun%252fapp",
	} {
		t.Run("relayed "+target, func(t *testing.T) {
			f.resetChild()
			res := f.send(t, http.MethodGet, target, f.readToken, "", f.pairedNodeID, "")
			require.NotContains(t, res.Body.String(), proxyPathNotCanonicalCode)
			require.Len(t, f.childSeen(), 1)
		})
	}
	// A token that may write, and an administrator, are relayed as before.
	for name, caller := range map[string]struct{ token, session string }{
		"write token": {f.writeToken, ""}, "administrator": {f.jwt, f.secureSession},
	} {
		for _, target := range []string{"/api/sites/a%252fhttps", "/api/sites/a%3Fb/logs"} {
			t.Run(name+" "+target, func(t *testing.T) {
				f.resetChild()
				res := f.send(t, http.MethodGet, target, caller.token, caller.session, f.pairedNodeID, "")
				require.Equal(t, http.StatusOK, res.Code, res.Body.String())
				require.Len(t, f.childSeen(), 1)
			})
		}
	}
}

// A WebSocket handshake on the route of a site is a request like any other.
func TestProxyRelaysNoHandshakeToAnotherRoute(t *testing.T) {
	f := setupDecodingPathFixture(t)
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	child := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.seen = append(f.seen, r.URL.Path)
		f.mu.Unlock()
		if conn, err := upgrader.Upgrade(w, r, nil); err == nil {
			_ = conn.Close()
		}
	}))
	t.Cleanup(child.Close)
	require.NoError(t, f.db.Model(&model.Node{}).Where("id = ?", f.legacyNodeID).Update("url", decodingFrontProxy(t, child.URL)).Error)

	header := http.Header{"Authorization": {"Bearer " + f.readToken}, "X-Node-Id": {strconv.FormatUint(f.legacyNodeID, 10)}}
	conn, res, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(f.server.URL, "http")+"/api/sites/a%252fhttps", header)
	if conn != nil {
		_ = conn.Close()
	}
	require.Error(t, err)
	require.Equal(t, http.StatusBadRequest, res.StatusCode)
	require.Empty(t, f.childSeen())
}

// Without the routes the proxy cannot tell, so it relays no such name.
func TestProxyWithoutRoutesRelaysPlainNamesOnly(t *testing.T) {
	f := setupDecodingPathFixture(t)
	middleware.ResetRegisteredRoutes()
	requireProxyPathRefused(t, f.send(t, http.MethodGet, "/api/sites/a%252fb", f.readToken, "", f.pairedNodeID, ""))
	require.Empty(t, f.childSeen())
	f.send(t, http.MethodGet, "/api/sites/example.com", f.readToken, "", f.pairedNodeID, "")
	require.Len(t, f.childSeen(), 1)
}
