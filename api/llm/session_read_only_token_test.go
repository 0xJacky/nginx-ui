package llm

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/internal/middleware"
	"github.com/0xJacky/Nginx-UI/internal/testdb"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// A conversation holds whatever the administrator pasted into it, so a
// service token limited to api:read reads none of them. A token with
// api:write may change every configuration anyway and keeps the access.
func TestLLMSessionReadsRefuseReadOnlyServiceToken(t *testing.T) {
	gin.SetMode(gin.TestMode)

	originalCryptoSecret := settings.CryptoSettings.Secret
	originalInstanceID := settings.NodeSettings.InstanceID
	settings.CryptoSettings.Secret = "test-crypto-secret"
	settings.NodeSettings.InstanceID = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	t.Cleanup(func() {
		settings.CryptoSettings.Secret = originalCryptoSecret
		settings.NodeSettings.InstanceID = originalInstanceID
	})

	db, err := gorm.Open(sqlite.Open(testdb.DSN(t)), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.MCPServiceToken{}, &model.LLMSession{}))
	// A service token only works while its creator is an enabled user.
	require.NoError(t, db.Create(&model.User{Model: model.Model{ID: 1}, Name: "admin", Status: true}).Error)
	model.Use(db)
	query.Use(db)
	query.SetDefault(db)

	const pasted = "upstream-password-pasted-into-the-chat"
	require.NoError(t, db.Create(&model.LLMSession{
		SessionID: "conversation-1",
		Title:     "Debugging the upstream",
		Path:      TerminalAssistantPath,
		Messages: model.LLMCompletionMessages{
			{Role: openai.ChatMessageRoleUser, Content: pasted},
		},
		MessageCount: 1,
	}).Error)

	_, readToken, err := internalmcp.CreateServiceToken("monitoring", []string{model.APITokenScopeRead}, nil, 1)
	require.NoError(t, err)
	_, writeToken, err := internalmcp.CreateServiceToken("automation", []string{model.APITokenScopeWrite}, nil, 1)
	require.NoError(t, err)

	router := gin.New()
	InitRouter(router.Group("/", middleware.AuthRequired()))

	get := func(path, token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, req)
		return recorder
	}

	for _, path := range []string{
		"/llm_sessions",
		"/llm_sessions/conversation-1",
		"/llm_messages?path=" + url.QueryEscape(TerminalAssistantPath),
	} {
		refused := get(path, readToken)
		assert.Equal(t, http.StatusForbidden, refused.Code, path)
		assert.NotContains(t, refused.Body.String(), pasted, path)
		assert.Contains(t, refused.Body.String(), "write access", path)

		allowed := get(path, writeToken)
		assert.Equal(t, http.StatusOK, allowed.Code, path)
		assert.Contains(t, allowed.Body.String(), pasted, path)
	}
}
