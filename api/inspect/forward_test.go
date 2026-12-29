package inspect

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/nodeauth"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestForwardQueueRequiresNodeController(t *testing.T) {
	previous := *settings.InspectSettings
	t.Cleanup(func() { *settings.InspectSettings = previous })
	settings.InspectSettings.DatabasePath = filepath.Join(t.TempDir(), "inspect.db")
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		if c.GetHeader("Test-Controller") != "" {
			principal := &nodeauth.Principal{ControllerInstanceID: c.GetHeader("Test-Controller")}
			c.Set(nodeauth.GinPrincipalKey, principal)
			c.Request = nodeauth.WithPrincipal(c.Request, principal)
		}
		c.Next()
	})
	InitNodeRouter(router.Group("/api"))
	for _, tt := range []struct {
		controller string
		status     int
	}{
		{"", http.StatusForbidden},
		{"invalid", http.StatusForbidden},
		{"11111111-1111-4111-8111-111111111111", http.StatusNoContent},
	} {
		req := httptest.NewRequest(http.MethodGet, "/api/node/inspect/queue", nil)
		req.Header.Set("Test-Controller", tt.controller)
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, req)
		require.Equal(t, tt.status, recorder.Code)
	}
}
