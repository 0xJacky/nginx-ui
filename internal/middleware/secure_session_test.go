package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/cache"
	"github.com/0xJacky/Nginx-UI/internal/nodeauth"
	"github.com/0xJacky/Nginx-UI/internal/testdb"
	internaluser "github.com/0xJacky/Nginx-UI/internal/user"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	cSettings "github.com/uozi-tech/cosy/settings"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestSecureSessionCookie(t *testing.T) {
	gin.SetMode(gin.TestMode)
	previousHTTPS := cSettings.ServerSettings.EnableHTTPS
	cSettings.ServerSettings.EnableHTTPS = true
	t.Cleanup(func() { cSettings.ServerSettings.EnableHTTPS = previousHTTPS })

	t.Run("sets cookie when not present", func(t *testing.T) {
		r := gin.New()
		r.Use(SecureSessionCookie())
		r.GET("/", func(c *gin.Context) {
			c.String(http.StatusOK, "ok")
		})

		req := httptest.NewRequest(http.MethodGet, "/", nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		cookies := w.Result().Cookies()
		var found *http.Cookie
		for _, c := range cookies {
			if c.Name == SecureSessionCookieName {
				found = c
				break
			}
		}

		assert.NotNil(t, found, "session cookie should be set")
		assert.NotEmpty(t, found.Value)
		assert.True(t, found.HttpOnly, "cookie must be HttpOnly")
		assert.Equal(t, http.SameSiteLaxMode, found.SameSite, "cookie must be SameSite=Lax")
		assert.Equal(t, "/", found.Path)
	})

	t.Run("does not overwrite existing cookie", func(t *testing.T) {
		r := gin.New()
		r.Use(SecureSessionCookie())
		r.GET("/", func(c *gin.Context) {
			c.String(http.StatusOK, "ok")
		})

		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.AddCookie(&http.Cookie{Name: SecureSessionCookieName, Value: "existing-value"})
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		cookies := w.Result().Cookies()
		for _, c := range cookies {
			if c.Name == SecureSessionCookieName {
				t.Fatal("should not set a new cookie when one already exists")
			}
		}
	})

	t.Run("cookie value is 32 hex chars", func(t *testing.T) {
		r := gin.New()
		r.Use(SecureSessionCookie())
		r.GET("/", func(c *gin.Context) {
			c.String(http.StatusOK, "ok")
		})

		req := httptest.NewRequest(http.MethodGet, "/", nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		for _, c := range w.Result().Cookies() {
			if c.Name == SecureSessionCookieName {
				assert.Len(t, c.Value, 32, "hex-encoded 16 bytes = 32 chars")
				return
			}
		}
		t.Fatal("cookie not found")
	})
}

func TestSecureSessionCookieUsesSeparateNameOverHTTP(t *testing.T) {
	gin.SetMode(gin.TestMode)
	previousHTTPS := cSettings.ServerSettings.EnableHTTPS
	cSettings.ServerSettings.EnableHTTPS = false
	t.Cleanup(func() { cSettings.ServerSettings.EnableHTTPS = previousHTTPS })

	r := gin.New()
	r.Use(SecureSessionCookie())
	r.GET("/", func(c *gin.Context) { c.Status(http.StatusNoContent) })

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	var found *http.Cookie
	for _, cookie := range w.Result().Cookies() {
		if cookie.Name == insecureSecureSessionCookieName {
			found = cookie
			break
		}
	}
	require.NotNil(t, found)
	assert.False(t, found.Secure)
}

func TestVerifiedNodePrincipalBypassesInternalSecureSessionOnly(t *testing.T) {
	gin.SetMode(gin.TestMode)
	principal := &nodeauth.Principal{CredentialID: "credential", AuthMethod: model.NodeAuthMethodPaired}

	internalRouter := gin.New()
	internalRouter.POST("/internal", func(c *gin.Context) {
		c.Set(nodeauth.GinPrincipalKey, principal)
		c.Next()
	}, RequireSecureSession(), func(c *gin.Context) {
		c.Status(http.StatusNoContent)
	})
	request := httptest.NewRequest(http.MethodPost, "/internal", nil)
	recorder := httptest.NewRecorder()
	internalRouter.ServeHTTP(recorder, request)
	require.Equal(t, http.StatusNoContent, recorder.Code)

	adminRouter := gin.New()
	adminRouter.POST("/admin", func(c *gin.Context) {
		c.Set(nodeauth.GinPrincipalKey, principal)
		c.Next()
	}, RequireInteractiveUser(), RequireSecureSession(), func(c *gin.Context) {
		c.Status(http.StatusNoContent)
	})
	request = httptest.NewRequest(http.MethodPost, "/admin", nil)
	recorder = httptest.NewRecorder()
	adminRouter.ServeHTTP(recorder, request)
	require.Equal(t, http.StatusForbidden, recorder.Code)
}

// Cluster requests reach a child as a node principal, which never signs in
// interactively, so a child installed with MFA required keeps serving them.
func TestNodePrincipalIgnoresGlobalMFAPolicy(t *testing.T) {
	gin.SetMode(gin.TestMode)
	previous := settings.AuthSettings.MFARequired
	settings.AuthSettings.MFARequired = true
	t.Cleanup(func() { settings.AuthSettings.MFARequired = previous })

	principal := &nodeauth.Principal{CredentialID: "credential", AuthMethod: model.NodeAuthMethodPaired}
	router := gin.New()
	router.POST("/internal", func(c *gin.Context) {
		c.Set(nodeauth.GinPrincipalKey, principal)
		c.Next()
	}, RequireSecureSession(), func(c *gin.Context) {
		c.Status(http.StatusNoContent)
	})
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/internal", nil))
	require.Equal(t, http.StatusNoContent, recorder.Code)
}

func TestEnsureSecureSessionCookie(t *testing.T) {
	gin.SetMode(gin.TestMode)
	previousHTTPS := cSettings.ServerSettings.EnableHTTPS
	cSettings.ServerSettings.EnableHTTPS = true
	t.Cleanup(func() { cSettings.ServerSettings.EnableHTTPS = previousHTTPS })

	r := gin.New()
	r.POST("/login", func(c *gin.Context) {
		EnsureSecureSessionCookie(c)
		c.String(http.StatusOK, "ok")
	})

	req := httptest.NewRequest(http.MethodPost, "/login", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	cookies := w.Result().Cookies()
	var found *http.Cookie
	for _, c := range cookies {
		if c.Name == SecureSessionCookieName {
			found = c
			break
		}
	}

	assert.NotNil(t, found, "session cookie should be set")
	assert.NotEmpty(t, found.Value)
	assert.True(t, found.HttpOnly, "cookie must be HttpOnly")
	assert.Equal(t, http.SameSiteLaxMode, found.SameSite, "cookie must be SameSite=Lax")
	assert.Equal(t, "/", found.Path)
}

func TestRequireSecureSessionAppliesToPasskeyOnlyUsers(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cache.InitInMemoryCache()
	t.Cleanup(cache.Shutdown)

	dbName := testdb.DSN(t)
	db, err := gorm.Open(sqlite.Open(dbName), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.Passkey{}))
	model.Use(db)

	passkeyUser := &model.User{Model: model.Model{ID: 1}, Name: "passkey", Status: true}
	require.NoError(t, db.Create(passkeyUser).Error)
	require.NoError(t, db.Create(&model.Passkey{UserID: passkeyUser.ID, Name: "key"}).Error)

	router := gin.New()
	router.POST("/sensitive", func(c *gin.Context) {
		c.Set("user", passkeyUser)
		c.Next()
	}, RequireSecureSession(), func(c *gin.Context) {
		c.String(http.StatusOK, "ok")
	})

	req := httptest.NewRequest(http.MethodPost, "/sensitive", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusUnauthorized, w.Code)

	sessionID := internaluser.SetSecureSessionID(passkeyUser.ID)
	req = httptest.NewRequest(http.MethodPost, "/sensitive", nil)
	req.Header.Set("X-Secure-Session-ID", sessionID)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)
}

func TestRequireSecureSessionFailsClosedWhenPasskeyLookupFails(t *testing.T) {
	gin.SetMode(gin.TestMode)

	dbName := testdb.DSN(t)
	db, err := gorm.Open(sqlite.Open(dbName), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.Passkey{}))
	model.Use(db)

	passkeyUser := &model.User{Model: model.Model{ID: 1}, Name: "passkey", Status: true}
	require.NoError(t, db.Create(passkeyUser).Error)
	require.NoError(t, db.Create(&model.Passkey{UserID: passkeyUser.ID, Name: "key"}).Error)
	require.NoError(t, db.Migrator().DropTable(&model.Passkey{}))

	handlerCalled := false
	router := gin.New()
	router.POST("/sensitive", func(c *gin.Context) {
		c.Set("user", passkeyUser)
		c.Next()
	}, RequireSecureSession(), func(c *gin.Context) {
		handlerCalled = true
		c.Status(http.StatusNoContent)
	})

	req := httptest.NewRequest(http.MethodPost, "/sensitive", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.False(t, handlerCalled)
}

func TestRequireSecureSessionAllowsUserWithoutPasskey(t *testing.T) {
	gin.SetMode(gin.TestMode)

	dbName := testdb.DSN(t)
	db, err := gorm.Open(sqlite.Open(dbName), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.Passkey{}))
	model.Use(db)

	userWithoutPasskey := &model.User{Model: model.Model{ID: 1}, Name: "password-only", Status: true}
	require.NoError(t, db.Create(userWithoutPasskey).Error)

	router := gin.New()
	router.POST("/sensitive", func(c *gin.Context) {
		c.Set("user", userWithoutPasskey)
		c.Next()
	}, RequireSecureSession(), func(c *gin.Context) {
		c.Status(http.StatusNoContent)
	})

	req := httptest.NewRequest(http.MethodPost, "/sensitive", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusNoContent, w.Code)
}

func TestUserNeedsSecureSessionFailsClosedWithoutDatabase(t *testing.T) {
	previousDB := model.UseDB()
	model.Use(nil)
	t.Cleanup(func() {
		model.Use(previousDB)
	})

	needsSecureSession, err := userNeedsSecureSession(&model.User{
		Model: model.Model{ID: 1},
	})

	require.NoError(t, err)
	assert.True(t, needsSecureSession)
}
