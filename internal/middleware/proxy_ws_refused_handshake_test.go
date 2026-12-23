package middleware_test

import (
	"bufio"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestWebSocketProxyClosesAfterRefusedHandshake drives the routes the web UI
// uses with a child that refuses every handshake. The caller gets the status
// of the child, and the connection ends without carrying another request.
func TestWebSocketProxyClosesAfterRefusedHandshake(t *testing.T) {
	f := setupProxyCredentialFixture(t, func(r *recordingChild) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			r.record(req, false)
			http.Error(w, "refused", http.StatusForbidden)
		})
	})

	// handshake sends a handshake and returns the answer.
	handshake := func(t *testing.T, path string, query url.Values, origin string) (*http.Response, net.Conn, *bufio.Reader) {
		t.Helper()
		conn, err := net.Dial("tcp", f.server.Listener.Addr().String())
		require.NoError(t, err)
		t.Cleanup(func() { _ = conn.Close() })
		require.NoError(t, conn.SetDeadline(time.Now().Add(10*time.Second)))
		_, err = io.WriteString(conn, "GET "+path+"?"+query.Encode()+" HTTP/1.1\r\nHost: "+f.server.Listener.Addr().String()+
			"\r\nCookie: "+f.cookie+"\r\nOrigin: "+origin+"\r\nConnection: Upgrade\r\nUpgrade: websocket\r\nSec-WebSocket-Version: 13\r\n"+
			"Sec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\n\r\n")
		require.NoError(t, err)
		reader := bufio.NewReader(conn)
		response, err := http.ReadResponse(reader, nil)
		require.NoError(t, err)
		_, err = io.ReadAll(response.Body)
		require.NoError(t, err)
		return response, conn, reader
	}

	for _, node := range []struct {
		name string
		id   uint64
	}{{"paired", f.pairedNodeID}, {"legacy", f.legacyNodeID}} {
		for _, path := range []string{"/api/analytic", "/api/nginx_log", "/api/pty", "/api/plugins/demo/http/feed"} {
			query := func() url.Values {
				return url.Values{
					"token":               {f.shortToken},
					"X-Secure-Session-ID": {f.secureSession},
					"x_node_id":           {strconv.FormatUint(node.id, 10)},
				}
			}
			t.Run(node.name+path, func(t *testing.T) {
				before := len(f.child.all())
				response, conn, reader := handshake(t, path, query(), f.server.URL)
				require.Equal(t, http.StatusForbidden, response.StatusCode)
				require.True(t, response.Close, "the answer must announce that the connection closes")
				// The connection may already be gone, so the write may fail.
				_, _ = io.WriteString(conn, "GET /other HTTP/1.1\r\nHost: controller\r\n\r\n")
				rest, _ := io.ReadAll(reader)
				require.Empty(t, string(rest), "the connection carried another answer")
				seen := f.child.all()[before:]
				require.Len(t, seen, 1, "the child received more than the handshake")
				require.Equal(t, path, seen[0].Path)
				requireNodeCredential(t, f, node.id, seen[0])
			})

			t.Run(node.name+path+" without a valid token", func(t *testing.T) {
				before := len(f.child.all())
				values := query()
				values.Set("token", "invalid")
				response, _, _ := handshake(t, path, values, f.server.URL)
				require.GreaterOrEqual(t, response.StatusCode, http.StatusBadRequest)
				require.Len(t, f.child.all(), before, "an unauthenticated handshake reached the child")
			})
		}

		t.Run(node.name+" foreign origin", func(t *testing.T) {
			before := len(f.child.all())
			response, _, _ := handshake(t, "/api/plugins/demo/http/feed", url.Values{
				"token":     {f.shortToken},
				"x_node_id": {strconv.FormatUint(node.id, 10)},
			}, "https://elsewhere.example")
			require.Equal(t, http.StatusForbidden, response.StatusCode)
			require.Len(t, f.child.all(), before, "a handshake from a foreign origin reached the child")
		})
	}
}
