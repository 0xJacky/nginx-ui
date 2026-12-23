package user

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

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

func setupShortTokenSecurityTest(t *testing.T) (*gin.Engine, *gorm.DB, *model.User, string) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	cache.InitInMemoryCache()

	previousSecret := cSettings.AppSettings.JwtSecret
	previousHTTPS := cSettings.ServerSettings.EnableHTTPS
	cSettings.AppSettings.JwtSecret = "short-token-security-test-secret"
	cSettings.ServerSettings.EnableHTTPS = false
	db, err := gorm.Open(sqlite.Open(testdb.DSN(t, "short-token")), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.AuthToken{}, &model.Passkey{}))
	model.Use(db)
	query.Use(db)
	query.SetDefault(db)

	u := &model.User{Model: model.Model{ID: 1}, Name: "short-token-user", Status: true}
	require.NoError(t, db.Create(u).Error)
	payload, err := internaluser.GenerateJWT(u)
	require.NoError(t, err)

	router := gin.New()
	public := router.Group("/api")
	InitAuthRouter(public)
	httpRoutes := router.Group("/api", middleware.AuthRequired())
	InitTokenRouter(httpRoutes)
	httpRoutes.GET("/nginx/status", func(c *gin.Context) { c.Status(http.StatusNoContent) })
	httpRoutes.POST("/system/restart", func(c *gin.Context) { c.Status(http.StatusNoContent) })
	wsRoutes := router.Group("/api", middleware.AuthRequiredWS())
	wsRoutes.GET("/nginx/detail_status/ws", func(c *gin.Context) { c.Status(http.StatusNoContent) })

	t.Cleanup(func() {
		cache.Shutdown()
		cSettings.AppSettings.JwtSecret = previousSecret
		cSettings.ServerSettings.EnableHTTPS = previousHTTPS
	})
	return router, db, u, payload.Token
}

func shortTokenRequest(router http.Handler, method, path, authorization string, withCookie bool) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}
	if withCookie {
		req.AddCookie(&http.Cookie{Name: middleware.SecureSessionCookieName + "_http", Value: "forged-nonempty-cookie"})
	}
	response := httptest.NewRecorder()
	router.ServeHTTP(response, req)
	return response
}

func issueWebSocketToken(t *testing.T, router http.Handler, jwt string) string {
	t.Helper()
	response := shortTokenRequest(router, http.MethodPost, "/api/token/short", "Bearer "+jwt, true)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var body struct {
		ShortToken string `json:"short_token"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
	require.Len(t, body.ShortToken, 16)
	return body.ShortToken
}

func TestShortTokenOnlyAuthenticatesWebSocketRoutes(t *testing.T) {
	router, db, u, jwt := setupShortTokenSecurityTest(t)
	shortToken := issueWebSocketToken(t, router, jwt)

	require.Equal(t, http.StatusNoContent, shortTokenRequest(router, http.MethodGet, "/api/nginx/status", "Bearer "+jwt, false).Code)
	require.Equal(t, http.StatusForbidden, shortTokenRequest(router, http.MethodGet, "/api/nginx/status", "Bearer "+shortToken, false).Code)
	require.Equal(t, http.StatusForbidden, shortTokenRequest(router, http.MethodPost, "/api/system/restart", "Bearer "+shortToken, false).Code)
	require.Equal(t, http.StatusForbidden, shortTokenRequest(router, http.MethodPost, "/api/token/short", "Bearer "+shortToken, true).Code)
	require.Equal(t, http.StatusForbidden, shortTokenRequest(router, http.MethodPost, "/api/token/short", "Bearer "+shortToken, false).Code)
	require.Equal(t, http.StatusNoContent, shortTokenRequest(router, http.MethodGet, "/api/nginx/detail_status/ws?token="+shortToken, "", true).Code)
	wsJWT := base64.RawURLEncoding.EncodeToString([]byte(jwt))
	require.Equal(t, http.StatusNoContent, shortTokenRequest(router, http.MethodGet, "/api/nginx/detail_status/ws?token="+wsJWT, "", false).Code)

	loaded, ok := internaluser.GetTokenUserByShortToken(shortToken)
	require.True(t, ok)
	require.Equal(t, u.ID, loaded.ID)

	legacyShortToken := "legacyshorttoken"
	legacy := &model.AuthToken{UserID: u.ID, ShortToken: legacyShortToken, ExpiredAt: time.Now().Add(time.Hour).Unix()}
	require.NoError(t, db.Create(legacy).Error)
	require.Equal(t, http.StatusForbidden, shortTokenRequest(router, http.MethodGet, "/api/nginx/status", legacyShortToken, false).Code)
	require.Equal(t, http.StatusForbidden, shortTokenRequest(router, http.MethodGet, "/api/nginx/detail_status/ws?token="+legacyShortToken, "", true).Code)
	var legacyCount int64
	require.NoError(t, db.Model(&model.AuthToken{}).Where("short_token = ?", legacyShortToken).Count(&legacyCount).Error)
	require.Zero(t, legacyCount)
}

func TestLogoutRevokesOnlyIssuingSessionAndItsShortTokens(t *testing.T) {
	router, db, u, firstJWT := setupShortTokenSecurityTest(t)
	var firstRow model.AuthToken
	require.NoError(t, db.Where("token = ?", firstJWT).Take(&firstRow).Error)
	firstMinted := issueWebSocketToken(t, router, firstJWT)
	var firstMintedRow model.AuthToken
	require.NoError(t, db.Where("short_token = ?", firstMinted).Take(&firstMintedRow).Error)

	secondPayload, err := internaluser.GenerateJWT(u)
	require.NoError(t, err)
	secondJWT := secondPayload.Token
	require.NotEqual(t, firstJWT, secondJWT)
	secondMinted := issueWebSocketToken(t, router, secondJWT)
	var secondRow model.AuthToken
	require.NoError(t, db.Where("token = ?", secondJWT).Take(&secondRow).Error)
	require.Equal(t, http.StatusNoContent, shortTokenRequest(router, http.MethodGet, "/api/nginx/detail_status/ws?token="+firstMinted, "", true).Code)
	_, ok := internaluser.GetTokenUserByShortToken(firstRow.ShortToken)
	require.True(t, ok)
	_, ok = internaluser.GetTokenUserByShortToken(secondMinted)
	require.True(t, ok)
	cache.Del("auth_token:" + firstJWT)
	_, cached := internaluser.GetCachedShortTokenData(firstRow.ShortToken)
	require.True(t, cached)

	response := shortTokenRequest(router, http.MethodDelete, "/api/logout", "Bearer "+firstJWT, false)
	require.Equal(t, http.StatusNoContent, response.Code, response.Body.String())
	_, ok = internaluser.GetTokenUser(firstJWT)
	require.False(t, ok)
	_, ok = internaluser.GetTokenUserByShortToken(firstRow.ShortToken)
	require.False(t, ok)
	_, ok = internaluser.GetTokenUserByShortToken(firstMinted)
	require.False(t, ok)
	_, cached = internaluser.GetCachedShortTokenData(firstRow.ShortToken)
	require.False(t, cached)
	// A second instance may still hold these cache entries after DB revocation.
	internaluser.CacheToken(&firstRow)
	internaluser.CacheToken(&firstMintedRow)
	_, ok = internaluser.GetTokenUser(firstJWT)
	require.False(t, ok)
	_, ok = internaluser.GetTokenUserByShortToken(firstMinted)
	require.False(t, ok)
	_, ok = internaluser.GetTokenUser(secondJWT)
	require.True(t, ok)
	_, ok = internaluser.GetTokenUserByShortToken(secondMinted)
	require.True(t, ok)
	var secondMintedRow model.AuthToken
	require.NoError(t, db.Where("short_token = ?", secondMinted).Take(&secondMintedRow).Error)
	require.NoError(t, internaluser.RevokeShortToken(secondMinted))
	internaluser.CacheToken(&secondMintedRow)
	_, ok = internaluser.GetTokenUserByShortToken(secondMinted)
	require.False(t, ok)
	_, ok = internaluser.GetTokenUser(secondJWT)
	require.True(t, ok)

	response = shortTokenRequest(router, http.MethodDelete, "/api/logout", secondJWT, false)
	require.Equal(t, http.StatusNoContent, response.Code, response.Body.String())
	_, ok = internaluser.GetTokenUserByShortToken(secondRow.ShortToken)
	require.False(t, ok)
}

// The token in the URL opens a WebSocket only for the browser it was issued to.
func TestShortTokenNeedsCookieOfItsBrowser(t *testing.T) {
	router, db, u, jwt := setupShortTokenSecurityTest(t)
	shortToken := issueWebSocketToken(t, router, jwt)
	handshake := func(token, cookie string) int {
		request := httptest.NewRequest(http.MethodGet, "/api/nginx/detail_status/ws?token="+token, nil)
		if cookie != "" {
			request.AddCookie(&http.Cookie{Name: middleware.SecureSessionCookieName + "_http", Value: cookie})
		}
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		return response.Code
	}

	require.Equal(t, http.StatusForbidden, handshake(shortToken, ""))
	require.Equal(t, http.StatusForbidden, handshake(shortToken, "another-browser"))
	require.Equal(t, http.StatusForbidden, shortTokenRequest(router, http.MethodPost, "/api/token/short", jwt, false).Code)
	// The router of a build with the web UI sets a cookie on every request.
	router.POST("/embedded/token/short", middleware.SecureSessionCookie(), middleware.AuthRequired(), IssueShortToken)
	require.Equal(t, http.StatusForbidden, shortTokenRequest(router, http.MethodPost, "/embedded/token/short", jwt, false).Code)
	require.Equal(t, http.StatusOK, shortTokenRequest(router, http.MethodPost, "/embedded/token/short", jwt, true).Code)
	// Every connection and reconnect of the browser, whichever tab opens it.
	for range 3 {
		require.Equal(t, http.StatusNoContent, handshake(shortToken, "forged-nonempty-cookie"))
	}

	// A token issued before tokens were bound to a browser.
	require.NoError(t, db.Model(&model.AuthToken{}).Where("short_token = ?", shortToken).Update("browser_hash", "").Error)
	require.Equal(t, http.StatusForbidden, handshake(shortToken, "forged-nonempty-cookie"))
	require.ErrorIs(t, db.Where("short_token = ?", shortToken).Take(&model.AuthToken{}).Error, gorm.ErrRecordNotFound)
	require.Equal(t, http.StatusNoContent, shortTokenRequest(router, http.MethodGet, "/api/nginx/status", jwt, false).Code)
	// The one stored with the login itself was never handed out.
	var login model.AuthToken
	require.NoError(t, db.Where("token = ? AND user_id = ?", jwt, u.ID).Take(&login).Error)
	require.Equal(t, http.StatusForbidden, handshake(login.ShortToken, "forged-nonempty-cookie"))
}

// The two-factor session is sent in a header when the token is requested, and
// the token stands for it in the handshake.
func TestShortTokenStandsForSecureSession(t *testing.T) {
	router, db, u, jwt := setupShortTokenSecurityTest(t)
	require.NoError(t, db.Model(u).Update("otp_secret", []byte("enrolled")).Error)
	router.GET("/api/secure/ws", middleware.AuthRequiredWS(), middleware.RequireSecureSession(),
		func(c *gin.Context) { c.Status(http.StatusNoContent) })
	secureSession := internaluser.SetSecureSessionID(u.ID)

	request := func(body, session string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/token/short", strings.NewReader(body))
		req.Header.Set("Authorization", jwt)
		req.Header.Set("X-Secure-Session-ID", session)
		req.AddCookie(&http.Cookie{Name: middleware.SecureSessionCookieName + "_http", Value: "forged-nonempty-cookie"})
		response := httptest.NewRecorder()
		router.ServeHTTP(response, req)
		return response
	}
	tokenOf := func(response *httptest.ResponseRecorder) string {
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		var body map[string]string
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
		return body["short_token"]
	}
	handshake := func(token, query string) int {
		return shortTokenRequest(router, http.MethodGet, "/api/secure/ws?token="+token+query, "", true).Code
	}

	secure := tokenOf(request(`{"secure_session":true}`, secureSession))
	require.Equal(t, http.StatusNoContent, handshake(secure, ""))
	require.Equal(t, http.StatusForbidden, shortTokenRequest(router, http.MethodGet, "/api/secure/ws?token="+secure, "", false).Code)
	var row model.AuthToken
	require.NoError(t, db.Where("short_token = ?", secure).Take(&row).Error)
	require.LessOrEqual(t, row.ExpiredAt, time.Now().Add(time.Minute).Unix())

	// Without asking for it, a token does not stand for the session, which a
	// web UI from before the update sends in the URL.
	for _, body := range []string{"", "{}"} {
		plain := tokenOf(request(body, secureSession))
		require.Equal(t, http.StatusUnauthorized, handshake(plain, ""))
		require.Equal(t, http.StatusNoContent, handshake(plain, "&X-Secure-Session-ID="+secureSession))
	}

	require.Equal(t, http.StatusUnauthorized, request(`{"secure_session":true}`, "").Code)
	require.Equal(t, http.StatusUnauthorized, request(`{"secure_session":true}`, internaluser.SetSecureSessionID(u.ID+1)).Code)
	require.Equal(t, http.StatusBadRequest, request(`{`, secureSession).Code)

	// The session is verified again in the handshake, and the token expires.
	require.NoError(t, db.Model(u).Update("mfa_version", 7).Error)
	require.Equal(t, http.StatusUnauthorized, handshake(secure, ""))
	require.NoError(t, db.Model(&model.AuthToken{}).Where("short_token = ?", secure).Update("expired_at", time.Now().Unix()-1).Error)
	require.Equal(t, http.StatusForbidden, handshake(secure, ""))
	require.Equal(t, http.StatusNoContent, shortTokenRequest(router, http.MethodGet, "/api/nginx/status", jwt, false).Code)
}

// An instance with HTTPS behind a proxy that serves it over HTTP: the browser
// stores no Secure cookie there.
func TestShortTokenBehindPlainHTTPProxy(t *testing.T) {
	router, _, _, jwt := setupShortTokenSecurityTest(t)
	cSettings.ServerSettings.EnableHTTPS = true
	for _, tt := range []struct {
		origin, name string
		secure       bool
	}{
		{"http://panel.example.com", middleware.SecureSessionCookieName + "_http", false},
		{"https://panel.example.com", middleware.SecureSessionCookieName, true},
	} {
		t.Run(tt.origin, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, "/api/token/short", nil)
			request.Header.Set("Authorization", jwt)
			request.Header.Set("Origin", tt.origin)
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			require.Equal(t, http.StatusOK, response.Code, response.Body.String())
			var body map[string]string
			require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
			cookies := response.Result().Cookies()
			require.Len(t, cookies, 1)
			require.Equal(t, tt.name, cookies[0].Name)
			require.Equal(t, tt.secure, cookies[0].Secure)
			require.True(t, cookies[0].HttpOnly)

			handshake := httptest.NewRequest(http.MethodGet, "/api/nginx/detail_status/ws?token="+body["short_token"], nil)
			handshake.AddCookie(cookies[0])
			response = httptest.NewRecorder()
			router.ServeHTTP(response, handshake)
			require.Equal(t, http.StatusNoContent, response.Code)
		})
	}
}
