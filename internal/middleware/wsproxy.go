package middleware

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/uozi-tech/cosy/logger"
)

const (
	wsProxyDialTimeout = 15 * time.Second
	// wsProxyAnswerTimeout limits the wait for the backend's answer to the
	// handshake. A child node may have to start an on-demand plugin first.
	wsProxyAnswerTimeout = 60 * time.Second
	// wsProxyMaxAnswerBytes limits the size of that answer, the body of a
	// refusal included.
	wsProxyMaxAnswerBytes = 1 << 20
)

// wsProxy forwards an incoming WebSocket upgrade request to a ws:// or wss://
// backend and, once the backend has switched protocols, copies frames over the
// hijacked client connection.
type wsProxy struct {
	target                   *url.URL
	dialAddr                 string
	useTLS                   bool
	tlsConfig                *tls.Config
	dialTimeout              time.Duration
	answerTimeout            time.Duration
	beforeHandshake          func(*http.Request) error
	requireDataFilesWithheld bool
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
		answerTimeout:   wsProxyAnswerTimeout,
		beforeHandshake: beforeHandshake,
	}, nil
}

// Proxy validates the WebSocket upgrade headers, runs beforeHandshake, dials
// the backend, forwards the handshake request and reads the answer. Only when
// the backend switched protocols does it hijack the client connection and copy
// frames bidirectionally until either side closes. Any other answer is passed
// on as a regular response and ends both connections, so that nothing but the
// handshake the caller was authorized for reaches the backend.
func (p *wsProxy) Proxy(writer http.ResponseWriter, request *http.Request) {
	// A handshake has no body (RFC 6455, section 4.1).
	if !isWebSocketUpgradeRequest(request) || request.ContentLength != 0 {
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
	defer remoteConn.Close()

	// A client that leaves before the answer ends the wait for it.
	stopWatching := context.AfterFunc(request.Context(), func() { _ = remoteConn.Close() })
	defer stopWatching()

	response, remoteReader, err := p.handshake(remoteConn, req)
	if err != nil {
		if request.Context().Err() == nil {
			logger.Error(err)
		}
		writer.Header().Set("Connection", "close")
		http.Error(writer, "bad gateway", http.StatusBadGateway)
		return
	}
	if response.StatusCode != http.StatusSwitchingProtocols {
		relayRefusedHandshake(writer, response)
		return
	}
	childWithheldDataFiles := takeDataFilesWithheld(response)
	if p.requireDataFilesWithheld && !childWithheldDataFiles {
		writeWSProxyJSONError(writer, http.StatusForbidden, ErrProxyNodeCannotWithholdDataFiles)
		return
	}

	// From here on the copy loops notice when either side leaves.
	stopWatching()
	clientConn, clientBuf, err := hijacker.Hijack()
	if err != nil {
		logger.Error(err)
		return
	}
	defer clientConn.Close()

	// Not response.Write: it would add body framing to the stream when the
	// backend sent a Transfer-Encoding. Writes to a bytes.Buffer cannot fail.
	var answer bytes.Buffer
	answer.WriteString("HTTP/1.1 101 Switching Protocols\r\n")
	_ = response.Header.Write(&answer)
	answer.WriteString("\r\n")
	// The backend may have sent its first frames together with the answer.
	frames, _ := remoteReader.Peek(remoteReader.Buffered())
	answer.Write(frames)
	if _, err := clientConn.Write(answer.Bytes()); err != nil {
		return
	}

	// A client that did not wait for the answer may have sent data already.
	if clientBuf != nil && clientBuf.Reader.Buffered() > 0 {
		if _, err := io.CopyN(remoteConn, clientBuf, int64(clientBuf.Reader.Buffered())); err != nil {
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

// handshake sends the handshake request and reads the backend's final answer:
// a regular response or a switch to the WebSocket protocol, anything else is
// an error. The cookies of the backend are removed from the answer, see
// FilterCookieHeaders. The returned reader holds what the backend already sent after the
// answer. The body of a regular response has to arrive before the deadline too;
// a stream may stay idle for as long as both sides want.
func (p *wsProxy) handshake(remoteConn net.Conn, req *http.Request) (*http.Response, *bufio.Reader, error) {
	timeout := p.answerTimeout
	if timeout <= 0 {
		timeout = wsProxyAnswerTimeout
	}
	if err := remoteConn.SetDeadline(time.Now().Add(timeout)); err != nil {
		return nil, nil, err
	}
	if err := req.Write(remoteConn); err != nil {
		return nil, nil, fmt.Errorf("send websocket handshake: %w", err)
	}

	limited := &io.LimitedReader{R: remoteConn, N: wsProxyMaxAnswerBytes}
	reader := bufio.NewReader(limited)
	for {
		response, err := http.ReadResponse(reader, req)
		if err != nil {
			if limited.N <= 0 {
				err = fmt.Errorf("answer exceeds %d bytes", wsProxyMaxAnswerBytes)
			}
			// The error quotes the backend, so keep it short for the log.
			return nil, nil, fmt.Errorf("read websocket handshake answer: %s", boundedLogValue(err.Error()))
		}
		FilterCookieHeaders(response.Header, NoCookieAllowed)
		switch code := response.StatusCode; {
		case code == http.StatusSwitchingProtocols:
			if !upgradesToWebSocket(response.Header) {
				return nil, nil, errors.New("websocket handshake answer switches to another protocol")
			}
			return response, reader, remoteConn.SetDeadline(time.Time{})
		case code < http.StatusContinue:
			return nil, nil, fmt.Errorf("websocket handshake answer has invalid status %d", code)
		case code < http.StatusOK:
			// An interim response; the final one follows.
		default:
			return response, reader, nil
		}
	}
}

// wsProxyHopByHopHeaders describe the connection to the backend, so a refusal
// is passed on without them, as httputil.ReverseProxy does.
var wsProxyHopByHopHeaders = []string{
	"Connection",
	"Keep-Alive",
	"Proxy-Authenticate",
	"Proxy-Authorization",
	"Proxy-Connection",
	"Te",
	"Trailer",
	"Transfer-Encoding",
	"Upgrade",
}

// relayRefusedHandshake passes the backend's refusal on to the client and has
// the server close the client connection afterwards.
func relayRefusedHandshake(writer http.ResponseWriter, response *http.Response) {
	for _, value := range response.Header.Values("Connection") {
		for name := range strings.SplitSeq(value, ",") {
			response.Header.Del(strings.TrimSpace(name))
		}
	}
	for _, name := range wsProxyHopByHopHeaders {
		response.Header.Del(name)
	}

	header := writer.Header()
	maps.Copy(header, response.Header)
	header.Set("Connection", "close")
	writer.WriteHeader(response.StatusCode)
	// The status must not wait for a body that arrives slowly.
	_ = http.NewResponseController(writer).Flush()
	_, _ = io.Copy(writer, response.Body)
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

func writeWSProxyJSONError(writer http.ResponseWriter, status int, payload any) {
	body, err := json.Marshal(payload)
	if err != nil {
		http.Error(writer, http.StatusText(status), status)
		return
	}
	writer.Header().Set("Content-Type", "application/json; charset=utf-8")
	writer.Header().Set("Connection", "close")
	writer.WriteHeader(status)
	_, _ = writer.Write(body)
}

func isWebSocketUpgradeRequest(r *http.Request) bool {
	return upgradesToWebSocket(r.Header)
}

// upgradesToWebSocket reports whether the headers of a request ask for, or
// those of an answer confirm, the switch to the WebSocket protocol.
func upgradesToWebSocket(header http.Header) bool {
	return hasHeaderToken(header.Values("Upgrade"), "websocket") &&
		hasHeaderToken(header.Values("Connection"), "upgrade")
}

func hasHeaderToken(values []string, token string) bool {
	for _, value := range values {
		for part := range strings.SplitSeq(value, ",") {
			if strings.EqualFold(strings.TrimSpace(part), token) {
				return true
			}
		}
	}
	return false
}
