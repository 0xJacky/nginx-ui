package basic_auth

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	internalauth "github.com/0xJacky/Nginx-UI/internal/basic_auth"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func newRouter(t *testing.T) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	previous := settings.NginxSettings.ConfigDir
	settings.NginxSettings.ConfigDir = t.TempDir()

	// The background pushes write while a test reads, so the database is a file
	// like in production: see testdb.DSN.
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "basic-auth.db")), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(&model.BasicAuthFile{}, &model.Site{}, &model.Namespace{}, &model.Node{}, &model.Notification{}, &model.ExternalNotify{}))
	model.Use(db)
	query.SetDefault(db)
	t.Cleanup(func() {
		pendingSyncs.Wait()
		model.Use(nil)
		settings.NginxSettings.ConfigDir = previous
	})

	router := gin.New()
	router.GET("basic_auth_files", GetFiles)
	router.POST("basic_auth_files", CreateFile)
	router.GET("basic_auth_files/:id", GetFile)
	router.DELETE("basic_auth_files/:id", DeleteFile)
	router.POST("basic_auth_files/:id/users", AddUser)
	router.PUT("basic_auth_files/:id/users/:username", SetPassword)
	router.DELETE("basic_auth_files/:id/users/:username", DeleteUser)
	router.POST("basic_auth/state", GetState)
	router.POST("basic_auth/apply", Apply)
	return router
}

func request(router http.Handler, method, path string, body any) *httptest.ResponseRecorder {
	payload, _ := json.Marshal(body)
	req := httptest.NewRequest(method, path, bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w
}

func TestHashesNeverReachTheClient(t *testing.T) {
	router := newRouter(t)

	responses := []*httptest.ResponseRecorder{
		request(router, http.MethodPost, "/basic_auth_files", gin.H{"name": "Staff", "slug": "staff"}),
		request(router, http.MethodPost, "/basic_auth_files/1/users", gin.H{"username": "alice@example.com", "password": " spaced secret "}),
		request(router, http.MethodPut, "/basic_auth_files/1/users/alice@example.com", gin.H{"password": "changed"}),
		request(router, http.MethodGet, "/basic_auth_files", nil),
		request(router, http.MethodGet, "/basic_auth_files/1", nil),
	}
	raw, err := os.ReadFile(internalauth.FilePath("staff"))
	require.NoError(t, err)
	hash := strings.TrimSpace(strings.SplitN(string(raw), ":", 2)[1])
	require.NotEmpty(t, hash)

	for _, w := range responses {
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		assert.NotContains(t, w.Body.String(), "$apr1$")
		assert.NotContains(t, w.Body.String(), "$6$")
		assert.NotContains(t, w.Body.String(), hash)
		assert.NotContains(t, w.Body.String(), "secret")
	}
	assert.Contains(t, responses[4].Body.String(), `"users":["alice@example.com"]`)

	w := request(router, http.MethodDelete, "/basic_auth_files/1/users/alice@example.com", nil)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"users":[]`)
}

func TestApplyOnlyUsesKnownFiles(t *testing.T) {
	router := newRouter(t)
	body := gin.H{
		"content": "server {\n    listen 80;\n}\n",
		"changes": []gin.H{{"server": 0, "mode": "file", "slug": "staff"}},
	}
	w := request(router, http.MethodPost, "/basic_auth/apply", body)
	assert.NotEqual(t, http.StatusOK, w.Code)

	require.Equal(t, http.StatusOK, request(router, http.MethodPost, "/basic_auth_files", gin.H{"name": "Staff", "slug": "staff"}).Code)
	w = request(router, http.MethodPost, "/basic_auth/apply", body)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), "auth_basic_user_file nginx-ui/auth/staff.htpasswd;")
	assert.Contains(t, w.Body.String(), `"mode":"file"`)
}

func writeConfig(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(settings.NginxSettings.ConfigDir, name)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
	return path
}

func TestDeleteNamesTheConfigurationFileInTheWay(t *testing.T) {
	router := newRouter(t)
	require.Equal(t, http.StatusOK, request(router, http.MethodPost, "/basic_auth_files", gin.H{"name": "Staff", "slug": "staff"}).Code)
	writeConfig(t, "conf.d/app.conf", "server { auth_basic x; auth_basic_user_file nginx-ui/auth/staff.htpasswd; }")

	w := request(router, http.MethodGet, "/basic_auth_files", nil)
	assert.Contains(t, w.Body.String(), `"file":"conf.d/app.conf","site":""`)
	w = request(router, http.MethodDelete, "/basic_auth_files/1", nil)
	assert.NotEqual(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "conf.d/app.conf")
	assert.FileExists(t, internalauth.FilePath("staff"))
}

// The site names the file only through a snippet, and its node cannot be
// reached, which the administrator has to learn.
func TestUserChangeThatDoesNotReachANodeIsReported(t *testing.T) {
	router := newRouter(t)
	require.Equal(t, http.StatusOK, request(router, http.MethodPost, "/basic_auth_files", gin.H{"name": "Staff", "slug": "staff"}).Code)
	writeConfig(t, "snippets/auth.conf", "auth_basic x; auth_basic_user_file nginx-ui/auth/staff.htpasswd;")
	path := writeConfig(t, "sites-available/app", "server { include snippets/auth.conf; }")
	node := &model.Node{Name: "edge-1", URL: "http://127.0.0.1:1", Enabled: true}
	require.NoError(t, model.UseDB().Create(node).Error)
	require.NoError(t, model.UseDB().Create(&model.Site{Path: path, SyncNodeIDs: []uint64{node.ID}}).Error)

	require.Equal(t, http.StatusOK, request(router, http.MethodPost, "/basic_auth_files/1/users", gin.H{"username": "alice", "password": "x"}).Code)
	n := query.Notification
	require.Eventually(t, func() bool {
		count, err := n.Count()
		return err == nil && count == 1
	}, 10*time.Second, 10*time.Millisecond)
	notification, err := n.First()
	require.NoError(t, err)
	assert.Equal(t, model.NotificationError, notification.Type)
	details := fmt.Sprint(notification.Details)
	assert.Contains(t, details, "edge-1")
	assert.Contains(t, details, "nginx-ui/auth/staff.htpasswd")
}

func TestUserChangeIsReportedWhenItsSitesAreUnknown(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root reads every file")
	}
	router := newRouter(t)
	require.Equal(t, http.StatusOK, request(router, http.MethodPost, "/basic_auth_files", gin.H{"name": "Staff", "slug": "staff"}).Code)
	path := writeConfig(t, "sites-available/app", "server { listen 80; }")
	require.NoError(t, os.Chmod(path, 0))
	require.NoError(t, model.UseDB().Create(&model.Node{Name: "edge-1", URL: "http://127.0.0.1:1", Enabled: true}).Error)

	require.Equal(t, http.StatusOK, request(router, http.MethodPost, "/basic_auth_files/1/users", gin.H{"username": "alice", "password": "x"}).Code)
	n := query.Notification
	require.Eventually(t, func() bool {
		count, err := n.Where(n.Title.Eq("Password File Usage Unknown")).Count()
		return err == nil && count == 1
	}, 10*time.Second, 10*time.Millisecond)
}
