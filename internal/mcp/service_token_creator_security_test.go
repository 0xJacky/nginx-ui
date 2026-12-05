package mcp

import (
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// serviceTokenScopes covers the management API and the MCP endpoint: both
// kinds of token go through VerifyServiceToken.
var serviceTokenScopes = []string{
	model.APITokenScopeRead,
	model.APITokenScopeWrite,
	model.MCPTokenScopeRead,
	model.MCPTokenScopeWrite,
}

func requireServiceTokenRevoked(t *testing.T, database *gorm.DB, record *model.MCPServiceToken) {
	t.Helper()
	var stored model.MCPServiceToken
	require.NoError(t, database.First(&stored, record.ID).Error)
	require.NotNil(t, stored.RevokedAt)
}

// A service token is only as valid as the account that issued it.
func TestServiceTokenRejectedWhenCreatorIsNotActive(t *testing.T) {
	const creatorID = 7
	tests := []struct {
		name       string
		deactivate func(t *testing.T, database *gorm.DB)
		reactivate func(t *testing.T, database *gorm.DB)
	}{
		{
			name: "disabled",
			deactivate: func(t *testing.T, database *gorm.DB) {
				require.NoError(t, database.Model(&model.User{}).Where("id = ?", creatorID).Update("status", false).Error)
			},
			reactivate: func(t *testing.T, database *gorm.DB) {
				require.NoError(t, database.Model(&model.User{}).Where("id = ?", creatorID).Update("status", true).Error)
			},
		},
		{
			name: "soft deleted",
			deactivate: func(t *testing.T, database *gorm.DB) {
				require.NoError(t, database.Delete(&model.User{}, creatorID).Error)
			},
			reactivate: func(t *testing.T, database *gorm.DB) {
				require.NoError(t, database.Unscoped().Model(&model.User{}).Where("id = ?", creatorID).Update("deleted_at", nil).Error)
			},
		},
		{
			name: "permanently deleted",
			deactivate: func(t *testing.T, database *gorm.DB) {
				require.NoError(t, database.Unscoped().Delete(&model.User{}, creatorID).Error)
			},
			reactivate: func(t *testing.T, database *gorm.DB) {
				// A new account that happens to get the same id.
				createServiceTokenCreator(t, database, creatorID)
			},
		},
	}
	for _, tt := range tests {
		for _, scope := range serviceTokenScopes {
			t.Run(tt.name+" "+scope, func(t *testing.T) {
				database := setupServiceTokenTest(t)
				record, rawToken, err := CreateServiceToken("automation", []string{scope}, nil, creatorID)
				require.NoError(t, err)
				otherRecord, otherToken, err := CreateServiceToken("other", []string{scope}, nil, 42)
				require.NoError(t, err)
				_, err = VerifyServiceToken(rawToken, time.Now())
				require.NoError(t, err)

				tt.deactivate(t, database)
				_, err = VerifyServiceToken(rawToken, time.Now())
				require.ErrorIs(t, err, errServiceTokenCreatorInactive)

				// The refused token is revoked, so it stays dead once the
				// account is active again, whoever changed the account.
				requireServiceTokenRevoked(t, database, record)
				tt.reactivate(t, database)
				_, err = VerifyServiceToken(rawToken, time.Now())
				require.Error(t, err)

				// The token of another, active creator is not affected.
				principal, err := VerifyServiceToken(otherToken, time.Now())
				require.NoError(t, err)
				assert.True(t, principal.HasScope(scope))
				var other model.MCPServiceToken
				require.NoError(t, database.First(&other, otherRecord.ID).Error)
				assert.Nil(t, other.RevokedAt)
			})
		}
	}
}

// Every token is created by an interactive administrator, so a stored token
// without a creator, or with one that never existed, is not accepted.
func TestServiceTokenWithoutCreatorIsRejected(t *testing.T) {
	for _, creatorID := range []uint64{0, 99} {
		database := setupServiceTokenTest(t)
		record, rawToken, err := CreateServiceToken("automation", []string{model.APITokenScopeWrite}, nil, 1)
		require.NoError(t, err)
		require.NoError(t, database.Model(record).Update("creator_id", creatorID).Error)

		_, err = VerifyServiceToken(rawToken, time.Now())
		require.ErrorIs(t, err, errServiceTokenCreatorInactive)
	}
}

// A wrong secret is refused before the creator is looked at and revokes
// nothing.
func TestInvalidServiceTokenSecretDoesNotRevoke(t *testing.T) {
	database := setupServiceTokenTest(t)
	record, rawToken, err := CreateServiceToken("automation", []string{model.APITokenScopeWrite}, nil, 7)
	require.NoError(t, err)
	require.NoError(t, database.Model(&model.User{}).Where("id = ?", 7).Update("status", false).Error)

	forged := []byte(rawToken)
	if forged[len(forged)-1] == 'A' {
		forged[len(forged)-1] = 'B'
	} else {
		forged[len(forged)-1] = 'A'
	}
	_, err = VerifyServiceToken(string(forged), time.Now())
	require.Error(t, err)
	require.NotErrorIs(t, err, errServiceTokenCreatorInactive)

	var stored model.MCPServiceToken
	require.NoError(t, database.First(&stored, record.ID).Error)
	require.Nil(t, stored.RevokedAt)
}

// The creator check fails closed when the user cannot be read, without
// revoking the token.
func TestServiceTokenRejectedWhenCreatorCannotBeRead(t *testing.T) {
	database := setupServiceTokenTest(t)
	record, rawToken, err := CreateServiceToken("automation", []string{model.APITokenScopeWrite}, nil, 7)
	require.NoError(t, err)
	require.NoError(t, database.Migrator().RenameTable("users", "users_unavailable"))

	_, err = VerifyServiceToken(rawToken, time.Now())
	require.Error(t, err)
	require.NotErrorIs(t, err, errServiceTokenCreatorInactive)

	require.NoError(t, database.Migrator().RenameTable("users_unavailable", "users"))
	var stored model.MCPServiceToken
	require.NoError(t, database.First(&stored, record.ID).Error)
	require.Nil(t, stored.RevokedAt)
	_, err = VerifyServiceToken(rawToken, time.Now())
	require.NoError(t, err)
}

func TestCreateServiceTokenRequiresActiveCreator(t *testing.T) {
	database := setupServiceTokenTest(t)
	require.NoError(t, database.Model(&model.User{}).Where("id = ?", 7).Update("status", false).Error)
	require.NoError(t, database.Delete(&model.User{}, 42).Error)

	for _, creatorID := range []uint64{0, 7, 42, 99} {
		_, _, err := CreateServiceToken("automation", []string{model.APITokenScopeRead}, nil, creatorID)
		require.ErrorIs(t, err, errServiceTokenCreatorInactive, "creator %d", creatorID)
	}
	var count int64
	require.NoError(t, database.Model(&model.MCPServiceToken{}).Count(&count).Error)
	require.Zero(t, count)

	_, _, err := CreateServiceToken("automation", []string{model.APITokenScopeRead}, nil, 1)
	require.NoError(t, err)
}

func TestRevokeServiceTokensByCreator(t *testing.T) {
	database := setupServiceTokenTest(t)
	first, firstToken, err := CreateServiceToken("first", []string{model.APITokenScopeWrite}, nil, 7)
	require.NoError(t, err)
	second, secondToken, err := CreateServiceToken("second", []string{model.MCPTokenScopeWrite}, nil, 7)
	require.NoError(t, err)
	revoked, _, err := CreateServiceToken("revoked earlier", []string{model.APITokenScopeRead}, nil, 7)
	require.NoError(t, err)
	require.NoError(t, RevokeServiceToken(revoked.PublicID))
	var before model.MCPServiceToken
	require.NoError(t, database.First(&before, revoked.ID).Error)
	_, otherToken, err := CreateServiceToken("other", []string{model.APITokenScopeWrite}, nil, 42)
	require.NoError(t, err)

	// The revocation takes part in the caller's transaction.
	require.Error(t, database.Transaction(func(tx *gorm.DB) error {
		require.NoError(t, RevokeServiceTokensByCreator(tx.Unscoped().Where("id = ?", 0), 7))
		return gorm.ErrInvalidTransaction
	}))
	_, err = VerifyServiceToken(firstToken, time.Now())
	require.NoError(t, err)

	require.NoError(t, RevokeServiceTokensByCreator(database, 7))
	requireServiceTokenRevoked(t, database, first)
	requireServiceTokenRevoked(t, database, second)
	_, err = VerifyServiceToken(firstToken, time.Now())
	require.Error(t, err)
	_, err = VerifyServiceToken(secondToken, time.Now())
	require.Error(t, err)

	// An earlier revocation keeps its time, and other creators keep their tokens.
	var after model.MCPServiceToken
	require.NoError(t, database.First(&after, revoked.ID).Error)
	assert.True(t, before.RevokedAt.Equal(*after.RevokedAt))
	_, err = VerifyServiceToken(otherToken, time.Now())
	require.NoError(t, err)

	require.Error(t, RevokeServiceTokensByCreator(nil, 7))
}
