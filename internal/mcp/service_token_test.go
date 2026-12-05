package mcp

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/testdb"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func setupServiceTokenTest(t *testing.T) *gorm.DB {
	t.Helper()
	originalSecret := settings.CryptoSettings.Secret
	originalInstanceID := settings.NodeSettings.InstanceID
	t.Cleanup(func() {
		settings.CryptoSettings.Secret = originalSecret
		settings.NodeSettings.InstanceID = originalInstanceID
		model.Use(nil)
	})
	settings.CryptoSettings.Secret = "mcp-token-test-root"
	settings.NodeSettings.InstanceID = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"

	database, err := gorm.Open(sqlite.Open(testdb.DSN(t)), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	require.NoError(t, err)
	require.NoError(t, database.AutoMigrate(&model.User{}, &model.MCPServiceToken{}))
	model.Use(database)
	// The enabled administrators the tests issue tokens for.
	for _, id := range []uint64{1, 7, 42} {
		createServiceTokenCreator(t, database, id)
	}
	return database
}

// createServiceTokenCreator stores an enabled user that can own service tokens.
func createServiceTokenCreator(t *testing.T, database *gorm.DB, id uint64) {
	t.Helper()
	require.NoError(t, database.Create(&model.User{
		Model:  model.Model{ID: id},
		Name:   fmt.Sprintf("creator-%d", id),
		Status: true,
	}).Error)
}

func TestServiceTokenStoredAsKeyedVerifierAndDisplayedOnce(t *testing.T) {
	database := setupServiceTokenTest(t)
	record, rawToken, err := CreateServiceToken(
		"automation",
		[]string{model.MCPTokenScopeRead},
		nil,
		42,
	)
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(rawToken, "nui_pat_"+record.PublicID+"_"))
	assert.NotEmpty(t, record.Verifier)
	assert.False(t, bytes.Contains(record.Verifier, []byte(rawToken)))
	assert.NotContains(t, string(record.Verifier), strings.TrimPrefix(rawToken, "nui_pat_"+record.PublicID+"_"))

	var stored model.MCPServiceToken
	require.NoError(t, database.First(&stored, record.ID).Error)
	assert.Empty(t, stored.LastUsedAt)
	assert.Equal(t, []string{model.MCPTokenScopeRead}, stored.Scopes)

	principal, err := VerifyServiceToken(rawToken, time.Now())
	require.NoError(t, err)
	assert.True(t, principal.HasScope(model.MCPTokenScopeRead))
	assert.False(t, principal.HasScope(model.MCPTokenScopeWrite))

	require.NoError(t, database.First(&stored, record.ID).Error)
	assert.NotNil(t, stored.LastUsedAt)
}

func TestServiceTokenWriteScopeIncludesReadAndRejectsUnsupportedScope(t *testing.T) {
	setupServiceTokenTest(t)
	_, rawToken, err := CreateServiceToken("writer", []string{model.MCPTokenScopeWrite}, nil, 1)
	require.NoError(t, err)
	principal, err := VerifyServiceToken(rawToken, time.Now())
	require.NoError(t, err)
	assert.True(t, principal.HasScope(model.MCPTokenScopeWrite))
	assert.True(t, principal.HasScope(model.MCPTokenScopeRead))

	_, _, err = CreateServiceToken("invalid", []string{"admin"}, nil, 1)
	require.ErrorContains(t, err, "unsupported")
	_, _, err = CreateServiceToken(strings.Repeat("密", 65), []string{model.MCPTokenScopeRead}, nil, 1)
	require.ErrorContains(t, err, "64 characters")
}

func TestServiceTokenAPIScopesAreIndependentFromMCPScopes(t *testing.T) {
	setupServiceTokenTest(t)
	_, rawToken, err := CreateServiceToken("api-writer", []string{model.APITokenScopeWrite}, nil, 7)
	require.NoError(t, err)

	principal, err := VerifyServiceToken(rawToken, time.Now())
	require.NoError(t, err)
	assert.Equal(t, uint64(7), principal.CreatorID)
	assert.True(t, principal.HasScope(model.APITokenScopeWrite))
	assert.True(t, principal.HasScope(model.APITokenScopeRead))
	assert.False(t, principal.HasScope(model.MCPTokenScopeRead))
	assert.False(t, principal.HasScope(model.MCPTokenScopeWrite))
}

func TestServiceTokenExpiryRevocationAndRotation(t *testing.T) {
	setupServiceTokenTest(t)
	expiresAt := time.Now().Add(time.Minute)
	record, originalToken, err := CreateServiceToken(
		"rotating",
		[]string{model.MCPTokenScopeRead, model.MCPTokenScopeWrite},
		&expiresAt,
		1,
	)
	require.NoError(t, err)

	_, rotatedToken, err := RotateServiceToken(record.PublicID)
	require.NoError(t, err)
	assert.NotEqual(t, originalToken, rotatedToken)
	_, err = VerifyServiceToken(originalToken, time.Now())
	require.Error(t, err)
	_, err = VerifyServiceToken(rotatedToken, time.Now())
	require.NoError(t, err)

	_, err = VerifyServiceToken(rotatedToken, expiresAt.Add(time.Second))
	require.ErrorContains(t, err, "expired")

	require.NoError(t, RevokeServiceToken(record.PublicID))
	_, err = VerifyServiceToken(rotatedToken, time.Now())
	require.Error(t, err)
}

func TestExpiredServiceTokenCannotBeRotated(t *testing.T) {
	database := setupServiceTokenTest(t)
	expiresAt := time.Now().Add(time.Minute)
	record, _, err := CreateServiceToken("expired", []string{model.APITokenScopeRead}, &expiresAt, 1)
	require.NoError(t, err)
	require.NoError(t, database.Model(record).Update("expires_at", time.Now().Add(-time.Minute)).Error)

	_, _, err = RotateServiceToken(record.PublicID)
	require.ErrorIs(t, err, gorm.ErrRecordNotFound)
}
