package migrate

import (
	"testing"

	"github.com/0xJacky/Nginx-UI/model"
	"github.com/go-acme/lego/v5/certcrypto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// previousCertSchema opens a database whose tables are the ones of the
// version before the column: the current schema without it.
func previousCertSchema(t *testing.T) *gorm.DB {
	t.Helper()
	database, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, database.AutoMigrate(&model.Cert{}, &model.Ingress{}, &model.Site{}))
	require.NoError(t, database.Migrator().DropColumn(&model.Cert{}, "AutoCertDisabledBy"))
	require.False(t, database.Migrator().HasColumn(&model.Cert{}, "AutoCertDisabledBy"))
	return database
}

// oldCert inserts a record the way the previous version stored it.
func oldCert(t *testing.T, database *gorm.DB, name, filename string, keyType certcrypto.KeyType, autoCert int) uint64 {
	t.Helper()
	require.NoError(t, database.Exec(
		`INSERT INTO certs (name, filename, domains, key_type, challenge_method, auto_cert, updated_at)
		 VALUES (?, ?, ?, ?, 'http01', ?, '2026-11-01 00:00:00')`,
		name, filename, `["`+name+`"]`, string(keyType), autoCert).Error)
	var id uint64
	require.NoError(t, database.Raw("SELECT id FROM certs WHERE name = ?", name).Scan(&id).Error)
	return id
}

func disabledBy(t *testing.T, database *gorm.DB, id uint64) *string {
	t.Helper()
	var value *string
	require.NoError(t, database.Raw("SELECT auto_cert_disabled_by FROM certs WHERE id = ?", id).Scan(&value).Error)
	return value
}

// Rows from before the column are never filled in, whatever they look like:
// the user's switch left the same row behind as the ingress controller and
// an import did.
func TestAddAutoCertDisabledByToCerts(t *testing.T) {
	for name, autoMigrateFirst := range map[string]bool{
		// The application adds the column with AutoMigrate before the
		// migrations run; the migration adds it when that did not happen.
		"after AutoMigrate": true,
		"on its own":        false,
	} {
		t.Run(name, func(t *testing.T) {
			database := previousCertSchema(t)
			// An ACME ingress that moved from RSA to P256, with the record of
			// the old key type switched off.
			require.NoError(t, database.Create(&model.Ingress{
				Name: "rekey", Owner: "test",
				Spec: model.IngressSpec{
					Hosts: []string{"rekey.example.com"},
					TLS:   model.IngressTLS{Mode: model.IngressTLSModeACME, KeyType: "P256"},
				},
			}).Error)
			require.NoError(t, database.Create(&model.Site{Path: "ingress-rekey", ManagedBy: "ingress:rekey"}).Error)
			ids := map[string]uint64{
				"current key type":    oldCert(t, database, "rekey-p256", "ingress-rekey", certcrypto.EC256, model.AutoCertEnabled),
				"superseded key type": oldCert(t, database, "rekey-rsa", "ingress-rekey", certcrypto.RSA2048, model.AutoCertDisabled),
				"deleted ingress":     oldCert(t, database, "orphan", "ingress-gone", certcrypto.RSA2048, model.AutoCertDisabled),
				"switched off":        oldCert(t, database, "user", "user.example.com", certcrypto.RSA2048, model.AutoCertDisabled),
				"paused":              oldCert(t, database, "paused", "paused.example.com", certcrypto.RSA2048, model.AutoCertPaused),
			}

			if autoMigrateFirst {
				require.NoError(t, database.AutoMigrate(&model.Cert{}))
			}
			require.NoError(t, AddAutoCertDisabledByToCerts.Migrate(database))
			require.True(t, database.Migrator().HasColumn(&model.Cert{}, "AutoCertDisabledBy"))

			for label, id := range ids {
				assert.Nil(t, disabledBy(t, database, id), label)

				// Read back through the model, NULL is the user's switch.
				var row model.Cert
				require.NoError(t, database.First(&row, id).Error, label)
				assert.Equal(t, model.AutoCertDisabledByUser, row.AutoCertDisabledBy, label)
				assert.False(t, row.AutoRenewalDisabledBySystem(), label)

				var updatedAt string
				require.NoError(t, database.Raw("SELECT updated_at FROM certs WHERE id = ?", id).Scan(&updatedAt).Error)
				assert.Contains(t, updatedAt, "2026-11-01", label)
			}

			// Running it again is a no-op and leaves later values alone.
			require.NoError(t, database.Exec("UPDATE certs SET auto_cert_disabled_by = 'ingress' WHERE id = ?",
				ids["deleted ingress"]).Error)
			require.NoError(t, AddAutoCertDisabledByToCerts.Migrate(database))
			assert.Equal(t, model.AutoCertDisabledByIngress, *disabledBy(t, database, ids["deleted ingress"]))
			assert.Nil(t, disabledBy(t, database, ids["switched off"]))
		})
	}
}
