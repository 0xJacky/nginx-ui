//go:build unembed

package router

import (
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/middleware"
	"github.com/0xJacky/Nginx-UI/internal/nodeauth"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"
	cosyRouter "github.com/uozi-tech/cosy/router"
)

// TestShortTokenSurvivesRelayedSetCookie does what the web UI does with a node
// selected: it gets a short token, sends a request that the controller relays,
// and then opens a WebSocket with that token. Every answer of the node sets a
// session-binding cookie of its own, as nodes of all versions do. It must not
// replace the controller's cookie, which the token is bound to.
func TestShortTokenSurvivesRelayedSetCookie(t *testing.T) {
	jwt := debugRouteCredentials(t)["interactive"]

	const cookieName = middleware.SecureSessionCookieName + "_http"
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	var relayed atomic.Int32
	node := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		relayed.Add(1)
		w.Header().Set("Set-Cookie", cookieName+"=set-by-the-node; Path=/; HttpOnly; SameSite=Lax")
		if middleware.IsWebSocketUpgrade(r) {
			if conn, err := upgrader.Upgrade(w, r, w.Header()); err == nil {
				_ = conn.Close()
			}
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(node.Close)
	record := &model.Node{Name: "node", URL: node.URL, Enabled: true,
		AuthMethod: model.NodeAuthMethodLegacy, CredentialStatus: model.NodeCredentialStatusActive}
	require.NoError(t, model.UseDB().Create(record).Error)
	encrypted, err := nodeauth.EncryptPrivateCredential(nodeauth.LegacyCredentialPurpose(record.ID), []byte("node-secret"))
	require.NoError(t, err)
	require.NoError(t, model.UseDB().Model(record).Update("encrypted_legacy_secret", encrypted).Error)
	nodeID := strconv.FormatUint(record.ID, 10)

	controller := httptest.NewServer(cosyRouter.GetEngine())
	t.Cleanup(controller.Close)
	jar, err := cookiejar.New(nil)
	require.NoError(t, err)
	browser := &http.Client{Jar: jar}
	send := func(method, path, node string) *http.Response {
		req, err := http.NewRequest(method, controller.URL+path, nil)
		require.NoError(t, err)
		req.Header.Set("Authorization", "Bearer "+jwt)
		req.Header.Set("Origin", controller.URL)
		if node != "" {
			req.Header.Set("X-Node-ID", node)
		}
		res, err := browser.Do(req)
		require.NoError(t, err)
		t.Cleanup(func() { _ = res.Body.Close() })
		return res
	}
	bindingCookie := func() string {
		controllerURL, err := url.Parse(controller.URL)
		require.NoError(t, err)
		for _, cookie := range jar.Cookies(controllerURL) {
			if cookie.Name == cookieName {
				return cookie.Value
			}
		}
		return ""
	}

	res := send(http.MethodPost, "/api/token/short", "")
	require.Equal(t, http.StatusOK, res.StatusCode)
	var issued struct {
		ShortToken string `json:"short_token"`
	}
	require.NoError(t, json.NewDecoder(res.Body).Decode(&issued))
	require.NotEmpty(t, issued.ShortToken)
	issuedTo := bindingCookie()
	require.NotEmpty(t, issuedTo)

	require.Equal(t, http.StatusOK, send(http.MethodGet, "/api/sites", nodeID).StatusCode)
	require.EqualValues(t, 1, relayed.Load(), "the request was not relayed")
	require.Equal(t, issuedTo, bindingCookie(), "the node replaced the controller's cookie")

	// The second handshake is a reconnect after the node answered the first.
	dialer := websocket.Dialer{Jar: jar}
	for range 2 {
		conn, res, err := dialer.Dial("ws"+strings.TrimPrefix(controller.URL, "http")+"/api/analytic?"+
			url.Values{"token": {issued.ShortToken}, "x_node_id": {nodeID}}.Encode(),
			http.Header{"Origin": {controller.URL}})
		require.NoError(t, err)
		require.Equal(t, http.StatusSwitchingProtocols, res.StatusCode)
		_ = conn.Close()
		require.Equal(t, issuedTo, bindingCookie(), "the handshake answer replaced the controller's cookie")
	}
}
