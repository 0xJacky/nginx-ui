package event

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/clustersync"
	"github.com/0xJacky/Nginx-UI/internal/kernel"
	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/internal/nodeauth"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The feed carries notifications and install errors, which quote URLs. Every
// client gets the events, a read-only one without the credentials in them. A
// controller gets them in full and redacts them itself.
func TestEventFeedHidesURLCredentialsFromReadOnlyClients(t *testing.T) {
	gin.SetMode(gin.TestMode)
	// The hub reads it for as long as the process lives, so it stays set.
	kernel.Context = context.Background()

	router := gin.New()
	router.GET("/events/:caller", func(c *gin.Context) {
		switch c.Param("caller") {
		case "reader", "writer":
			scope := map[string]string{"reader": model.APITokenScopeRead, "writer": model.APITokenScopeWrite}[c.Param("caller")]
			c.Set(internalmcp.ServiceTokenPrincipalKey, &internalmcp.ServiceTokenPrincipal{Scopes: []string{scope}})
		case "node":
			c.Set(nodeauth.GinPrincipalKey, &nodeauth.Principal{})
		}
	}, Bus)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)

	clients := map[string]bool{"reader": true, "node": false, "writer": false, "administrator": false}
	connections := map[string]*websocket.Conn{}
	for target := range clients {
		conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"/events/"+target, http.Header{"Origin": {server.URL}})
		require.NoError(t, err, target)
		t.Cleanup(func() { _ = conn.Close() })
		connections[target] = conn
	}

	require.Eventually(t, func() bool {
		GetHub().mutex.RLock()
		defer GetHub().mutex.RUnlock()
		return len(GetHub().clients) == len(clients)
	}, 5*time.Second, 5*time.Millisecond)
	notification := &model.Notification{Title: "Plugin updates available", Details: map[string]any{
		"plugins": "Example", "updates": []any{map[string]any{"source": "https://u:MARK@catalog.example/index.json"}},
	}}
	GetHub().BroadcastMessage("notification", notification)
	// The results of a synchronization quote what a node answered.
	GetHub().BroadcastMessage("cluster_sync_task", &clustersync.Task{Label: "Sync results", Summary: &clustersync.Summary{
		Results: []clustersync.Result{{Error: "responded 500: https://u:MARK@catalog.example/index.json"}},
	}})

	for target, readOnly := range clients {
		conn := connections[target]
		require.NoError(t, conn.SetReadDeadline(time.Now().Add(5*time.Second)))
		for _, title := range []string{"Plugin updates available", "Sync results"} {
			for {
				_, frame, err := conn.ReadMessage()
				require.NoError(t, err, target)
				if !strings.Contains(string(frame), title) {
					continue
				}
				assert.Contains(t, string(frame), "catalog.example", target)
				assert.Equal(t, !readOnly, strings.Contains(string(frame), "MARK"), target)
				break
			}
		}
	}
}
