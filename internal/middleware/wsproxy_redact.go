package middleware

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gorilla/websocket"
	"github.com/uozi-tech/cosy/logger"
)

// wsRedactWriteTimeout limits how long a client may take to accept a message.
const wsRedactWriteTimeout = 10 * time.Second

// relayRedacted relays a feed of JSON messages from the backend and lets redact
// change each of them. Proxy copies bytes and cannot do that. A message that is
// no JSON object cannot be checked, so it is left out. The feed goes one
// way: what the client sends is read, to notice when it leaves, and dropped.
func (p *wsProxy) relayRedacted(writer http.ResponseWriter, request *http.Request, redact func(message map[string]any)) {
	if !isWebSocketUpgradeRequest(request) || request.ContentLength != 0 {
		http.Error(writer, "bad request", http.StatusBadRequest)
		return
	}

	backend, response, err := p.dialMessages(request)
	if err != nil {
		if response != nil && errors.Is(err, websocket.ErrBadHandshake) && response.StatusCode != http.StatusSwitchingProtocols {
			FilterCookieHeaders(response.Header, NoCookieAllowed)
			// The dialer keeps only the start of the body.
			response.Header.Del("Content-Length")
			relayRefusedHandshake(writer, response)
			return
		}
		if request.Context().Err() == nil {
			logger.Error(boundedLogValue(err.Error()))
		}
		http.Error(writer, "bad gateway", http.StatusBadGateway)
		return
	}
	defer backend.Close()
	backend.SetReadLimit(maxServiceTokenRedactionBodySize)

	// The caller is authenticated by a token it had to add itself, and Proxy
	// leaves the origin to the backend, which trusts the controller.
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	client, err := upgrader.Upgrade(writer, request, nil)
	if err != nil {
		logger.Error(err)
		return
	}
	defer client.Close()

	go func() {
		defer backend.Close()
		for {
			if _, _, err := client.NextReader(); err != nil {
				return
			}
		}
	}()

	// The pings of the backend keep both connections in use.
	answerPing := backend.PingHandler()
	backend.SetPingHandler(func(data string) error {
		_ = client.WriteControl(websocket.PingMessage, []byte(data), time.Now().Add(wsRedactWriteTimeout))
		return answerPing(data)
	})
	for {
		kind, message, err := backend.ReadMessage()
		if err != nil {
			relayClose(client, err)
			return
		}
		redacted, err := redactWSMessage(kind, message, redact)
		if err != nil {
			logger.Warn("Left out a WebSocket message of a node:", err)
			continue
		}
		_ = client.SetWriteDeadline(time.Now().Add(wsRedactWriteTimeout))
		if err := client.WriteMessage(websocket.TextMessage, redacted); err != nil {
			return
		}
	}
}

// dialMessages opens the WebSocket of the backend with the handshake request
// Proxy would send.
func (p *wsProxy) dialMessages(request *http.Request) (*websocket.Conn, *http.Response, error) {
	handshake := request.Clone(request.Context())
	handshake.URL = &url.URL{Path: p.target.Path, RawPath: p.target.RawPath, RawQuery: request.URL.RawQuery}
	if p.beforeHandshake != nil {
		if err := p.beforeHandshake(handshake); err != nil {
			return nil, nil, err
		}
	}
	// The dialer sets these itself and refuses a request that has them.
	for name := range handshake.Header {
		if name == "Upgrade" || name == "Connection" || strings.HasPrefix(name, "Sec-Websocket-") {
			handshake.Header.Del(name)
		}
	}

	target := *p.target
	target.RawQuery = handshake.URL.RawQuery
	dialer := websocket.Dialer{TLSClientConfig: p.tlsConfig, HandshakeTimeout: p.dialTimeout + p.answerTimeout}
	return dialer.DialContext(request.Context(), target.String(), handshake.Header)
}

func redactWSMessage(kind int, message []byte, redact func(message map[string]any)) ([]byte, error) {
	var decoded map[string]any
	if kind != websocket.TextMessage {
		return nil, errors.New("the message is not text")
	}
	// The error would quote a part of the message.
	if err := json.Unmarshal(message, &decoded); err != nil || decoded == nil {
		return nil, errors.New("the message is no JSON object")
	}
	redact(decoded)
	return json.Marshal(decoded)
}

// relayClose tells the client why the feed ended.
func relayClose(client *websocket.Conn, cause error) {
	code := websocket.CloseInternalServerErr
	if closed, ok := errors.AsType[*websocket.CloseError](cause); ok && closed.Code != websocket.CloseAbnormalClosure &&
		closed.Code != websocket.CloseNoStatusReceived && closed.Code != websocket.CloseTLSHandshake {
		code = closed.Code
	}
	_ = client.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(code, ""), time.Now().Add(wsRedactWriteTimeout))
}
