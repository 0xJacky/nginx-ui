package backup

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	cosysettings "github.com/uozi-tech/cosy/settings"
	"gopkg.in/ini.v1"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// writeForeignBackup writes the extracted Nginx UI part of a backup whose
// database is encrypted with the key of another server.
func writeForeignBackup(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "app.ini"),
		[]byte("[app]\nJwtSecret = source-session\n[crypto]\nSecret = source-key\n[database]\nName = database\n"), 0o600))

	previous := settings.CryptoSettings.Secret
	settings.CryptoSettings.Secret = "source-key"
	defer func() { settings.CryptoSettings.Secret = previous }()

	db, err := gorm.Open(sqlite.Open(filepath.Join(dir, "database.db")), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(model.GenerateAllModel()...))
	secret := map[string]string{"token": "secret"}
	for _, record := range []any{
		&model.User{Name: "admin", Password: "hash", Status: true, OTPSecret: []byte("ciphertext"),
			RecoveryCodes: model.RecoveryCodes{Codes: []*model.RecoveryCode{{Code: "aaaaa-bbbbb"}}}},
		&model.Plugin{PluginID: "com.example.plugin", Enabled: true, Settings: map[string]any{"token": "secret"}},
		&model.CertDeployTarget{Name: "cdn", Kind: "plugin:cdn", Config: secret},
		&model.BlocklistSource{Name: "list", Kind: "plugin:list", Config: secret},
		&model.UpstreamDiscovery{UpstreamName: "app", Kind: "plugin:consul", Service: "app", Config: secret},
		&model.SiteConfig{Host: "example.com:443", ProbeConfig: secret},
		&model.UpstreamConfig{Socket: "127.0.0.1:80", ProbeConfig: secret},
		&model.AutoBackup{Name: "daily", S3AccessKeyID: "id", S3SecretAccessKey: "key", StorageConfig: secret},
		&model.ExternalNotify{Type: "telegram", Config: secret},
	} {
		require.NoError(t, db.Create(record).Error, "%T", record)
	}
	closeDatabase(t, db)
	return dir
}

func closeDatabase(t *testing.T, db *gorm.DB) {
	t.Helper()
	sqlDB, err := db.DB()
	require.NoError(t, err)
	require.NoError(t, sqlDB.Close())
}

func newSliceOf(prototype any) any {
	return reflect.New(reflect.SliceOf(reflect.TypeOf(prototype))).Interface()
}

// useDestination makes a server with the given app.ini the restore target.
func useDestination(t *testing.T, appINI string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "app.ini")
	require.NoError(t, os.WriteFile(path, []byte(appINI), 0o600))
	previousPath, previousSecret := cosysettings.ConfPath, settings.CryptoSettings.Secret
	cosysettings.ConfPath, settings.CryptoSettings.Secret = path, "destination-key"
	t.Cleanup(func() {
		cosysettings.ConfPath, settings.CryptoSettings.Secret = previousPath, previousSecret
	})
	return path
}

// restorePortable restores the extracted Nginx UI part of a backup that another
// server made.
func restorePortable(t *testing.T, source string) {
	t.Helper()
	plan, err := prepareNginxUIConfig(source, ManifestTrustPortable, nil)
	require.NoError(t, err)
	defer plan.Cleanup()
	applied, err := plan.Apply()
	require.NoError(t, err)
	require.NoError(t, applied.Commit())
}

// One value that cannot be decrypted makes the read of the whole table fail,
// which is how every plugin went missing after a restore.
func TestPortableRestoreLeavesEveryTableReadable(t *testing.T) {
	source := writeForeignBackup(t)
	configPath := useDestination(t, "[crypto]\nSecret = destination-key\n")

	restorePortable(t, source)

	db, err := gorm.Open(sqlite.Open(filepath.Join(filepath.Dir(configPath), "database.db")), &gorm.Config{})
	require.NoError(t, err)
	defer closeDatabase(t, db)
	for _, prototype := range model.GenerateAllModel() {
		rows := newSliceOf(prototype)
		assert.NoError(t, db.Find(rows).Error, "%T", prototype)
	}

	var plugin model.Plugin
	require.NoError(t, db.First(&plugin).Error)
	assert.True(t, plugin.Enabled)
	assert.Empty(t, plugin.Settings)
	var target model.CertDeployTarget
	require.NoError(t, db.First(&target).Error)
	assert.Equal(t, "cdn", target.Name)
	assert.Empty(t, target.Config)
	var user model.User
	require.NoError(t, db.First(&user).Error)
	assert.Equal(t, "hash", user.Password)
	assert.Empty(t, user.OTPSecret)
}

func TestPortableCredentialColumnsCoverTheEncryptedFields(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "schema.db")), &gorm.Config{})
	require.NoError(t, err)
	defer closeDatabase(t, db)

	columns, err := portableCredentialColumns(db)
	require.NoError(t, err)
	for _, want := range []portableCredentialColumn{
		{"users", "otp_secret"}, {"users", "recovery_codes"}, {"dns_credentials", "config"}, {"acme_users", "key"},
		{"certs", "resource"}, {"external_notifies", "config"}, {"auto_backups", "s3_access_key_id"},
		{"auto_backups", "s3_secret_access_key"}, {"auto_backups", "storage_config"}, {"nodes", "encrypted_legacy_secret"},
		{"plugins", "settings"}, {"cert_deploy_targets", "config"}, {"blocklist_sources", "config"},
		{"upstream_discoveries", "config"}, {"site_configs", "probe_config"}, {"upstream_configs", "probe_config"},
	} {
		assert.Contains(t, columns, want)
	}
}

func TestPortableRestoreInstallsANewServer(t *testing.T) {
	jwtSecret := func(t *testing.T, path string) string {
		t.Helper()
		config, err := ini.Load(path)
		require.NoError(t, err)
		return config.Section("app").Key("JwtSecret").String()
	}

	t.Run("a new server gets its own session secret", func(t *testing.T) {
		configPath := useDestination(t, "[crypto]\nSecret = destination-key\n")
		restorePortable(t, writeForeignBackup(t))
		secret := jwtSecret(t, configPath)
		assert.NotEmpty(t, secret, "the server would show the install page again")
		assert.NotEqual(t, "source-session", secret)
	})

	t.Run("an installed server keeps its session secret", func(t *testing.T) {
		configPath := useDestination(t, "[app]\nJwtSecret = destination-session\n[crypto]\nSecret = destination-key\n")
		restorePortable(t, writeForeignBackup(t))
		assert.Equal(t, "destination-session", jwtSecret(t, configPath))
	})

	// Without accounts to sign in with, the setup has to stay open.
	t.Run("a backup without a database", func(t *testing.T) {
		source := writeForeignBackup(t)
		require.NoError(t, os.Remove(filepath.Join(source, "database.db")))
		configPath := useDestination(t, "[crypto]\nSecret = destination-key\n")
		restorePortable(t, source)
		assert.Empty(t, jwtSecret(t, configPath))
	})
}
