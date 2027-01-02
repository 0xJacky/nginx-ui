package middleware_test

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/middleware"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/router"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"
)

// actingGETRoutes change the server although they are GET requests.
var actingGETRoutes = []struct{ route, target string }{
	{"/api/domain/:name/cert", "/api/domain/example.com/cert"},
	{"/api/nodes/:id/domain/:name/cert", "/api/nodes/7/domain/example.com/cert"},
	{"/api/sites/:name/https", "/api/sites/example.com/https"},
}

// actingRoutesFixture mounts the authentication, proxy and guard middleware
// of these routes on a controller and on a child node. The handlers are
// stand-ins that record which instance they ran on.
type actingRoutesFixture struct {
	*relationshipFixture
	controllerURL string

	mu      sync.Mutex
	handled []string
}

func setupActingRoutesFixture(t *testing.T) *actingRoutesFixture {
	t.Helper()
	f := &actingRoutesFixture{relationshipFixture: setupRelationshipFixture(t, router.NodeRouters)}
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	mount := func(instance string) string {
		engine := gin.New()
		engine.GET("/api/config_base_path", middleware.AuthRequired(), func(c *gin.Context) {
			middleware.ConfirmDataDirProtected(c)
			c.Status(http.StatusOK)
		})
		group := engine.Group("", middleware.AuthRequiredWS(), middleware.ProxyWs(), middleware.RequireSecureSession(), middleware.RejectInDemo())
		handler := func(c *gin.Context) {
			f.mu.Lock()
			f.handled = append(f.handled, instance+" "+c.FullPath())
			f.mu.Unlock()
			if conn, err := upgrader.Upgrade(c.Writer, c.Request, nil); err == nil {
				_ = conn.Close()
			}
		}
		for _, acting := range actingGETRoutes {
			group.GET(acting.route, handler)
		}
		server := httptest.NewServer(engine)
		t.Cleanup(server.Close)
		return server.URL
	}
	f.controllerURL = mount("controller")
	childURL := mount("child")
	require.NoError(t, f.db.Model(&model.Node{}).Where("id = ?", f.pairedNodeID).Update("url", childURL).Error)
	return f
}

// open starts a WebSocket on the controller and returns the status and body
// of the handshake and the handlers it reached.
func (f *actingRoutesFixture) open(t *testing.T, target, token string, nodeID uint64) (status int, body string, handled []string) {
	t.Helper()
	f.mu.Lock()
	f.handled = nil
	f.mu.Unlock()
	query := url.Values{"token": {base64.RawURLEncoding.EncodeToString([]byte(token))}}
	if nodeID != 0 {
		query.Set("x_node_id", strconv.FormatUint(nodeID, 10))
	}
	conn, response, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(f.controllerURL, "http")+target+"?"+query.Encode(), nil)
	if err == nil {
		// The stand-in closes the connection, after which it has recorded itself.
		_, _, _ = conn.ReadMessage()
		_ = conn.Close()
	}
	require.NotNil(t, response, "%v", err)
	content := make([]byte, 512)
	n, _ := response.Body.Read(content)
	f.mu.Lock()
	defer f.mu.Unlock()
	return response.StatusCode, string(content[:n]), append([]string(nil), f.handled...)
}

// GET routes that change the server need the write scope, whichever node the
// request selects.
func TestActingGETRoutesNeedWriteScope(t *testing.T) {
	f := setupActingRoutesFixture(t)
	for _, acting := range actingGETRoutes {
		for _, node := range []struct {
			instance string
			id       uint64
		}{{"controller", 0}, {"child", f.pairedNodeID}} {
			t.Run(node.instance+" "+acting.route, func(t *testing.T) {
				status, body, handled := f.open(t, acting.target, f.readToken, node.id)
				require.Equal(t, http.StatusForbidden, status)
				require.JSONEq(t, `{"message":"Authorization failed"}`, body)
				require.Empty(t, handled)

				status, _, handled = f.open(t, acting.target, f.writeToken, node.id)
				require.Equal(t, http.StatusSwitchingProtocols, status)
				require.Equal(t, []string{node.instance + " " + acting.route}, handled)
			})
		}
	}
}

// The stand-ins above carry the guards the routes are registered with.
func TestActingGETRoutesAreRegisteredWithTheirGuards(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var names []string
	engine := gin.New()
	group := engine.Group("/api", func(c *gin.Context) {
		names = c.HandlerNames()
		c.Abort()
	})
	for _, register := range router.ProxiedWebSocketRouters {
		register(group)
	}
	for _, acting := range actingGETRoutes {
		names = nil
		engine.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, acting.target, nil))
		require.Len(t, names, 4, acting.route)
		require.Contains(t, names[1], "middleware.RequireSecureSession.", acting.route)
		require.Contains(t, names[2], "middleware.RejectInDemo.", acting.route)
	}
}
