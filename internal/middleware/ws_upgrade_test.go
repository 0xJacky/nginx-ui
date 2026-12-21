package middleware

import (
	"bufio"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/net/http/httpguts"
)

func TestIsWebSocketUpgrade(t *testing.T) {
	cases := []struct {
		name       string
		upgrade    []string
		connection []string
		want       bool
	}{
		{name: "browser handshake", upgrade: []string{"websocket"}, connection: []string{"Upgrade"}, want: true},
		{name: "mixed case", upgrade: []string{"WebSocket"}, connection: []string{"upgrade"}, want: true},
		{name: "connection token list", upgrade: []string{"websocket"}, connection: []string{"keep-alive, Upgrade"}, want: true},
		{name: "connection token on a later line", upgrade: []string{"websocket"}, connection: []string{"keep-alive", "Upgrade"}, want: true},
		{name: "connection token on the first of two lines", upgrade: []string{"websocket"}, connection: []string{"UPGRADE", "keep-alive"}, want: true},
		{name: "connection token list on a later line", upgrade: []string{"websocket"}, connection: []string{"keep-alive", "close, uPgRaDe"}, want: true},
		{name: "upgrade token on a later line", upgrade: []string{"h2c", "websocket"}, connection: []string{"Upgrade"}, want: true},
		{name: "upgrade token list", upgrade: []string{"h2c, WebSocket"}, connection: []string{"Upgrade"}, want: true},
		{name: "plain request", want: false},
		{name: "keep-alive request", connection: []string{"keep-alive"}, want: false},
		{name: "upgrade header only", upgrade: []string{"websocket"}, connection: []string{"keep-alive"}, want: false},
		{name: "connection lines without the token", upgrade: []string{"websocket"}, connection: []string{"keep-alive", "close"}, want: false},
		{name: "connection header only", connection: []string{"Upgrade"}, want: false},
		{name: "connection lines only", connection: []string{"keep-alive", "Upgrade"}, want: false},
		{name: "other protocol", upgrade: []string{"h2c"}, connection: []string{"Upgrade"}, want: false},
		{name: "other protocols on every line", upgrade: []string{"h2c", "TLS/1.0"}, connection: []string{"keep-alive", "Upgrade"}, want: false},
		{name: "longer protocol name", upgrade: []string{"websockets"}, connection: []string{"Upgrade"}, want: false},
		{name: "longer connection option", upgrade: []string{"websocket"}, connection: []string{"upgraded"}, want: false},
		{name: "tab after the comma", upgrade: []string{"websocket"}, connection: []string{"keep-alive,\tUpgrade"}, want: true},
		{name: "empty list element", upgrade: []string{"websocket"}, connection: []string{",Upgrade"}, want: true},
		{name: "empty first connection line", upgrade: []string{"websocket"}, connection: []string{"", "Upgrade"}, want: true},
		{name: "protocol with version", upgrade: []string{"websocket/13"}, connection: []string{"Upgrade"}, want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, "/ws", nil)
			for _, value := range tc.upgrade {
				request.Header.Add("Upgrade", value)
			}
			for _, value := range tc.connection {
				request.Header.Add("Connection", value)
			}
			got := IsWebSocketUpgrade(request)
			assert.Equal(t, tc.want, got)

			// The components that act on the request after the middleware
			// must never see a WebSocket handshake where it saw none.
			if websocket.IsWebSocketUpgrade(request) {
				assert.True(t, got, "the gorilla upgrader accepts this handshake")
			}
			if reverseProxyUpgradesToWebSocket(request.Header) {
				assert.True(t, got, "httputil.ReverseProxy switches this request to WebSocket")
			}
			// Both share one implementation today; this keeps them from
			// drifting apart later.
			assert.Equal(t, isWebSocketUpgradeRequest(request), got, "the node proxy reads the headers the same way")
		})
	}
}

// reverseProxyUpgradesToWebSocket mirrors how httputil.ReverseProxy decides on
// a protocol switch: the upgrade option on any Connection line, and the first
// Upgrade line as the protocol it switches to.
func reverseProxyUpgradesToWebSocket(header http.Header) bool {
	return httpguts.HeaderValuesContainsToken(header["Connection"], "Upgrade") &&
		strings.EqualFold(header.Get("Upgrade"), "websocket")
}

// Every handshake that httputil.ReverseProxy switches to WebSocket must have
// gone through the upgrade branch of ForWebSocketUpgrade, however the client
// spread its Connection header over the request.
func TestForWebSocketUpgradeAgreesWithReverseProxy(t *testing.T) {
	gin.SetMode(gin.TestMode)
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		_ = conn.Close()
	}))
	defer backend.Close()
	target, err := url.Parse(backend.URL)
	require.NoError(t, err)
	proxy := httputil.NewSingleHostReverseProxy(target)

	var picked atomic.Value
	mark := func(name string) gin.HandlerFunc {
		return func(c *gin.Context) {
			picked.Store(name)
			c.Next()
		}
	}
	router := gin.New()
	router.GET("/ws", ForWebSocketUpgrade(mark("upgrade"), mark("regular")), func(c *gin.Context) {
		proxy.ServeHTTP(c.Writer, c.Request)
	})
	frontend := httptest.NewServer(router)
	defer frontend.Close()

	const handshakeFields = "Sec-WebSocket-Version: 13\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\n"
	for _, tc := range []struct {
		name       string
		headers    string
		wantStatus int
		wantBranch string
	}{
		{"browser handshake", "Connection: Upgrade\r\nUpgrade: websocket\r\n" + handshakeFields,
			http.StatusSwitchingProtocols, "upgrade"},
		{"connection token list", "Connection: keep-alive, Upgrade\r\nUpgrade: websocket\r\n" + handshakeFields,
			http.StatusSwitchingProtocols, "upgrade"},
		{"connection token on a second line", "Connection: keep-alive\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n" + handshakeFields,
			http.StatusSwitchingProtocols, "upgrade"},
		{"empty first connection line", "Connection: \r\nConnection: Upgrade\r\nUpgrade: websocket\r\n" + handshakeFields,
			http.StatusSwitchingProtocols, "upgrade"},
		// The proxy forwards only the first Upgrade line, which the backend
		// refuses; the request still takes the upgrade branch.
		{"websocket on a later upgrade line", "Connection: Upgrade\r\nUpgrade: h2c\r\nUpgrade: websocket\r\n" + handshakeFields,
			http.StatusUpgradeRequired, "upgrade"},
		{"no upgrade option", "Connection: keep-alive\r\nUpgrade: websocket\r\n" + handshakeFields,
			http.StatusBadRequest, "regular"},
		{"plain request", "", http.StatusBadRequest, "regular"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			picked.Store("")
			conn, err := net.Dial("tcp", frontend.Listener.Addr().String())
			require.NoError(t, err)
			defer conn.Close()
			require.NoError(t, conn.SetDeadline(time.Now().Add(testWait)))

			_, err = fmt.Fprintf(conn, "GET /ws HTTP/1.1\r\nHost: %s\r\n%s\r\n", frontend.Listener.Addr(), tc.headers)
			require.NoError(t, err)
			response, err := http.ReadResponse(bufio.NewReader(conn), nil)
			require.NoError(t, err)
			_ = response.Body.Close()

			require.Equal(t, tc.wantStatus, response.StatusCode)
			assert.Equal(t, tc.wantBranch, picked.Load())
		})
	}
}

func TestForWebSocketUpgradeSelectsPerRequest(t *testing.T) {
	var picked string
	mark := func(name string) gin.HandlerFunc {
		return func(c *gin.Context) {
			picked = name
			c.Next()
		}
	}

	router := gin.New()
	router.GET("/x", ForWebSocketUpgrade(mark("upgrade"), mark("regular")), func(c *gin.Context) {
		c.Status(http.StatusNoContent)
	})

	plain := httptest.NewRecorder()
	router.ServeHTTP(plain, httptest.NewRequest(http.MethodGet, "/x", nil))
	require.Equal(t, http.StatusNoContent, plain.Code)
	assert.Equal(t, "regular", picked)

	request := httptest.NewRequest(http.MethodGet, "/x", nil)
	request.Header.Set("Connection", "Upgrade")
	request.Header.Set("Upgrade", "websocket")
	upgrade := httptest.NewRecorder()
	router.ServeHTTP(upgrade, request)
	require.Equal(t, http.StatusNoContent, upgrade.Code)
	assert.Equal(t, "upgrade", picked)
}
