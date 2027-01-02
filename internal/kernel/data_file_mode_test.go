package kernel

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/inspect"
	"github.com/0xJacky/Nginx-UI/internal/system"
	"github.com/0xJacky/Nginx-UI/internal/testdb"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	cosysettings "github.com/uozi-tech/cosy/settings"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestRestrictDataFilesAccessTightensExistingFiles(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no POSIX permission bits")
	}

	db, err := gorm.Open(sqlite.Open(testdb.DSN(t)), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.AutoBackup{}))
	originalDB := model.UseDB()
	model.Use(db)
	query.SetDefault(db)
	t.Cleanup(func() {
		model.Use(originalDB)
		if originalDB != nil {
			query.SetDefault(originalDB)
		}
	})

	dataDir := t.TempDir()
	backupDir := t.TempDir()

	prevConfPath := cosysettings.ConfPath
	prevInspectPath := settings.InspectSettings.DatabasePath
	prevHostKey := settings.NginxSettings.HostPrivateKeyPath
	t.Cleanup(func() {
		cosysettings.ConfPath = prevConfPath
		settings.InspectSettings.DatabasePath = prevInspectPath
		settings.NginxSettings.HostPrivateKeyPath = prevHostKey
	})

	cosysettings.ConfPath = filepath.Join(dataDir, "app.ini")
	inspectDB := filepath.Join(dataDir, "inspect.db")
	settings.InspectSettings.DatabasePath = inspectDB
	hostKey := filepath.Join(dataDir, "host_key")
	settings.NginxSettings.HostPrivateKeyPath = hostKey

	installSecret := filepath.Join(dataDir, system.InstallSecretFileName)
	knownHosts := filepath.Join(dataDir, "known_hosts")
	inspectWAL := inspectDB + "-wal"
	inspectSHM := inspectDB + "-shm"
	backupArchive := filepath.Join(backupDir, "nightly_1700000000.zip")
	backupKey := backupArchive + ".key"
	unrelatedFile := filepath.Join(backupDir, "notes.txt")

	for _, file := range []string{
		installSecret,
		knownHosts,
		inspectDB,
		inspectWAL,
		inspectSHM,
		hostKey,
		backupArchive,
		backupKey,
		unrelatedFile,
	} {
		require.NoError(t, os.WriteFile(file, []byte("synthetic"), 0o644))
	}

	require.NoError(t, query.AutoBackup.Create(&model.AutoBackup{
		Name:        "nightly",
		BackupType:  model.BackupTypeNginxAndNginxUI,
		StorageType: model.StorageTypeLocal,
		StoragePath: backupDir,
	}))

	RestrictDataFilesAccess(context.Background())

	for _, file := range []string{
		installSecret,
		knownHosts,
		inspectDB,
		inspectWAL,
		inspectSHM,
		hostKey,
		backupArchive,
		backupKey,
	} {
		info, err := os.Stat(file)
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o600), info.Mode().Perm(), "mode of %s", file)
	}

	// Unrelated files in the backup storage directory keep their mode.
	unrelatedInfo, err := os.Stat(unrelatedFile)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o644), unrelatedInfo.Mode().Perm())
}

func TestInspectOpenStoreCreatesOwnerOnlyDatabaseAndSidecars(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no POSIX permission bits")
	}

	dbPath := filepath.Join(t.TempDir(), "inspect.db")
	store, err := inspect.OpenStore(dbPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })

	for _, path := range []string{dbPath, dbPath + "-wal", dbPath + "-shm"} {
		info, statErr := os.Stat(path)
		if os.IsNotExist(statErr) {
			continue
		}
		require.NoError(t, statErr)
		assert.Equal(t, os.FileMode(0o600), info.Mode().Perm(), "mode of %s", path)
	}
}
