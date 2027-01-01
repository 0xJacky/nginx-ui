package backup

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/require"
	cosysettings "github.com/uozi-tech/cosy/settings"
	"gopkg.in/ini.v1"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

const exporterAppINI = `[app]
PageSize = 50
JwtSecret = exporter-jwt-secret
[crypto]
Secret = exporter-crypto-secret
[node]
Name = exporter
Secret = exporter-node-secret
[cluster]
Node = http://192.0.2.1?node_secret=child-secret
[nginx]
ReloadCmd = exporter-reload
[database]
Name = database
`

// useInstallation makes root an installation with the given app.ini.
func useInstallation(t *testing.T, root, appINI, cryptoSecret string) {
	t.Helper()
	path, crypto, nginx := cosysettings.ConfPath, settings.CryptoSettings.Secret, *settings.NginxSettings
	t.Cleanup(func() {
		cosysettings.ConfPath, settings.CryptoSettings.Secret, *settings.NginxSettings = path, crypto, nginx
	})
	cosysettings.ConfPath = filepath.Join(root, "app.ini")
	settings.CryptoSettings.Secret = cryptoSecret
	settings.NginxSettings.ConfigDir = filepath.Join(root, "nginx")
	require.NoError(t, os.MkdirAll(settings.NginxSettings.ConfigDir, 0o755))
	require.NoError(t, os.WriteFile(cosysettings.ConfPath, []byte(appINI), 0o600))
}

func writeCredentialDatabase(t *testing.T) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(applicationDatabasePath()), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.AutoBackup{}))
	require.NoError(t, db.Create(&model.AutoBackup{Name: "daily", S3SecretAccessKey: "stored-key"}).Error)
	closeDatabase(t, db)
}

func storedKey(t *testing.T) string {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(applicationDatabasePath()), &gorm.Config{})
	require.NoError(t, err)
	defer closeDatabase(t, db)
	var task model.AutoBackup
	require.NoError(t, db.First(&task).Error)
	return task.S3SecretAccessKey
}

func restoreResult(t *testing.T, result Result) RestoreResult {
	t.Helper()
	archive := filepath.Join(t.TempDir(), "backup.zip")
	require.NoError(t, os.WriteFile(archive, result.BackupContent, 0o600))
	key, err := base64.StdEncoding.DecodeString(result.AESKey)
	require.NoError(t, err)
	iv, err := base64.StdEncoding.DecodeString(result.AESIv)
	require.NoError(t, err)
	restored, err := Restore(RestoreOptions{BackupPath: archive, AESKey: key, AESIv: iv, RestoreDir: t.TempDir(), RestoreNginxUI: true})
	require.NoError(t, err)
	return restored
}

func currentSetting(t *testing.T, section, key string) string {
	t.Helper()
	config, err := ini.Load(cosysettings.ConfPath)
	require.NoError(t, err)
	return config.Section(section).Key(key).String()
}

func TestBackupWithoutCredentialsRestores(t *testing.T) {
	makeBackup := func(t *testing.T) Result {
		useInstallation(t, t.TempDir(), exporterAppINI, "exporter-crypto-secret")
		writeCredentialDatabase(t)
		result, err := BackupWithoutCredentials()
		require.NoError(t, err)
		return result
	}

	t.Run("on the same server", func(t *testing.T) {
		result := makeBackup(t)
		require.NoError(t, os.WriteFile(cosysettings.ConfPath, []byte(`[app]
PageSize = 10
JwtSecret = exporter-jwt-secret
[crypto]
Secret = exporter-crypto-secret
[node]
Name = renamed
Secret = rotated-node-secret
`), 0o600))

		restored := restoreResult(t, result)
		require.Equal(t, ManifestTrustCurrentServer, restored.TrustLevel)
		require.Subset(t, restored.SkippedSettings, []string{"app.JwtSecret", "cluster.Node", "crypto.Secret", "node.Secret"})
		require.Equal(t, "50", currentSetting(t, "app", "PageSize"))
		require.Equal(t, "exporter", currentSetting(t, "node", "Name"))
		require.Equal(t, "exporter-reload", currentSetting(t, "nginx", "ReloadCmd"))
		require.Equal(t, "exporter-jwt-secret", currentSetting(t, "app", "JwtSecret"))
		require.Equal(t, "exporter-crypto-secret", currentSetting(t, "crypto", "Secret"))
		require.Equal(t, "rotated-node-secret", currentSetting(t, "node", "Secret"))
		require.Equal(t, "stored-key", storedKey(t))
	})

	// The documented move: only the [crypto] section comes along by hand.
	t.Run("on a new server with the same crypto secret", func(t *testing.T) {
		result := makeBackup(t)
		useInstallation(t, t.TempDir(), "[crypto]\nSecret = exporter-crypto-secret\n[node]\nSecret = new-node-secret\n", "exporter-crypto-secret")

		restored := restoreResult(t, result)
		require.Equal(t, ManifestTrustCurrentServer, restored.TrustLevel)
		require.Equal(t, "exporter-reload", currentSetting(t, "nginx", "ReloadCmd"))
		require.Equal(t, "exporter-crypto-secret", currentSetting(t, "crypto", "Secret"))
		require.Equal(t, "new-node-secret", currentSetting(t, "node", "Secret"))
		require.NotEmpty(t, currentSetting(t, "app", "JwtSecret"), "the server would show the install page again")
		require.Equal(t, "stored-key", storedKey(t))
	})

	t.Run("on a new server", func(t *testing.T) {
		result := makeBackup(t)
		useInstallation(t, t.TempDir(), "[crypto]\nSecret = new-crypto-secret\n[node]\nSecret = new-node-secret\n", "new-crypto-secret")

		restored := restoreResult(t, result)
		require.Equal(t, ManifestTrustPortable, restored.TrustLevel)
		require.Equal(t, "50", currentSetting(t, "app", "PageSize"))
		require.Equal(t, "new-crypto-secret", currentSetting(t, "crypto", "Secret"))
		require.Equal(t, "new-node-secret", currentSetting(t, "node", "Secret"))
		require.NotEmpty(t, currentSetting(t, "app", "JwtSecret"))
		require.Empty(t, storedKey(t))
	})
}

// A backup of an administrator is the format earlier versions read, and it
// brings its own secrets back.
func TestFullBackupStaysComplete(t *testing.T) {
	useInstallation(t, t.TempDir(), exporterAppINI, "exporter-crypto-secret")
	writeCredentialDatabase(t)
	result, err := Backup()
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(cosysettings.ConfPath,
		[]byte("[crypto]\nSecret = exporter-crypto-secret\n[node]\nSecret = rotated-node-secret\n"), 0o600))

	restored := restoreResult(t, result)
	require.Equal(t, ManifestTrustCurrentServer, restored.TrustLevel)
	require.Empty(t, restored.SkippedSettings)
	content, err := os.ReadFile(cosysettings.ConfPath)
	require.NoError(t, err)
	require.Contains(t, string(content), "exporter-node-secret")
	require.Contains(t, string(content), "child-secret")
}

func TestManifestSchemaTellsWithheldSettings(t *testing.T) {
	useInstallation(t, t.TempDir(), exporterAppINI, "exporter-crypto-secret")
	for _, test := range []struct {
		create func() (Result, error)
		schema int
	}{{Backup, 2}, {BackupWithoutCredentials, 3}} {
		result, err := test.create()
		require.NoError(t, err)
		archive := filepath.Join(t.TempDir(), "backup.zip")
		require.NoError(t, os.WriteFile(archive, result.BackupContent, 0o600))
		dir := t.TempDir()
		require.NoError(t, extractZipArchive(archive, dir))
		content, err := os.ReadFile(filepath.Join(dir, ManifestFile))
		require.NoError(t, err)
		var manifest Manifest
		require.NoError(t, json.Unmarshal(content, &manifest))
		require.Equal(t, test.schema, manifest.Schema)
		require.Equal(t, test.schema == 3, len(manifest.WithheldSettings) > 0)
	}
}

// The files left out of the Nginx configuration directory stay where they are
// on a restore, and everything else there is replaced as usual.
func TestBackupWithoutCredentialsLeavesFilesOfTheNginxDirectoryOut(t *testing.T) {
	useInstallation(t, t.TempDir(), exporterAppINI, "exporter-crypto-secret")
	previous := settings.NodeSettings.Secret
	settings.NodeSettings.Secret = "exporter-node-secret"
	t.Cleanup(func() { settings.NodeSettings.Secret = previous })
	full, err := Backup()
	require.NoError(t, err)

	nginxDir := settings.NginxSettings.ConfigDir
	write := func(name, content string) {
		path := filepath.Join(nginxDir, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	}
	withheld := map[string]string{
		"backups/app.ini.bak":     exporterAppINI,
		"backups/app.ini.v1":      "[server]\nNodeSecret = exporter-node-secret\n",
		"backups/.env":            "NGINX_UI_CRYPTO_SECRET=exporter-crypto-secret\n",
		"backups/daily_1.zip.key": full.AESKey + ":" + full.AESIv,
	}
	for name, content := range withheld {
		write(name, content)
	}
	write("backups/daily_1.zip", string(full.BackupContent))
	write("nginx.conf", "events {}")
	write("conf.d/node.conf", `proxy_set_header X-Node-Secret "exporter-node-secret";`)

	result, err := BackupWithoutCredentials()
	require.NoError(t, err)
	archive := filepath.Join(t.TempDir(), "backup.zip")
	require.NoError(t, os.WriteFile(archive, result.BackupContent, 0o600))
	key, err := base64.StdEncoding.DecodeString(result.AESKey)
	require.NoError(t, err)
	iv, err := base64.StdEncoding.DecodeString(result.AESIv)
	require.NoError(t, err)
	restore := func(nginxDir string) string {
		settings.NginxSettings.ConfigDir = nginxDir
		extracted := t.TempDir()
		_, err := Restore(RestoreOptions{BackupPath: archive, AESKey: key, AESIv: iv, RestoreDir: extracted, RestoreNginx: true})
		require.NoError(t, err)
		return filepath.Join(extracted, NginxDir)
	}

	write("nginx.conf", "changed")
	write("added.conf", "added later")
	inArchive := restore(nginxDir)
	for name, content := range withheld {
		require.NoFileExists(t, filepath.Join(inArchive, name))
		current, err := os.ReadFile(filepath.Join(nginxDir, name))
		require.NoError(t, err)
		require.Equal(t, content, string(current))
		info, err := os.Stat(filepath.Join(nginxDir, name))
		require.NoError(t, err)
		require.Zero(t, info.Mode().Perm()&0o077)
	}
	require.FileExists(t, filepath.Join(inArchive, "conf.d/node.conf"), "the Nginx configuration stays complete")
	require.FileExists(t, filepath.Join(nginxDir, "backups/daily_1.zip"))
	require.NoFileExists(t, filepath.Join(nginxDir, "added.conf"))
	content, err := os.ReadFile(filepath.Join(nginxDir, "nginx.conf"))
	require.NoError(t, err)
	require.Equal(t, "events {}", string(content))

	// A new server does not have them.
	other := filepath.Join(t.TempDir(), "nginx")
	require.NoError(t, os.MkdirAll(other, 0o755))
	restore(other)
	require.FileExists(t, filepath.Join(other, "nginx.conf"))
	require.NoFileExists(t, filepath.Join(other, "backups/app.ini.bak"))
}

func TestKeepWithheldFilesStaysInsideTheDirectories(t *testing.T) {
	root := t.TempDir()
	outside, current, candidate := filepath.Join(root, "outside"), filepath.Join(root, "current"), filepath.Join(root, "candidate")
	for _, dir := range []string{outside, filepath.Join(current, "sub"), candidate} {
		require.NoError(t, os.MkdirAll(dir, 0o755))
	}
	require.NoError(t, os.WriteFile(filepath.Join(outside, "file"), []byte("outside"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(current, "sub", "file"), []byte("current"), 0o600))
	require.NoError(t, os.Symlink(outside, filepath.Join(candidate, "sub")))

	// A name the current directory cannot supply does not stop the restore.
	require.NoError(t, os.Symlink(outside, filepath.Join(current, "moved")))
	require.NoError(t, keepWithheldFiles(current, candidate, []string{"../outside/file", "moved/file", "sub/file/below", "missing"}))
	entries, err := os.ReadDir(candidate)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	require.Error(t, keepWithheldFiles(current, candidate, []string{"sub/file"}))
	content, err := os.ReadFile(filepath.Join(outside, "file"))
	require.NoError(t, err)
	require.Equal(t, "outside", string(content))
}
