package mcp

import (
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupServiceTokenRoleTest(t *testing.T, role string) *gorm.DB {
	t.Helper()
	database := setupServiceTokenTest(t)
	require.NoError(t, database.Model(&model.User{}).Where("id = 1").Update("role", role).Error)
	return database
}

func TestReadOnlyUserCannotCreateWriteToken(t *testing.T) {
	database := setupServiceTokenRoleTest(t, model.UserRoleReadOnly)
	for _, scope := range []string{model.APITokenScopeWrite, model.MCPTokenScopeWrite} {
		_, _, err := CreateServiceToken("t", []string{scope}, nil, 1)
		assert.ErrorIs(t, err, errServiceTokenNeedsAdmin, scope)
	}
	var count int64
	require.NoError(t, database.Model(&model.MCPServiceToken{}).Count(&count).Error)
	assert.Zero(t, count)

	_, _, err := CreateServiceToken("t", []string{model.APITokenScopeRead, model.MCPTokenScopeRead}, nil, 1)
	assert.NoError(t, err)
}

// The role in the database counts even when the tokens were not revoked with
// the change, for example because it was made directly in the database.
func TestTokenScopesAreCappedByCreatorRole(t *testing.T) {
	database := setupServiceTokenRoleTest(t, model.UserRoleAdmin)
	_, raw, err := CreateServiceToken("t", []string{model.APITokenScopeWrite, model.MCPTokenScopeWrite}, nil, 1)
	require.NoError(t, err)
	principal, err := VerifyServiceToken(raw, time.Now())
	require.NoError(t, err)
	assert.True(t, principal.HasScope(model.APITokenScopeWrite))
	assert.False(t, principal.ReadOnlyCreator)

	require.NoError(t, database.Model(&model.User{}).Where("id = 1").Update("role", model.UserRoleReadOnly).Error)
	principal, err = VerifyServiceToken(raw, time.Now())
	require.NoError(t, err)
	assert.False(t, principal.HasScope(model.APITokenScopeWrite))
	assert.False(t, principal.HasScope(model.MCPTokenScopeWrite))
	assert.True(t, principal.HasScope(model.APITokenScopeRead))
	assert.True(t, principal.HasScope(model.MCPTokenScopeRead))
	assert.True(t, principal.ReadOnlyCreator)
}
