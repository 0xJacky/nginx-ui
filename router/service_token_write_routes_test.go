//go:build unembed

package router

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/middleware"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	cosyRouter "github.com/uozi-tech/cosy/router"
)

// guardedReads are the GET routes that carry a guard and change nothing. They
// were reviewed one by one: add a route here only if a request to it leaves
// the server as it was. Their guards still decide about a service token.
var guardedReads = []string{
	// Lists what a stored storage credential can see.
	"GET /api/auto_backup/:id/stored",
	// Finds the places a certificate could be replaced in.
	"GET /api/certs/:id/replace_targets",
	// Completes code and answers on the same connection.
	"GET /api/code_completion",
	// Reports how a batch another request started ended.
	"GET /api/config_sync_batch/:id",
	// Renders the host setup files, reads a public key and looks for SSH
	// servers.
	"GET /api/host/setup/preview",
	"GET /api/host/setup/publickey",
	"GET /api/host/setup/ssh-targets",
	// Shows assistant conversations.
	"GET /api/llm_sessions",
	"GET /api/llm_sessions/:session_id",
	// Only the authenticated controller may read its forwarding queue.
	"GET /api/node/inspect/queue",
}

const guardProbeHeader = "X-Test-Guard-Probe"

// guardProbe builds the production router once more, with a middleware in
// front that can report the guards of a route instead of serving it.
func guardProbe(t *testing.T) func(route gin.RouteInfo) bool {
	t.Helper()
	var names []string
	cosyRouter.Init()
	cosyRouter.GetEngine().Use(func(c *gin.Context) {
		if c.GetHeader(guardProbeHeader) != "" {
			names = c.HandlerNames()
			c.AbortWithStatus(http.StatusNoContent)
		}
	})
	InitRouter()

	return func(route gin.RouteInfo) bool {
		names = nil
		request := httptest.NewRequest(route.Method, requestPath(route.Path), nil)
		request.Header.Set(guardProbeHeader, "1")
		require.Equal(t, http.StatusNoContent, serveRequest(request).Code, route.Path)
		require.NotEmpty(t, names, route.Path)
		for _, name := range names {
			if strings.Contains(name, "/internal/middleware.Require") || strings.Contains(name, "/internal/middleware.RejectInDemo.") {
				return true
			}
		}
		return false
	}
}

// refusedByScope reports whether authentication refuses an api:read token on
// a route, before any guard of the route runs, on this node and for another.
func refusedByScope(route gin.RouteInfo, token string) bool {
	for _, node := range []string{"", "7"} {
		response := serveWithNode(route.Method, requestPath(route.Path), token, node)
		if response.Code != http.StatusForbidden || !strings.Contains(response.Body.String(), `"Authorization failed"`) {
			return false
		}
	}
	return true
}

// undecidedGuardedReads returns the guarded routes an api:read token may call
// by their method, but that neither need the write scope nor were reviewed as
// changing nothing.
func undecidedGuardedReads(isGuarded func(gin.RouteInfo) bool, readToken string) (undecided []string, guarded int) {
	reviewed := asSet(guardedReads)
	for _, route := range cosyRouter.GetEngine().Routes() {
		switch route.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
		default:
			continue
		}
		if !isGuarded(route) {
			continue
		}
		guarded++
		if name := route.Method + " " + route.Path; !reviewed[name] && !refusedByScope(route, readToken) {
			undecided = append(undecided, name)
		}
	}
	return undecided, guarded
}

// The scope of a token is decided before the guards of a route run. A GET
// route that carries one has to be in serviceTokenWriteGETPaths of the
// middleware package or, when it changes nothing, in guardedReads.
func TestGuardedGETRoutesNeedWriteScope(t *testing.T) {
	credentials := debugRouteCredentials(t)
	// No guarded handler runs: RejectInDemo refuses everybody, and the other
	// guards refuse a read token.
	originalDemo := settings.NodeSettings.Demo
	settings.NodeSettings.Demo = true
	t.Cleanup(func() { settings.NodeSettings.Demo = originalDemo })

	isGuarded := guardProbe(t)
	undecided, guarded := undecidedGuardedReads(isGuarded, credentials["api:read"])
	assert.Empty(t, undecided, "decide whether these routes act on something: list them in serviceTokenWriteGETPaths or in guardedReads")
	assert.Greater(t, guarded, len(guardedReads))

	registered := map[string]gin.RouteInfo{}
	for _, route := range cosyRouter.GetEngine().Routes() {
		registered[route.Method+" "+route.Path] = route
	}
	for _, name := range guardedReads {
		route, ok := registered[name]
		if assert.True(t, ok, "%s is not registered", name) {
			assert.True(t, isGuarded(route), "%s carries no guard any more", name)
			assert.False(t, refusedByScope(route, credentials["api:read"]), "%s needs the write scope, remove it from guardedReads", name)
		}
	}
	for _, name := range actingReads {
		route, ok := registered[name]
		if assert.True(t, ok, "%s is not registered", name) {
			assert.True(t, refusedByScope(route, credentials["api:read"]), "%s acts on something, list it in serviceTokenWriteGETPaths", name)
		}
	}
}

// A guarded GET route nobody decided about is reported, on the groups for
// plain requests and for WebSockets.
func TestGuardedGETRouteWithoutDecisionIsReported(t *testing.T) {
	credentials := debugRouteCredentials(t)
	originalDemo, originalHTTP, originalWS := settings.NodeSettings.Demo, ProxiedRouters, ProxiedWebSocketRouters
	settings.NodeSettings.Demo = true
	t.Cleanup(func() {
		settings.NodeSettings.Demo, ProxiedRouters, ProxiedWebSocketRouters = originalDemo, originalHTTP, originalWS
	})
	handler := func(c *gin.Context) { c.Status(http.StatusNoContent) }
	ProxiedRouters = append(append([]func(*gin.RouterGroup){}, originalHTTP...), func(g *gin.RouterGroup) {
		g.GET("test_added/:name/run", middleware.RequireSecureSession(), handler)
		g.GET("test_added/:name", handler)
		g.HEAD("test_added", middleware.RequireSecureSession(), handler)
	})
	ProxiedWebSocketRouters = append(append([]func(*gin.RouterGroup){}, originalWS...), func(g *gin.RouterGroup) {
		g.Group("", middleware.RejectInDemo()).GET("test_added_ws", handler)
	})

	undecided, _ := undecidedGuardedReads(guardProbe(t), credentials["api:read"])
	assert.ElementsMatch(t, []string{"GET /api/test_added/:name/run", "HEAD /api/test_added", "GET /api/test_added_ws"}, undecided)
}

// InitRouter hands the registered routes to the node proxy, which refuses a
// name that reads as another one of them to a read-only token. Node 7 does not
// exist, so a request that passes the check ends there.
func TestNodeProxyKnowsTheRegisteredRoutes(t *testing.T) {
	credentials := debugRouteCredentials(t)
	for target, refused := range map[string]bool{
		"/api/sites/a%252fhttps":  true,
		"/api/sites/a%252fb":      false,
		"/api/sites/example.com":  false,
		"/api/streams/a%252fb":    false,
		"/api/streams/100%25.com": false,
	} {
		response := serveWithNode(http.MethodGet, target, credentials["api:read"], "7")
		if refused {
			assert.Equal(t, http.StatusBadRequest, response.Code, target)
			assert.Contains(t, response.Body.String(), `"code":40003`, target)
		} else {
			assert.Equal(t, http.StatusServiceUnavailable, response.Code, target)
		}
	}
}
