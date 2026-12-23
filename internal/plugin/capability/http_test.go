package capability

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/middleware"
	"github.com/0xJacky/Nginx-UI/internal/plugin"
	"github.com/0xJacky/Nginx-UI/internal/plugin/jsonrpc"
	"github.com/0xJacky/Nginx-UI/internal/plugin/protocol"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func init() {
	gin.SetMode(gin.TestMode)
}

// fakeHTTPHost is a HTTPHost whose answers the test controls. It is a
// separate type from dns01_test.go's fakeHost, which serves a different
// interface.
type fakeHTTPHost struct {
	info     *plugin.Info
	infoErr  error
	manifest *protocol.Manifest
	dataDir  string

	caller     jsonrpc.Caller
	acquireErr error
	initResult protocol.InitializeResult
	hasInit    bool
	// secret is what HTTPSecret answers, "test-secret" when empty. noSecret
	// makes it answer that the plugin has none.
	secret   string
	noSecret bool

	mu       sync.Mutex
	acquired []string
	released int
}

func (h *fakeHTTPHost) Get(string) (*plugin.Info, error) { return h.info, h.infoErr }

func (h *fakeHTTPHost) Manifest(string) (*protocol.Manifest, bool) {
	return h.manifest, h.manifest != nil
}

func (h *fakeHTTPHost) Acquire(_ context.Context, id string) (jsonrpc.Caller, func(), error) {
	h.mu.Lock()
	h.acquired = append(h.acquired, id)
	h.mu.Unlock()
	release := func() {
		h.mu.Lock()
		h.released++
		h.mu.Unlock()
	}
	if h.acquireErr != nil {
		return nil, release, h.acquireErr
	}
	return h.caller, release, nil
}

func (h *fakeHTTPHost) DataDir(string) string { return h.dataDir }

func (h *fakeHTTPHost) InitializeResult(string) (protocol.InitializeResult, bool) {
	return h.initResult, h.hasInit
}

func (h *fakeHTTPHost) HTTPSecret(string) (string, bool) {
	if h.noSecret {
		return "", false
	}
	if h.secret == "" {
		return "test-secret", true
	}
	return h.secret, true
}

func (h *fakeHTTPHost) acquireCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.acquired)
}

func (h *fakeHTTPHost) releaseCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.released
}

// assertReleasedOnce waits for the handler to release the plugin. The release
// runs when the handler returns, which can be after the client read the reply.
func assertReleasedOnce(t *testing.T, host *fakeHTTPHost) {
	t.Helper()
	assert.Eventually(t, func() bool { return host.releaseCount() == 1 }, 2*time.Second, 5*time.Millisecond,
		"releases = %d, want 1", host.releaseCount())
}

// httpManifest builds a minimal manifest declaring the http capability.
func httpManifest(listen string) *protocol.Manifest {
	return &protocol.Manifest{
		ID:           "official.http",
		Name:         "HTTP Plugin",
		Version:      "1.0.0",
		APIVersion:   protocol.APIVersion,
		Capabilities: []string{protocol.CapabilityHTTP},
		HTTP:         &protocol.ManifestHTTP{Listen: listen},
	}
}

func enabledInfo() *plugin.Info {
	return &plugin.Info{
		ID:           "official.http",
		Enabled:      true,
		Capabilities: []string{protocol.CapabilityHTTP},
	}
}

// newHTTPTestContext builds a gin.Context the way AuthRequired leaves it: the
// authenticated user set under "user" and the route params a real router
// would have parsed from "/plugins/:id/http/*path".
func newHTTPTestContext(method, target string, body io.Reader, id, subPath string) (*gin.Context, *httptest.ResponseRecorder) {
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(method, target, body)
	c.Params = gin.Params{{Key: "id", Value: id}, {Key: "path", Value: subPath}}
	c.Set("user", &model.User{Model: model.Model{ID: 7}, Name: "alice"})
	return c, recorder
}

func TestNewHTTPHandlerRejectsUnknownOrUndeclaredPlugins(t *testing.T) {
	cases := []struct {
		name string
		host *fakeHTTPHost
		id   string
	}{
		{"invalid id", &fakeHTTPHost{}, "not an id"},
		{"unknown plugin", &fakeHTTPHost{infoErr: plugin.ErrPluginNotFound}, "official.http"},
		{"disabled", &fakeHTTPHost{info: &plugin.Info{ID: "official.http", Enabled: false, Capabilities: []string{protocol.CapabilityHTTP}}}, "official.http"},
		{"capability not declared", &fakeHTTPHost{info: &plugin.Info{ID: "official.http", Enabled: true}}, "official.http"},
		{
			"manifest missing http block",
			&fakeHTTPHost{info: enabledInfo(), manifest: &protocol.Manifest{ID: "official.http", Capabilities: []string{protocol.CapabilityHTTP}}},
			"official.http",
		},
		{
			"unknown listen mode",
			&fakeHTTPHost{info: enabledInfo(), manifest: httpManifest("carrier-pigeon")},
			"official.http",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, recorder := newHTTPTestContext(http.MethodGet, "/api/plugins/x/http/echo", nil, tc.id, "/echo")
			NewHTTPHandler(tc.host)(c)
			assert.Equal(t, http.StatusNotFound, recorder.Code)
		})
	}
}

// socketTempDir returns a temporary directory short enough to hold a unix
// socket. macOS limits socket paths to 104 bytes and its per-user TMPDIR plus
// a long test name already exceeds that, so t.TempDir() cannot be used there.
func socketTempDir(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		return t.TempDir()
	}

	dir, err := os.MkdirTemp("/tmp", "nui-")
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	return dir
}

// startUnixHTTPServer runs handler behind a real unix socket in dir, the same
// layout the http capability expects: "<DataDir>/http.sock".
func startUnixHTTPServer(t *testing.T, dir string, handler http.HandlerFunc) {
	t.Helper()
	listener, err := net.Listen("unix", filepath.Join(dir, httpSocketName))
	require.NoError(t, err)

	server := &http.Server{Handler: handler}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() { _ = server.Close() })
}

// newUnixProxyServer wraps NewHTTPHandler in a real HTTP server. The unix
// mode goes through httputil.ReverseProxy, which probes the ResponseWriter
// for http.CloseNotifier; httptest.ResponseRecorder does not implement it, so
// the handler must be exercised through a real listener instead of being
// called with a bare recorder.
func newUnixProxyServer(t *testing.T, host HTTPHost) *httptest.Server {
	t.Helper()
	router := gin.New()
	router.Any("/plugins/:id/http/*path", func(c *gin.Context) {
		c.Set("user", &model.User{Model: model.Model{ID: 7}, Name: "alice"})
		NewHTTPHandler(host)(c)
	})
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	return server
}

func TestNewHTTPHandlerProxiesToTheUnixSocket(t *testing.T) {
	dir := socketTempDir(t)

	var (
		mu           sync.Mutex
		sawMethod    string
		sawPath      string
		sawQuery     string
		sawUser      string
		sawUserID    string
		sawAuth      string
		sawCookie    string
		sawHasCookie bool
		sawSecrets   []string
		sawHeaders   http.Header
	)
	startUnixHTTPServer(t, dir, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)

		mu.Lock()
		sawMethod = r.Method
		sawPath = r.URL.Path
		sawQuery = r.URL.RawQuery
		sawUser = r.Header.Get(headerPluginUser)
		sawUserID = r.Header.Get(headerPluginUserID)
		sawAuth = r.Header.Get("Authorization")
		_, sawHasCookie = r.Header["Cookie"]
		sawCookie = r.Header.Get("Cookie")
		sawSecrets = r.Header.Values(headerPluginSecret)
		sawHeaders = r.Header.Clone()
		mu.Unlock()

		w.Header().Set("X-Plugin-Reply", "yes")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write(append([]byte("echo:"), body...))
	})

	host := &fakeHTTPHost{info: enabledInfo(), manifest: httpManifest("unix"), dataDir: dir}
	server := newUnixProxyServer(t, host)

	req, err := http.NewRequest(http.MethodPost, server.URL+"/plugins/official.http/http/hello?x=1", strings.NewReader("payload"))
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer secret")
	req.Header.Set("Cookie", "session=abc")
	req.Header.Set("Proxy-Authorization", "Basic secret")
	req.Header.Set("X-Secure-Session-ID", "secure-session")
	// A client that guesses the header must not get its value through.
	req.Header.Add(headerPluginSecret, "forged")
	req.Header.Add("nginx-ui-plugin-secret", "forged-too")
	req.Header.Add(headerPluginUser, "mallory")
	req.Header.Set("X-Nginx-UI-User", "mallory")
	// Credentials of another node authenticate against nginx-ui itself.
	req.Header.Set("X-Node-Secret", "node-secret")
	req.Header.Set("X-Node-ID", "2")
	req.Header.Set("Signature-Input", "sig=()")
	req.Header.Set("Signature", "sig=:AA==:")
	req.Header.Set("X-Nginx-UI-Credential-ID", "credential")
	req.Header.Set("Accept", "application/json")

	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	respBody, err := io.ReadAll(resp.Body)
	require.NoError(t, err)

	require.Equal(t, http.StatusCreated, resp.StatusCode)
	assert.Equal(t, "yes", resp.Header.Get("X-Plugin-Reply"))
	assert.Equal(t, "echo:payload", string(respBody))

	mu.Lock()
	defer mu.Unlock()
	assert.Equal(t, http.MethodPost, sawMethod)
	assert.Equal(t, "/hello", sawPath)
	assert.Equal(t, "x=1", sawQuery)
	assert.Equal(t, "alice", sawUser)
	assert.Equal(t, "7", sawUserID)
	assert.Empty(t, sawAuth, "Authorization must not reach the plugin")
	assert.False(t, sawHasCookie, "Cookie must not reach the plugin")
	assert.Empty(t, sawCookie)
	assert.Equal(t, []string{"test-secret"}, sawSecrets, "only the secret of the host reaches the plugin")
	assert.Equal(t, []string{"alice"}, sawHeaders.Values(headerPluginUser))
	for _, name := range []string{"X-Nginx-UI-User", "X-Node-Secret", "X-Node-ID", "Signature-Input", "Signature", "X-Nginx-UI-Credential-ID", "Proxy-Authorization", "X-Secure-Session-ID"} {
		assert.Empty(t, sawHeaders.Values(name), "%s must not reach the plugin", name)
	}
	assert.Equal(t, "application/json", sawHeaders.Get("Accept"), "other headers pass through")

	assert.Equal(t, 1, host.acquireCount())
	assertReleasedOnce(t, host)
}

// A client may name any header in Connection, and a proxy drops the headers
// named there. The headers the host sets must be written after that, or the
// client decides whether the plugin sees who is calling.
func TestNewHTTPHandlerUnixProxyKeepsHostHeadersNamedInConnection(t *testing.T) {
	dir := socketTempDir(t)

	var (
		mu         sync.Mutex
		sawHeaders http.Header
	)
	startUnixHTTPServer(t, dir, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		sawHeaders = r.Header.Clone()
		mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})

	host := &fakeHTTPHost{info: enabledInfo(), manifest: httpManifest("unix"), dataDir: dir}
	server := newUnixProxyServer(t, host)

	req, err := http.NewRequest(http.MethodGet, server.URL+"/plugins/official.http/http/hello", nil)
	require.NoError(t, err)
	req.Header.Set("Connection", strings.Join([]string{headerPluginUser, headerPluginUserID, headerPluginSecret, "X-Client-Hop"}, ", "))
	req.Header.Set("X-Client-Hop", "dropped")

	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusNoContent, resp.StatusCode)

	mu.Lock()
	defer mu.Unlock()
	assert.Equal(t, []string{"alice"}, sawHeaders.Values(headerPluginUser))
	assert.Equal(t, []string{"7"}, sawHeaders.Values(headerPluginUserID))
	assert.Equal(t, []string{"test-secret"}, sawHeaders.Values(headerPluginSecret))
	assert.Empty(t, sawHeaders.Values("X-Client-Hop"), "a hop-by-hop header of the client is still dropped")
}

// The plugin keeps the forwarding headers of the reverse proxy in front of
// the host, with the client address appended to X-Forwarded-For.
func TestNewHTTPHandlerUnixProxyKeepsForwardedHeaders(t *testing.T) {
	dir := socketTempDir(t)

	var (
		mu         sync.Mutex
		sawHeaders http.Header
	)
	startUnixHTTPServer(t, dir, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		sawHeaders = r.Header.Clone()
		mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})

	host := &fakeHTTPHost{info: enabledInfo(), manifest: httpManifest("unix"), dataDir: dir}
	server := newUnixProxyServer(t, host)

	req, err := http.NewRequest(http.MethodGet, server.URL+"/plugins/official.http/http/hello", nil)
	require.NoError(t, err)
	req.Header.Set("X-Forwarded-For", "203.0.113.7")
	req.Header.Set("X-Forwarded-Proto", "https")
	req.Header.Set("X-Forwarded-Host", "ui.example.com")

	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusNoContent, resp.StatusCode)

	mu.Lock()
	defer mu.Unlock()
	assert.Equal(t, "203.0.113.7, 127.0.0.1", sawHeaders.Get("X-Forwarded-For"))
	assert.Equal(t, "https", sawHeaders.Get("X-Forwarded-Proto"))
	assert.Equal(t, "ui.example.com", sawHeaders.Get("X-Forwarded-Host"))
}

func TestNewHTTPHandlerUnixProxyReturns503WhenTheSocketIsMissing(t *testing.T) {
	dir := t.TempDir() // no listener bound here

	host := &fakeHTTPHost{info: enabledInfo(), manifest: httpManifest("unix"), dataDir: dir}
	server := newUnixProxyServer(t, host)

	resp, err := http.Get(server.URL + "/plugins/official.http/http/x")
	require.NoError(t, err)
	defer resp.Body.Close()
	respBody, err := io.ReadAll(resp.Body)
	require.NoError(t, err)

	assert.Equal(t, http.StatusServiceUnavailable, resp.StatusCode)
	assert.Contains(t, string(respBody), "55004")
	assertReleasedOnce(t, host)
}

func TestNewHTTPHandlerUnixProxyReturns503WithoutASecret(t *testing.T) {
	dir := socketTempDir(t)
	called := make(chan struct{}, 1)
	startUnixHTTPServer(t, dir, func(http.ResponseWriter, *http.Request) { called <- struct{}{} })

	host := &fakeHTTPHost{info: enabledInfo(), manifest: httpManifest("unix"), dataDir: dir, noSecret: true}
	server := newUnixProxyServer(t, host)

	resp, err := http.Get(server.URL + "/plugins/official.http/http/x")
	require.NoError(t, err)
	defer resp.Body.Close()

	assert.Equal(t, http.StatusServiceUnavailable, resp.StatusCode)
	assert.Empty(t, called, "a request without the secret must not be sent to the plugin")
}

func TestNewHTTPHandlerUnixProxyReturns503WhenAcquireFails(t *testing.T) {
	host := &fakeHTTPHost{info: enabledInfo(), manifest: httpManifest("unix"), acquireErr: plugin.ErrPluginNotRunning}
	server := newUnixProxyServer(t, host)

	resp, err := http.Get(server.URL + "/plugins/official.http/http/x")
	require.NoError(t, err)
	defer resp.Body.Close()
	respBody, err := io.ReadAll(resp.Body)
	require.NoError(t, err)

	assert.Equal(t, http.StatusServiceUnavailable, resp.StatusCode)
	assert.Contains(t, string(respBody), "55004")
	assertReleasedOnce(t, host)
	assert.Equal(t, 1, host.acquireCount())
}

func TestNewHTTPHandlerRPCRoundTrip(t *testing.T) {
	caller := newFakeCaller()
	caller.results[protocol.MethodHTTPHandle] = protocol.HTTPHandleResult{
		Status:     http.StatusTeapot,
		Headers:    map[string][]string{"X-Reply": {"brewed"}},
		BodyBase64: base64.StdEncoding.EncodeToString([]byte("kettle")),
	}
	host := &fakeHTTPHost{info: enabledInfo(), manifest: httpManifest("rpc"), caller: caller}

	c, recorder := newHTTPTestContext(http.MethodPost, "/api/plugins/official.http/http/brew?x=1",
		strings.NewReader("water"), "official.http", "/brew")
	c.Request.Header.Set("Authorization", "Bearer secret")
	c.Request.Header.Set(headerPluginSecret, "forged")
	c.Request.Header.Set("X-Node-Secret", "node-secret")
	c.Request.Header.Set("Accept", "text/plain")

	NewHTTPHandler(host)(c)

	require.Equal(t, http.StatusTeapot, recorder.Code)
	assert.Equal(t, "brewed", recorder.Header().Get("X-Reply"))
	assert.Equal(t, "kettle", recorder.Body.String())

	calls := caller.methodCalls(protocol.MethodHTTPHandle)
	require.Len(t, calls, 1)
	var params protocol.HTTPHandleParams
	require.NoError(t, json.Unmarshal(calls[0].Params, &params))
	assert.Equal(t, http.MethodPost, params.Method)
	assert.Equal(t, "/brew", params.Path)
	assert.Equal(t, "x=1", params.Query)
	assert.Equal(t, "7", params.User.ID)
	assert.Equal(t, "alice", params.User.Name)
	decoded, err := base64.StdEncoding.DecodeString(params.BodyBase64)
	require.NoError(t, err)
	assert.Equal(t, "water", string(decoded))
	_, hasAuth := params.Headers["Authorization"]
	assert.False(t, hasAuth, "Authorization must not be forwarded to the plugin")
	_, hasSecret := params.Headers[headerPluginSecret]
	assert.False(t, hasSecret, "a client supplied secret header must not be forwarded")
	_, hasNodeSecret := params.Headers["X-Node-Secret"]
	assert.False(t, hasNodeSecret, "node credentials must not be forwarded")
	assert.Equal(t, []string{"text/plain"}, params.Headers["Accept"])

	assertReleasedOnce(t, host)
}

func TestNewHTTPHandlerRPCRejectsOversizedBody(t *testing.T) {
	caller := newFakeCaller()
	host := &fakeHTTPHost{info: enabledInfo(), manifest: httpManifest("rpc"), caller: caller}

	oversized := bytes.Repeat([]byte("a"), maxRPCBodyBytes+1)
	c, recorder := newHTTPTestContext(http.MethodPost, "/api/plugins/official.http/http/big",
		bytes.NewReader(oversized), "official.http", "/big")

	NewHTTPHandler(host)(c)

	assert.Equal(t, http.StatusRequestEntityTooLarge, recorder.Code)
	assert.Empty(t, caller.methodCalls(protocol.MethodHTTPHandle))
	assert.Zero(t, host.acquireCount())
}

func TestNewHTTPHandlerRPCReturns503OnCallError(t *testing.T) {
	caller := newFakeCaller()
	caller.errs[protocol.MethodHTTPHandle] = &protocol.Error{Code: protocol.CodeInternalError, Message: "boom"}
	host := &fakeHTTPHost{info: enabledInfo(), manifest: httpManifest("rpc"), caller: caller}

	c, recorder := newHTTPTestContext(http.MethodGet, "/api/plugins/official.http/http/x", nil, "official.http", "/x")

	NewHTTPHandler(host)(c)

	assert.Equal(t, http.StatusServiceUnavailable, recorder.Code)
	assert.Contains(t, recorder.Body.String(), "boom")
	assertReleasedOnce(t, host)
}

func TestIsRedirectLocationAllowed(t *testing.T) {
	const (
		requestPath = "/api/plugins/official.http/http/echo"
		prefix      = "/api/plugins/official.http/http/"
	)

	cases := []struct {
		name     string
		status   int
		location string
		want     bool
	}{
		{"relative inside prefix", http.StatusTemporaryRedirect, "next?x=1", true},
		{"relative root of the prefix", http.StatusFound, "./", true},
		{"query-only", http.StatusTemporaryRedirect, "?page=2", true},
		{"absolute path inside prefix", http.StatusFound, "/api/plugins/official.http/http/next", true},
		{"relative outside prefix", http.StatusTemporaryRedirect, "../users", false},
		{"relative dot segments outside prefix", http.StatusFound, "users/../../../../api/users", false},
		{"absolute same-origin REST API", http.StatusTemporaryRedirect, "/api/users", false},
		{"absolute same-origin prefix lookalike", http.StatusFound, "/api/plugins/official.http/http-other", false},
		{"encoded traversal", http.StatusFound, "/api/plugins/official.http/http/%2e%2e/users", false},
		{"encoded dot traversal", http.StatusFound, "%2e/../%2e/../%2e/../users", false},
		{"uppercase encoded dot traversal", http.StatusFound, "%2E/../%2E/../%2E/../users", false},
		{"encoded separator", http.StatusFound, "/api%2fusers", false},
		{"pipe encoded separator traversal", http.StatusFound, "|%2f%2f%2f%2f%2f..%2f..%2f..%2f..%2fusers", false},
		{"uppercase pipe encoded separator traversal", http.StatusFound, "|%2F%2F%2F%2F%2F..%2F%2F%2F%2F%2Fusers", false},
		{"uppercase pipe encoded backslash traversal", http.StatusFound, "|%5C%5C%5C%5C%5C..%5C..%5C..%5C..%5Cusers", false},
		{"uppercase encoded separator traversal", http.StatusFound, "/%2F%2F%2F%2F%2F..%2F..%2F..%2F..%2Fusers", false},
		{"lowercase encoded backslash", http.StatusFound, "/api%5cusers", false},
		{"uppercase encoded backslash", http.StatusFound, "/api%5Cusers", false},
		{"encoded backslash traversal", http.StatusFound, "/api/plugins/official.http/http/%2e%2e%5cusers", false},
		{"query encoded slash is data", http.StatusTemporaryRedirect, "next?to=%2fapi%2fusers", true},
		{"query uppercase encoded slash is data", http.StatusFound, "next?to=%2Fapi", true},
		{"query encoded backslash is data", http.StatusFound, "next?q=%5c", true},
		{"query encoded dot is data", http.StatusFound, "next?q=%2e%2e", true},
		{"fragment encoded slash is data", http.StatusFound, "next#%2fapi", true},
		{"fragment encoded backslash is data", http.StatusFound, "next#%5Capi", true},
		{"fragment encoded dot is data", http.StatusFound, "next#%2E%2E", true},
		{"protocol-relative", http.StatusTemporaryRedirect, "//evil.example/path", false},
		{"absolute URL", http.StatusTemporaryRedirect, "https://ui.example.com/api/plugins/official.http/http/next", false},
		{"backslash", http.StatusFound, `\api\users`, false},
		{"307", http.StatusTemporaryRedirect, "/api/users", false},
		{"308", http.StatusPermanentRedirect, "/api/users", false},
		{"304 with Location is untouched", http.StatusNotModified, "/api/users", true},
		{"304 without Location is untouched", http.StatusNotModified, "", true},
		{"3xx without Location is untouched", http.StatusFound, "", true},
		{"2xx Location is untouched", http.StatusOK, "/api/users", true},
		{"malformed Location", http.StatusFound, "/a%zz", false},
		{"leading space hides the absolute REST API", http.StatusFound, " /api/users", false},
		{"leading spaces hide a protocol-relative URL", http.StatusFound, "  //evil.example/path", false},
		{"leading tab hides the absolute REST API", http.StatusFound, "\t/api/users", false},
		{"leading newline hides the absolute REST API", http.StatusFound, "\n/api/users", false},
		{"whitespace only is no Location", http.StatusFound, " \t\r\n", true},
		{"leading space same-prefix URL normalizes to an allowed path", http.StatusFound, " /api/plugins/official.http/http/next", true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want,
				isRedirectLocationAllowed(tc.status, tc.location, requestPath, prefix))
		})
	}
}

func TestNewHTTPHandlerUnixProxyChecksRedirectLocation(t *testing.T) {
	cases := []struct {
		name         string
		locations    []string
		wantStatus   int
		wantLocation string
		wantBody     string
	}{
		{"relative inside prefix", []string{"next?x=1"}, http.StatusTemporaryRedirect, "next?x=1", "upstream-secret"},
		{"absolute same-origin REST API", []string{"/api/users"}, http.StatusServiceUnavailable, "", "55219"},
		{"protocol-relative", []string{"//evil.example/path"}, http.StatusServiceUnavailable, "", "55219"},
		{"relative outside prefix", []string{"../users"}, http.StatusServiceUnavailable, "", "55219"},
		{"307 absolute URL", []string{"https://ui.example.com/api/users"}, http.StatusServiceUnavailable, "", "55219"},
		{"duplicate values safe then evil", []string{"next?x=1", "/api/users"}, http.StatusServiceUnavailable, "", "55219"},
		{"duplicate values evil then safe", []string{"/api/users", "next?x=1"}, http.StatusServiceUnavailable, "", "55219"},
		{"encoded separator pipe traversal", []string{"|%2f%2f%2f%2f%2f..%2f..%2f..%2f..%2fusers"}, http.StatusServiceUnavailable, "", "55219"},
		{"uppercase encoded separator pipe traversal", []string{"|%2F%2F%2F%2F%2F..%2F%2F%2F%2F%2Fusers"}, http.StatusServiceUnavailable, "", "55219"},
		{"uppercase encoded separator traversal", []string{"/%2F%2F%2F%2F%2F..%2F..%2F..%2F..%2Fusers"}, http.StatusServiceUnavailable, "", "55219"},
		{"encoded dot traversal", []string{"%2e/../%2e/../%2e/../users"}, http.StatusServiceUnavailable, "", "55219"},
		{"uppercase encoded dot traversal", []string{"%2E/../%2E/../%2E/../users"}, http.StatusServiceUnavailable, "", "55219"},
		{"encoded dot in query is data", []string{"next?x=%2e%2e"}, http.StatusTemporaryRedirect, "next?x=%2e%2e", "upstream-secret"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if runtime.GOOS == "windows" {
				// The unix proxy tests need a real unix socket listener, which
				// this environment does not provide; the helper and the rpc
				// path cover the policy here.
				t.Skip("unix sockets are not reliable in this test environment")
			}
			dir := socketTempDir(t)
			startUnixHTTPServer(t, dir, func(w http.ResponseWriter, _ *http.Request) {
				for _, location := range tc.locations {
					w.Header().Add("Location", location)
				}
				w.WriteHeader(http.StatusTemporaryRedirect)
				_, _ = w.Write([]byte("upstream-secret"))
			})

			host := &fakeHTTPHost{info: enabledInfo(), manifest: httpManifest("unix"), dataDir: dir}
			server := newUnixProxyServer(t, host)

			client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			}}
			resp, err := client.Get(server.URL + "/plugins/official.http/http/echo")
			require.NoError(t, err)
			defer resp.Body.Close()
			body, err := io.ReadAll(resp.Body)
			require.NoError(t, err)

			assert.Equal(t, tc.wantStatus, resp.StatusCode)
			if tc.wantLocation == "" {
				assert.Empty(t, resp.Header.Values("Location"))
			} else {
				assert.Equal(t, []string{tc.wantLocation}, resp.Header.Values("Location"))
			}
			// The upstream body must not leak through a refused redirect, and
			// only its own error envelope may reach the client.
			assert.Equal(t, tc.wantBody == "upstream-secret", strings.Contains(string(body), "upstream-secret"))
			assert.Contains(t, string(body), tc.wantBody)
			assertReleasedOnce(t, host)
		})
	}
}

func TestNewHTTPHandlerRPCRefusesRedirectOutsidePrefix(t *testing.T) {
	cases := []struct {
		name         string
		status       int
		headers      map[string][]string
		wantStatus   int
		wantLocation string
		wantBody     string
	}{
		{"relative inside prefix", http.StatusTemporaryRedirect, map[string][]string{"Location": {"next?x=1"}}, http.StatusTemporaryRedirect, "next?x=1", "rpc-secret"},
		{"lowercase location header", http.StatusFound, map[string][]string{"location": {"/api/users"}}, http.StatusServiceUnavailable, "", "55219"},
		{"307", http.StatusTemporaryRedirect, map[string][]string{"Location": {"/api/users"}}, http.StatusServiceUnavailable, "", "55219"},
		{"308", http.StatusPermanentRedirect, map[string][]string{"Location": {"/api/users"}}, http.StatusServiceUnavailable, "", "55219"},
		{"protocol-relative", http.StatusFound, map[string][]string{"Location": {"//evil.example/path"}}, http.StatusServiceUnavailable, "", "55219"},
		{"relative outside prefix", http.StatusFound, map[string][]string{"Location": {"../users"}}, http.StatusServiceUnavailable, "", "55219"},
		{"leading space hides the absolute REST API", http.StatusFound, map[string][]string{"Location": {" /api/users"}}, http.StatusServiceUnavailable, "", "55219"},
		{"leading spaces hide a protocol-relative URL", http.StatusFound, map[string][]string{"Location": {"  //evil.example/path"}}, http.StatusServiceUnavailable, "", "55219"},
		{"leading tab hides the absolute REST API", http.StatusFound, map[string][]string{"Location": {"\t/api/users"}}, http.StatusServiceUnavailable, "", "55219"},
		{"leading newline hides the absolute REST API", http.StatusFound, map[string][]string{"Location": {"\n/api/users"}}, http.StatusServiceUnavailable, "", "55219"},
		{"two Location values safe then evil", http.StatusTemporaryRedirect, map[string][]string{"Location": {"/api/plugins/official.http/http/safe", "/api/users"}}, http.StatusServiceUnavailable, "", "55219"},
		{"two Location values evil then safe", http.StatusTemporaryRedirect, map[string][]string{"Location": {"/api/users", "/api/plugins/official.http/http/safe"}}, http.StatusServiceUnavailable, "", "55219"},
		{"encoded separator pipe traversal", http.StatusFound, map[string][]string{"Location": {"|%2f%2f%2f%2f%2f..%2f..%2f..%2f..%2fusers"}}, http.StatusServiceUnavailable, "", "55219"},
		{"uppercase encoded separator pipe traversal", http.StatusFound, map[string][]string{"Location": {"|%2F%2F%2F%2F%2F..%2F%2F%2F%2F%2Fusers"}}, http.StatusServiceUnavailable, "", "55219"},
		{"uppercase encoded separator traversal", http.StatusFound, map[string][]string{"Location": {"/%2F%2F%2F%2F%2F..%2F%2F%2F%2F%2Fusers"}}, http.StatusServiceUnavailable, "", "55219"},
		{"encoded dot traversal", http.StatusFound, map[string][]string{"Location": {"%2e/../%2e/../%2e/../users"}}, http.StatusServiceUnavailable, "", "55219"},
		{"uppercase encoded dot traversal", http.StatusFound, map[string][]string{"Location": {"%2E/../%2E/../%2E/../users"}}, http.StatusServiceUnavailable, "", "55219"},
		{"encoded dot in query is data", http.StatusTemporaryRedirect, map[string][]string{"Location": {"next?x=%2e%2e"}}, http.StatusTemporaryRedirect, "next?x=%2e%2e", "rpc-secret"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			caller := newFakeCaller()
			caller.results[protocol.MethodHTTPHandle] = protocol.HTTPHandleResult{
				Status:     tc.status,
				Headers:    tc.headers,
				BodyBase64: base64.StdEncoding.EncodeToString([]byte("rpc-secret")),
			}
			host := &fakeHTTPHost{info: enabledInfo(), manifest: httpManifest("rpc"), caller: caller}

			c, recorder := newHTTPTestContext(http.MethodGet, "/api/plugins/official.http/http/echo",
				nil, "official.http", "/echo")

			NewHTTPHandler(host)(c)

			assert.Equal(t, tc.wantStatus, recorder.Code)
			if tc.wantLocation == "" {
				assert.Empty(t, recorder.Header().Values("Location"))
			} else {
				assert.Equal(t, []string{tc.wantLocation}, recorder.Header().Values("Location"))
			}
			assert.Equal(t, tc.wantBody == "rpc-secret", strings.Contains(recorder.Body.String(), "rpc-secret"))
			assert.Contains(t, recorder.Body.String(), tc.wantBody)
			assertReleasedOnce(t, host)
		})
	}
}

// TestNewHTTPHandlerUnixProxyDropsAccelHeaders checks that nginx directives a
// plugin sets never reach the client through the proxy. X-Accel-Redirect would
// make nginx serve another path without changing the browser URL, bypassing
// the bridge, while X-Accel-Buffering only tunes streaming and stays.
func TestNewHTTPHandlerUnixProxyDropsAccelHeaders(t *testing.T) {
	if runtime.GOOS == "windows" {
		// A real unix socket listener is required; the rpc test covers the
		// header stripping this environment cannot exercise.
		t.Skip("unix sockets are not reliable in this test environment")
	}
	dir := socketTempDir(t)
	startUnixHTTPServer(t, dir, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-Accel-Redirect", "/api/users")
		w.Header().Set("X-Accel-Buffering", "no")
		w.Header().Set("X-Plugin-Reply", "yes")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("streamed"))
	})

	host := &fakeHTTPHost{info: enabledInfo(), manifest: httpManifest("unix"), dataDir: dir}
	server := newUnixProxyServer(t, host)

	resp, err := http.Get(server.URL + "/plugins/official.http/http/echo")
	require.NoError(t, err)
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)

	assert.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Empty(t, resp.Header.Values("X-Accel-Redirect"), "a plugin must not send nginx an internal redirect")
	for key := range resp.Header {
		assert.False(t, strings.EqualFold(key, "X-Accel-Redirect"), "key %q must be stripped", key)
	}
	assert.Equal(t, "no", resp.Header.Get("X-Accel-Buffering"), "streaming headers stay")
	assert.Equal(t, "yes", resp.Header.Get("X-Plugin-Reply"), "other headers stay")
	assert.Equal(t, "streamed", string(body))
	assertReleasedOnce(t, host)
}

// TestNewHTTPHandlerRPCStripsAccelRedirect checks the rpc fallback removes an
// X-Accel-Redirect the plugin filled under any casing, before any header
// reaches the client, while keeping X-Accel-Buffering, other headers and the
// body.
func TestNewHTTPHandlerRPCStripsAccelRedirect(t *testing.T) {
	caller := newFakeCaller()
	caller.results[protocol.MethodHTTPHandle] = protocol.HTTPHandleResult{
		Status: http.StatusOK,
		Headers: map[string][]string{
			"x-accel-redirect":  {"/api/users"},
			"X-Accel-Redirect":  {"/api/plugins/official.http/http/other"},
			"X-Accel-Buffering": {"no"},
			"X-Reply":           {"brewed"},
		},
		BodyBase64: base64.StdEncoding.EncodeToString([]byte("kettle")),
	}
	host := &fakeHTTPHost{info: enabledInfo(), manifest: httpManifest("rpc"), caller: caller}

	c, recorder := newHTTPTestContext(http.MethodGet, "/api/plugins/official.http/http/echo",
		nil, "official.http", "/echo")

	NewHTTPHandler(host)(c)

	assert.Equal(t, http.StatusOK, recorder.Code)
	assert.Empty(t, recorder.Header().Values("X-Accel-Redirect"))
	for key := range recorder.Header() {
		assert.False(t, strings.EqualFold(key, "X-Accel-Redirect"), "key %q must be stripped", key)
	}
	assert.Equal(t, "no", recorder.Header().Get("X-Accel-Buffering"), "streaming headers stay")
	assert.Equal(t, "brewed", recorder.Header().Get("X-Reply"), "other headers stay")
	assert.Equal(t, "kettle", recorder.Body.String(), "the body stays")
	assertReleasedOnce(t, host)
}

// TestNewHTTPHandlerRPCRefusesUnsafeLocationAcrossKeyCasings checks that a
// plugin cannot hide an unsafe Location under a casing the check did not read.
// The result headers are a raw map, so both keys reach the handler and Go
// randomizes their iteration order; run the request many times so both orders
// must be refused.
func TestNewHTTPHandlerRPCRefusesUnsafeLocationAcrossKeyCasings(t *testing.T) {
	const iterations = 50
	for i := 0; i < iterations; i++ {
		caller := newFakeCaller()
		caller.results[protocol.MethodHTTPHandle] = protocol.HTTPHandleResult{
			Status: http.StatusFound,
			Headers: map[string][]string{
				"Location": {"/api/plugins/official.http/http/safe"},
				"location": {"/api/users"},
			},
			BodyBase64: base64.StdEncoding.EncodeToString([]byte("rpc-secret")),
		}
		host := &fakeHTTPHost{info: enabledInfo(), manifest: httpManifest("rpc"), caller: caller}

		c, recorder := newHTTPTestContext(http.MethodGet, "/api/plugins/official.http/http/echo",
			nil, "official.http", "/echo")

		NewHTTPHandler(host)(c)

		assert.Equal(t, http.StatusServiceUnavailable, recorder.Code, "iteration %d", i)
		assert.Empty(t, recorder.Header().Values("Location"), "iteration %d", i)
		assert.NotContains(t, recorder.Body.String(), "rpc-secret", "iteration %d", i)
		assert.Contains(t, recorder.Body.String(), "55219", "iteration %d", i)
	}
}

func TestNewHTTPHandlerProxiesWebSocketsWithoutHandshakeCredentials(t *testing.T) {
	dir := socketTempDir(t)

	queries := make(chan string, 1)
	secrets := make(chan []string, 1)
	upgrader := websocket.Upgrader{}
	startUnixHTTPServer(t, dir, func(w http.ResponseWriter, r *http.Request) {
		queries <- r.URL.RawQuery
		secrets <- r.Header.Values(headerPluginSecret)
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		for {
			kind, data, err := conn.ReadMessage()
			if err != nil {
				return
			}
			if err = conn.WriteMessage(kind, append([]byte("echo:"), data...)); err != nil {
				return
			}
		}
	})

	host := &fakeHTTPHost{info: enabledInfo(), manifest: httpManifest("unix"), dataDir: dir}
	server := newUnixProxyServer(t, host)

	target := "ws" + strings.TrimPrefix(server.URL, "http") + "/plugins/official.http/http/events?token=secret&X-Secure-Session-ID=secure-session&x_node_id=3&room=1"
	conn, _, err := websocket.DefaultDialer.Dial(target, http.Header{headerPluginSecret: {"forged"}})
	require.NoError(t, err)
	defer conn.Close()

	require.NoError(t, conn.WriteMessage(websocket.TextMessage, []byte("ping")))
	_, reply, err := conn.ReadMessage()
	require.NoError(t, err)
	assert.Equal(t, "echo:ping", string(reply))

	assert.Equal(t, "room=1", <-queries, "session credentials must not reach the plugin")
	assert.Equal(t, []string{"test-secret"}, <-secrets, "upgrades carry the secret of the host only")
}

func TestNewHTTPHandlerKeepsQueryOfPlainRequests(t *testing.T) {
	dir := socketTempDir(t)

	queries := make(chan string, 1)
	startUnixHTTPServer(t, dir, func(w http.ResponseWriter, r *http.Request) {
		queries <- r.URL.RawQuery
	})

	host := &fakeHTTPHost{info: enabledInfo(), manifest: httpManifest("unix"), dataDir: dir}
	server := newUnixProxyServer(t, host)

	resp, err := http.Get(server.URL + "/plugins/official.http/http/x?token=mine&x_node_id=3")
	require.NoError(t, err)
	defer resp.Body.Close()

	assert.Equal(t, "token=mine&x_node_id=3", <-queries)
}

// TestNewHTTPHandlerRPCStripsHandshakeCredentials checks that the rpc fallback
// withholds the host's handshake credentials and node selector from the query
// of an upgrade, as the unix proxy does, and keeps the query of a plain
// request, which belongs to the plugin.
func TestNewHTTPHandlerRPCStripsHandshakeCredentials(t *testing.T) {
	cases := []struct {
		name    string
		upgrade bool
		want    string
	}{
		{"upgrade", true, "room=1"},
		{"plain request", false, "token=mine&x_node_id=3&room=1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			caller := newFakeCaller()
			caller.results[protocol.MethodHTTPHandle] = protocol.HTTPHandleResult{Status: http.StatusOK}
			host := &fakeHTTPHost{info: enabledInfo(), manifest: httpManifest("rpc"), caller: caller}

			query := "token=mine&x_node_id=3&room=1"
			if tc.upgrade {
				query = "token=secret&X-Secure-Session-ID=secure-session&x_node_id=3&room=1"
			}
			c, _ := newHTTPTestContext(http.MethodGet, "/api/plugins/official.http/http/events?"+query,
				nil, "official.http", "/events")
			if tc.upgrade {
				c.Request.Header.Set("Connection", "Upgrade")
				c.Request.Header.Set("Upgrade", "websocket")
			}

			NewHTTPHandler(host)(c)

			calls := caller.methodCalls(protocol.MethodHTTPHandle)
			require.Len(t, calls, 1)
			var params protocol.HTTPHandleParams
			require.NoError(t, json.Unmarshal(calls[0].Params, &params))
			assert.Equal(t, tc.want, params.Query)
		})
	}
}

// pluginSetCookies are cookies a plugin tries to set. Only the first may reach
// the browser, the others would replace a cookie of Nginx UI.
var pluginSetCookies = []string{
	"theme=dark; Path=/",
	middleware.SecureSessionCookieName + "=plugin; Path=/",
	middleware.SecureSessionCookieName + "_http=plugin; Path=/",
	"=" + middleware.SecureSessionCookieName + "_http=plugin",
	"secure_session_id=plugin; Path=/",
}

func TestNewHTTPHandlerUnixProxyKeepsHostCookies(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix sockets are not reliable in this test environment")
	}
	dir := socketTempDir(t)
	startUnixHTTPServer(t, dir, func(w http.ResponseWriter, r *http.Request) {
		w.Header()["Set-Cookie"] = pluginSetCookies
		w.Header().Set("Clear-Site-Data", `"cookies"`)
		if middleware.IsWebSocketUpgrade(r) {
			upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
			conn, err := upgrader.Upgrade(w, r, w.Header())
			if err != nil {
				return
			}
			defer conn.Close()
			_ = conn.WriteMessage(websocket.TextMessage, []byte("hello"))
			return
		}
		_, _ = w.Write([]byte("body"))
	})
	host := &fakeHTTPHost{info: enabledInfo(), manifest: httpManifest("unix"), dataDir: dir}
	server := newUnixProxyServer(t, host)

	resp, err := http.Get(server.URL + "/plugins/official.http/http/echo")
	require.NoError(t, err)
	defer resp.Body.Close()
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, pluginSetCookies[:1], resp.Header.Values("Set-Cookie"))
	assert.Empty(t, resp.Header.Values("Clear-Site-Data"))

	conn, resp, err := websocket.DefaultDialer.Dial(
		"ws"+strings.TrimPrefix(server.URL, "http")+"/plugins/official.http/http/events", nil)
	require.NoError(t, err)
	defer conn.Close()
	assert.Equal(t, pluginSetCookies[:1], resp.Header.Values("Set-Cookie"))
	assert.Empty(t, resp.Header.Values("Clear-Site-Data"))
	_, message, err := conn.ReadMessage()
	require.NoError(t, err)
	assert.Equal(t, "hello", string(message))
}

func TestNewHTTPHandlerRPCKeepsHostCookies(t *testing.T) {
	caller := newFakeCaller()
	caller.results[protocol.MethodHTTPHandle] = protocol.HTTPHandleResult{
		Headers: map[string][]string{
			"Set-Cookie":      pluginSetCookies,
			"set-cookie":      pluginSetCookies[1:],
			"clear-site-data": {`"cookies"`},
			"X-Reply":         {"brewed"},
		},
	}
	host := &fakeHTTPHost{info: enabledInfo(), manifest: httpManifest("rpc"), caller: caller}
	c, recorder := newHTTPTestContext(http.MethodGet, "/api/plugins/official.http/http/echo",
		nil, "official.http", "/echo")

	NewHTTPHandler(host)(c)

	assert.Equal(t, http.StatusOK, recorder.Code)
	assert.Equal(t, pluginSetCookies[:1], recorder.Header().Values("Set-Cookie"))
	assert.Empty(t, recorder.Header().Values("Clear-Site-Data"))
	assert.Equal(t, "brewed", recorder.Header().Get("X-Reply"))
}
