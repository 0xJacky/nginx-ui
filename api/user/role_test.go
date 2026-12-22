package user

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	internaluser "github.com/0xJacky/Nginx-UI/internal/user"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func storedRole(t *testing.T, db *gorm.DB, id uint64) string {
	t.Helper()
	var u model.User
	require.NoError(t, db.Unscoped().First(&u, id).Error)
	return u.Role
}

func (f manageUserAuthorizationFixture) request(method, path string, body any) *httptest.ResponseRecorder {
	return performUserRequest(f.router, method, path, f.interactiveToken, body)
}

// Users that existed before roles get the column default.
func TestExistingUsersBecomeAdministrators(t *testing.T) {
	db := setupManageUserAuthorizationFixture(t).database
	require.NoError(t, db.Migrator().DropColumn(&model.User{}, "role"))
	require.NoError(t, db.AutoMigrate(&model.User{}))

	assert.Equal(t, model.UserRoleAdmin, storedRole(t, db, 1))
	assert.Equal(t, model.UserRoleAdmin, storedRole(t, db, 2))
}

func TestManageUserRoles(t *testing.T) {
	fixture := setupManageUserAuthorizationFixture(t)

	for name, tt := range map[string]struct {
		body gin.H
		role string
	}{
		"without a role": {gin.H{"name": "carol", "password": "carol-password"}, model.UserRoleAdmin},
		"read-only":      {gin.H{"name": "dave", "password": "dave-password", "role": model.UserRoleReadOnly}, model.UserRoleReadOnly},
	} {
		response := fixture.request(http.MethodPost, "/api/users", tt.body)
		require.Equal(t, http.StatusOK, response.Code, "%s: %s", name, response.Body)
		var created model.User
		require.NoError(t, fixture.database.Where("name = ?", tt.body["name"]).First(&created).Error)
		assert.Equal(t, tt.role, created.Role, name)
	}

	response := fixture.request(http.MethodPost, "/api/users/2", gin.H{"role": "owner"})
	assert.Equal(t, http.StatusNotAcceptable, response.Code, response.Body.String())
	// A client that does not know roles, or sends none, keeps the stored one.
	require.Equal(t, http.StatusOK, fixture.request(http.MethodPost, "/api/users/2", gin.H{"role": model.UserRoleReadOnly}).Code)
	require.Equal(t, http.StatusOK, fixture.request(http.MethodPost, "/api/users/2", gin.H{"name": "renamed"}).Code)
	require.Equal(t, http.StatusOK, fixture.request(http.MethodPost, "/api/users/2", gin.H{"name": "renamed", "role": ""}).Code)
	assert.Equal(t, model.UserRoleReadOnly, storedRole(t, fixture.database, 2))
}

func TestLastAdministratorRemains(t *testing.T) {
	// The initial user cannot be deleted, so the last administrator is the
	// second user, who acts on their own account.
	setup := func(t *testing.T) creatorTokenFixture {
		fixture := setupCreatorTokenFixture(t)
		session, err := internaluser.GenerateJWT(&model.User{Model: model.Model{ID: managedUserID}, Name: "managed-user"})
		require.NoError(t, err)
		fixture.interactiveToken = session.Token
		return fixture
	}
	changes := []struct {
		name, method, path string
		body               any
	}{
		{"demote", http.MethodPost, "/api/users/2", gin.H{"role": model.UserRoleReadOnly}},
		{"disable", http.MethodPost, "/api/users/2", gin.H{"status": false}},
		{"delete", http.MethodDelete, "/api/users/2", nil},
		{"delete permanently", http.MethodDelete, "/api/users/2?permanent=1", nil},
	}
	others := map[string]func(db *gorm.DB) error{
		"read-only": func(db *gorm.DB) error {
			return db.Model(&model.User{}).Where("id = 1").Update("role", model.UserRoleReadOnly).Error
		},
		"disabled": func(db *gorm.DB) error {
			return db.Model(&model.User{}).Where("id = 1").Update("status", false).Error
		},
		"deleted": func(db *gorm.DB) error { return db.Delete(&model.User{}, 1).Error },
	}
	for _, change := range changes {
		for other, prepare := range others {
			t.Run(change.name+" while the other one is "+other, func(t *testing.T) {
				fixture := setup(t)
				require.NoError(t, prepare(fixture.database))

				response := fixture.request(change.method, change.path, change.body)
				assert.Contains(t, response.Body.String(), `"code":40311`)

				var admin model.User
				require.NoError(t, fixture.database.First(&admin, managedUserID).Error)
				assert.True(t, admin.Status)
				assert.True(t, admin.IsAdmin())
				// The session and the tokens are left alone as well.
				assert.Equal(t, http.StatusOK, fixture.request(http.MethodGet, "/api/users", nil).Code)
				fixture.requireTokensAccepted(t, fixture.apiToken, fixture.mcpToken)
			})
		}
		t.Run(change.name+" with another administrator", func(t *testing.T) {
			fixture := setup(t)
			response := fixture.request(change.method, change.path, change.body)
			assert.Less(t, response.Code, 300, response.Body.String())
			var u model.User
			err := fixture.database.First(&u, managedUserID).Error
			assert.True(t, err != nil || !u.IsAdmin() || !u.Status)
		})
	}
}

// Two administrators who demote each other at the same time cannot both win.
func TestConcurrentDemotionsKeepAnAdministrator(t *testing.T) {
	fixture := setupManageUserAuthorizationFixture(t)
	var wg sync.WaitGroup
	for id := 1; id <= 2; id++ {
		wg.Go(func() {
			fixture.request(http.MethodPost, fmt.Sprintf("/api/users/%d", id), gin.H{"role": model.UserRoleReadOnly})
		})
	}
	wg.Wait()
	assert.NoError(t, internaluser.EnsureAdminRemains(fixture.database))
}

func TestDemotionAppliesToSessionsConnectionsAndTokens(t *testing.T) {
	fixture := setupCreatorTokenFixture(t)
	_, readToken, err := internalmcp.CreateServiceToken("managed-read", []string{model.APITokenScopeRead}, nil, managedUserID)
	require.NoError(t, err)
	var managed model.User
	require.NoError(t, fixture.database.First(&managed, managedUserID).Error)
	session, err := internaluser.GenerateJWT(&managed)
	require.NoError(t, err)
	writeProbe := func(token string) int {
		return performUserRequest(fixture.router, http.MethodPost, "/api/write_probe", token, nil).Code
	}
	require.Equal(t, http.StatusNoContent, writeProbe(session.Token))

	// Saving the same role again leaves an open connection alone.
	peer := trackUserConnection(t, &managed)
	require.Equal(t, http.StatusOK, fixture.request(http.MethodPost, "/api/users/2", gin.H{"role": model.UserRoleAdmin}).Code)
	requirePeerOpen(t, peer)

	response := fixture.request(http.MethodPost, "/api/users/2", gin.H{"role": model.UserRoleReadOnly})
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())

	requirePeerClosed(t, peer)
	assert.Equal(t, http.StatusForbidden, writeProbe(session.Token))
	assert.Equal(t, http.StatusOK, performUserRequest(fixture.router, http.MethodGet, "/api/users", session.Token, nil).Code)
	fixture.requireTokensRejected(t, fixture.apiToken, fixture.mcpToken)
	_, err = internalmcp.VerifyServiceToken(readToken, time.Now())
	assert.NoError(t, err, "a read token stays")

	// The user cannot take the role back.
	assert.Equal(t, http.StatusForbidden,
		performUserRequest(fixture.router, http.MethodPost, "/api/users/2", session.Token, gin.H{"role": model.UserRoleAdmin}).Code)
	assert.Equal(t, model.UserRoleReadOnly, storedRole(t, fixture.database, managedUserID))

	// Promoted again, the session writes again and the old tokens do not.
	require.Equal(t, http.StatusOK, fixture.request(http.MethodPost, "/api/users/2", gin.H{"role": model.UserRoleAdmin}).Code)
	assert.Equal(t, http.StatusNoContent, writeProbe(session.Token))
	fixture.requireTokensRejected(t, fixture.apiToken, fixture.mcpToken)
}
