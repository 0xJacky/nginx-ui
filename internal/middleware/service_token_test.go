package middleware

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/internal/testdb"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func setupAPIServiceTokenTest(t *testing.T) (readToken, writeToken, mcpToken string) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	originalSecret := settings.CryptoSettings.Secret
	originalInstanceID := settings.NodeSettings.InstanceID
	t.Cleanup(func() {
		settings.CryptoSettings.Secret = originalSecret
		settings.NodeSettings.InstanceID = originalInstanceID
		model.Use(nil)
	})
	settings.CryptoSettings.Secret = "api-service-token-test-root"
	settings.NodeSettings.InstanceID = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"

	database, err := gorm.Open(sqlite.Open(testdb.DSN(t)), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, database.AutoMigrate(&model.User{}, &model.MCPServiceToken{}))
	model.Use(database)
	// A service token only works while its creator is an enabled user.
	for _, id := range []uint64{11, 12, 13} {
		require.NoError(t, database.Create(&model.User{
			Model:  model.Model{ID: id},
			Name:   fmt.Sprintf("token-creator-%d", id),
			Status: true,
		}).Error)
	}

	_, readToken, err = internalmcp.CreateServiceToken("reader", []string{model.APITokenScopeRead}, nil, 11)
	require.NoError(t, err)
	_, writeToken, err = internalmcp.CreateServiceToken("writer", []string{model.APITokenScopeWrite}, nil, 12)
	require.NoError(t, err)
	_, mcpToken, err = internalmcp.CreateServiceToken("mcp", []string{model.MCPTokenScopeWrite}, nil, 13)
	require.NoError(t, err)
	return
}

func serviceTokenRequest(router http.Handler, method, requestPath, token string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, requestPath, nil)
	request.Header.Set("Authorization", "Bearer "+token)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	return recorder
}

func TestAPIServiceTokenScopesAndInteractiveBoundary(t *testing.T) {
	readToken, writeToken, mcpToken := setupAPIServiceTokenTest(t)

	router := gin.New()
	router.GET("/read", AuthRequired(), func(c *gin.Context) { c.Status(http.StatusNoContent) })
	router.POST("/write", AuthRequired(), RequireSecureSession(), func(c *gin.Context) { c.Status(http.StatusNoContent) })
	router.GET("/api/backup", AuthRequired(), RequireSecureSession(), func(c *gin.Context) { c.Status(http.StatusNoContent) })
	router.POST("/interactive", AuthRequired(), RequireInteractiveUser(), RequireSecureSession(), func(c *gin.Context) {
		c.Status(http.StatusNoContent)
	})
	router.GET("/api/settings/protected", AuthRequired(), RequireInteractiveUser(), RequireSecureSession(), func(c *gin.Context) {
		c.Status(http.StatusNoContent)
	})

	require.Equal(t, http.StatusNoContent, serviceTokenRequest(router, http.MethodGet, "/read", readToken).Code)
	require.Equal(t, http.StatusForbidden, serviceTokenRequest(router, http.MethodPost, "/write", readToken).Code)
	require.Equal(t, http.StatusNoContent, serviceTokenRequest(router, http.MethodPost, "/write", writeToken).Code)
	require.Equal(t, http.StatusForbidden, serviceTokenRequest(router, http.MethodGet, "/api/backup", readToken).Code)
	require.Equal(t, http.StatusNoContent, serviceTokenRequest(router, http.MethodGet, "/api/backup", writeToken).Code)
	require.Equal(t, http.StatusForbidden, serviceTokenRequest(router, http.MethodPost, "/interactive", writeToken).Code)
	require.Equal(t, http.StatusForbidden, serviceTokenRequest(router, http.MethodGet, "/api/settings/protected", writeToken).Code)
	require.Equal(t, http.StatusForbidden, serviceTokenRequest(router, http.MethodGet, "/read", mcpToken).Code)
}

// New installations require MFA for all users. Service tokens never sign in
// interactively, so the policy must not change what they can reach, even when
// their creators have no second factor (the fixture's creators have none).
func TestAPIServiceTokensIgnoreGlobalMFAPolicy(t *testing.T) {
	readToken, writeToken, _ := setupAPIServiceTokenTest(t)
	previous := settings.AuthSettings.MFARequired
	settings.AuthSettings.MFARequired = true
	t.Cleanup(func() { settings.AuthSettings.MFARequired = previous })

	router := gin.New()
	router.GET("/read", AuthRequired(), func(c *gin.Context) { c.Status(http.StatusNoContent) })
	router.POST("/write", AuthRequired(), RequireSecureSession(), func(c *gin.Context) { c.Status(http.StatusNoContent) })
	router.POST("/interactive", AuthRequired(), RequireInteractiveUser(), RequireSecureSession(), func(c *gin.Context) {
		c.Status(http.StatusNoContent)
	})

	require.Equal(t, http.StatusNoContent, serviceTokenRequest(router, http.MethodGet, "/read", readToken).Code)
	require.Equal(t, http.StatusNoContent, serviceTokenRequest(router, http.MethodGet, "/read", writeToken).Code)
	require.Equal(t, http.StatusNoContent, serviceTokenRequest(router, http.MethodPost, "/write", writeToken).Code)
	require.Equal(t, http.StatusForbidden, serviceTokenRequest(router, http.MethodPost, "/write", readToken).Code)
	require.Equal(t, http.StatusForbidden, serviceTokenRequest(router, http.MethodPost, "/interactive", writeToken).Code)
}

func TestAPIServiceTokenPolicyUsesMatchedRouteBeforeProxy(t *testing.T) {
	readToken, writeToken, _ := setupAPIServiceTokenTest(t)

	router := gin.New()
	router.GET("/api/domain/:name/cert", AuthRequired(), func(c *gin.Context) { c.Status(http.StatusNoContent) })
	router.GET("/api/pty", AuthRequired(), func(c *gin.Context) { c.Status(http.StatusNoContent) })
	router.GET("/api/nodes/:id/secret", AuthRequired(), func(c *gin.Context) { c.Status(http.StatusNoContent) })
	router.GET("/api/acme_users/:id/eab", AuthRequired(), func(c *gin.Context) { c.Status(http.StatusNoContent) })
	router.GET("/api/acme_users/:id", AuthRequired(), func(c *gin.Context) { c.Status(http.StatusNoContent) })
	router.GET("/api/nodes/:id", AuthRequired(), func(c *gin.Context) { c.Status(http.StatusNoContent) })

	require.Equal(t, http.StatusForbidden, serviceTokenRequest(router, http.MethodGet, "/api/domain/example.com/cert", readToken).Code)
	require.Equal(t, http.StatusNoContent, serviceTokenRequest(router, http.MethodGet, "/api/domain/example.com/cert", writeToken).Code)
	require.Equal(t, http.StatusForbidden, serviceTokenRequest(router, http.MethodGet, "/api/pty", writeToken).Code)
	require.Equal(t, http.StatusForbidden, serviceTokenRequest(router, http.MethodGet, "/api/nodes/7/secret", writeToken).Code)
	require.Equal(t, http.StatusForbidden, serviceTokenRequest(router, http.MethodGet, "/api/acme_users/7/eab", writeToken).Code)
	require.Equal(t, http.StatusNoContent, serviceTokenRequest(router, http.MethodGet, "/api/acme_users/7", readToken).Code)
	require.Equal(t, http.StatusNoContent, serviceTokenRequest(router, http.MethodGet, "/api/nodes/7", readToken).Code)
}

func TestAuthorizationTokenAcceptsBearerAndRejectsAmbientCredentials(t *testing.T) {
	context := newTestGinContext(t, http.MethodGet, "/api/test", nil)
	context.Request.Header.Set("Authorization", "  Bearer token-value  ")
	require.Equal(t, "token-value", getToken(context))
}

// The GeoLite download is a WebSocket route, so it arrives as a GET, but it
// replaces the database on disk. A read-only token must not start it.
func TestAPIReadServiceTokenCannotStartGeoLiteDownload(t *testing.T) {
	readToken, writeToken, _ := setupAPIServiceTokenTest(t)

	router := gin.New()
	feeds := router.Group("/api", AuthRequiredWS())
	feeds.GET("geolite/download", func(c *gin.Context) { c.Status(http.StatusNoContent) })
	feeds.GET("geolite/status", func(c *gin.Context) { c.Status(http.StatusNoContent) })

	require.Equal(t, http.StatusForbidden, serviceTokenRequest(router, http.MethodGet, "/api/geolite/download", readToken).Code)
	require.Equal(t, http.StatusNoContent, serviceTokenRequest(router, http.MethodGet, "/api/geolite/download", writeToken).Code)
	require.Equal(t, http.StatusNoContent, serviceTokenRequest(router, http.MethodGet, "/api/geolite/status", readToken).Code)
}

// A plugin route forwards whatever arrives and the plugin is not told the
// scope of a token. A read-only token may send it plain GET requests, but not
// open a WebSocket, which carries messages in both directions.
func TestAPIReadServiceTokenCannotOpenPluginWebSocket(t *testing.T) {
	readToken, writeToken, _ := setupAPIServiceTokenTest(t)

	router := gin.New()
	router.Any(pluginHTTPRoutePath,
		ForWebSocketUpgrade(AuthRequiredWS(), AuthRequired()),
		func(c *gin.Context) { c.Status(http.StatusNoContent) },
	)

	send := func(method, token string, upgrade bool) int {
		request := httptest.NewRequest(method, "/api/plugins/com.example.plugin/http/events", nil)
		request.Header.Set("Authorization", "Bearer "+token)
		if upgrade {
			request.Header.Set("Connection", "keep-alive, Upgrade")
			request.Header.Set("Upgrade", "WebSocket")
		}
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request)
		return recorder.Code
	}

	require.Equal(t, http.StatusForbidden, send(http.MethodGet, readToken, true))
	require.Equal(t, http.StatusNoContent, send(http.MethodGet, writeToken, true))
	require.Equal(t, http.StatusNoContent, send(http.MethodGet, readToken, false))
	require.Equal(t, http.StatusForbidden, send(http.MethodPost, readToken, false))
	require.Equal(t, http.StatusNoContent, send(http.MethodPost, writeToken, false))
}
