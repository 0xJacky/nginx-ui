package llm

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/cache"
	"github.com/0xJacky/Nginx-UI/internal/middleware"
	"github.com/0xJacky/Nginx-UI/internal/testdb"
	internaluser "github.com/0xJacky/Nginx-UI/internal/user"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	cSettings "github.com/uozi-tech/cosy/settings"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// setupModelsStepUpTest mounts the main-node LLM routes behind the real
// authentication middleware, with a fake provider that counts its requests.
func setupModelsStepUpTest(t *testing.T) (router *gin.Engine, provider *httptest.Server, hits *atomic.Int32) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	cache.InitInMemoryCache()

	originalJWTSecret := cSettings.AppSettings.JwtSecret
	cSettings.AppSettings.JwtSecret = "test-secret"
	t.Cleanup(func() {
		cache.Shutdown()
		cSettings.AppSettings.JwtSecret = originalJWTSecret
	})

	db, err := gorm.Open(sqlite.Open(testdb.DSN(t)), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.AuthToken{}, &model.Passkey{}))
	model.Use(db)
	query.Use(db)
	query.SetDefault(db)

	hits = &atomic.Int32{}
	provider = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"object":"list","data":[{"id":"PROVIDER-MARKER","object":"model","owned_by":"test"}]}`))
	}))
	t.Cleanup(provider.Close)

	router = gin.New()
	InitLocalRouter(router.Group("/", middleware.AuthRequired()))
	return router, provider, hits
}

func postListModels(t *testing.T, router *gin.Engine, token, secureSessionID, baseURL string) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(gin.H{"provider": "custom", "base_url": baseURL, "token": "caller-key"})
	require.NoError(t, err)

	req := httptest.NewRequest(http.MethodPost, "/llm/models", bytes.NewReader(body))
	req.Header.Set("Authorization", token)
	req.Header.Set("Content-Type", "application/json")
	if secureSessionID != "" {
		req.Header.Set("X-Secure-Session-ID", secureSessionID)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

// Listing models makes the server contact the base URL in the request, so a
// user with an enrolled second factor must pass the secure-session step-up
// first, like the other endpoints that test an outbound connection.
func TestListModelsRequiresSecureSessionForOTPUser(t *testing.T) {
	router, provider, hits := setupModelsStepUpTest(t)

	otpUser := &model.User{Model: model.Model{ID: 1}, Name: "otp", Status: true, Language: "en", OTPSecret: []byte("otp-enabled")}
	require.NoError(t, query.User.Create(otpUser))
	payload, err := internaluser.GenerateJWT(otpUser)
	require.NoError(t, err)

	rec := postListModels(t, router, payload.Token, "", provider.URL)
	require.Equal(t, http.StatusUnauthorized, rec.Code, rec.Body.String())
	require.Zero(t, hits.Load(), "provider must not be contacted without a secure session")

	rec = postListModels(t, router, payload.Token, "not-a-session", provider.URL)
	require.Equal(t, http.StatusUnauthorized, rec.Code, rec.Body.String())
	require.Zero(t, hits.Load(), "provider must not be contacted with an invalid secure session")

	// After the step-up the settings form can still list the models.
	rec = postListModels(t, router, payload.Token, internaluser.SetSecureSessionID(otpUser.ID), provider.URL)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), "PROVIDER-MARKER")
	require.EqualValues(t, 1, hits.Load())
}

// A user without a second factor has no step-up to pass and keeps listing the
// models directly.
func TestListModelsWithoutSecondFactorNeedsNoSecureSession(t *testing.T) {
	router, provider, hits := setupModelsStepUpTest(t)

	plainUser := &model.User{Model: model.Model{ID: 1}, Name: "admin", Status: true, Language: "en"}
	require.NoError(t, query.User.Create(plainUser))
	payload, err := internaluser.GenerateJWT(plainUser)
	require.NoError(t, err)

	rec := postListModels(t, router, payload.Token, "", provider.URL)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), "PROVIDER-MARKER")
	require.EqualValues(t, 1, hits.Load())
}
