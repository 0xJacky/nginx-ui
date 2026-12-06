package system

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	internalSystem "github.com/0xJacky/Nginx-UI/internal/system"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	appSettings "github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	cSettings "github.com/uozi-tech/cosy/settings"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func setupInstallHandlerTest(t *testing.T) string {
	t.Helper()

	confDir := t.TempDir()
	confPath := filepath.Join(confDir, "app.ini")
	require.NoError(t, os.WriteFile(confPath, []byte("[app]\n[server]\nPort = 9000\n"), 0644))

	t.Setenv(appSettings.MFARequiredEnv, "")
	appSettings.Init(confPath)
	cSettings.ConfPath = confPath
	cSettings.AppSettings.JwtSecret = ""
	appSettings.NodeSettings.SkipInstallation = false
	appSettings.NodeSettings.Secret = ""
	appSettings.NodeSettings.Demo = false
	appSettings.AuthSettings.MFARequired = false

	dbPath := filepath.Join(confDir, "install.db")
	db, err := gorm.Open(sqlite.Open(dbPath), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.Passkey{}))
	model.Use(db)
	query.Use(db)
	query.SetDefault(db)
	require.NoError(t, db.Create(&model.User{Model: model.Model{ID: 1}, Name: "admin"}).Error)

	require.NoError(t, internalSystem.EnsureInstallSecret())

	// Never contact a real CA from the install tests.
	previousRegister := registerDefaultACMEUser
	registerDefaultACMEUser = func(context.Context) {}

	t.Cleanup(func() {
		registerDefaultACMEUser = previousRegister
		_ = internalSystem.CleanupInstallSecret()
		cSettings.AppSettings.JwtSecret = ""
		appSettings.NodeSettings.SkipInstallation = false
		appSettings.NodeSettings.Secret = ""
		appSettings.NodeSettings.Demo = false
		appSettings.AuthSettings.MFARequired = false
	})

	return confDir
}

func TestInstallNginxUIConsumesInstallSecret(t *testing.T) {
	confDir := setupInstallHandlerTest(t)

	body, err := json.Marshal(InstallJson{
		Email:    "admin@example.com",
		Username: "new-admin",
		Password: "Passw0rd123",
	})
	require.NoError(t, err)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/install", bytes.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")

	InstallNginxUI(c)

	require.Equal(t, http.StatusOK, w.Code)

	_, err = os.Stat(filepath.Join(confDir, internalSystem.InstallSecretFileName))
	require.True(t, os.IsNotExist(err))

	user, err := query.User.Where(query.User.ID.Eq(1)).First()
	require.NoError(t, err)
	require.Equal(t, "new-admin", user.Name)
	require.NotEmpty(t, cSettings.AppSettings.JwtSecret)
}

func postInstall(t *testing.T, email string) *httptest.ResponseRecorder {
	t.Helper()
	return postInstallJSON(t, InstallJson{
		Email:    email,
		Username: "new-admin",
		Password: "Passw0rd123",
	})
}

func postInstallJSON(t *testing.T, payload any) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(payload)
	require.NoError(t, err)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/install", bytes.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	InstallNginxUI(c)
	return w
}

func TestInstallNginxUIRegistersDefaultACMEUserInBackground(t *testing.T) {
	setupInstallHandlerTest(t)

	registered := make(chan string, 1)
	release := make(chan struct{})
	registerDefaultACMEUser = func(context.Context) {
		// The email must already be saved when registration starts.
		registered <- appSettings.CertSettings.Email
		// A slow CA must not hold up the install response.
		<-release
	}
	defer close(release)

	w := postInstall(t, "acme@example.com")
	require.Equal(t, http.StatusOK, w.Code)

	select {
	case email := <-registered:
		require.Equal(t, "acme@example.com", email)
	case <-time.After(5 * time.Second):
		t.Fatal("the default ACME user was not registered after installation")
	}
}

func TestInstallNginxUIDoesNotRegisterACMEUserWhenRejected(t *testing.T) {
	setupInstallHandlerTest(t)

	var calls atomic.Int32
	registerDefaultACMEUser = func(context.Context) { calls.Add(1) }

	w := postInstall(t, "not-an-email")
	require.NotEqual(t, http.StatusOK, w.Code)

	time.Sleep(50 * time.Millisecond)
	require.Zero(t, calls.Load())
}

// storedMFARequired reads the policy back from app.ini, which is what the
// next boot loads.
func storedMFARequired(t *testing.T, confDir string) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(confDir, "app.ini"))
	require.NoError(t, err)
	for _, line := range strings.Split(string(content), "\n") {
		key, value, ok := strings.Cut(line, "=")
		if ok && strings.TrimSpace(key) == "MFARequired" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func TestInstallNginxUIRequiresMFAByDefault(t *testing.T) {
	confDir := setupInstallHandlerTest(t)

	// An older wizard, or a scripted install, does not send the field.
	w := postInstallJSON(t, map[string]string{
		"email":    "admin@example.com",
		"username": "new-admin",
		"password": "Passw0rd123",
	})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.True(t, appSettings.AuthSettings.MFARequired)
	require.Equal(t, "true", storedMFARequired(t, confDir))
}

func TestInstallNginxUIHonorsWizardMFAOptOut(t *testing.T) {
	confDir := setupInstallHandlerTest(t)

	disabled := false
	w := postInstallJSON(t, InstallJson{
		Email:       "admin@example.com",
		Username:    "new-admin",
		Password:    "Passw0rd123",
		MFARequired: &disabled,
	})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.False(t, appSettings.AuthSettings.MFARequired)
	require.Equal(t, "false", storedMFARequired(t, confDir))
}

func TestInstallNginxUIHonorsEnvironmentMFAOptOut(t *testing.T) {
	setupInstallHandlerTest(t)
	// The environment is parsed at boot and overrides app.ini, so it also
	// wins over the wizard switch.
	t.Setenv(appSettings.MFARequiredEnv, "false")
	appSettings.AuthSettings.MFARequired = false

	enabled := true
	w := postInstallJSON(t, InstallJson{
		Email:       "admin@example.com",
		Username:    "new-admin",
		Password:    "Passw0rd123",
		MFARequired: &enabled,
	})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.False(t, appSettings.AuthSettings.MFARequired)
}

func TestInstallNginxUIKeepsMFAOffInDemo(t *testing.T) {
	setupInstallHandlerTest(t)
	// Enrolment is refused on the demo, so requiring it would lock everyone out.
	appSettings.NodeSettings.Demo = true

	w := postInstall(t, "admin@example.com")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.False(t, appSettings.AuthSettings.MFARequired)
}

func TestInstallLockCheckReportsMFADefaultOnlyBeforeInstall(t *testing.T) {
	setupInstallHandlerTest(t)

	check := func() map[string]any {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/install", nil)
		InstallLockCheck(c)
		require.Equal(t, http.StatusOK, w.Code)
		var body map[string]any
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
		return body
	}

	body := check()
	require.Equal(t, false, body["lock"])
	require.Equal(t, true, body["mfa_required"])
	require.Equal(t, false, body["mfa_required_env"])

	t.Setenv(appSettings.MFARequiredEnv, "false")
	body = check()
	require.Equal(t, false, body["mfa_required"])
	require.Equal(t, true, body["mfa_required_env"])

	cSettings.AppSettings.JwtSecret = "installed"
	body = check()
	require.Equal(t, true, body["lock"])
	require.NotContains(t, body, "mfa_required")
	require.NotContains(t, body, "mfa_required_env")
}
