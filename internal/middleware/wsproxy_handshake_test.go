package middleware

import (
	"bufio"
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	testHandshake = "GET /ws HTTP/1.1\r\nHost: controller\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n" +
		"Sec-WebSocket-Version: 13\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\n\r\n"
	testSwitchAnswer = "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n" +
		"Sec-WebSocket-Accept: s3pPLMBiTxaQ9kYGzzhZRbK+xOo=\r\n\r\n"
	// testWait is how long a test waits for something that has to happen.
	testWait = 10 * time.Second
)

// startWSFrontend serves a wsProxy for target the way the controller does.
func startWSFrontend(t *testing.T, target string, tlsConfig *tls.Config, answerTimeout time.Duration) *httptest.Server {
	t.Helper()
	proxy, err := newWSProxy(target, nil, tlsConfig)
	require.NoError(t, err)
	if answerTimeout > 0 {
		proxy.answerTimeout = answerTimeout
	}
	frontend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The controller's CORS middleware sets this before the proxy runs.
		w.Header().Set("Access-Control-Allow-Origin", "controller")
		proxy.Proxy(w, r)
	}))
	t.Cleanup(frontend.Close)
	return frontend
}

// startRawChild accepts connections, reads one handshake from each and hands
// the connection to serve. closed receives one value per connection that the
// proxy closed.
func startRawChild(t *testing.T, serve func(conn net.Conn, reader *bufio.Reader)) (target string, closed <-chan struct{}) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })
	ended := make(chan struct{}, 16)
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				_ = conn.SetDeadline(time.Now().Add(2 * testWait))
				reader := bufio.NewReader(conn)
				if _, err := http.ReadRequest(reader); err != nil {
					return
				}
				serve(conn, reader)
				if _, err := io.Copy(io.Discard, reader); !isTimeout(err) {
					ended <- struct{}{}
				}
			}()
		}
	}()
	return "ws://" + listener.Addr().String() + "/ws", ended
}

func isTimeout(err error) bool {
	netErr, ok := err.(net.Error)
	return ok && netErr.Timeout()
}

func dialRaw(t *testing.T, server *httptest.Server) (net.Conn, *bufio.Reader) {
	t.Helper()
	conn, err := net.Dial("tcp", server.Listener.Addr().String())
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	require.NoError(t, conn.SetDeadline(time.Now().Add(testWait)))
	return conn, bufio.NewReader(conn)
}

func requireSignal(t *testing.T, signal <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-signal:
	case <-time.After(testWait):
		t.Fatal(what)
	}
}

// requireClosed checks that the proxy ended the client connection.
func requireClosed(t *testing.T, reader *bufio.Reader) {
	t.Helper()
	rest, err := io.ReadAll(reader)
	require.False(t, isTimeout(err), "the client connection stayed open")
	require.Empty(t, string(rest), "the client received more than one answer")
}

func TestWSProxyClosesAfterRefusedHandshake(t *testing.T) {
	const next = "POST /other HTTP/1.1\r\nHost: controller\r\nContent-Length: 0\r\n\r\n"

	for _, test := range []struct {
		name     string
		status   int
		together bool
	}{
		{"forbidden", http.StatusForbidden, false},
		{"forbidden, next request sent with the handshake", http.StatusForbidden, true},
		{"unauthorized", http.StatusUnauthorized, false},
		{"regular response", http.StatusOK, false},
		{"redirect", http.StatusFound, false},
		{"no content", http.StatusNoContent, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			var requests atomic.Int32
			childClosed := make(chan struct{}, 4)
			child := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				w.Header().Set("X-Child", "yes")
				w.Header().Set("Access-Control-Allow-Origin", "child")
				w.Header().Set("Keep-Alive", "timeout=5")
				w.Header().Set("Connection", "X-Hop")
				w.Header().Set("X-Hop", "for the next hop only")
				w.WriteHeader(test.status)
				if test.status != http.StatusNoContent {
					_, _ = io.WriteString(w, "answer of the child")
				}
			}))
			child.Config.ConnState = func(_ net.Conn, state http.ConnState) {
				if state == http.StateClosed {
					childClosed <- struct{}{}
				}
			}
			child.Start()
			t.Cleanup(child.Close)
			frontend := startWSFrontend(t, "ws"+strings.TrimPrefix(child.URL, "http")+"/ws", nil, 0)

			conn, reader := dialRaw(t, frontend)
			first := testHandshake
			if test.together {
				first += next
			}
			_, err := io.WriteString(conn, first)
			require.NoError(t, err)

			response, err := http.ReadResponse(reader, nil)
			require.NoError(t, err)
			body, err := io.ReadAll(response.Body)
			require.NoError(t, err)
			require.Equal(t, test.status, response.StatusCode)
			require.Equal(t, "yes", response.Header.Get("X-Child"))
			require.Equal(t, []string{"child"}, response.Header.Values("Access-Control-Allow-Origin"))
			require.Empty(t, response.Header.Get("Keep-Alive"))
			require.Empty(t, response.Header.Get("X-Hop"))
			require.True(t, response.Close, "the answer must announce that the connection closes")
			if test.status != http.StatusNoContent {
				require.Equal(t, "answer of the child", string(body))
			}

			if !test.together {
				// The connection may already be gone, so the write may fail.
				_, _ = io.WriteString(conn, next)
			}
			requireClosed(t, reader)
			requireSignal(t, childClosed, "the connection to the child stayed open")
			require.EqualValues(t, 1, requests.Load(), "the child received more than the handshake")
		})
	}
}

func TestWSProxyRejectsInvalidAnswers(t *testing.T) {
	for _, test := range []struct {
		name, answer string
	}{
		{"not HTTP", "SSH-2.0-OpenSSH_9.9\r\n"},
		{"invalid status", "HTTP/1.1 abc Nope\r\n\r\n"},
		{"status below 100", "HTTP/1.1 099 Nope\r\n\r\n"},
		{"broken header", "HTTP/1.1 101 Switching Protocols\r\nno colon here\r\n\r\n"},
		{"switch without Upgrade", "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\n\r\n"},
		{"switch without Connection", "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\n\r\n"},
		{"switch to another protocol", "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: h2c\r\n\r\n"},
		{"oversized header", strings.Replace(testSwitchAnswer, "\r\n", "\r\nX-Long: "+strings.Repeat("a", 2*wsProxyMaxAnswerBytes)+"\r\n", 1)},
		{"endless interim answers", strings.Repeat("HTTP/1.1 100 Continue\r\n\r\n", wsProxyMaxAnswerBytes/20)},
	} {
		t.Run(test.name, func(t *testing.T) {
			target, childClosed := startRawChild(t, func(conn net.Conn, _ *bufio.Reader) {
				_, _ = io.WriteString(conn, test.answer)
			})
			conn, reader := dialRaw(t, startWSFrontend(t, target, nil, 0))
			_, err := io.WriteString(conn, testHandshake)
			require.NoError(t, err)

			response, err := http.ReadResponse(reader, nil)
			require.NoError(t, err)
			_, err = io.ReadAll(response.Body)
			require.NoError(t, err)
			require.Equal(t, http.StatusBadGateway, response.StatusCode)
			requireClosed(t, reader)
			requireSignal(t, childClosed, "the connection to the child stayed open")
		})
	}

	t.Run("no answer", func(t *testing.T) {
		target, _ := startRawChild(t, func(conn net.Conn, _ *bufio.Reader) { _ = conn.Close() })
		conn, reader := dialRaw(t, startWSFrontend(t, target, nil, 0))
		_, err := io.WriteString(conn, testHandshake)
		require.NoError(t, err)
		response, err := http.ReadResponse(reader, nil)
		require.NoError(t, err)
		require.Equal(t, http.StatusBadGateway, response.StatusCode)
	})
}

func TestWSProxyRejectsHandshakeWithBody(t *testing.T) {
	var requests atomic.Int32
	child := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { requests.Add(1) }))
	t.Cleanup(child.Close)
	frontend := startWSFrontend(t, "ws"+strings.TrimPrefix(child.URL, "http")+"/ws", nil, 0)

	for _, body := range []string{"Content-Length: 4\r\n\r\nbody", "Transfer-Encoding: chunked\r\n\r\n4\r\nbody\r\n0\r\n\r\n"} {
		conn, reader := dialRaw(t, frontend)
		_, err := io.WriteString(conn, strings.TrimSuffix(testHandshake, "\r\n")+body)
		require.NoError(t, err)
		response, err := http.ReadResponse(reader, nil)
		require.NoError(t, err)
		require.Equal(t, http.StatusBadRequest, response.StatusCode)
	}
	require.Zero(t, requests.Load())
}

func TestWSProxyChildThatNeverAnswers(t *testing.T) {
	t.Run("the wait is limited", func(t *testing.T) {
		t.Parallel()
		target, childClosed := startRawChild(t, func(net.Conn, *bufio.Reader) {})
		conn, reader := dialRaw(t, startWSFrontend(t, target, nil, 200*time.Millisecond))
		_, err := io.WriteString(conn, testHandshake)
		require.NoError(t, err)
		response, err := http.ReadResponse(reader, nil)
		require.NoError(t, err)
		require.Equal(t, http.StatusBadGateway, response.StatusCode)
		requireSignal(t, childClosed, "the connection to the child stayed open")
	})

	t.Run("a client that leaves ends the wait", func(t *testing.T) {
		t.Parallel()
		received := make(chan struct{}, 1)
		target, childClosed := startRawChild(t, func(net.Conn, *bufio.Reader) { received <- struct{}{} })
		conn, _ := dialRaw(t, startWSFrontend(t, target, nil, time.Hour))
		_, err := io.WriteString(conn, testHandshake)
		require.NoError(t, err)
		requireSignal(t, received, "the handshake did not reach the child")
		require.NoError(t, conn.Close())
		requireSignal(t, childClosed, "the connection to the child stayed open")
	})

	t.Run("the status does not wait for the body", func(t *testing.T) {
		t.Parallel()
		statusSeen := make(chan struct{})
		target, _ := startRawChild(t, func(conn net.Conn, _ *bufio.Reader) {
			_, _ = io.WriteString(conn, "HTTP/1.1 403 Forbidden\r\nContent-Length: 4\r\n\r\n")
			<-statusSeen
			_, _ = io.WriteString(conn, "late")
		})
		defer close(statusSeen)
		conn, reader := dialRaw(t, startWSFrontend(t, target, nil, 0))
		_, err := io.WriteString(conn, testHandshake)
		require.NoError(t, err)
		response, err := http.ReadResponse(reader, nil)
		require.NoError(t, err)
		require.Equal(t, http.StatusForbidden, response.StatusCode)
		statusSeen <- struct{}{}
		body, err := io.ReadAll(response.Body)
		require.NoError(t, err)
		require.Equal(t, "late", string(body))
	})

	t.Run("a refusal without end", func(t *testing.T) {
		t.Parallel()
		target, childClosed := startRawChild(t, func(conn net.Conn, _ *bufio.Reader) {
			_, _ = io.WriteString(conn, "HTTP/1.1 403 Forbidden\r\nContent-Length: 1000\r\n\r\npart")
		})
		conn, reader := dialRaw(t, startWSFrontend(t, target, nil, 5*time.Second))
		_, err := io.WriteString(conn, testHandshake)
		require.NoError(t, err)
		response, err := http.ReadResponse(reader, nil)
		require.NoError(t, err)
		require.Equal(t, http.StatusForbidden, response.StatusCode)
		body, err := io.ReadAll(response.Body)
		require.ErrorIs(t, err, io.ErrUnexpectedEOF)
		require.Equal(t, "part", string(body))
		requireSignal(t, childClosed, "the connection to the child stayed open")
	})
}

// TestWSProxyKeepsDataAroundTheAnswer covers data that arrives together with
// the two halves of the handshake and must reach the other side in order.
func TestWSProxyKeepsDataAroundTheAnswer(t *testing.T) {
	first := bytes.Repeat([]byte("first frames "), 1000)
	early := bytes.Repeat([]byte("early client data "), 100)

	for _, test := range []struct {
		name   string
		answer string
	}{
		{"at once", testSwitchAnswer},
		{"after interim answers", "HTTP/1.1 100 Continue\r\n\r\nHTTP/1.1 103 Early Hints\r\nLink: </a>\r\n\r\n" + testSwitchAnswer},
		{"with body framing", strings.Replace(testSwitchAnswer, "\r\n", "\r\nTransfer-Encoding: chunked\r\n", 1)},
	} {
		t.Run(test.name, func(t *testing.T) {
			received := make(chan []byte, 1)
			target, childClosed := startRawChild(t, func(conn net.Conn, reader *bufio.Reader) {
				_, _ = conn.Write(append([]byte(test.answer), first...))
				data := make([]byte, len(early)+len("later"))
				_, _ = io.ReadFull(reader, data)
				received <- data
				_, _ = io.WriteString(conn, "reply")
			})
			conn, reader := dialRaw(t, startWSFrontend(t, target, nil, 0))
			_, err := conn.Write(append([]byte(testHandshake), early...))
			require.NoError(t, err)

			response, err := http.ReadResponse(reader, nil)
			require.NoError(t, err)
			require.Equal(t, http.StatusSwitchingProtocols, response.StatusCode)
			require.Equal(t, "s3pPLMBiTxaQ9kYGzzhZRbK+xOo=", response.Header.Get("Sec-WebSocket-Accept"))
			data := make([]byte, len(first))
			_, err = io.ReadFull(reader, data)
			require.NoError(t, err)
			require.True(t, bytes.Equal(first, data), "the first frames of the child changed")

			_, err = io.WriteString(conn, "later")
			require.NoError(t, err)
			select {
			case data := <-received:
				require.Equal(t, string(early)+"later", string(data))
			case <-time.After(testWait):
				t.Fatal("the client data did not reach the child")
			}
			data = make([]byte, len("reply"))
			_, err = io.ReadFull(reader, data)
			require.NoError(t, err)
			require.Equal(t, "reply", string(data))

			require.NoError(t, conn.Close())
			requireSignal(t, childClosed, "the connection to the child stayed open")
		})
	}
}

// streamingChild upgrades after delay, pushes two lines like a live log and
// then echoes like a terminal. The message "bye" makes it close the stream;
// ended receives the error that ended a stream from the other side.
func streamingChild(delay time.Duration, ended chan<- error) http.Handler {
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }, Subprotocols: []string{"shell"}}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(delay)
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		for line := range 2 {
			if err := conn.WriteMessage(websocket.TextMessage, fmt.Appendf(nil, "line %d", line)); err != nil {
				return
			}
		}
		for {
			kind, message, err := conn.ReadMessage()
			if err != nil {
				ended <- err
				return
			}
			if string(message) == "bye" {
				_ = conn.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(4001, "done"))
				return
			}
			if err := conn.WriteMessage(kind, message); err != nil {
				return
			}
		}
	})
}

func TestWSProxyLongLivedStreams(t *testing.T) {
	const answerTimeout = 5 * time.Second

	for _, scheme := range []string{"ws", "wss verified", "wss unverified"} {
		t.Run(scheme, func(t *testing.T) {
			t.Parallel()
			ended := make(chan error, 8)
			child := httptest.NewUnstartedServer(streamingChild(50*time.Millisecond, ended))
			var tlsConfig *tls.Config
			switch scheme {
			case "ws":
				child.Start()
			case "wss verified":
				child.StartTLS()
				roots := x509.NewCertPool()
				roots.AddCert(child.Certificate())
				tlsConfig = &tls.Config{RootCAs: roots}
			case "wss unverified":
				child.StartTLS()
				tlsConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // the setting under test
			}
			t.Cleanup(child.Close)
			frontend := startWSFrontend(t, "ws"+strings.TrimPrefix(child.URL, "http")+"/ws", tlsConfig, answerTimeout)

			open := func(t *testing.T) *websocket.Conn {
				t.Helper()
				dialer := websocket.Dialer{Subprotocols: []string{"shell"}, HandshakeTimeout: testWait}
				conn, response, err := dialer.Dial("ws"+strings.TrimPrefix(frontend.URL, "http")+"/ws", nil)
				require.NoError(t, err)
				t.Cleanup(func() { _ = conn.Close() })
				require.Equal(t, http.StatusSwitchingProtocols, response.StatusCode)
				require.Equal(t, "shell", conn.Subprotocol())
				require.NoError(t, conn.SetReadDeadline(time.Now().Add(2*testWait)))
				for line := range 2 {
					_, message, err := conn.ReadMessage()
					require.NoError(t, err)
					require.Equal(t, fmt.Sprintf("line %d", line), string(message))
				}
				return conn
			}
			echo := func(t *testing.T, conn *websocket.Conn, kind int, message []byte) {
				t.Helper()
				// Both directions at once, so a large frame cannot stall.
				written := make(chan error, 1)
				go func() { written <- conn.WriteMessage(kind, message) }()
				gotKind, got, err := conn.ReadMessage()
				require.NoError(t, err)
				require.NoError(t, <-written)
				require.Equal(t, kind, gotKind)
				require.True(t, bytes.Equal(message, got), "the message changed")
			}

			t.Run("terminal traffic, an idle pause and a large frame", func(t *testing.T) {
				conn := open(t)
				for i := range 200 {
					echo(t, conn, websocket.TextMessage, fmt.Appendf(nil, "key %d", i))
				}
				// The limit on the handshake must not end an open stream.
				time.Sleep(answerTimeout + 500*time.Millisecond)
				echo(t, conn, websocket.TextMessage, []byte("after the pause"))
				echo(t, conn, websocket.BinaryMessage, bytes.Repeat([]byte{0, 1, 2, 255}, 2<<20))
			})

			t.Run("the client closes", func(t *testing.T) {
				conn := open(t)
				require.NoError(t, conn.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, "")))
				_ = conn.Close()
				for {
					select {
					case err := <-ended:
						// The stream of the subtest above may end here as well.
						if websocket.IsCloseError(err, websocket.CloseNormalClosure) {
							return
						}
					case <-time.After(testWait):
						t.Fatal("the close frame did not reach the child")
					}
				}
			})

			t.Run("the child closes", func(t *testing.T) {
				conn := open(t)
				require.NoError(t, conn.WriteMessage(websocket.TextMessage, []byte("bye")))
				_, _, err := conn.ReadMessage()
				require.True(t, websocket.IsCloseError(err, 4001), "got %v", err)
			})

			t.Run("parallel streams", func(t *testing.T) {
				conns := make([]*websocket.Conn, 20)
				for i := range conns {
					conns[i] = open(t)
				}
				results := make(chan error, len(conns))
				for i, conn := range conns {
					go func() {
						for j := range 50 {
							want := fmt.Sprintf("stream %d message %d", i, j)
							if err := conn.WriteMessage(websocket.TextMessage, []byte(want)); err != nil {
								results <- err
								return
							}
							if _, got, err := conn.ReadMessage(); err != nil || string(got) != want {
								results <- fmt.Errorf("got %q, want %q: %w", got, want, err)
								return
							}
						}
						results <- nil
					}()
				}
				for range conns {
					assert.NoError(t, <-results)
				}
			})
		})
	}

	t.Run("an untrusted certificate is refused", func(t *testing.T) {
		child := httptest.NewTLSServer(streamingChild(0, make(chan error, 1)))
		t.Cleanup(child.Close)
		frontend := startWSFrontend(t, "ws"+strings.TrimPrefix(child.URL, "http")+"/ws", nil, 0)
		_, response, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(frontend.URL, "http")+"/ws", nil)
		require.Error(t, err)
		require.Equal(t, http.StatusBadGateway, response.StatusCode)
	})
}
