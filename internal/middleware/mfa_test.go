package middleware

import (
	"bufio"
	"net"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/user"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type hijackableTestWriter struct {
	gin.ResponseWriter
	conn net.Conn
	rw   *bufio.ReadWriter
}

func (h *hijackableTestWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return h.conn, h.rw, nil
}

func TestMFAResponseWriterHijackTracksUserWithoutMFA(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	serverConn, clientConn := net.Pipe()
	t.Cleanup(func() {
		_ = serverConn.Close()
		_ = clientConn.Close()
	})

	rw := bufio.NewReadWriter(bufio.NewReader(serverConn), bufio.NewWriter(serverConn))
	w := &mfaResponseWriter{
		ResponseWriter: &hijackableTestWriter{
			ResponseWriter: c.Writer,
			conn:           serverConn,
			rw:             rw,
		},
		user: &model.User{
			Model:      model.Model{ID: 9901},
			MFAVersion: 1,
		},
	}

	tracked, gotRW, err := w.Hijack()
	require.NoError(t, err)
	require.Equal(t, rw, gotRW)
	t.Cleanup(func() { _ = tracked.Close() })

	// Connection must remain tracked for in-process CloseMFAConnections even without MFA polling.
	user.CloseMFAConnections(9901)

	require.Eventually(t, func() bool {
		_ = clientConn.SetReadDeadline(time.Now().Add(20 * time.Millisecond))
		var buf [1]byte
		_, readErr := clientConn.Read(buf[:])
		if netErr, ok := readErr.(net.Error); ok && netErr.Timeout() {
			return false
		}
		return readErr != nil
	}, time.Second, 10*time.Millisecond)
}
