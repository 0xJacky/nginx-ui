package upstream

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/internal/middleware"
	internalUpstream "github.com/0xJacky/Nginx-UI/internal/upstream"
	"github.com/0xJacky/Nginx-UI/internal/upstream/convert"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// serviceTokenUpstreamAPI serves the real upstream routes behind the real
// authentication middleware and returns an api:write service token, which
// the middleware resolves to a token principal and no user.
func serviceTokenUpstreamAPI(t *testing.T) (*gin.Engine, string, string) {
	t.Helper()
	_, confDir := serverStateAPI(t)
	t.Cleanup(convert.WaitForSync)

	originalCryptoSecret := settings.CryptoSettings.Secret
	originalInstanceID := settings.NodeSettings.InstanceID
	settings.CryptoSettings.Secret = "test-crypto-secret"
	settings.NodeSettings.InstanceID = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	t.Cleanup(func() {
		settings.CryptoSettings.Secret = originalCryptoSecret
		settings.NodeSettings.InstanceID = originalInstanceID
	})

	require.NoError(t, model.UseDB().AutoMigrate(&model.User{}, &model.MCPServiceToken{}))
	// A service token only works while its creator is an enabled user.
	require.NoError(t, model.UseDB().Create(&model.User{Model: model.Model{ID: 1}, Name: "admin", Status: true}).Error)
	_, token, err := internalmcp.CreateServiceToken("ci", []string{model.APITokenScopeWrite}, nil, 1)
	require.NoError(t, err)

	router := gin.New()
	InitHTTPRouter(router.Group("/", middleware.AuthRequired()))
	return router, confDir, token
}

func doTokenJSON(t *testing.T, router *gin.Engine, token, target, body string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, target, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	var resp map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp), w.Body.String())
	return w.Code, resp
}

func TestServiceTokenWritesManagedUpstreams(t *testing.T) {
	router, confDir, token := serviceTokenUpstreamAPI(t)
	groupPath := filepath.Join(confDir, "conf.d", "upstream-backend_pool.conf")

	status, resp := doTokenJSON(t, router, token, "/upstreams",
		`{"name":"backend_pool","servers":[{"address":"127.0.0.1:8081"},{"address":"127.0.0.1:8082"}]}`)
	require.Equal(t, http.StatusOK, status, resp)
	assert.FileExists(t, groupPath)

	status, resp = doTokenJSON(t, router, token, "/upstreams/backend_pool",
		`{"method":"ip_hash","servers":[{"address":"127.0.0.1:8081"},{"address":"127.0.0.1:8082"}]}`)
	require.Equal(t, http.StatusOK, status, resp)
	assert.Equal(t, "ip_hash", resp["method"])

	status, resp = doTokenJSON(t, router, token, "/upstream/server_state",
		`{"upstream":"backend_pool","config_path":"`+groupPath+`","address":"127.0.0.1:8082","enabled":false}`)
	require.Equal(t, http.StatusOK, status, resp)
	written, err := os.ReadFile(groupPath)
	require.NoError(t, err)
	assert.Contains(t, string(written), "server 127.0.0.1:8082 down;")
}

func TestServiceTokenConvertsSiteUpstream(t *testing.T) {
	router, confDir, token := serviceTokenUpstreamAPI(t)

	sitePath := filepath.Join(confDir, "sites-available", "shop")
	content := "upstream shop_pool {\n    server 127.0.0.1:8081;\n}\n\n" +
		"server { listen 80; location / { proxy_pass http://shop_pool; } }\n"
	require.NoError(t, os.WriteFile(sitePath, []byte(content), 0o644))
	require.NoError(t, os.Symlink(sitePath, filepath.Join(confDir, "sites-enabled", "shop")))
	require.NoError(t, internalUpstream.ScanConfig(sitePath, []byte(content)))

	status, resp := doTokenJSON(t, router, token, "/upstream/convert", `{"site":"shop","upstream":"shop_pool"}`)
	require.Equal(t, http.StatusOK, status, resp)
	assert.Equal(t, "shop_pool", resp["name"])
	assert.FileExists(t, filepath.Join(confDir, "conf.d", "upstream-shop_pool.conf"))
}
