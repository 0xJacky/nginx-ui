package middleware

import (
	"bufio"
	"crypto/tls"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"
)

func TestNewWSProxyDefaultPortsAndTLSDefaults(t *testing.T) {
	t.Run("ws defaults to port 80", func(t *testing.T) {
		p, err := newWSProxy("ws://example.com/ws", nil, nil)
		require.NoError(t, err)
		require.Equal(t, "example.com:80", p.dialAddr)
		require.False(t, p.useTLS)
		require.Nil(t, p.tlsConfig)
	})

	t.Run("wss defaults to port 443 with secure TLS", func(t *testing.T) {
		p, err := newWSProxy("wss://example.com/ws", nil, nil)
		require.NoError(t, err)
		require.Equal(t, "example.com:443", p.dialAddr)
		require.True(t, p.useTLS)
		require.NotNil(t, p.tlsConfig)
		require.False(t, p.tlsConfig.InsecureSkipVerify)
		require.Equal(t, uint16(tls.VersionTLS12), p.tlsConfig.MinVersion)
		require.Equal(t, "example.com", p.tlsConfig.ServerName)
	})

	t.Run("explicit port and IPv6 host are preserved", func(t *testing.T) {
		p, err := newWSProxy("wss://[::1]:8443/feed", nil, nil)
		require.NoError(t, err)
		require.Equal(t, "[::1]:8443", p.dialAddr)
		require.Equal(t, "::1", p.tlsConfig.ServerName)
	})

	t.Run("unsupported scheme rejected", func(t *testing.T) {
		_, err := newWSProxy("https://example.com/ws", nil, nil)
		require.Error(t, err)
	})
}

func TestWSProxyRejectsNonWebSocketRequest(t *testing.T) {
	p, err := newWSProxy("ws://127.0.0.1:80/ws", nil, nil)
	require.NoError(t, err)

	req := httptest.NewRequest(http.MethodGet, "/ws", nil)
	rec := httptest.NewRecorder()
	p.Proxy(rec, req)
	require.Equal(t, http.StatusBadRequest, rec.Code)

	reqMissingConnection := httptest.NewRequest(http.MethodGet, "/ws", nil)
	reqMissingConnection.Header.Set("Upgrade", "websocket")
	rec2 := httptest.NewRecorder()
	p.Proxy(rec2, reqMissingConnection)
	require.Equal(t, http.StatusBadRequest, rec2.Code)
}

func TestWSProxyAcceptsMultiTokenConnectionHeader(t *testing.T) {
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		mt, msg, err := conn.ReadMessage()
		if err != nil {
			return
		}
		_ = conn.WriteMessage(mt, msg)
	}))
	defer backend.Close()

	target := "ws" + strings.TrimPrefix(backend.URL, "http") + "/echo"
	proxy, err := newWSProxy(target, nil, nil)
	require.NoError(t, err)

	frontend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxy.Proxy(w, r)
	}))
	defer frontend.Close()

	// Send a raw HTTP/1.1 upgrade with a multi-token Connection header like Firefox sends.
	host := strings.TrimPrefix(frontend.URL, "http://")
	rawConn, err := net.Dial("tcp", host)
	require.NoError(t, err)
	defer rawConn.Close()
	require.NoError(t, rawConn.SetDeadline(time.Now().Add(5*time.Second)))

	_, err = fmt.Fprintf(rawConn, "GET /echo HTTP/1.1\r\nHost: %s\r\nConnection: keep-alive, Upgrade\r\n"+
		"Upgrade: websocket\r\nSec-WebSocket-Version: 13\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\n\r\n", host)
	require.NoError(t, err)

	res, err := http.ReadResponse(bufio.NewReader(rawConn), nil)
	require.NoError(t, err)
	_ = res.Body.Close()
	require.Equal(t, http.StatusSwitchingProtocols, res.StatusCode)
}

func TestWSProxyReturnsBadGatewayOnDialFailureBeforeHijack(t *testing.T) {
	// Start and immediately close a listener so dialing fails deterministically.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	closedAddr := ln.Addr().String()
	require.NoError(t, ln.Close())

	proxy, err := newWSProxy("ws://"+closedAddr+"/ws", nil, nil)
	require.NoError(t, err)

	frontend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxy.Proxy(w, r)
	}))
	defer frontend.Close()

	endpoint := "ws" + strings.TrimPrefix(frontend.URL, "http") + "/ws"
	conn, res, err := websocket.DefaultDialer.Dial(endpoint, nil)
	if conn != nil {
		_ = conn.Close()
	}
	require.Error(t, err)
	require.NotNil(t, res)
	defer res.Body.Close()
	require.Equal(t, http.StatusBadGateway, res.StatusCode)
}

func TestWSProxyBoundsTLSHandshakeTimeout(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)

	var (
		mu       sync.Mutex
		conns    []net.Conn
		acceptWg sync.WaitGroup
	)
	acceptWg.Add(1)
	go func() {
		defer acceptWg.Done()
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			conns = append(conns, conn)
			mu.Unlock()
		}
	}()
	t.Cleanup(func() {
		_ = ln.Close()
		acceptWg.Wait()
		mu.Lock()
		for _, c := range conns {
			_ = c.Close()
		}
		mu.Unlock()
	})

	proxy, err := newWSProxy("wss://"+ln.Addr().String()+"/ws", nil, &tls.Config{
		InsecureSkipVerify: true, //nolint:gosec // test-only raw TCP listener that stalls TLS handshake
	})
	require.NoError(t, err)
	proxy.dialTimeout = 100 * time.Millisecond

	frontend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxy.Proxy(w, r)
	}))
	defer frontend.Close()

	endpoint := "ws" + strings.TrimPrefix(frontend.URL, "http") + "/ws"
	start := time.Now()
	conn, res, err := websocket.DefaultDialer.Dial(endpoint, nil)
	elapsed := time.Since(start)
	if conn != nil {
		_ = conn.Close()
	}
	require.Error(t, err)
	require.NotNil(t, res)
	defer res.Body.Close()
	require.Equal(t, http.StatusBadGateway, res.StatusCode)
	require.Less(t, elapsed, 2*time.Second)
}
