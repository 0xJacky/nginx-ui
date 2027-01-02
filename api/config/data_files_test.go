package config

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/internal/middleware"
	"github.com/0xJacky/Nginx-UI/model"
	appsettings "github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	cosysettings "github.com/uozi-tech/cosy/settings"
)

func issueScopedConfigServiceToken(t *testing.T, scopes ...string) map[string]string {
	t.Helper()

	originalCryptoSecret := appsettings.CryptoSettings.Secret
	originalInstanceID := appsettings.NodeSettings.InstanceID
	appsettings.CryptoSettings.Secret = "test-crypto-secret"
	appsettings.NodeSettings.InstanceID = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	t.Cleanup(func() {
		appsettings.CryptoSettings.Secret = originalCryptoSecret
		appsettings.NodeSettings.InstanceID = originalInstanceID
	})

	require.NoError(t, model.UseDB().AutoMigrate(&model.MCPServiceToken{}))
	_, token, err := internalmcp.CreateServiceToken("ci", scopes, nil, 2)
	require.NoError(t, err)
	return map[string]string{"Authorization": "Bearer " + token}
}

func newConfigReadRouter() *gin.Engine {
	r := gin.New()
	r.Use(middleware.AuthRequired())
	r.GET("/config", GetConfig)
	r.POST("/config_rename", Rename)
	return r
}

func TestServiceTokenConfigDataFileReadProtection(t *testing.T) {
	confDir, adminToken := setupConfigSecurityTest(t)

	prevConfPath := cosysettings.ConfPath
	prevNodeSecret := appsettings.NodeSettings.Secret
	t.Cleanup(func() {
		cosysettings.ConfPath = prevConfPath
		appsettings.NodeSettings.Secret = prevNodeSecret
	})
	dataDir := t.TempDir()
	cosysettings.ConfPath = filepath.Join(dataDir, "app.ini")
	appsettings.NodeSettings.Secret = "synthetic-node-secret-value-999999"

	require.NoError(t, os.WriteFile(filepath.Join(confDir, "app.ini"), []byte("[node]\nSecret = synthetic-node-secret-value-999999\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(confDir, "copy.conf"), []byte("[node]\nSecret = synthetic-node-secret-value-999999\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(confDir, "normal.conf"), []byte("server { listen 80; }\n"), 0o644))

	adminHeaders := map[string]string{"Authorization": adminToken.plainToken}

	router := newConfigReadRouter()

	doGet := func(path string, headers map[string]string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/config?path="+path, nil)
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}

	for _, file := range []string{"app.ini", "copy.conf"} {
		t.Run("admin allowed "+file, func(t *testing.T) {
			w := doGet(file, adminHeaders)
			assert.Equal(t, http.StatusOK, w.Code)
		})
	}

	readHeaders := issueScopedConfigServiceToken(t, model.APITokenScopeRead)
	writeHeaders := issueScopedConfigServiceToken(t, model.APITokenScopeWrite)

	for _, file := range []string{"app.ini", "copy.conf"} {
		t.Run("api:read refused "+file, func(t *testing.T) {
			w := doGet(file, readHeaders)
			assert.Equal(t, http.StatusForbidden, w.Code)
			assert.NotContains(t, w.Body.String(), "synthetic-node-secret-value-999999")
		})
		t.Run("api:write refused "+file, func(t *testing.T) {
			w := doGet(file, writeHeaders)
			assert.Equal(t, http.StatusForbidden, w.Code)
			assert.NotContains(t, w.Body.String(), "synthetic-node-secret-value-999999")
			var payload map[string]any
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &payload))
			assert.EqualValues(t, 40040, payload["code"])
		})
	}

	t.Run("normal config stays readable for both token scopes", func(t *testing.T) {
		for _, hdrs := range []map[string]string{readHeaders, writeHeaders} {
			w := doGet("normal.conf", hdrs)
			assert.Equal(t, http.StatusOK, w.Code)
			assert.Contains(t, w.Body.String(), "listen 80")
		}
	})
}

func TestServiceTokenCannotSaveOrRenameDataDirConfig(t *testing.T) {
	confDir, adminToken := setupConfigSecurityTest(t)

	prevConfPath := cosysettings.ConfPath
	t.Cleanup(func() {
		cosysettings.ConfPath = prevConfPath
	})
	dataDir := filepath.Join(t.TempDir(), "nginx-ui-data")
	require.NoError(t, os.MkdirAll(dataDir, 0o755))
	cosysettings.ConfPath = filepath.Join(dataDir, "app.ini")

	adminHeaders := map[string]string{"Authorization": adminToken.plainToken}
	router := newConfigMutationRouter()

	dataDirConf := "server {\n    listen 80;\n    root " + dataDir + ";\n}\n"

	t.Run("interactive admin can still save root pointing at data dir", func(t *testing.T) {
		w := performJSONRequest(t, router, http.MethodPost, "/configs", gin.H{
			"name":    "admin-data.conf",
			"content": dataDirConf,
		}, adminHeaders)
		assert.Equal(t, http.StatusOK, w.Code)
	})

	writeHeaders := issueConfigServiceToken(t)

	t.Run("api:write refused on POST /configs", func(t *testing.T) {
		w := performJSONRequest(t, router, http.MethodPost, "/configs", gin.H{
			"name":    "serve-data.conf",
			"content": dataDirConf,
		}, writeHeaders)
		assert.NotEqual(t, http.StatusOK, w.Code)
		assert.Contains(t, w.Body.String(), "40039")
	})

	t.Run("api:write refused on POST /config", func(t *testing.T) {
		existing := filepath.Join(confDir, "editable.conf")
		require.NoError(t, os.WriteFile(existing, []byte("server { listen 80; }\n"), 0o644))
		w := performJSONRequest(t, router, http.MethodPost, "/config", gin.H{
			"path":    "editable.conf",
			"content": "server {\n    location /db { alias " + filepath.Join(dataDir, "database.db") + "; }\n}\n",
		}, writeHeaders)
		assert.NotEqual(t, http.StatusOK, w.Code)
		assert.Contains(t, w.Body.String(), "40039")
	})

	t.Run("api:write refused on POST /config_rename of file serving data dir", func(t *testing.T) {
		preexisting := filepath.Join(confDir, "disabled.bak")
		require.NoError(t, os.WriteFile(preexisting, []byte(dataDirConf), 0o644))
		w := performJSONRequest(t, router, http.MethodPost, "/config_rename", gin.H{
			"base_path": "",
			"orig_name": "disabled.bak",
			"new_name":  "active.conf",
		}, writeHeaders)
		assert.NotEqual(t, http.StatusOK, w.Code)
		assert.Contains(t, w.Body.String(), "40039")
	})
}
