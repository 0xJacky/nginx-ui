package snippet

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/internal/middleware"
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

// serviceTokenSnippetAPI serves the snippet routes behind the real
// authentication middleware against a temporary nginx configuration tree whose
// test and reload always succeed, and returns an api:write service token.
func serviceTokenSnippetAPI(t *testing.T) (*gin.Engine, string, string) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	confDir := t.TempDir()
	originalNginx := *settings.NginxSettings
	originalCryptoSecret := settings.CryptoSettings.Secret
	originalInstanceID := settings.NodeSettings.InstanceID
	settings.NginxSettings.ConfigDir = confDir
	settings.NginxSettings.PIDPath = filepath.Join(confDir, "nginx.pid")
	settings.NginxSettings.TestConfigCmd = "true"
	settings.NginxSettings.ReloadCmd = "true"
	settings.NginxSettings.RestartCmd = "true"
	settings.CryptoSettings.Secret = "test-crypto-secret"
	settings.NodeSettings.InstanceID = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	t.Cleanup(func() {
		*settings.NginxSettings = originalNginx
		settings.CryptoSettings.Secret = originalCryptoSecret
		settings.NodeSettings.InstanceID = originalInstanceID
	})
	require.NoError(t, os.WriteFile(settings.NginxSettings.PIDPath, []byte(strconv.Itoa(os.Getpid())), 0o644))

	db, err := gorm.Open(sqlite.Open(testdb.DSN(t)), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.MCPServiceToken{}, &model.Config{}, &model.ConfigBackup{}, &model.Node{}))
	// A service token only works while its creator is an enabled user.
	require.NoError(t, db.Create(&model.User{Model: model.Model{ID: 1}, Name: "admin", Status: true}).Error)
	model.Use(db)
	query.Use(db)
	query.SetDefault(db)

	_, token, err := internalmcp.CreateServiceToken("ci", []string{model.APITokenScopeWrite}, nil, 1)
	require.NoError(t, err)

	router := gin.New()
	InitRouter(router.Group("/", middleware.AuthRequired()))
	return router, confDir, token
}

func postJSON(t *testing.T, router http.Handler, target, token string, body any) *httptest.ResponseRecorder {
	t.Helper()
	payload, err := json.Marshal(body)
	require.NoError(t, err)
	req := httptest.NewRequest(http.MethodPost, target, bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, req)
	return recorder
}

// A service token carries no user, so saving a snippet with one must not
// depend on a user being present in the request.
func TestServiceTokenSavesSnippet(t *testing.T) {
	router, confDir, token := serviceTokenSnippetAPI(t)
	path := filepath.Join(confDir, "snippets", "cache.conf")

	recorder := postJSON(t, router, "/snippets", token, gin.H{
		"file":      "cache.conf",
		"name_i18n": gin.H{"en": "Static cache"},
		"content":   "expires 7d;",
	})
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	written, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Contains(t, string(written), "expires 7d;")

	recorder = postJSON(t, router, "/snippets/cache.conf", token, gin.H{
		"name_i18n": gin.H{"en": "Static cache"},
		"content":   "expires 1d;",
	})
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	written, err = os.ReadFile(path)
	require.NoError(t, err)
	assert.Contains(t, string(written), "expires 1d;")
}
