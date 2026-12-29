package mcp

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// A reverse proxy on the same host reaches Nginx UI over loopback and passes on
// the public host name, as the Nginx of the official Docker image does.
func TestMCPAcceptsPublicHostNamesOverLoopback(t *testing.T) {
	router, token, _ := setupMCPSecurityRouter(t)
	server := httptest.NewServer(router)
	defer server.Close()

	request := func(ctx context.Context, method, path, body, authorization string) *http.Response {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, method, server.URL+path, bytes.NewBufferString(body))
		require.NoError(t, err)
		req.Host = "nginx-ui.example.com"
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		if authorization != "" {
			req.Header.Set("Authorization", authorization)
		}
		response, err := server.Client().Do(req)
		require.NoError(t, err)
		t.Cleanup(func() { _ = response.Body.Close() })
		return response
	}
	initialize := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`

	t.Run("streamable HTTP", func(t *testing.T) {
		response := request(t.Context(), http.MethodPost, "/mcp", initialize, "Bearer "+token)
		body, err := io.ReadAll(response.Body)
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, response.StatusCode, string(body))
		require.Contains(t, string(body), "serverInfo")
	})

	t.Run("SSE", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		stream := request(ctx, http.MethodGet, "/mcp", "", "Bearer "+token)
		require.Equal(t, http.StatusOK, stream.StatusCode)
		require.Equal(t, "no", stream.Header.Get("X-Accel-Buffering"), "Nginx would hold the events back")

		var endpoint string
		lines := bufio.NewScanner(stream.Body)
		for endpoint == "" && lines.Scan() {
			endpoint, _ = strings.CutPrefix(lines.Text(), "data: ")
			if !strings.HasPrefix(endpoint, "/mcp_message") {
				endpoint = ""
			}
		}
		require.NotEmpty(t, endpoint, "the stream did not name its message endpoint")

		message := request(ctx, http.MethodPost, endpoint, initialize, "Bearer "+token)
		require.Equal(t, http.StatusAccepted, message.StatusCode)
	})

	// The credential is what keeps a page rebound to this address out.
	t.Run("without a credential", func(t *testing.T) {
		response := request(t.Context(), http.MethodPost, "/mcp", initialize, "")
		body, err := io.ReadAll(response.Body)
		require.NoError(t, err)
		require.Equal(t, http.StatusForbidden, response.StatusCode)
		require.JSONEq(t, `{"message":"Authorization failed"}`, string(body))
	})
}
