//go:build unembed

package router

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestPluginWebSocketNeedsWriteScope checks the production route: a read-only
// service token reaches a plugin with a plain GET, but its WebSocket handshake
// is refused before the request is forwarded. No plugin is installed, so a
// request that passes authentication ends in 404.
func TestPluginWebSocketNeedsWriteScope(t *testing.T) {
	credentials := debugRouteCredentials(t)

	const target = "/api/plugins/com.example.plugin/http/events"
	handshake := func(credential string) int {
		request := newWebSocketUpgradeRequest(target, "http://example.com")
		request.Header.Set("Authorization", "Bearer "+credential)
		return serveRequest(request).Code
	}

	assert.Equal(t, http.StatusForbidden, handshake(credentials["api:read"]))
	assert.Equal(t, http.StatusNotFound, handshake(credentials["api:write"]))
	assert.Equal(t, http.StatusNotFound, handshake(credentials["interactive"]))
	assert.Equal(t, http.StatusNotFound, serveAuthenticated(http.MethodGet, target, credentials["api:read"]).Code)
}
