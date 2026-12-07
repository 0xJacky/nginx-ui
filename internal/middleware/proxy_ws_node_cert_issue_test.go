package middleware

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/nodeauth"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"
)

// nodeCertIssueHandshake is what the instance that handled an issue request
// for one of its nodes saw of it.
type nodeCertIssueHandshake struct {
	HandledBy      string     `json:"handled_by"`
	Path           string     `json:"path"`
	NodeID         string     `json:"node_id"`
	Name           string     `json:"name"`
	Query          url.Values `json:"query"`
	FromController bool       `json:"from_controller"`
}

// The web UI renews a certificate that an instance issued for one of its
// nodes on GET /api/nodes/:id/domain/:name/cert, :id being a node of the
// instance that holds the record. With a node selected the request names it
// in x_node_id, and the controller must hand the request to that node as it
// is, so the node resolves :id in its own node table. Without a selected node
// the controller handles it itself.
func TestWebSocketProxyRoutesNodeCertIssueToSelectedNode(t *testing.T) {
	state := setupProxyAuthorizationTest(t)
	const route = "/api/nodes/:id/domain/:name/cert"

	// The authentication, proxy and secure session middleware that
	// router.InitRouter puts in front of the certificate WebSocket routes on
	// every instance. The handler is a stand-in: issuing is not exercised.
	mount := func(instance string, checkOrigin func(*http.Request) bool) *gin.Engine {
		upgrader := websocket.Upgrader{CheckOrigin: checkOrigin}
		engine := gin.New()
		engine.GET(route, AuthRequiredWS(), ProxyWs(), RequireSecureSession(), func(c *gin.Context) {
			_, fromController := c.Get(nodeauth.GinPrincipalKey)
			conn, err := upgrader.Upgrade(c.Writer, c.Request, nil)
			if err != nil {
				return
			}
			defer conn.Close()
			if err := conn.WriteJSON(nodeCertIssueHandshake{
				HandledBy:      instance,
				Path:           c.Request.URL.Path,
				NodeID:         c.Param("id"),
				Name:           c.Param("name"),
				Query:          c.Request.URL.Query(),
				FromController: fromController,
			}); err != nil {
				t.Errorf("write %s response: %v", instance, err)
			}
		})
		return engine
	}

	// The node checks the origin as the issue handlers do: a handshake the
	// controller signed is accepted without a browser origin.
	childServer := httptest.NewServer(mount("selected node", CheckWebSocketOrigin))
	defer childServer.Close()
	selectedNodeID := registerProxyTestNode(t, childServer.URL)

	controllerServer := httptest.NewServer(mount("controller", func(*http.Request) bool { return true }))
	defer controllerServer.Close()

	// Node 4 of the selected node. The controller knows no node with this id,
	// which must not matter: it never resolves it.
	const path = "/api/nodes/4/domain/b.conf/cert"
	dial := func(t *testing.T, values url.Values) (*nodeCertIssueHandshake, *http.Response) {
		t.Helper()
		values.Set("token", base64.RawURLEncoding.EncodeToString([]byte(state.jwt)))
		endpoint := "ws" + strings.TrimPrefix(controllerServer.URL, "http") + path + "?" + values.Encode()
		conn, response, err := websocket.DefaultDialer.Dial(endpoint, nil)
		if err != nil {
			require.NotNil(t, response, err)
			return nil, response
		}
		defer conn.Close()
		var seen nodeCertIssueHandshake
		require.NoError(t, conn.ReadJSON(&seen))
		return &seen, response
	}

	t.Run("a selected node handles it", func(t *testing.T) {
		seen, _ := dial(t, url.Values{
			"x_node_id":           {strconv.FormatUint(selectedNodeID, 10)},
			"X-Secure-Session-ID": {state.secureSession},
		})
		require.NotNil(t, seen)
		require.Equal(t, "selected node", seen.HandledBy)
		require.Equal(t, path, seen.Path)
		require.Equal(t, "4", seen.NodeID)
		require.Equal(t, "b.conf", seen.Name)
		require.True(t, seen.FromController, "the node must see the controller's node principal")
		// The node handles the request itself and gets none of the caller's
		// credentials.
		for _, key := range []string{"x_node_id", "token", "X-Secure-Session-ID"} {
			require.NotContains(t, seen.Query, key)
		}
	})

	t.Run("without a selected node the controller handles it", func(t *testing.T) {
		seen, _ := dial(t, url.Values{"X-Secure-Session-ID": {state.secureSession}})
		require.NotNil(t, seen)
		require.Equal(t, "controller", seen.HandledBy)
		require.Equal(t, "4", seen.NodeID)
		require.Equal(t, "b.conf", seen.Name)
		require.False(t, seen.FromController)
	})

	t.Run("the caller's secure session is checked before forwarding", func(t *testing.T) {
		seen, response := dial(t, url.Values{"x_node_id": {strconv.FormatUint(selectedNodeID, 10)}})
		require.Nil(t, seen)
		defer response.Body.Close()
		require.Equal(t, http.StatusUnauthorized, response.StatusCode)
	})
}
