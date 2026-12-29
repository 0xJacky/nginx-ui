package streams

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/nodeauth"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// setupStreamLifecycle mounts the real routes on a node that has one enabled
// stream, named replicatedStreamName.
func setupStreamLifecycle(t *testing.T) (*gorm.DB, *gin.Engine) {
	t.Helper()
	db := setupStreamWithNodeSettings(t)
	require.NoError(t, db.AutoMigrate(&model.Cert{}, &model.LLMSession{}))
	// The namespace and the nodes of the shared fixture are not needed here.
	require.NoError(t, db.Model(&model.Stream{}).Where("1 = 1").
		Updates(map[string]any{"namespace_id": 0, "sync_node_ids": "[]"}).Error)

	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set("user", &model.User{Name: "admin", Status: true})
		// A replicated change has no nodes to sync to. The background sync of
		// an ordinary one would outlive the test and read its database.
		c.Request = nodeauth.WithPrincipal(c.Request, &nodeauth.Principal{AuthMethod: model.NodeAuthMethodLegacy})
	})
	InitRouter(router.Group("/api"))
	return db, router
}

func requestStream(t *testing.T, router http.Handler, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var payload bytes.Buffer
	if body != nil {
		require.NoError(t, json.NewEncoder(&payload).Encode(body))
	}
	request := httptest.NewRequest(method, "/api/streams"+path, &payload)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set(nodeauth.ReplicatedFromHeader, `"22222222-2222-4222-8222-222222222222"`)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	return response
}

func enabledStreamLink(name string) string {
	return filepath.Join(settings.NginxSettings.ConfigDir, "streams-enabled", name)
}

func TestStreamIsDisabledEnabledAndDeletedOverHTTP(t *testing.T) {
	db, router := setupStreamLifecycle(t)
	path := streamPath(t, replicatedStreamName)
	link := enabledStreamLink(replicatedStreamName)

	// A stream in use cannot be deleted.
	response := requestStream(t, router, http.MethodDelete, "/"+replicatedStreamName, nil)
	require.NotEqual(t, http.StatusOK, response.Code)
	require.FileExists(t, path)
	require.FileExists(t, link)

	response = requestStream(t, router, http.MethodPost, "/"+replicatedStreamName+"/disable", nil)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	require.NoFileExists(t, link)
	require.FileExists(t, path)

	response = requestStream(t, router, http.MethodPost, "/"+replicatedStreamName+"/enable", nil)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	target, err := os.Readlink(link)
	require.NoError(t, err)
	require.Equal(t, path, target)

	response = requestStream(t, router, http.MethodPost, "/"+replicatedStreamName+"/disable", nil)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	response = requestStream(t, router, http.MethodDelete, "/"+replicatedStreamName, nil)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	require.NoFileExists(t, path)
	var rows int64
	require.NoError(t, db.Unscoped().Model(&model.Stream{}).Where("path = ?", path).Count(&rows).Error)
	require.Zero(t, rows)
}

func TestEnableStreamReportsAFailedNginxTest(t *testing.T) {
	_, router := setupStreamLifecycle(t)
	link := enabledStreamLink(replicatedStreamName)
	require.NoError(t, os.Remove(link))
	settings.NginxSettings.TestConfigCmd = "echo 'nginx: [emerg] stream test failure' >&2; exit 1"

	response := requestStream(t, router, http.MethodPost, "/"+replicatedStreamName+"/enable", nil)

	require.NotEqual(t, http.StatusOK, response.Code)
	assert.Contains(t, response.Body.String(), "stream test failure")
	require.NoFileExists(t, link, "a stream that fails the test must not stay enabled")
}

func TestRenameStreamMovesItsLinkHistoryAndRecord(t *testing.T) {
	db, router := setupStreamLifecycle(t)
	oldPath, newPath := streamPath(t, replicatedStreamName), streamPath(t, "renamed")
	otherPath := streamPath(t, replicatedStreamName+"2")
	require.NoError(t, db.Create([]*model.ConfigBackup{
		{Name: replicatedStreamName, FilePath: oldPath, Content: "old"},
		{Name: replicatedStreamName + "2", FilePath: otherPath, Content: "other"},
	}).Error)

	response := requestStream(t, router, http.MethodPost, "/"+replicatedStreamName+"/rename", gin.H{"new_name": "renamed"})

	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	require.NoFileExists(t, oldPath)
	require.FileExists(t, newPath)
	_, err := os.Lstat(enabledStreamLink(replicatedStreamName))
	require.ErrorIs(t, err, os.ErrNotExist)
	target, err := os.Readlink(enabledStreamLink("renamed"))
	require.NoError(t, err)
	require.Equal(t, newPath, target)

	require.NoError(t, db.Where("path = ?", newPath).First(&model.Stream{}).Error)
	var histories []model.ConfigBackup
	require.NoError(t, db.Order("id").Find(&histories).Error)
	require.Len(t, histories, 2)
	assert.Equal(t, newPath, histories[0].FilePath)
	assert.Equal(t, otherPath, histories[1].FilePath, "a stream whose name only starts the same keeps its history")
}

func TestRenameAndDuplicateStreamKeepAnExistingTarget(t *testing.T) {
	_, router := setupStreamLifecycle(t)
	taken := streamPath(t, "taken")
	require.NoError(t, os.WriteFile(taken, []byte("# taken\n"), 0o644))

	for path, body := range map[string]gin.H{
		"/rename":    {"new_name": "taken"},
		"/duplicate": {"name": "taken"},
	} {
		response := requestStream(t, router, http.MethodPost, "/"+replicatedStreamName+path, body)
		require.NotEqual(t, http.StatusOK, response.Code, path)
		content, err := os.ReadFile(taken)
		require.NoError(t, err)
		require.Equal(t, "# taken\n", string(content), path)
		require.FileExists(t, streamPath(t, replicatedStreamName), path)
	}
}

func TestDuplicateStreamCopiesTheFileDisabled(t *testing.T) {
	_, router := setupStreamLifecycle(t)

	response := requestStream(t, router, http.MethodPost, "/"+replicatedStreamName+"/duplicate", gin.H{"name": "copy"})

	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	source, err := os.ReadFile(streamPath(t, replicatedStreamName))
	require.NoError(t, err)
	duplicate, err := os.ReadFile(streamPath(t, "copy"))
	require.NoError(t, err)
	assert.Equal(t, string(source), string(duplicate))
	require.NoFileExists(t, enabledStreamLink("copy"))
}

func TestGetStreamFollowsTheEditorMode(t *testing.T) {
	_, router := setupStreamLifecycle(t)

	read := func() (stream struct {
		Advanced  bool           `json:"advanced"`
		Status    string         `json:"status"`
		Config    string         `json:"config"`
		Tokenized map[string]any `json:"tokenized"`
	}) {
		response := requestStream(t, router, http.MethodGet, "/"+replicatedStreamName, nil)
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &stream))
		return stream
	}

	basic := read()
	assert.False(t, basic.Advanced)
	assert.Equal(t, "enabled", basic.Status)
	assert.Contains(t, basic.Config, "listen 9000;")
	assert.NotEmpty(t, basic.Tokenized)

	response := requestStream(t, router, http.MethodPost, "/"+replicatedStreamName+"/advance", gin.H{"advanced": true})
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	advanced := read()
	assert.True(t, advanced.Advanced)
	assert.Equal(t, "server {\n    listen 9000;\n}\n", advanced.Config)
	assert.Empty(t, advanced.Tokenized)
}
