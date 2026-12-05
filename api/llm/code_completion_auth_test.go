package llm

import (
	"net/http"
	"net/http/httptest"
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

// Code completion keys its in-flight requests by user. A service token
// carries none, so the route refuses it before the WebSocket upgrade instead
// of failing on the first completion request.
func TestCodeCompletionRefusesServiceToken(t *testing.T) {
	gin.SetMode(gin.TestMode)

	originalEnabled := settings.OpenAISettings.EnableCodeCompletion
	originalCryptoSecret := settings.CryptoSettings.Secret
	originalInstanceID := settings.NodeSettings.InstanceID
	settings.OpenAISettings.EnableCodeCompletion = true
	settings.CryptoSettings.Secret = "test-crypto-secret"
	settings.NodeSettings.InstanceID = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	t.Cleanup(func() {
		settings.OpenAISettings.EnableCodeCompletion = originalEnabled
		settings.CryptoSettings.Secret = originalCryptoSecret
		settings.NodeSettings.InstanceID = originalInstanceID
	})

	db, err := gorm.Open(sqlite.Open(testdb.DSN(t)), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.MCPServiceToken{}))
	// A service token only works while its creator is an enabled user.
	require.NoError(t, db.Create(&model.User{Model: model.Model{ID: 1}, Name: "admin", Status: true}).Error)
	model.Use(db)
	query.Use(db)
	query.SetDefault(db)

	_, token, err := internalmcp.CreateServiceToken("ci", []string{model.APITokenScopeWrite}, nil, 1)
	require.NoError(t, err)

	router := gin.New()
	InitLocalWebSocketRouter(router.Group("/", middleware.AuthRequiredWS()))

	req := httptest.NewRequest(http.MethodGet, "/code_completion", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "websocket")
	req.Header.Set("Sec-WebSocket-Version", "13")
	req.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
	// A same-origin handshake, so only the caller check can refuse it.
	req.Header.Set("Origin", "http://example.com")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, req)

	assert.Equal(t, http.StatusForbidden, recorder.Code)
	assert.Contains(t, recorder.Body.String(), "interactive administrator")
}
