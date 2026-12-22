package basic_auth

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	internalauth "github.com/0xJacky/Nginx-UI/internal/basic_auth"
	"github.com/0xJacky/Nginx-UI/internal/testdb"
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

	db, err := gorm.Open(sqlite.Open(testdb.DSN(t)), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.BasicAuthFile{}))
	model.Use(db)
	query.SetDefault(db)
	t.Cleanup(func() {
		model.Use(nil)
		settings.NginxSettings.ConfigDir = previous
	})

	router := gin.New()
	router.GET("basic_auth_files", GetFiles)
	router.POST("basic_auth_files", CreateFile)
	router.GET("basic_auth_files/:id", GetFile)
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
