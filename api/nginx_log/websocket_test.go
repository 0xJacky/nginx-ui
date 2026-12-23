package nginx_log

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/helper"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"
)

const keepaliveTestTimeout = 5 * time.Second

func useShortKeepalive(t *testing.T) helper.WebSocketKeepaliveConfig {
	t.Helper()

	cfg := helper.WebSocketKeepaliveConfig{
		PingPeriod: 50 * time.Millisecond,
		PongWait:   500 * time.Millisecond,
		WriteWait:  250 * time.Millisecond,
	}
	previous := helper.WebSocketKeepaliveDefaults
	helper.WebSocketKeepaliveDefaults = cfg
	t.Cleanup(func() { helper.WebSocketKeepaliveDefaults = previous })
	return cfg
}

// startLogServer serves Log and closes the returned channel once the handler
// has returned.
func startLogServer(t *testing.T) (string, http.Header, <-chan struct{}) {
	t.Helper()

	gin.SetMode(gin.TestMode)
	exited := make(chan struct{})
	router := gin.New()
	router.GET("/nginx_log", func(c *gin.Context) {
		defer close(exited)
		Log(c)
	})
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)

	url := "ws" + strings.TrimPrefix(server.URL, "http") + "/nginx_log"
	return url, http.Header{"Origin": {server.URL}}, exited
}

func dialLog(t *testing.T, url string, header http.Header, answerPings bool) (*websocket.Conn, <-chan struct{}) {
	t.Helper()

	ws, _, err := websocket.DefaultDialer.Dial(url, header)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ws.Close() })

	pings := make(chan struct{}, 1024)
	ws.SetPingHandler(func(data string) error {
		select {
		case pings <- struct{}{}:
		default:
		}
		if !answerPings {
			return nil
		}
		return ws.WriteControl(websocket.PongMessage, []byte(data), time.Now().Add(time.Second))
	})
	go func() {
		for {
			if _, _, err := ws.ReadMessage(); err != nil {
				return
			}
		}
	}()

	return ws, pings
}

func TestLogWebSocketReleasesPeerThatStopsAnsweringPings(t *testing.T) {
	useShortKeepalive(t)
	url, header, exited := startLogServer(t)
	dialLog(t, url, header, false)

	select {
	case <-exited:
	case <-time.After(keepaliveTestTimeout):
		t.Fatal("log handler outlived a peer that stopped answering pings")
	}
}

func TestLogWebSocketKeepsIdleResponsivePeer(t *testing.T) {
	cfg := useShortKeepalive(t)
	url, header, exited := startLogServer(t)
	ws, pings := dialLog(t, url, header, true)

	idlePings := int(2*cfg.PongWait/cfg.PingPeriod) + 1
	timeout := time.After(keepaliveTestTimeout)
	for i := 0; i < idlePings; i++ {
		select {
		case <-pings:
		case <-exited:
			t.Fatalf("handler exited after %d of %d pings", i, idlePings)
		case <-timeout:
			t.Fatalf("saw %d of %d pings", i, idlePings)
		}
	}

	message := websocket.FormatCloseMessage(websocket.CloseNormalClosure, "")
	if err := ws.WriteControl(websocket.CloseMessage, message, time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	select {
	case <-exited:
	case <-time.After(keepaliveTestTimeout):
		t.Fatal("log handler did not exit after a normal close")
	}
}

func TestTailNginxLogStopsWithSession(t *testing.T) {
	done := make(chan struct{})
	returned := make(chan struct{})
	errChan := make(chan error, 2)

	// No control message ever arrives, as when the peer vanishes before
	// choosing a log. The tail goroutine must not wait for one forever.
	go func() {
		defer close(returned)
		tailNginxLog(done, nil, make(chan controlStruct), errChan, feedPolicy{})
	}()

	close(done)
	select {
	case <-returned:
	case <-time.After(keepaliveTestTimeout):
		t.Fatal("tail goroutine leaked after the session ended")
	}
}

func TestHandleLogControlStopsWithSession(t *testing.T) {
	useShortKeepalive(t)

	done := make(chan struct{})
	returned := make(chan struct{})
	errChan := make(chan error, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(returned)
		ws, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer ws.Close()

		keepalive := helper.StartWebSocketKeepalive(ws)
		defer keepalive.Stop()
		// Nobody drains controlChan, as when the tail goroutine already quit.
		handleLogControl(done, keepalive, make(chan controlStruct), errChan)
	}))
	t.Cleanup(server.Close)

	ws, _ := dialLog(t, "ws"+strings.TrimPrefix(server.URL, "http"), nil, true)
	if err := ws.WriteJSON(controlStruct{Type: "access"}); err != nil {
		t.Fatal(err)
	}

	close(done)
	select {
	case <-returned:
	case <-time.After(keepaliveTestTimeout):
		t.Fatal("control goroutine stayed blocked on a control nobody reads")
	}
	select {
	case err := <-errChan:
		t.Fatalf("session end reported %v", err)
	default:
	}
}

func dialLogSession(t *testing.T, url string, header http.Header) (*websocket.Conn, <-chan string) {
	t.Helper()
	ws, _, err := websocket.DefaultDialer.Dial(url, header)
	require.NoError(t, err)
	t.Cleanup(func() { _ = ws.Close() })

	frames := make(chan string, 32)
	go func() {
		defer close(frames)
		for {
			_, payload, err := ws.ReadMessage()
			if err != nil {
				return
			}
			frames <- string(payload)
		}
	}()
	return ws, frames
}

func selectLogFile(t *testing.T, ws *websocket.Conn, path string) {
	t.Helper()
	control, err := json.Marshal(controlStruct{Path: path})
	require.NoError(t, err)
	require.NoError(t, ws.WriteMessage(websocket.TextMessage, control))
}

func waitForFrame(t *testing.T, frames <-chan string) string {
	t.Helper()
	select {
	case frame, ok := <-frames:
		require.True(t, ok, "websocket closed before expected log line arrived")
		return frame
	case <-time.After(keepaliveTestTimeout):
		t.Fatal("timed out waiting for log line")
		return ""
	}
}

func appendToLog(t *testing.T, path, content string) {
	t.Helper()
	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	require.NoError(t, err)
	defer file.Close()
	_, err = file.WriteString(content)
	require.NoError(t, err)
}

func TestLocalLogFollowsAppendedLines(t *testing.T) {
	useShortKeepalive(t)
	files := setupSecretLogDir(t)
	url, header, exited := startLogServer(t)

	ws, frames := dialLogSession(t, url, header)
	selectLogFile(t, ws, files.accessLog)
	// Give the handler time to open the file and seek to EOF.
	time.Sleep(150 * time.Millisecond)

	requireAppendedLines(t, frames, files.accessLog, func() { time.Sleep(50 * time.Millisecond) })

	_ = ws.Close()
	select {
	case <-exited:
	case <-time.After(keepaliveTestTimeout):
		t.Fatal("log handler did not exit after close")
	}
}

// requireAppendedLines appends a partial line to the followed log at path,
// then finishes it with CRLF, followed by a second line. settle waits until
// the feed has read what was appended. Both lines must arrive without their
// line endings.
func requireAppendedLines(t *testing.T, frames <-chan string, path string, settle func()) {
	t.Helper()
	appendToLog(t, path, "first ")
	settle()
	appendToLog(t, path, "line\r\nsecond line\n")

	require.Equal(t, "first line", waitForFrame(t, frames))
	require.Equal(t, "second line", waitForFrame(t, frames))
}

func TestLocalLogFollowsCopyTruncateRotation(t *testing.T) {
	useShortKeepalive(t)
	files := setupSecretLogDir(t)
	url, header, exited := startLogServer(t)

	ws, frames := dialLogSession(t, url, header)
	selectLogFile(t, ws, files.accessLog)
	time.Sleep(150 * time.Millisecond)

	appendToLog(t, files.accessLog, "before truncate with enough bytes to exceed post-truncate size\n")
	require.Equal(t, "before truncate with enough bytes to exceed post-truncate size", waitForFrame(t, frames))

	require.NoError(t, os.Truncate(files.accessLog, 0))
	time.Sleep(100 * time.Millisecond)
	appendToLog(t, files.accessLog, "after truncate\n")

	require.Equal(t, "after truncate", waitForFrame(t, frames))

	_ = ws.Close()
	select {
	case <-exited:
	case <-time.After(keepaliveTestTimeout):
		t.Fatal("log handler did not exit after close")
	}
}

func TestLocalLogFollowsRenameRecreateRotation(t *testing.T) {
	useShortKeepalive(t)
	files := setupSecretLogDir(t)
	url, header, exited := startLogServer(t)

	ws, frames := dialLogSession(t, url, header)
	selectLogFile(t, ws, files.accessLog)
	time.Sleep(150 * time.Millisecond)

	appendToLog(t, files.accessLog, "before rotate\n")
	require.Equal(t, "before rotate", waitForFrame(t, frames))

	rotatedPath := filepath.Join(files.root, "access.log.1")
	require.NoError(t, os.Rename(files.accessLog, rotatedPath))
	require.NoError(t, os.WriteFile(files.accessLog, []byte("after rotate line 1\n"), 0o600))

	require.Equal(t, "after rotate line 1", waitForFrame(t, frames))

	appendToLog(t, files.accessLog, "after rotate line 2\n")
	require.Equal(t, "after rotate line 2", waitForFrame(t, frames))

	_ = ws.Close()
	select {
	case <-exited:
	case <-time.After(keepaliveTestTimeout):
		t.Fatal("log handler did not exit after close")
	}
}

func TestLocalLogSwitchesFilesOnControlMessage(t *testing.T) {
	useShortKeepalive(t)
	files := setupSecretLogDir(t)
	secondLog := filepath.Join(files.root, "second.log")
	require.NoError(t, os.WriteFile(secondLog, []byte("existing second log line\n"), 0o600))

	url, header, exited := startLogServer(t)
	ws, frames := dialLogSession(t, url, header)

	selectLogFile(t, ws, files.accessLog)
	time.Sleep(150 * time.Millisecond)
	appendToLog(t, files.accessLog, "from first log\n")
	require.Equal(t, "from first log", waitForFrame(t, frames))

	// Switch to second.log and verify writes to the first log are no longer streamed.
	selectLogFile(t, ws, secondLog)
	time.Sleep(150 * time.Millisecond)

	appendToLog(t, files.accessLog, "ignored first log line\n")
	appendToLog(t, secondLog, "from second log\n")
	require.Equal(t, "from second log", waitForFrame(t, frames))

	_ = ws.Close()
	select {
	case <-exited:
	case <-time.After(keepaliveTestTimeout):
		t.Fatal("log handler did not exit after close")
	}
}

// testLogLineCap is the line cap of the tests that set one, see
// useMaxLogLineBytes.
const testLogLineCap = 16

// useMaxLogLineBytes caps the lines of the feeds started from now on at limit
// bytes until the test ends.
func useMaxLogLineBytes(t *testing.T, limit int) {
	t.Helper()
	previous := maxLogLineBytes
	maxLogLineBytes = limit
	t.Cleanup(func() { maxLogLineBytes = previous })
}

func TestLocalLogBoundsUnterminatedLineBufferAndPreservesCRLFBoundaries(t *testing.T) {
	useShortKeepalive(t)
	useMaxLogLineBytes(t, testLogLineCap)

	files := setupSecretLogDir(t)
	url, header, exited := startLogServer(t)

	ws, frames := dialLogSession(t, url, header)
	selectLogFile(t, ws, files.accessLog)
	time.Sleep(150 * time.Millisecond)

	requireBoundedLines(t, frames, files.accessLog, func() { time.Sleep(100 * time.Millisecond) })

	_ = ws.Close()
	select {
	case <-exited:
	case <-time.After(keepaliveTestTimeout):
		t.Fatal("log handler did not exit after close")
	}
}

// requireBoundedLines appends to the followed log at path, whose feed caps
// lines at testLogLineCap bytes. settle waits until the feed has read what was
// appended.
func requireBoundedLines(t *testing.T, frames <-chan string, path string, settle func()) {
	t.Helper()
	// Unterminated overlong line exceeding the line cap must be chunked immediately
	// without waiting for a newline.
	chunkA := strings.Repeat("a", testLogLineCap)
	chunkB := strings.Repeat("b", testLogLineCap)
	appendToLog(t, path, chunkA+chunkB+"tail")
	require.Equal(t, chunkA, waitForFrame(t, frames))
	require.Equal(t, chunkB, waitForFrame(t, frames))

	// Finish the remaining "tail" segment.
	appendToLog(t, path, "\n")
	require.Equal(t, "tail", waitForFrame(t, frames))

	// CRLF at maxLineBytes-1 and maxLineBytes boundaries must not produce spurious empty lines.
	x15 := strings.Repeat("x", testLogLineCap-1)
	y16 := strings.Repeat("y", testLogLineCap)
	appendToLog(t, path, x15+"\r\n"+y16+"\r\n"+"after-crlf\n")
	require.Equal(t, x15, waitForFrame(t, frames))
	require.Equal(t, y16, waitForFrame(t, frames))
	require.Equal(t, "after-crlf", waitForFrame(t, frames))

	// CRLF straddling two writes right at maxLineBytes must also not emit an empty line.
	z16 := strings.Repeat("z", testLogLineCap)
	appendToLog(t, path, z16+"\r")
	settle()
	appendToLog(t, path, "\nafter-split-crlf\n")
	require.Equal(t, z16, waitForFrame(t, frames))
	require.Equal(t, "after-split-crlf", waitForFrame(t, frames))
}

func TestLocalLogFlushesPartialLastLineOnRenameRotation(t *testing.T) {
	useShortKeepalive(t)
	files := setupSecretLogDir(t)
	url, header, exited := startLogServer(t)

	ws, frames := dialLogSession(t, url, header)
	selectLogFile(t, ws, files.accessLog)
	time.Sleep(150 * time.Millisecond)

	// Append a trailing line without '\n' right before rename/create rotation.
	appendToLog(t, files.accessLog, "final partial line before rename")
	time.Sleep(100 * time.Millisecond)

	rotatedPath := filepath.Join(files.root, "access.log.1")
	require.NoError(t, os.Rename(files.accessLog, rotatedPath))
	require.NoError(t, os.WriteFile(files.accessLog, []byte("first line after rename\n"), 0o600))

	require.Equal(t, "final partial line before rename", waitForFrame(t, frames))
	require.Equal(t, "first line after rename", waitForFrame(t, frames))

	_ = ws.Close()
	select {
	case <-exited:
	case <-time.After(keepaliveTestTimeout):
		t.Fatal("log handler did not exit after close")
	}
}

func TestLocalLogFlushesPartialLastLineOnCopyTruncateRotation(t *testing.T) {
	useShortKeepalive(t)
	files := setupSecretLogDir(t)
	url, header, exited := startLogServer(t)

	ws, frames := dialLogSession(t, url, header)
	selectLogFile(t, ws, files.accessLog)
	time.Sleep(150 * time.Millisecond)

	requirePartialLineSentOnTruncation(t, frames, files.accessLog, func() { time.Sleep(150 * time.Millisecond) })

	_ = ws.Close()
	select {
	case <-exited:
	case <-time.After(keepaliveTestTimeout):
		t.Fatal("log handler did not exit after close")
	}
}

// requirePartialLineSentOnTruncation appends a line without its end to the
// followed log at path and truncates the log once the feed has read it, which
// settle waits for. The line must still arrive, before the first line written
// after the truncation.
func requirePartialLineSentOnTruncation(t *testing.T, frames <-chan string, path string, settle func()) {
	t.Helper()
	partialLine := "buffered partial line before truncate that exceeds post-truncate size"
	appendToLog(t, path, partialLine)
	// Allow the tailer to read the partial line into pending and advance offset.
	settle()

	require.NoError(t, os.Truncate(path, 0))
	settle()
	appendToLog(t, path, "after truncate\n")

	require.Equal(t, partialLine, waitForFrame(t, frames))
	require.Equal(t, "after truncate", waitForFrame(t, frames))
}
