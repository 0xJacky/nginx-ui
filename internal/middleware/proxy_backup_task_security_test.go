package middleware_test

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

const proxyServiceTokenMarker = "__nginx_ui_proxy_service_token"

// backupTaskChild is a node that records the backup requests it receives.
type backupTaskChild struct {
	mu      sync.Mutex
	marked  []bool
	changes int
}

func newBackupTaskChild(t *testing.T, withholds bool) (*backupTaskChild, string) {
	t.Helper()
	child := &backupTaskChild{}
	engine := gin.New()
	engine.GET("/api/auto_backup/storage_backends", func(c *gin.Context) {
		if withholds && c.Request.URL.Query().Has(proxyServiceTokenMarker) {
			c.Header("Backup-Credentials-Withheld", "?1")
		}
		c.JSON(http.StatusOK, gin.H{"data": []any{}})
	})
	change := func(c *gin.Context) {
		child.mu.Lock()
		defer child.mu.Unlock()
		child.changes++
		child.marked = append(child.marked, c.Query(proxyServiceTokenMarker) == "true")
		c.JSON(http.StatusOK, gin.H{"id": 1, "name": "daily"})
	}
	engine.POST("/api/auto_backup", change)
	engine.POST("/api/auto_backup/:id", change)
	engine.POST("/api/auto_backup/:id/run", change)
	server := httptest.NewServer(engine)
	t.Cleanup(server.Close)
	return child, server.URL
}

// A node is told that a service token creates or changes a backup task. One
// that does not know what to do with that does not get the change.
func TestProxyRelaysBackupTasksOfServiceTokens(t *testing.T) {
	f := setupCanonicalPathFixture(t)
	for _, nodeID := range []uint64{f.legacyNodeID, f.pairedNodeID} {
		for _, path := range []string{"/api/auto_backup", "/api/auto_backup/1"} {
			child, url := newBackupTaskChild(t, true)
			f.setNode(t, nodeID, true, url)
			res := f.send(t, http.MethodPost, path, f.writeToken, "", nodeID, `{"name":"daily"}`)
			require.Equal(t, http.StatusOK, res.Code, res.Body.String())
			// An administrator is not marked, whatever the client sends.
			res = f.send(t, http.MethodPost, path+"?"+proxyServiceTokenMarker+"=true", f.jwt, f.secureSession, nodeID, `{"name":"daily"}`)
			require.Equal(t, http.StatusOK, res.Code, res.Body.String())
			require.Equal(t, []bool{true, false}, child.marked)

			child, url = newBackupTaskChild(t, false)
			f.setNode(t, nodeID, true, url)
			res = f.send(t, http.MethodPost, path, f.writeToken, "", nodeID, `{"name":"daily"}`)
			require.Equal(t, http.StatusForbidden, res.Code, res.Body.String())
			require.Contains(t, res.Body.String(), "40308")
			require.Zero(t, child.changes)
			res = f.send(t, http.MethodPost, path, f.jwt, f.secureSession, nodeID, `{"name":"daily"}`)
			require.Equal(t, http.StatusOK, res.Code, res.Body.String())
			// Running a stored task sends nothing anywhere new.
			res = f.send(t, http.MethodPost, "/api/auto_backup/1/run", f.writeToken, "", nodeID, "")
			require.Equal(t, http.StatusOK, res.Code, res.Body.String())
			require.Equal(t, 2, child.changes)
		}
	}

	f.setNode(t, f.pairedNodeID, true, "http://127.0.0.1:1")
	res := f.send(t, http.MethodPost, "/api/auto_backup", f.writeToken, "", f.pairedNodeID, `{}`)
	require.Equal(t, http.StatusServiceUnavailable, res.Code, res.Body.String())
}
