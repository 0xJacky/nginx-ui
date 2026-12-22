package streams

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/nodeauth"
	"github.com/0xJacky/Nginx-UI/internal/stream"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

const replicatedStreamName = "tcp_proxy"

// setupStreamWithNodeSettings gives the node an enabled stream with settings
// of its own. Nginx test and reload are no-ops.
func setupStreamWithNodeSettings(t *testing.T) *gorm.DB {
	t.Helper()

	original := *settings.NginxSettings
	db := setupStreamBatchUpdateTest(t)
	require.NoError(t, db.AutoMigrate(&model.Node{}, &model.ConfigBackup{}))
	t.Cleanup(func() { *settings.NginxSettings = original })
	// Runs before the restores above: replications read the settings.
	t.Cleanup(stream.WaitForSync)

	confDir := settings.NginxSettings.ConfigDir
	for _, dir := range []string{"streams-available", "streams-enabled"} {
		require.NoError(t, os.MkdirAll(filepath.Join(confDir, dir), 0o755))
	}
	settings.NginxSettings.PIDPath = filepath.Join(confDir, "nginx.pid")
	settings.NginxSettings.ReloadCmd = "true"
	settings.NginxSettings.RestartCmd = "true"
	settings.NginxSettings.TestConfigCmd = "true"
	require.NoError(t, os.WriteFile(settings.NginxSettings.PIDPath, []byte(strconv.Itoa(os.Getpid())), 0o644))

	path := streamPath(t, replicatedStreamName)
	require.NoError(t, os.WriteFile(path, []byte("server {\n    listen 9000;\n}\n"), 0o644))
	require.NoError(t, os.Symlink(path, filepath.Join(confDir, "streams-enabled", replicatedStreamName)))
	namespace := &model.Namespace{Name: "production"}
	require.NoError(t, db.Create(namespace).Error)
	require.NoError(t, db.Create(&model.Stream{
		Path: path, NamespaceID: namespace.ID, SyncNodeIDs: []uint64{3, 4},
	}).Error)
	return db
}

func postStream(t *testing.T, body gin.H, replicated bool) *httptest.ResponseRecorder {
	t.Helper()

	router := gin.New()
	router.POST("/api/streams/:name", func(c *gin.Context) {
		if replicated {
			c.Request.Header.Set(nodeauth.ReplicatedFromHeader, `"22222222-2222-4222-8222-222222222222"`)
			c.Request = nodeauth.WithPrincipal(c.Request, &nodeauth.Principal{AuthMethod: model.NodeAuthMethodLegacy})
		}
	}, SaveStream)

	payload, err := json.Marshal(body)
	require.NoError(t, err)
	request := httptest.NewRequest(http.MethodPost, "/api/streams/"+replicatedStreamName, bytes.NewReader(payload))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	return response
}

func loadReplicatedStream(t *testing.T, db *gorm.DB) model.Stream {
	t.Helper()

	var record model.Stream
	require.NoError(t, db.Where("path = ?", streamPath(t, replicatedStreamName)).First(&record).Error)
	return record
}

// See TestReplicatedSaveKeepsNodeSettings of the sites API (issue #927).
func TestReplicatedStreamSaveKeepsNodeSettings(t *testing.T) {
	db := setupStreamWithNodeSettings(t)

	response := postStream(t, gin.H{
		"content": "server {\n    listen 9001;\n}\n", "overwrite": true, "post_action": "", "namespace": "",
	}, true)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())

	record := loadReplicatedStream(t, db)
	assert.Equal(t, []uint64{3, 4}, record.SyncNodeIDs)
	assert.EqualValues(t, 1, record.NamespaceID)
}

func TestReplicatedStreamSaveAppliesSentSyncNodes(t *testing.T) {
	db := setupStreamWithNodeSettings(t)

	response := postStream(t, gin.H{
		"content": "server {\n    listen 9001;\n}\n", "overwrite": true, "sync_node_ids": []uint64{},
	}, true)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.Empty(t, loadReplicatedStream(t, db).SyncNodeIDs)
}

func TestOrdinaryStreamSaveClearsSyncNodes(t *testing.T) {
	bodies := map[string]gin.H{
		"field left out": {"content": "server {\n    listen 9001;\n}\n", "overwrite": true},
		"field empty":    {"content": "server {\n    listen 9001;\n}\n", "overwrite": true, "sync_node_ids": []uint64{}},
	}
	for name, body := range bodies {
		t.Run(name, func(t *testing.T) {
			db := setupStreamWithNodeSettings(t)

			response := postStream(t, body, false)
			require.Equal(t, http.StatusOK, response.Code, response.Body.String())
			assert.Empty(t, loadReplicatedStream(t, db).SyncNodeIDs)
		})
	}
}

// The node that receives a replicated save says whether the change is live.
func TestSaveStreamReportsApplyState(t *testing.T) {
	for action, want := range map[string]string{
		model.PostSyncActionReloadNginx: "applied",
		"":                              "reload_pending",
	} {
		setupStreamWithNodeSettings(t)
		response := postStream(t, gin.H{
			"content": "server {\n    listen 9001;\n}\n", "overwrite": true, "post_action": action,
		}, true)
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())

		var body map[string]any
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
		assert.Equal(t, want, body["apply_state"])
	}
}
