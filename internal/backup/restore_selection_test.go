package backup

import (
	"archive/zip"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	cosysettings "github.com/uozi-tech/cosy/settings"
)

func TestRestoreDoesNotDecryptOrExtractUnselectedComponents(t *testing.T) {
	tempDir, cleanup := setupTestEnvironment(t)
	defer cleanup()

	configPath := filepath.Join(tempDir, "config", "config.ini")
	if err := os.WriteFile(configPath, []byte("[app]\nName = Selection Test\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	originalConfPath := cosysettings.ConfPath
	cosysettings.ConfPath = configPath
	defer func() { cosysettings.ConfPath = originalConfPath }()

	backupResult, err := Backup()
	if err != nil {
		t.Fatal(err)
	}
	backupPath := filepath.Join(tempDir, backupResult.BackupName)
	if err := os.WriteFile(backupPath, backupResult.BackupContent, 0o644); err != nil {
		t.Fatal(err)
	}
	key, err := DecodeFromBase64(backupResult.AESKey)
	if err != nil {
		t.Fatal(err)
	}
	iv, err := DecodeFromBase64(backupResult.AESIv)
	if err != nil {
		t.Fatal(err)
	}

	restoreDir := filepath.Join(tempDir, "restore-selection")
	result, err := Restore(RestoreOptions{
		BackupPath: backupPath,
		AESKey:     key,
		AESIv:      iv,
		RestoreDir: restoreDir,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.NginxRestored || result.NginxUIRestored {
		t.Fatalf("unselected components were reported as restored: %+v", result)
	}
	for _, directory := range []string{NginxDir, NginxUIDir} {
		if _, err := os.Stat(filepath.Join(restoreDir, directory)); !os.IsNotExist(err) {
			t.Fatalf("unselected component %q was extracted: %v", directory, err)
		}
	}
	for _, encryptedArchive := range []string{NginxZipName, NginxUIZipName} {
		if _, err := zip.OpenReader(filepath.Join(restoreDir, encryptedArchive)); err == nil {
			t.Fatalf("unselected component %q was decrypted", encryptedArchive)
		}
	}
}

func TestBackupAndRestorePreservesNginxFileModesAndKeepsDataPrivate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix file modes are not enforced on Windows")
	}

	tempDir, cleanup := setupTestEnvironment(t)
	defer cleanup()

	configPath := filepath.Join(tempDir, "config", "app.ini")
	require.NoError(t, os.WriteFile(configPath, []byte("[app]\nName = Mode Test\n"), 0o600))
	require.NoError(t, os.Chmod(configPath, 0o600))
	dbPath := filepath.Join(tempDir, "config", settings.DatabaseSettings.GetName()+".db")
	createSQLiteBackupFixture(t, dbPath)
	require.NoError(t, os.Chmod(dbPath, 0o600))

	originalConfPath := cosysettings.ConfPath
	cosysettings.ConfPath = configPath
	defer func() { cosysettings.ConfPath = originalConfPath }()

	nginxDir := settings.NginxSettings.ConfigDir
	modeCases := map[string]os.FileMode{
		"public.conf":    0o644,
		"group.htpasswd": 0o640,
		"private.key":    0o600,
	}
	for name, mode := range modeCases {
		p := filepath.Join(nginxDir, name)
		require.NoError(t, os.WriteFile(p, []byte("# "+name+"\n"), mode))
		require.NoError(t, os.Chmod(p, mode))
	}

	backupResult, err := Backup()
	require.NoError(t, err)
	backupPath := filepath.Join(tempDir, backupResult.BackupName)
	require.NoError(t, os.WriteFile(backupPath, backupResult.BackupContent, 0o600))
	key, err := DecodeFromBase64(backupResult.AESKey)
	require.NoError(t, err)
	iv, err := DecodeFromBase64(backupResult.AESIv)
	require.NoError(t, err)

	// Remove originals to prove restore recreates them from the archive.
	for name := range modeCases {
		require.NoError(t, os.Remove(filepath.Join(nginxDir, name)))
	}

	restoreDir := filepath.Join(tempDir, "restore-modes")
	result, err := Restore(RestoreOptions{
		BackupPath:     backupPath,
		AESKey:         key,
		AESIv:          iv,
		RestoreDir:     restoreDir,
		RestoreNginx:   true,
		RestoreNginxUI: true,
	})
	require.NoError(t, err)
	require.True(t, result.NginxRestored)
	require.True(t, result.NginxUIRestored)

	for name, wantMode := range modeCases {
		info, statErr := os.Stat(filepath.Join(nginxDir, name))
		require.NoError(t, statErr)
		assert.Equal(t, wantMode, info.Mode().Perm(), "nginx file %s should keep its original mode", name)
	}

	for _, privateFile := range []string{
		filepath.Join(restoreDir, NginxUIDir, "app.ini"),
		filepath.Join(restoreDir, NginxUIDir, filepath.Base(dbPath)),
	} {
		info, statErr := os.Stat(privateFile)
		require.NoError(t, statErr)
		assert.Equal(t, os.FileMode(0o600), info.Mode().Perm(), "Nginx UI data file %s must stay 0600", privateFile)
	}
}
