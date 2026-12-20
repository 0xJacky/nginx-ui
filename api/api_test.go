package api

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/cache"
	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/internal/middleware"
	"github.com/0xJacky/Nginx-UI/internal/testdb"
	internaluser "github.com/0xJacky/Nginx-UI/internal/user"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	cosysettings "github.com/uozi-tech/cosy/settings"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestActorName(t *testing.T) {
	gin.SetMode(gin.TestMode)

	principal := &internalmcp.ServiceTokenPrincipal{
		PublicID:  "token-1",
		Name:      "ci",
		Scopes:    []string{model.APITokenScopeWrite},
		CreatorID: 2,
	}
	admin := &model.User{Model: model.Model{ID: 2}, Name: "admin"}

	for name, tc := range map[string]struct {
		values map[string]any
		want   string
	}{
		"interactive user": {values: map[string]any{"user": admin}, want: "admin"},
		"service token":    {values: map[string]any{internalmcp.ServiceTokenPrincipalKey: principal}, want: "token:ci"},
		// The token is the actor even if a user was put in the context too.
		"service token and user": {
			values: map[string]any{internalmcp.ServiceTokenPrincipalKey: principal, "user": admin},
			want:   "token:ci",
		},
		"nothing":              {values: map[string]any{}, want: ""},
		"nil principal":        {values: map[string]any{internalmcp.ServiceTokenPrincipalKey: (*internalmcp.ServiceTokenPrincipal)(nil)}, want: ""},
		"wrong user type":      {values: map[string]any{"user": "admin"}, want: ""},
		"wrong principal type": {values: map[string]any{internalmcp.ServiceTokenPrincipalKey: "ci"}, want: ""},
	} {
		t.Run(name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			for key, value := range tc.values {
				c.Set(key, value)
			}
			assert.NotPanics(t, func() {
				assert.Equal(t, tc.want, ActorName(c))
			})
		})
	}
}

// TestActorNameThroughAuthMiddleware checks the name against what the real
// authentication middleware puts in the context: a logged-in administrator is
// still recorded by name, and a service token, which carries no user, is
// recorded by its own name instead of panicking.
func TestActorNameThroughAuthMiddleware(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cache.InitInMemoryCache()
	t.Cleanup(cache.Shutdown)

	originalJWTSecret := cosysettings.AppSettings.JwtSecret
	originalCryptoSecret := settings.CryptoSettings.Secret
	originalInstanceID := settings.NodeSettings.InstanceID
	originalNodeSecret := settings.NodeSettings.Secret
	cosysettings.AppSettings.JwtSecret = "test-secret"
	settings.CryptoSettings.Secret = "test-crypto-secret"
	settings.NodeSettings.InstanceID = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	settings.NodeSettings.Secret = "test-node-secret"
	t.Cleanup(func() {
		cosysettings.AppSettings.JwtSecret = originalJWTSecret
		settings.CryptoSettings.Secret = originalCryptoSecret
		settings.NodeSettings.InstanceID = originalInstanceID
		settings.NodeSettings.Secret = originalNodeSecret
	})

	db, err := gorm.Open(sqlite.Open(testdb.DSN(t)), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.AuthToken{}, &model.Passkey{}, &model.MCPServiceToken{}))
	model.Use(db)
	query.Use(db)
	query.SetDefault(db)

	admin := &model.User{Name: "alice", Status: true, Language: "en"}
	require.NoError(t, db.Create(admin).Error)
	payload, err := internaluser.GenerateJWT(admin)
	require.NoError(t, err)
	_, serviceToken, err := internalmcp.CreateServiceToken("deploy-bot", []string{model.APITokenScopeWrite}, nil, admin.ID)
	require.NoError(t, err)

	router := gin.New()
	router.POST("/actor", middleware.AuthRequired(), func(c *gin.Context) {
		c.String(http.StatusOK, ActorName(c))
	})

	for name, tc := range map[string]struct {
		headers map[string]string
		want    string
	}{
		"interactive user": {headers: map[string]string{"Authorization": "Bearer " + payload.Token}, want: "alice"},
		"service token":    {headers: map[string]string{"Authorization": "Bearer " + serviceToken}, want: "token:deploy-bot"},
		// A cluster node acts as the initial administrator, as before.
		"cluster node": {headers: map[string]string{"X-Node-Secret": "test-node-secret"}, want: "alice"},
	} {
		t.Run(name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/actor", nil)
			for key, value := range tc.headers {
				req.Header.Set(key, value)
			}
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, req)

			require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
			assert.Equal(t, tc.want, recorder.Body.String())
		})
	}
}

func TestBatchIDsKeepsNamesAsSent(t *testing.T) {
	// cosy accepts a list of strings and numbers, or a single one.
	assert.Equal(t, []string{"my site.conf", "12"}, BatchIDs(map[string]any{"ids": []any{"my site.conf", float64(12)}}))
	assert.Equal(t, []string{"my site.conf"}, BatchIDs(map[string]any{"ids": "my site.conf"}))
}
