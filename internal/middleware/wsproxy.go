package middleware

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/uozi-tech/cosy/logger"
)

const wsProxyDialTimeout = 15 * time.Second

// wsProxy forwards an incoming WebSocket upgrade request to a ws:// or wss://
// backend over a hijacked TCP or TLS connection.
type wsProxy struct {
	target          *url.URL
	dialAddr        string
	useTLS          bool
	tlsConfig       *tls.Config
	dialTimeout     time.Duration
	beforeHandshake func(*http.Request) error
}

// newWSProxy parses rawURL and builds a WebSocket reverse proxy. TLS
// certificate verification is enabled by default for wss:// targets unless the
// caller explicitly configures tlsConfig otherwise.
func newWSProxy(rawURL string, beforeHandshake func(*http.Request) error, tlsConfig *tls.Config) (*wsProxy, error) {
	target, err := url.Parse(rawURL)
	if err != nil {
		return nil, err
	}

	var (
		useTLS      bool
		defaultPort string
	)
	switch strings.ToLower(target.Scheme) {
	case "ws":
		defaultPort = "80"
	case "wss":
		useTLS = true
		defaultPort = "443"
	default:
		return nil, fmt.Errorf("unsupported websocket scheme %q", target.Scheme)
	}

	host := target.Hostname()
	if host == "" {
		return nil, fmt.Errorf("missing websocket target host in %q", rawURL)
	}
	port := target.Port()
	if port == "" {
		port = defaultPort
	}

	var cfg *tls.Config
	if useTLS {
		if tlsConfig != nil {
			cfg = tlsConfig.Clone()
		} else {
			cfg = &tls.Config{MinVersion: tls.VersionTLS12}
		}
		if cfg.ServerName == "" {
			cfg.ServerName = host
		}
	}

	return &wsProxy{
		target:          target,
		dialAddr:        net.JoinHostPort(host, port),
		useTLS:          useTLS,
		tlsConfig:       cfg,
		dialTimeout:     wsProxyDialTimeout,
		beforeHandshake: beforeHandshake,
	}, nil
}

// Proxy validates the WebSocket upgrade headers, runs beforeHandshake, dials
// the backend, hijacks the client connection, forwards the handshake request,
// and copies frames bidirectionally until either side closes.
func (p *wsProxy) Proxy(writer http.ResponseWriter, request *http.Request) {
	if !isWebSocketUpgradeRequest(request) {
		http.Error(writer, "bad request", http.StatusBadRequest)
		return
	}

	hijacker, ok := writer.(http.Hijacker)
	if !ok {
		http.Error(writer, "hijacking not supported", http.StatusInternalServerError)
		return
	}

	req := request.Clone(request.Context())
	req.URL.Scheme = ""
	req.URL.Host = ""
	req.URL.Path = p.target.Path
	req.URL.RawPath = p.target.RawPath
	req.URL.Fragment = ""
	req.URL.RawFragment = ""
	if req.URL.Path == "" {
		req.URL.Path = "/"
	}
	req.RequestURI = ""
	req.Host = p.target.Host

	if p.beforeHandshake != nil {
		if err := p.beforeHandshake(req); err != nil {
			logger.Error(err)
			http.Error(writer, "bad gateway", http.StatusBadGateway)
			return
		}
	}

	remoteConn, err := p.dial(request.Context())
	if err != nil {
		logger.Error(err)
		http.Error(writer, "bad gateway", http.StatusBadGateway)
		return
	}

	clientConn, clientBuf, err := hijacker.Hijack()
	if err != nil {
		_ = remoteConn.Close()
		logger.Error(err)
		return
	}

	if err := req.Write(remoteConn); err != nil {
		_ = remoteConn.Close()
		_ = clientConn.Close()
		logger.Error(err)
		return
	}

	if clientBuf != nil && clientBuf.Reader.Buffered() > 0 {
		if _, err := io.CopyN(remoteConn, clientBuf, int64(clientBuf.Reader.Buffered())); err != nil {
			_ = remoteConn.Close()
			_ = clientConn.Close()
			return
		}
	}

	done := make(chan error, 2)
	go func() {
		_, err := io.Copy(remoteConn, clientConn)
		done <- err
	}()
	go func() {
		_, err := io.Copy(clientConn, remoteConn)
		done <- err
	}()

	<-done
	_ = remoteConn.Close()
	_ = clientConn.Close()
	<-done
}

func (p *wsProxy) dial(ctx context.Context) (net.Conn, error) {
	timeout := p.dialTimeout
	if timeout <= 0 {
		timeout = wsProxyDialTimeout
	}
	dialCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	dialer := &net.Dialer{Timeout: timeout}
	tcpConn, err := dialer.DialContext(dialCtx, "tcp", p.dialAddr)
	if err != nil {
		return nil, err
	}
	if !p.useTLS {
		return tcpConn, nil
	}

	tlsConn := tls.Client(tcpConn, p.tlsConfig.Clone())
	if err := tlsConn.HandshakeContext(dialCtx); err != nil {
		_ = tcpConn.Close()
		return nil, err
	}
	return tlsConn, nil
}

func isWebSocketUpgradeRequest(r *http.Request) bool {
	return hasHeaderToken(r.Header.Values("Upgrade"), "websocket") &&
		hasHeaderToken(r.Header.Values("Connection"), "upgrade")
}

func hasHeaderToken(values []string, token string) bool {
	for _, value := range values {
		for _, part := range strings.Split(value, ",") {
			if strings.EqualFold(strings.TrimSpace(part), token) {
				return true
			}
		}
	}
	return false
}
