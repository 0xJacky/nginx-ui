package nodeauth

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/require"
)

func newLegacyTestNode(t *testing.T, nodeURL string) *model.Node {
	t.Helper()
	database, _, _ := setupSignatureTest(t)
	require.NoError(t, database.AutoMigrate(&model.Node{}, &model.NodeCredential{}))
	node := &model.Node{URL: nodeURL, AuthMethod: model.NodeAuthMethodLegacy, Enabled: true}
	require.NoError(t, database.Create(node).Error)
	secret, err := EncryptPrivateCredential(LegacyCredentialPurpose(node.ID), []byte("node-secret"))
	require.NoError(t, err)
	require.NoError(t, database.Model(node).Update("encrypted_legacy_secret", secret).Error)
	return node
}

// The name of a site or stream does not lead a request to a node out of the
// route it was built for, also behind proxies that decode the path.
func TestNodeRequestsKeepTheirPath(t *testing.T) {
	var mu sync.Mutex
	var seen []string
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		seen = append(seen, r.URL.Path)
	}))
	t.Cleanup(server.Close)

	node := newLegacyTestNode(t, server.URL)
	resty := NewRestyClient(node).SetBaseURL(node.URL)
	plain, err := NewHTTPClient(node, 0)
	require.NoError(t, err)
	send := func(name string) []error {
		_, restyErr := resty.R().SetBody(map[string]any{"content": ""}).Post("/api/streams/" + name)
		response, plainErr := plain.Post(node.URL+"/api/streams/"+name, "application/json", strings.NewReader("{}"))
		if plainErr == nil {
			_ = response.Body.Close()
		}
		return []error{restyErr, plainErr}
	}

	for _, name := range []string{
		"../sites/x", "./x", "x/..", "..", "%2e%2e/sites/x", "%2E%2e%2fsites%2Fx", "..%2fsites%2fx?%zz",
		"%2e%2e%2fsites%2fx?%zz", "x%2f%2e%2e%2f..%2fsites", `..\sites\x`, "..%5csites", "%252e%252e%252fsites%252fx",
		"%252e%252e%252fsites%252fx%3f%25zz?%zz", "a%25zz%252f%252e%252e%252fsites", "a%2f..%3fx",
		"%" + strings.Repeat("25", 6),
	} {
		t.Run("refused "+name, func(t *testing.T) {
			for _, err := range send(name) {
				require.ErrorIs(t, err, errNodePathDotSegment)
			}
			require.Empty(t, seen)
		})
	}
	for _, name := range []string{
		"example.com.conf", "a..b", "..conf", "conf..", ".hidden", "...", "my site", "网站.conf", "a+b;c,d", "100%25", url.PathEscape("50% off?"), "a%2Fb", "%" + strings.Repeat("25", 5),
	} {
		t.Run("sent "+name, func(t *testing.T) {
			seen = nil
			for _, err := range send(name) {
				require.NoError(t, err)
			}
			want, err := url.PathUnescape(name)
			require.NoError(t, err)
			require.Equal(t, []string{"/api/streams/" + want, "/api/streams/" + want}, seen)
			seen = nil
		})
	}
}

// A node may move a request to https on the same host. Any other redirect is
// refused before the target is contacted with the credential of the node.
func TestNodeRequestsFollowOnlyTheRedirectToHTTPS(t *testing.T) {
	var reached atomic.Int32
	count := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Node-Secret") == "node-secret" {
			reached.Add(1)
		}
	})
	secure, other := httptest.NewTLSServer(count), httptest.NewServer(count)
	t.Cleanup(secure.Close)
	t.Cleanup(other.Close)
	var location string
	status := http.StatusTemporaryRedirect
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/other" {
			count(w, r)
			return
		}
		w.Header().Set("Location", location)
		w.WriteHeader(status)
	}))
	t.Cleanup(server.Close)

	node := newLegacyTestNode(t, server.URL)
	oldInsecure := settings.HTTPSettings.InsecureSkipVerify
	settings.HTTPSettings.InsecureSkipVerify = true
	t.Cleanup(func() { settings.HTTPSettings.InsecureSkipVerify = oldInsecure })
	plain, err := NewHTTPClient(node, 0)
	require.NoError(t, err)

	// The body differs per case, since repeating one request looks like a
	// replication cycle.
	const path = "/api/streams/example.conf"
	for _, tc := range []struct {
		name, location string
		followed       bool
	}{
		{"https on the same host", secure.URL + path + "?a=b", true},
		{"https with another path", secure.URL + "/api/other?a=b", false},
		{"https with another query", secure.URL + path, false},
		{"https on another host", strings.Replace(secure.URL, "127.0.0.1", "localhost", 1) + path + "?a=b", false},
		{"another path on the node", "/api/other", false},
		{"another port", other.URL + path + "?a=b", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			location = tc.location
			reached.Store(0)
			_, restyErr := NewRestyClient(node).SetBaseURL(node.URL).R().SetBody(map[string]any{"content": tc.name}).Post(path + "?a=b")
			response, plainErr := plain.Post(node.URL+path+"?a=b", "application/json", strings.NewReader(tc.name))
			if plainErr == nil {
				_ = response.Body.Close()
			}
			if tc.followed {
				require.NoError(t, restyErr)
				require.NoError(t, plainErr)
				require.EqualValues(t, 2, reached.Load())
				return
			}
			require.ErrorIs(t, restyErr, errNodeRedirect)
			require.ErrorIs(t, plainErr, errNodeRedirect)
			require.Zero(t, reached.Load())
		})
	}

	t.Run("a read or a write moved by 301", func(t *testing.T) {
		location, status = secure.URL+path, http.StatusMovedPermanently
		reached.Store(0)
		response, err := plain.Get(node.URL + path)
		require.NoError(t, err)
		_ = response.Body.Close()
		require.EqualValues(t, 1, reached.Load())

		_, err = plain.Post(node.URL+path, "application/json", strings.NewReader("moved"))
		require.ErrorIs(t, err, errNodeRedirect)
		require.EqualValues(t, 1, reached.Load())
	})
}
