package middleware_test

import (
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"testing"

	"github.com/0xJacky/Nginx-UI/model"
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
	return f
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
