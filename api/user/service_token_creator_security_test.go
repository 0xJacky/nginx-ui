package user

import (
	"errors"
	"net/http"
	"testing"
	"time"

	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/internal/middleware"
	internaluser "github.com/0xJacky/Nginx-UI/internal/user"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// managedUserID is the second user of setupManageUserAuthorizationFixture, the
// one the administrator acts on.
const managedUserID = 2

// userDeactivations lists every way an administrator ends a user's access
// through the API.
var userDeactivations = []struct {
	name   string
	method string
	path   string
	body   any
	status int
	// verify checks that the account change itself was made.
	verify func(t *testing.T, db *gorm.DB)
}{
	{
		name: "disable", method: http.MethodPost, path: "/api/users/2", body: gin.H{"status": false}, status: http.StatusOK,
		verify: func(t *testing.T, db *gorm.DB) {
			var managed model.User
			require.NoError(t, db.First(&managed, managedUserID).Error)
			require.False(t, managed.Status)
		},
	},
	{
		name: "soft delete", method: http.MethodDelete, path: "/api/users/2", status: http.StatusNoContent,
		verify: func(t *testing.T, db *gorm.DB) {
			var managed model.User
			require.NoError(t, db.Unscoped().First(&managed, managedUserID).Error)
			require.NotNil(t, managed.DeletedAt)
			require.True(t, managed.DeletedAt.Valid)
		},
	},
	{
		name: "permanent delete", method: http.MethodDelete, path: "/api/users/2?permanent=1", status: http.StatusNoContent,
		verify: func(t *testing.T, db *gorm.DB) {
			var count int64
			require.NoError(t, db.Unscoped().Model(&model.User{}).Where("id = ?", managedUserID).Count(&count).Error)
			require.Zero(t, count)
		},
	},
}

type creatorTokenFixture struct {
	manageUserAuthorizationFixture
	apiToken string
	mcpToken string
}

// setupCreatorTokenFixture mints an api:write and an mcp:write service token
// for the managed user and adds a route that needs the api:write scope.
func setupCreatorTokenFixture(t *testing.T) creatorTokenFixture {
	t.Helper()
	fixture := creatorTokenFixture{manageUserAuthorizationFixture: setupManageUserAuthorizationFixture(t)}
	fixture.router.POST("/api/write_probe", middleware.AuthRequired(), func(c *gin.Context) {
		c.Status(http.StatusNoContent)
	})

	var err error
	_, fixture.apiToken, err = internalmcp.CreateServiceToken("managed-api", []string{model.APITokenScopeWrite}, nil, managedUserID)
	require.NoError(t, err)
	_, fixture.mcpToken, err = internalmcp.CreateServiceToken("managed-mcp", []string{model.MCPTokenScopeWrite}, nil, managedUserID)
	require.NoError(t, err)
	fixture.requireTokensAccepted(t, fixture.apiToken, fixture.mcpToken)
	return fixture
}

// requireTokensAccepted fails unless the api token authenticates a read and a
// write request and the mcp token still verifies.
func (f creatorTokenFixture) requireTokensAccepted(t *testing.T, apiToken, mcpToken string) {
	t.Helper()
	require.Equal(t, http.StatusOK, performUserRequest(f.router, http.MethodGet, "/api/users", apiToken, nil).Code)
	require.Equal(t, http.StatusNoContent, performUserRequest(f.router, http.MethodPost, "/api/write_probe", apiToken, nil).Code)
	principal, err := internalmcp.VerifyServiceToken(mcpToken, time.Now())
	require.NoError(t, err)
	require.True(t, principal.HasScope(model.MCPTokenScopeWrite))
}

// requireTokensRejected fails if the api token authenticates any request or
// the mcp token still verifies.
func (f creatorTokenFixture) requireTokensRejected(t *testing.T, apiToken, mcpToken string) {
	t.Helper()
	require.Equal(t, http.StatusForbidden, performUserRequest(f.router, http.MethodGet, "/api/users", apiToken, nil).Code,
		"api service token of an inactive creator still authenticates")
	require.Equal(t, http.StatusForbidden, performUserRequest(f.router, http.MethodPost, "/api/write_probe", apiToken, nil).Code,
		"api service token of an inactive creator still authenticates")
	_, err := internalmcp.VerifyServiceToken(mcpToken, time.Now())
	require.Error(t, err, "mcp service token of an inactive creator still verifies")
}

func (f creatorTokenFixture) liveTokens(t *testing.T, creatorID uint64) int64 {
	t.Helper()
	var live int64
	require.NoError(t, f.database.Model(&model.MCPServiceToken{}).
		Where("creator_id = ? AND revoked_at IS NULL", creatorID).Count(&live).Error)
	return live
}

// A service token carries the authority of the administrator who created it,
// so it stops working once that account is disabled or deleted.
func TestServiceTokensStopWorkingWhenCreatorIsDeactivated(t *testing.T) {
	for _, tt := range userDeactivations {
		t.Run(tt.name, func(t *testing.T) {
			fixture := setupCreatorTokenFixture(t)
			var managed model.User
			require.NoError(t, fixture.database.First(&managed, managedUserID).Error)
			session, err := internaluser.GenerateJWT(&managed)
			require.NoError(t, err)

			response := performUserRequest(fixture.router, tt.method, tt.path, fixture.interactiveToken, tt.body)
			require.Equal(t, tt.status, response.Code, response.Body.String())
			tt.verify(t, fixture.database)

			// The interactive session ends as before.
			require.Equal(t, http.StatusForbidden, performUserRequest(fixture.router, http.MethodGet, "/api/users", session.Token, nil).Code)

			fixture.requireTokensRejected(t, fixture.apiToken, fixture.mcpToken)
			require.Zero(t, fixture.liveTokens(t, managedUserID), "the creator's service tokens are not revoked")

			// The tokens of the administrator who made the change keep working.
			require.Equal(t, http.StatusOK, performUserRequest(fixture.router, http.MethodGet, "/api/users", fixture.readToken, nil).Code)
			require.Equal(t, http.StatusNoContent, performUserRequest(fixture.router, http.MethodPost, "/api/write_probe", fixture.writeToken, nil).Code)
			require.EqualValues(t, 2, fixture.liveTokens(t, 1))
		})
	}
}

// Enabling or recovering the account later does not bring the tokens back:
// they were revoked, and the user has to create new ones.
func TestServiceTokensStayRevokedWhenCreatorIsReactivated(t *testing.T) {
	tests := []struct {
		name       string
		deactivate int
		method     string
		body       any
		status     int
	}{
		{name: "enable after disable", deactivate: 0, method: http.MethodPost, body: gin.H{"status": true}, status: http.StatusOK},
		{name: "recover after soft delete", deactivate: 1, method: http.MethodPatch, status: http.StatusNoContent},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fixture := setupCreatorTokenFixture(t)
			deactivation := userDeactivations[tt.deactivate]
			response := performUserRequest(fixture.router, deactivation.method, deactivation.path, fixture.interactiveToken, deactivation.body)
			require.Equal(t, deactivation.status, response.Code, response.Body.String())

			response = performUserRequest(fixture.router, tt.method, "/api/users/2", fixture.interactiveToken, tt.body)
			require.Equal(t, tt.status, response.Code, response.Body.String())

			// The account is active again and can sign in.
			var managed model.User
			require.NoError(t, fixture.database.First(&managed, managedUserID).Error)
			require.True(t, managed.Status)
			_, err := internaluser.GenerateJWT(&managed)
			require.NoError(t, err)

			fixture.requireTokensRejected(t, fixture.apiToken, fixture.mcpToken)

			// Tokens created after the account came back work as usual.
			_, apiToken, err := internalmcp.CreateServiceToken("managed-api-new", []string{model.APITokenScopeWrite}, nil, managedUserID)
			require.NoError(t, err)
			_, mcpToken, err := internalmcp.CreateServiceToken("managed-mcp-new", []string{model.MCPTokenScopeWrite}, nil, managedUserID)
			require.NoError(t, err)
			fixture.requireTokensAccepted(t, apiToken, mcpToken)
		})
	}
}

// A user that was disabled or deleted without the tokens being revoked, by an
// earlier version or directly in the database, does not get them back either.
func TestReactivatingUserRevokesTokensLeftByEarlierDeactivation(t *testing.T) {
	tests := []struct {
		name       string
		deactivate func(t *testing.T, db *gorm.DB)
		method     string
		body       any
		status     int
	}{
		{
			name: "enable",
			deactivate: func(t *testing.T, db *gorm.DB) {
				require.NoError(t, db.Model(&model.User{}).Where("id = ?", managedUserID).Update("status", false).Error)
			},
			method: http.MethodPost, body: gin.H{"status": true}, status: http.StatusOK,
		},
		{
			name: "recover",
			deactivate: func(t *testing.T, db *gorm.DB) {
				require.NoError(t, db.Delete(&model.User{}, managedUserID).Error)
			},
			method: http.MethodPatch, status: http.StatusNoContent,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fixture := setupCreatorTokenFixture(t)
			tt.deactivate(t, fixture.database)
			require.EqualValues(t, 2, fixture.liveTokens(t, managedUserID))

			response := performUserRequest(fixture.router, tt.method, "/api/users/2", fixture.interactiveToken, tt.body)
			require.Equal(t, tt.status, response.Code, response.Body.String())
			require.NoError(t, fixture.database.Where("status = ?", true).First(&model.User{}, managedUserID).Error)

			fixture.requireTokensRejected(t, fixture.apiToken, fixture.mcpToken)
			require.Zero(t, fixture.liveTokens(t, managedUserID))
		})
	}
}

// Changes that leave the account active leave its service tokens alone.
func TestOtherUserChangesKeepServiceTokens(t *testing.T) {
	tests := []struct {
		name   string
		method string
		path   string
		body   any
		status int
	}{
		{name: "rename", method: http.MethodPost, path: "/api/users/2", body: gin.H{"name": "renamed-user"}, status: http.StatusOK},
		{name: "save an enabled user", method: http.MethodPost, path: "/api/users/2", body: gin.H{"name": "managed-user", "status": true}, status: http.StatusOK},
		{name: "change the password", method: http.MethodPost, path: "/api/users/2", body: gin.H{"password": "a-new-password"}, status: http.StatusOK},
		{name: "recover a user that is not deleted", method: http.MethodPatch, path: "/api/users/2", status: http.StatusNoContent},
		{name: "disable another user", method: http.MethodPost, path: "/api/users/3", body: gin.H{"status": false}, status: http.StatusOK},
		{name: "delete another user", method: http.MethodDelete, path: "/api/users/3", status: http.StatusNoContent},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fixture := setupCreatorTokenFixture(t)
			require.NoError(t, fixture.database.Create(&model.User{
				Model: model.Model{ID: 3}, Name: "other-user", Status: true, Language: "en",
			}).Error)

			response := performUserRequest(fixture.router, tt.method, tt.path, fixture.interactiveToken, tt.body)
			require.Equal(t, tt.status, response.Code, response.Body.String())

			fixture.requireTokensAccepted(t, fixture.apiToken, fixture.mcpToken)
			require.EqualValues(t, 2, fixture.liveTokens(t, managedUserID))
		})
	}

	t.Run("refused delete of the initial user", func(t *testing.T) {
		fixture := setupCreatorTokenFixture(t)
		response := performUserRequest(fixture.router, http.MethodDelete, "/api/users/1", fixture.interactiveToken, nil)
		require.NotEqual(t, http.StatusNoContent, response.Code, response.Body.String())
		require.Equal(t, http.StatusOK, performUserRequest(fixture.router, http.MethodGet, "/api/users", fixture.readToken, nil).Code)
		require.EqualValues(t, 2, fixture.liveTokens(t, 1))
	})
}

// The account change and the token revocation succeed or fail together.
func TestUserDeactivationAndTokenRevocationAreAtomic(t *testing.T) {
	for _, tt := range userDeactivations {
		t.Run(tt.name+" is refused when the tokens cannot be revoked", func(t *testing.T) {
			fixture := setupCreatorTokenFixture(t)
			require.NoError(t, fixture.database.Migrator().DropTable(&model.MCPServiceToken{}))

			response := performUserRequest(fixture.router, tt.method, tt.path, fixture.interactiveToken, tt.body)
			require.GreaterOrEqual(t, response.Code, http.StatusBadRequest, response.Body.String())

			var managed model.User
			require.NoError(t, fixture.database.First(&managed, managedUserID).Error)
			require.True(t, managed.Status)
		})

		t.Run(tt.name+" keeps the tokens when the account change fails", func(t *testing.T) {
			fixture := setupCreatorTokenFixture(t)
			failUserWrites := func(db *gorm.DB) {
				if db.Statement.Table == "users" {
					_ = db.AddError(errors.New("forced user write failure"))
				}
			}
			require.NoError(t, fixture.database.Callback().Update().Before("gorm:update").Register("test:fail_user_update", failUserWrites))
			require.NoError(t, fixture.database.Callback().Delete().Before("gorm:delete").Register("test:fail_user_delete", failUserWrites))

			response := performUserRequest(fixture.router, tt.method, tt.path, fixture.interactiveToken, tt.body)
			require.GreaterOrEqual(t, response.Code, http.StatusBadRequest, response.Body.String())

			require.NoError(t, fixture.database.Callback().Update().Remove("test:fail_user_update"))
			require.NoError(t, fixture.database.Callback().Delete().Remove("test:fail_user_delete"))
			var managed model.User
			require.NoError(t, fixture.database.First(&managed, managedUserID).Error)
			require.True(t, managed.Status)
			require.EqualValues(t, 2, fixture.liveTokens(t, managedUserID))
			fixture.requireTokensAccepted(t, fixture.apiToken, fixture.mcpToken)
		})
	}
}
