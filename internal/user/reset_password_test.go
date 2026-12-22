package user

import (
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/testdb"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestUpdateInitUserPasswordReenablesDisabledUser(t *testing.T) {
	dbName := testdb.DSN(t)
	database, err := gorm.Open(sqlite.Open(dbName), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, database.AutoMigrate(&model.User{}, &model.Passkey{}, &model.MCPServiceToken{}))
	require.NoError(t, database.Create(&model.User{
		Model:    model.Model{ID: 1},
		Name:     "admin",
		Password: "old-hash",
		Status:   true,
	}).Error)
	require.NoError(t, database.Model(&model.User{}).
		Where("id = ?", 1).Update("status", false).Error)
	var disabled bool
	require.NoError(t, database.Raw("SELECT status FROM users WHERE id = ?", 1).
		Scan(&disabled).Error)
	assert.False(t, disabled)

	model.Use(database)
	query.Use(database)
	query.SetDefault(database)

	require.NoError(t, updateInitUserPassword("new-hash", true))

	var updated model.User
	require.NoError(t, database.First(&updated, 1).Error)
	assert.Equal(t, "new-hash", updated.Password)
	assert.True(t, updated.Status)
}

// setupResetPasswordTest stores the initial user with the given status and a
// live service token created by it.
func setupResetPasswordTest(t *testing.T, status bool) *gorm.DB {
	t.Helper()
	database, err := gorm.Open(sqlite.Open(testdb.DSN(t)), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, database.AutoMigrate(&model.User{}, &model.Passkey{}, &model.MCPServiceToken{}))
	require.NoError(t, database.Create(&model.User{
		Model:    model.Model{ID: 1},
		Name:     "admin",
		Password: "old-hash",
		Status:   true,
	}).Error)
	require.NoError(t, database.Model(&model.User{}).Where("id = ?", 1).Update("status", status).Error)
	require.NoError(t, database.Create(&model.MCPServiceToken{
		PublicID:  "admin-token",
		Name:      "admin-token",
		Verifier:  []byte("verifier"),
		Scopes:    []string{model.APITokenScopeWrite},
		CreatorID: 1,
	}).Error)
	model.Use(database)
	query.Use(database)
	query.SetDefault(database)
	return database
}

func liveInitUserServiceTokens(t *testing.T, database *gorm.DB) int64 {
	t.Helper()
	var live int64
	require.NoError(t, database.Model(&model.MCPServiceToken{}).
		Where("creator_id = ? AND revoked_at IS NULL", 1).Count(&live).Error)
	return live
}

// Enabling the disabled initial user through a password reset does not revive
// the service tokens it created.
func TestUpdateInitUserPasswordRevokesServiceTokensOfDisabledUser(t *testing.T) {
	database := setupResetPasswordTest(t, false)

	require.NoError(t, updateInitUserPassword("new-hash", true))

	var updated model.User
	require.NoError(t, database.First(&updated, 1).Error)
	assert.True(t, updated.Status)
	assert.Zero(t, liveInitUserServiceTokens(t, database))
}

// A password reset of an enabled initial user keeps its service tokens, as a
// password change through the API does.
func TestUpdateInitUserPasswordKeepsServiceTokensOfEnabledUser(t *testing.T) {
	database := setupResetPasswordTest(t, true)

	require.NoError(t, updateInitUserPassword("new-hash", false))

	var updated model.User
	require.NoError(t, database.First(&updated, 1).Error)
	assert.Equal(t, "new-hash", updated.Password)
	assert.EqualValues(t, 1, liveInitUserServiceTokens(t, database))
}

// The reset still enables a disabled initial user on a database that has no
// service token table yet.
func TestUpdateInitUserPasswordWithoutServiceTokenTable(t *testing.T) {
	database := setupResetPasswordTest(t, false)
	require.NoError(t, database.Migrator().DropTable(&model.MCPServiceToken{}))

	require.NoError(t, updateInitUserPassword("new-hash", true))

	var updated model.User
	require.NoError(t, database.First(&updated, 1).Error)
	assert.Equal(t, "new-hash", updated.Password)
	assert.True(t, updated.Status)
}

// The command recovers an instance whose initial user is read-only.
func TestUpdateInitUserPasswordRestoresAdministrator(t *testing.T) {
	database := setupResetPasswordTest(t, true)
	require.NoError(t, database.Model(&model.User{}).Where("id = ?", 1).Update("role", model.UserRoleReadOnly).Error)

	require.NoError(t, updateInitUserPassword("new-hash", false))

	var updated model.User
	require.NoError(t, database.First(&updated, 1).Error)
	assert.True(t, updated.IsAdmin())
}

// The command may run before the server migrated the database to roles.
func TestUpdateInitUserPasswordWithoutRoleColumn(t *testing.T) {
	database := setupResetPasswordTest(t, true)
	require.NoError(t, database.Migrator().DropColumn(&model.User{}, "role"))

	require.NoError(t, updateInitUserPassword("new-hash", false))

	var password string
	require.NoError(t, database.Raw("SELECT password FROM users WHERE id = 1").Scan(&password).Error)
	assert.Equal(t, "new-hash", password)
}
