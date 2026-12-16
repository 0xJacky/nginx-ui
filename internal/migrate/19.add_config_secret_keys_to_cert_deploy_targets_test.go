package migrate

import (
	"testing"

	"github.com/0xJacky/Nginx-UI/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// previousCertDeployTargetSchema opens a database whose tables are the ones of
// the version before the column: the current schema without it.
func previousCertDeployTargetSchema(t *testing.T) *gorm.DB {
	t.Helper()
	database, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, database.AutoMigrate(&model.CertDeployTarget{}))
	require.NoError(t, database.Migrator().DropColumn(&model.CertDeployTarget{}, "ConfigSecretKeys"))
	require.False(t, database.Migrator().HasColumn(&model.CertDeployTarget{}, "ConfigSecretKeys"))
	return database
}

// oldCertDeployTarget inserts a record the way the previous version stored
// it, without the AES serializer of the model.
func oldCertDeployTarget(t *testing.T, database *gorm.DB, name, kind, config string) uint64 {
	t.Helper()
	require.NoError(t, database.Exec(
		`INSERT INTO cert_deploy_targets (name, kind, config, cert_id, enabled, updated_at)
		 VALUES (?, ?, ?, 0, 1, '2026-12-01 00:00:00')`,
		name, kind, config).Error)
	var id uint64
	require.NoError(t, database.Raw("SELECT id FROM cert_deploy_targets WHERE name = ?", name).Scan(&id).Error)
	return id
}

func secretKeysOf(t *testing.T, database *gorm.DB, id uint64) string {
	t.Helper()
	var value string
	require.NoError(t, database.Raw("SELECT config_secret_keys FROM cert_deploy_targets WHERE id = ?", id).Scan(&value).Error)
	return value
}

// Rows from before the column are never filled in from the current form: a
// field may have been secret when the values were saved and stopped being
// secret since, so every non-empty stored value stays unknown until a save
// records the keys.
func TestAddConfigSecretKeysToCertDeployTargets(t *testing.T) {
	for name, autoMigrateFirst := range map[string]bool{
		// The application adds the column with AutoMigrate before the
		// migrations run; the migration adds it when that did not happen.
		"after AutoMigrate": true,
		"on its own":        false,
	} {
		t.Run(name, func(t *testing.T) {
			database := previousCertDeployTargetSchema(t)
			// A target saved before the column existed, with a credential and
			// a value the current form may declare non-secret.
			legacyID := oldCertDeployTarget(t, database, "legacy", "plugin:example-cdn",
				`{"zone_id":"zone_123","api_token":"secret-token"}`)

			if autoMigrateFirst {
				require.NoError(t, database.AutoMigrate(&model.CertDeployTarget{}))
			}
			require.NoError(t, AddConfigSecretKeysToCertDeployTargets.Migrate(database))
			require.True(t, database.Migrator().HasColumn(&model.CertDeployTarget{}, "ConfigSecretKeys"))

			assert.Empty(t, secretKeysOf(t, database, legacyID),
				"a legacy row records no keys, so every value stays unknown")

			// Running it again is a no-op and leaves later values alone.
			require.NoError(t, database.Exec("UPDATE cert_deploy_targets SET config_secret_keys = ? WHERE id = ?",
				`["api_token"]`, legacyID).Error)
			require.NoError(t, AddConfigSecretKeysToCertDeployTargets.Migrate(database))
			assert.Equal(t, `["api_token"]`, secretKeysOf(t, database, legacyID))

			var updatedAt string
			require.NoError(t, database.Raw("SELECT updated_at FROM cert_deploy_targets WHERE id = ?", legacyID).Scan(&updatedAt).Error)
			assert.Contains(t, updatedAt, "2026-12-01")
		})
	}
}
