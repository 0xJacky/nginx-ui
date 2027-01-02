package sites

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/internal/site"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	cosysettings "github.com/uozi-tech/cosy/settings"
)

// Site B uses an upstream that site A defines. Switching A to maintenance must
// keep the upstream, and nginx must never see B without it.
func TestEnableMaintenanceKeepsUpstreamUsedByAnotherSite(t *testing.T) {
	setupManagedSiteAPITest(t, "shop.example.com", "", true)
	confDir := settings.NginxSettings.ConfigDir

	require.NoError(t, os.WriteFile(sitePath(t, "shop.example.com"), []byte(`upstream wordpress_backend {
    server 127.0.0.1:9001;
}
server {
    listen 80;
    server_name shop.example.com;
    location ~ \.php$ {
        fastcgi_pass wordpress_backend;
    }
}
`), 0o644))
	otherPath := sitePath(t, "example.com")
	require.NoError(t, os.WriteFile(otherPath, []byte(`server {
    listen 80;
    server_name example.com;
    location /api/ {
        fastcgi_pass wordpress_backend;
    }
}
`), 0o644))
	otherEnabledPath, err := site.ResolveEnabledPath("example.com")
	require.NoError(t, err)
	require.NoError(t, os.Symlink(otherPath, otherEnabledPath))

	// Like nginx -t: example.com is only valid while an enabled file defines
	// the upstream.
	check := fmt.Sprintf("grep -qs 'upstream wordpress_backend' %s/*", filepath.Join(confDir, "sites-enabled"))
	settings.NginxSettings.TestConfigCmd = check
	settings.NginxSettings.ReloadCmd = check

	response := serveManagedSiteRequest(t, http.MethodPost, "/api/sites/shop.example.com/maintenance", nil)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())

	maintenancePath, err := site.ResolveEnabledMaintenancePath("shop.example.com")
	require.NoError(t, err)
	maintenance, err := os.ReadFile(maintenancePath)
	require.NoError(t, err)
	require.Contains(t, string(maintenance), "upstream wordpress_backend {")

	enabledPath, err := site.ResolveEnabledPath("shop.example.com")
	require.NoError(t, err)
	_, err = os.Lstat(enabledPath)
	require.True(t, os.IsNotExist(err), "the normal site should be replaced by its maintenance config")
}

func TestDisableSiteRefusesMaintenanceDataDirForServiceToken(t *testing.T) {
	setupManagedSiteAPITest(t, "data.example.com", "", false)
	dataDir := filepath.Join(t.TempDir(), "nginx-ui-data")
	require.NoError(t, os.MkdirAll(dataDir, 0o755))
	webRoot := filepath.Join(t.TempDir(), "www")
	require.NoError(t, os.MkdirAll(webRoot, 0o755))

	prevConfPath := cosysettings.ConfPath
	cosysettings.ConfPath = filepath.Join(dataDir, "app.ini")
	t.Cleanup(func() { cosysettings.ConfPath = prevConfPath })

	require.NoError(t, os.WriteFile(sitePath(t, "data.example.com"), []byte(
		"server {\n    listen 80;\n    server_name data.example.com;\n    root "+dataDir+";\n}\n",
	), 0o644))
	maintenancePath, err := site.ResolveEnabledMaintenancePath("data.example.com")
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(maintenancePath, []byte("server { listen 80; return 503; }\n"), 0o644))

	okPath := sitePath(t, "ok.example.com")
	require.NoError(t, os.WriteFile(okPath, []byte(
		"server {\n    listen 80;\n    server_name ok.example.com;\n    root "+webRoot+";\n}\n",
	), 0o644))
	okMaintenancePath, err := site.ResolveEnabledMaintenancePath("ok.example.com")
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(okMaintenancePath, []byte("server { listen 80; return 503; }\n"), 0o644))

	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set(internalmcp.ServiceTokenPrincipalKey, &internalmcp.ServiceTokenPrincipal{
			Scopes: []string{model.APITokenScopeWrite},
		})
		c.Request = c.Request.WithContext(internalmcp.WithServiceToken(c.Request.Context()))
		c.Next()
	})
	router.POST("/api/sites/:name/disable", DisableSite)
	router.POST("/api/sites/batch/disable", BatchDisableSites)

	t.Cleanup(site.WaitForSync)

	t.Run("single disable refuses maintenance site serving data dir", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/sites/data.example.com/disable", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		assert.Equal(t, http.StatusInternalServerError, rec.Code, rec.Body.String())
		assert.Contains(t, rec.Body.String(), "40039")
		enabledPath, err := site.ResolveEnabledPath("data.example.com")
		require.NoError(t, err)
		_, statErr := os.Lstat(enabledPath)
		assert.True(t, os.IsNotExist(statErr))
	})

	t.Run("batch disable refuses maintenance site serving data dir", func(t *testing.T) {
		body, err := json.Marshal(map[string]any{"names": []string{"data.example.com"}})
		require.NoError(t, err)
		req := httptest.NewRequest(http.MethodPost, "/api/sites/batch/disable", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		assert.Equal(t, http.StatusInternalServerError, rec.Code, rec.Body.String())
		assert.Contains(t, rec.Body.String(), "40039")
	})

	t.Run("single disable still works for ordinary maintenance site", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/sites/ok.example.com/disable", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		assert.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	})
}
