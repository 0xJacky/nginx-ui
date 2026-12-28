package middleware

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// IsWebSocketUpgrade reports whether the request asks to switch to the
// WebSocket protocol. Connection and Upgrade may each arrive on several
// lines and as comma-separated lists, and every element of every line
// counts: the node proxy, httputil.ReverseProxy and the gorilla upgrader all
// read every Connection line, so reading only the first one would classify a
// request differently from them.
func IsWebSocketUpgrade(r *http.Request) bool {
	return upgradesToWebSocket(r.Header)
}

// ForWebSocketUpgrade picks a middleware per request: upgrade requests run
// upgrade, every other request runs regular. It lets one route serve both
// header authenticated calls and browser WebSockets, which can only carry
// their credentials in the query string.
func ForWebSocketUpgrade(upgrade, regular gin.HandlerFunc) gin.HandlerFunc {
	return func(c *gin.Context) {
		if IsWebSocketUpgrade(c.Request) {
			upgrade(c)
			return
		}
		regular(c)
	}
}

// RequireWebSocketOrigin rejects an upgrade from an origin the host does not
// trust, the check the host's own WebSocket handlers run when they upgrade.
// Routes that proxy the upgrade elsewhere never upgrade themselves, so they
// need it as a middleware, after the authentication and before the proxy: an
// authenticated node may send any origin, since it relays the one of a browser.
func RequireWebSocketOrigin() gin.HandlerFunc {
	return func(c *gin.Context) {
		if !CheckWebSocketOrigin(c.Request) {
			c.AbortWithStatus(http.StatusForbidden)
			return
		}
		c.Next()
	}
}
