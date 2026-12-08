package system

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/cache"
	"github.com/0xJacky/Nginx-UI/internal/middleware"
	"github.com/0xJacky/Nginx-UI/internal/testdb"
	internaluser "github.com/0xJacky/Nginx-UI/internal/user"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	appSettings "github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	cSettings "github.com/uozi-tech/cosy/settings"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// setupUpgradeChannelStepUpTest mounts the private system routes behind the
// real authentication middleware, with app.ini in a temporary directory.
func setupUpgradeChannelStepUpTest(t *testing.T) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)

	confPath := filepath.Join(t.TempDir(), "app.ini")
	require.NoError(t, os.WriteFile(confPath, []byte("[app]\n[server]\nPort = 9000\n[node]\nUpgradeChannel = stable\n"), 0o644))
	t.Setenv(appSettings.MFARequiredEnv, "")
	appSettings.Init(confPath)
	cSettings.ConfPath = confPath
	cSettings.AppSettings.JwtSecret = "test-secret"
	appSettings.NodeSettings.Demo = false
	appSettings.AuthSettings.MFARequired = false

	cache.InitInMemoryCache()
	t.Cleanup(func() {
		cache.Shutdown()
		cSettings.AppSettings.JwtSecret = ""
		appSettings.NodeSettings.UpgradeChannel = ""
	})

	db, err := gorm.Open(sqlite.Open(testdb.DSN(t)), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.AuthToken{}, &model.Passkey{}))
	model.Use(db)
	query.Use(db)
	query.SetDefault(db)

	router := gin.New()
	InitPrivateRouter(router.Group("/", middleware.AuthRequired()))
	return router
}

func postUpgradeChannel(t *testing.T, router *gin.Engine, token, secureSessionID, channel string) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(gin.H{"channel": channel})
	require.NoError(t, err)

	req := httptest.NewRequest(http.MethodPost, "/upgrade/channel", bytes.NewReader(body))
	req.Header.Set("Authorization", token)
	req.Header.Set("Content-Type", "application/json")
	if secureSessionID != "" {
		req.Header.Set("X-Secure-Session-ID", secureSessionID)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

// The upgrade channel decides which builds the next upgrade fetches, so a user
// with an enrolled second factor must pass the secure-session step-up to
// change it, like the upgrade itself.
func TestSaveUpgradeChannelRequiresSecureSessionForOTPUser(t *testing.T) {
	router := setupUpgradeChannelStepUpTest(t)

	otpUser := &model.User{Model: model.Model{ID: 1}, Name: "otp", Status: true, Language: "en", OTPSecret: []byte("otp-enabled")}
	require.NoError(t, query.User.Create(otpUser))
	payload, err := internaluser.GenerateJWT(otpUser)
	require.NoError(t, err)

	rec := postUpgradeChannel(t, router, payload.Token, "", "dev")
	require.Equal(t, http.StatusUnauthorized, rec.Code, rec.Body.String())
	require.Equal(t, "stable", appSettings.NodeSettings.UpgradeChannel)

	rec = postUpgradeChannel(t, router, payload.Token, "not-a-session", "dev")
	require.Equal(t, http.StatusUnauthorized, rec.Code, rec.Body.String())
	require.Equal(t, "stable", appSettings.NodeSettings.UpgradeChannel)

	// After the step-up the channel is saved.
	rec = postUpgradeChannel(t, router, payload.Token, internaluser.SetSecureSessionID(otpUser.ID), "dev")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, "dev", appSettings.NodeSettings.UpgradeChannel)
}

// A user without a second factor has no step-up to pass and keeps changing the
// channel directly.
func TestSaveUpgradeChannelWithoutSecondFactorNeedsNoSecureSession(t *testing.T) {
	router := setupUpgradeChannelStepUpTest(t)

	plainUser := &model.User{Model: model.Model{ID: 1}, Name: "admin", Status: true, Language: "en"}
	require.NoError(t, query.User.Create(plainUser))
	payload, err := internaluser.GenerateJWT(plainUser)
	require.NoError(t, err)

	rec := postUpgradeChannel(t, router, payload.Token, "", "prerelease")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, "prerelease", appSettings.NodeSettings.UpgradeChannel)
}
