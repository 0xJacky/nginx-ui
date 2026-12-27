package cert

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/helper"
	"github.com/0xJacky/Nginx-UI/internal/translation"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/gorilla/websocket"
	"github.com/uozi-tech/cosy/logger"
)

// Logger records the log of one certificate operation and streams it to a
// reader. Logging never waits for the reader, and it is safe at any time, even
// after Close: goroutines of the ACME library can outlive the operation.
type Logger struct {
	mu     sync.Mutex
	buffer []string
	cert   *model.Cert
	ws     *helper.SafeWebSocketWriter

	// deliver hands one message to the reader. Only the delivery goroutine
	// calls it, without holding mu.
	deliver func(msg []byte)
	// pending holds the messages the reader has not been handed yet.
	pending [][]byte
	closed  bool
	// changed signals the delivery goroutine that pending or closed changed.
	changed *sync.Cond
	// drained is closed once the reader has got every message.
	drained   chan struct{}
	closeOnce sync.Once
}

// NewLogger returns a Logger that streams to the websocket given to
// SetWebSocket. It must be closed.
func NewLogger() *Logger {
	l := newLogger()
	l.deliver = l.writeWebSocket
	go l.deliverMessages()
	return l
}

func newLogger() *Logger {
	l := &Logger{drained: make(chan struct{})}
	l.changed = sync.NewCond(&l.mu)
	return l
}

// deliverMessages hands the messages to the reader in the order they were
// logged, until the logger is closed and nothing is left.
func (t *Logger) deliverMessages() {
	defer close(t.drained)
	for {
		t.mu.Lock()
		for len(t.pending) == 0 && !t.closed {
			t.changed.Wait()
		}
		messages := t.pending
		t.pending = nil
		t.mu.Unlock()

		if len(messages) == 0 {
			return
		}
		for _, msg := range messages {
			t.deliver(msg)
		}
	}
}

func (t *Logger) writeWebSocket(msg []byte) {
	t.mu.Lock()
	ws := t.ws
	t.mu.Unlock()
	if ws != nil {
		_ = ws.WriteMessage(websocket.TextMessage, msg)
	}
}

func (t *Logger) SetCertModel(cert *model.Cert) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.cert = cert
}

func (t *Logger) SetWebSocket(ws *helper.SafeWebSocketWriter) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.ws = ws
}

// Info logs a message and streams it to the reader. After Close there is
// neither a reader nor a record to store it in, so it only reaches the
// application log.
func (t *Logger) Info(c *translation.Container) {
	t.mu.Lock()
	defer t.mu.Unlock()

	result, err := c.ToJSON()
	if err != nil {
		return
	}

	logger.Info("AutoCert", c.ToString())

	if t.closed {
		return
	}
	t.buffer = append(t.buffer, string(result))
	t.pending = append(t.pending, result)
	t.changed.Signal()
}

// Error logs an error. Errors are not streamed: the caller reports the outcome.
func (t *Logger) Error(err error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	logger.Error("AutoCert", err)

	if t.closed {
		return
	}
	t.buffer = append(t.buffer, fmt.Sprintf("%s [Error] %s",
		time.Now().Format(time.DateTime),
		strings.TrimSpace(err.Error()),
	))
}

// Close stores the log in the certificate record and waits until the reader
// has got every message. Close it before reporting the outcome to the same
// reader, so that the outcome comes last. Further calls do nothing.
func (t *Logger) Close() {
	t.closeOnce.Do(func() {
		t.mu.Lock()
		t.closed = true
		t.changed.Signal()
		cert, log := t.cert, strings.Join(t.buffer, "\n")
		t.mu.Unlock()

		if cert != nil {
			_ = cert.Updates(&model.Cert{
				Log: log,
			})
		}
		<-t.drained
	})
}

func (t *Logger) ToString() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return strings.Join(t.buffer, "\n")
}
