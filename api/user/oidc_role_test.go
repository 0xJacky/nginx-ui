package user

import (
	"testing"
	"time"

	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func setupOIDCRoleTest(t *testing.T, groups ...any) {
	t.Helper()
	originalCryptoSecret, originalInstanceID := settings.CryptoSettings.Secret, settings.NodeSettings.InstanceID
	t.Cleanup(func() {
		settings.CryptoSettings.Secret, settings.NodeSettings.InstanceID = originalCryptoSecret, originalInstanceID
	})
	settings.CryptoSettings.Secret = "oidc-role-test-root"
	settings.NodeSettings.InstanceID = "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
	setupOIDCAutoCreateTest(t, oidcProfile("alice", groups...), adminUser())
	require.NoError(t, model.UseDB().AutoMigrate(&model.MCPServiceToken{}))
	settings.OIDCSettings.AllowedGroups = []string{"staff"}
	settings.OIDCSettings.AdminGroups = []string{"ops"}
}

func createdOIDCUser(t *testing.T) model.User {
	t.Helper()
	users := storedUsers(t)
	require.Len(t, users, 2)
	return users[1]
}

func TestOIDCCreatedUserRole(t *testing.T) {
	for name, tt := range map[string]struct {
		groups      []any
		adminGroups []string
		role        string
	}{
		"allowed group":           {[]any{"staff"}, []string{"ops"}, model.UserRoleReadOnly},
		"admin group":             {[]any{"staff", "ops"}, []string{"ops"}, model.UserRoleAdmin},
		"admin group alone":       {[]any{"ops"}, []string{"ops"}, model.UserRoleAdmin},
		"no admin groups are set": {[]any{"staff", "ops"}, nil, model.UserRoleReadOnly},
	} {
		t.Run(name, func(t *testing.T) {
			setupOIDCRoleTest(t, tt.groups...)
			settings.OIDCSettings.AdminGroups = tt.adminGroups
			requireOIDCLoginAs(t, oidcLogin(t), "alice")
			assert.Equal(t, tt.role, createdOIDCUser(t).Role)
		})
	}
}

// With AdminGroups set, every login brings the role in line with the groups.
func TestOIDCRoleFollowsGroups(t *testing.T) {
	setupOIDCRoleTest(t, "staff", "ops")
	requireOIDCLoginAs(t, oidcLogin(t), "alice")
	created := createdOIDCUser(t)
	require.Equal(t, model.UserRoleAdmin, created.Role)
	_, writeToken, err := internalmcp.CreateServiceToken("alice", []string{model.APITokenScopeWrite}, nil, created.ID)
	require.NoError(t, err)
	peer := trackUserConnection(t, &created)

	settings.OIDCSettings.AdminGroups = []string{"another group"}
	requireOIDCLoginAs(t, oidcLogin(t), "alice")
	assert.Equal(t, model.UserRoleReadOnly, createdOIDCUser(t).Role)
	requirePeerClosed(t, peer)
	_, err = internalmcp.VerifyServiceToken(writeToken, time.Now())
	assert.Error(t, err)

	settings.OIDCSettings.AdminGroups = []string{"ops"}
	requireOIDCLoginAs(t, oidcLogin(t), "alice")
	assert.Equal(t, model.UserRoleAdmin, createdOIDCUser(t).Role)
}

// Without AdminGroups an administrator decides, and logins leave the role be.
func TestOIDCRoleIsLocalWithoutAdminGroups(t *testing.T) {
	setupOIDCRoleTest(t, "staff")
	settings.OIDCSettings.AdminGroups = nil
	requireOIDCLoginAs(t, oidcLogin(t), "alice")
	require.NoError(t, model.UseDB().Model(&model.User{}).Where("name = ?", "alice").Update("role", model.UserRoleAdmin).Error)
	requireOIDCLoginAs(t, oidcLogin(t), "alice")
	assert.Equal(t, model.UserRoleAdmin, createdOIDCUser(t).Role)
}

// The groups say nothing about a user an administrator added.
func TestOIDCRoleOfAddedUserIsLocal(t *testing.T) {
	setupOIDCAutoCreateTest(t, oidcProfile("alice", "staff"), adminUser(), &model.User{Name: "alice", Status: true})
	settings.OIDCSettings.AdminGroups = []string{"ops"}
	requireOIDCLoginAs(t, oidcLogin(t), "alice")
	assert.Equal(t, model.UserRoleAdmin, createdOIDCUser(t).Role)
}

func TestOIDCLoginKeepsLastAdministrator(t *testing.T) {
	setupOIDCRoleTest(t, "staff", "ops")
	requireOIDCLoginAs(t, oidcLogin(t), "alice")
	require.NoError(t, model.UseDB().Model(&model.User{}).Where("name <> ?", "alice").Update("status", false).Error)

	settings.OIDCSettings.AdminGroups = []string{"another group"}
	requireOIDCLoginAs(t, oidcLogin(t), "alice")
	assert.Equal(t, model.UserRoleAdmin, createdOIDCUser(t).Role)
}
