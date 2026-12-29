package user

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/middleware"
	internaluser "github.com/0xJacky/Nginx-UI/internal/user"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
)

const currentUserPassword = " old password "

// setupCurrentUser signs in user 2 of the fixture, who has a password, and
// returns the routes the user reaches together with the session.
func setupCurrentUser(t *testing.T) (manageUserAuthorizationFixture, *gin.Engine, *internaluser.AccessTokenPayload) {
	t.Helper()
	fixture := setupManageUserAuthorizationFixture(t)
	hash, err := bcrypt.GenerateFromPassword([]byte(currentUserPassword), bcrypt.MinCost)
	require.NoError(t, err)
	require.NoError(t, fixture.database.Model(&model.User{}).Where("id = ?", 2).Update("password", string(hash)).Error)

	var current model.User
	require.NoError(t, fixture.database.First(&current, 2).Error)
	session, err := internaluser.GenerateJWT(&current)
	require.NoError(t, err)

	router := gin.New()
	InitUserRouter(router.Group("/api", middleware.AuthRequired()))
	return fixture, router, session
}

func storedUser(t *testing.T, fixture manageUserAuthorizationFixture, id uint64) model.User {
	t.Helper()
	var stored model.User
	require.NoError(t, fixture.database.First(&stored, id).Error)
	return stored
}

func TestGetCurrentUserLeavesOutThePassword(t *testing.T) {
	fixture, router, session := setupCurrentUser(t)

	response := performUserRequest(router, http.MethodGet, "/api/user", session.Token, nil)

	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var body map[string]any
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
	assert.Equal(t, "managed-user", body["name"])
	assert.NotContains(t, response.Body.String(), storedUser(t, fixture, 2).Password)
}

func TestUpdateCurrentUserChangesOnlyTheProfileOfTheCaller(t *testing.T) {
	fixture, router, session := setupCurrentUser(t)
	before := storedUser(t, fixture, 2)

	response := performUserRequest(router, http.MethodPost, "/api/user", session.Token, gin.H{
		"name": "new-name", "language": "zh_CN",
		// None of these belong to the profile.
		"id": 1, "role": "readonly", "status": false, "password": "injected",
	})

	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	after := storedUser(t, fixture, 2)
	assert.Equal(t, "new-name", after.Name)
	assert.Equal(t, "zh_CN", after.Language)
	assert.Equal(t, before.Role, after.Role)
	assert.Equal(t, before.Status, after.Status)
	assert.Equal(t, before.Password, after.Password)
	assert.Equal(t, "interactive-admin", storedUser(t, fixture, 1).Name)
	_, ok := internaluser.GetTokenUser(session.Token)
	assert.True(t, ok, "a profile change keeps the session")
}

func TestUpdateCurrentUserLanguage(t *testing.T) {
	fixture, router, session := setupCurrentUser(t)

	response := performUserRequest(router, http.MethodPost, "/api/user/language", session.Token, gin.H{"language": "fr_FR"})
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.Equal(t, "fr_FR", storedUser(t, fixture, 2).Language)
	assert.Equal(t, "managed-user", storedUser(t, fixture, 2).Name)

	response = performUserRequest(router, http.MethodPost, "/api/user/language", session.Token, gin.H{})
	assert.NotEqual(t, http.StatusOK, response.Code)
	assert.Equal(t, "fr_FR", storedUser(t, fixture, 2).Language)
}

func TestUpdateCurrentUserPasswordNeedsTheOldOne(t *testing.T) {
	fixture, router, session := setupCurrentUser(t)
	before := storedUser(t, fixture, 2).Password

	// The surrounding spaces are part of the password.
	for _, old := range []string{"wrong", "old password"} {
		response := performUserRequest(router, http.MethodPost, "/api/user/password", session.Token, gin.H{
			"old_password": old, "new_password": "new password",
		})
		require.Equal(t, http.StatusUnauthorized, response.Code, response.Body.String())
	}

	assert.Equal(t, before, storedUser(t, fixture, 2).Password)
	_, ok := internaluser.GetTokenUser(session.Token)
	assert.True(t, ok)
}

func TestUpdateCurrentUserPasswordSignsTheUserOut(t *testing.T) {
	fixture, router, session := setupCurrentUser(t)

	response := performUserRequest(router, http.MethodPost, "/api/user/password", session.Token, gin.H{
		"old_password": currentUserPassword, "new_password": " new password ",
	})

	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	hash := []byte(storedUser(t, fixture, 2).Password)
	require.NoError(t, bcrypt.CompareHashAndPassword(hash, []byte(" new password ")))
	require.Error(t, bcrypt.CompareHashAndPassword(hash, []byte(currentUserPassword)))
	_, ok := internaluser.GetTokenUser(session.Token)
	assert.False(t, ok, "every session of the user ends with the old password")
	assert.NotZero(t, countUserTokens(t, fixture.database, 1), "other users stay signed in")
}

func TestUpdateCurrentUserPasswordIsRefusedInDemo(t *testing.T) {
	fixture, router, session := setupCurrentUser(t)
	previous := settings.NodeSettings.Demo
	settings.NodeSettings.Demo = true
	t.Cleanup(func() { settings.NodeSettings.Demo = previous })
	before := storedUser(t, fixture, 2).Password

	response := performUserRequest(router, http.MethodPost, "/api/user/password", session.Token, gin.H{
		"old_password": currentUserPassword, "new_password": "new password",
	})

	require.NotEqual(t, http.StatusOK, response.Code)
	assert.Equal(t, before, storedUser(t, fixture, 2).Password)
}
