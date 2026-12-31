package backup

import (
	"archive/zip"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/testdb"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// linkDirectory creates link pointing to target, which may be relative to it.
// Windows only lets privileged users create symbolic links, so it falls back
// to a junction there.
func linkDirectory(t *testing.T, target, link string) {
	t.Helper()
	err := os.Symlink(target, link)
	if err != nil && runtime.GOOS == "windows" {
		if !filepath.IsAbs(target) {
			target = filepath.Join(filepath.Dir(link), target)
		}
		err = exec.Command("cmd", "/c", "mklink", "/J", link, target).Run()
	}
	if err != nil {
		t.Skipf("directory links unavailable: %v", err)
	}
}

func grantBackupAccess(t *testing.T, paths ...string) {
	t.Helper()
	original := settings.BackupSettings.GrantedAccessPath
	settings.BackupSettings.GrantedAccessPath = paths
	t.Cleanup(func() { settings.BackupSettings.GrantedAccessPath = original })
}

func readZipFiles(t *testing.T, path string) map[string]string {
	t.Helper()
	reader, err := zip.OpenReader(path)
	require.NoError(t, err)
	defer reader.Close()

	files := make(map[string]string)
	for _, file := range reader.File {
		if file.FileInfo().IsDir() {
			continue
		}
		source, err := file.Open()
		require.NoError(t, err)
		content, err := io.ReadAll(source)
		require.NoError(t, source.Close())
		require.NoError(t, err)
		files[filepath.ToSlash(file.Name)] = string(content)
	}
	return files
}

// TestExecuteAutoBackupOfLinkedDirectory backs up a directory through a link,
// like the "current" link a deployment tool moves to the newest release.
func TestExecuteAutoBackupOfLinkedDirectory(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(testdb.DSN(t)), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.AutoBackup{}, &model.Notification{}, &model.ExternalNotify{}))
	originalDB := model.UseDB()
	model.Use(db)
	query.SetDefault(db)
	t.Cleanup(func() {
		model.Use(originalDB)
		if originalDB != nil {
			query.SetDefault(originalDB)
		}
	})

	root := t.TempDir()
	release := filepath.Join(root, "releases", "5")
	storage := filepath.Join(root, "backups")
	require.NoError(t, os.MkdirAll(filepath.Join(release, "conf"), 0o755))
	require.NoError(t, os.MkdirAll(storage, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(release, "index.html"), []byte("hello"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(release, "conf", "app.conf"), []byte("setting"), 0o600))
	linkDirectory(t, filepath.Join("releases", "5"), filepath.Join(root, "current"))
	expected := map[string]string{"index.html": "hello", "conf/app.conf": "setting"}
	if err := os.Symlink("index.html", filepath.Join(release, "home.html")); err == nil {
		// A link inside the tree is stored as a link.
		expected["home.html"] = "index.html"
	}
	grantBackupAccess(t, root)

	task := &model.AutoBackup{
		Name:        "release",
		BackupType:  model.BackupTypeCustomDir,
		StorageType: model.StorageTypeLocal,
		BackupPath:  filepath.Join(root, "current"),
		StoragePath: storage,
	}
	require.NoError(t, db.Create(task).Error)
	require.NoError(t, ExecuteAutoBackup(task))

	archives, err := filepath.Glob(filepath.Join(storage, "*.zip"))
	require.NoError(t, err)
	require.Len(t, archives, 1)
	assert.Equal(t, expected, readZipFiles(t, archives[0]))
}

// TestCopyLinkedNginxDirectory covers a configuration
// directory that is a link to another location.
func TestCopyLinkedNginxDirectory(t *testing.T) {
	root, cleanup := setupTestEnvironment(t)
	defer cleanup()
	link := filepath.Join(root, "etc-nginx")
	linkDirectory(t, filepath.Join(root, "nginx"), link)
	settings.NginxSettings.ConfigDir = link

	staged := filepath.Join(root, "staged")
	_, err := backupNginxFiles(staged, false)
	require.NoError(t, err)
	content, err := os.ReadFile(filepath.Join(staged, "nginx.conf"))
	require.NoError(t, err)
	assert.Contains(t, string(content), "worker_processes auto;")

	// The copy a restore into a mounted directory falls back to.
	rollback := filepath.Join(root, "rollback")
	require.NoError(t, copyDirectory(link, rollback))
	assert.FileExists(t, filepath.Join(rollback, "nginx.conf"))
}

func TestValidateBackupPathOfLinkedDirectory(t *testing.T) {
	root := t.TempDir()
	granted := filepath.Join(root, "granted")
	outside := filepath.Join(root, "outside")
	require.NoError(t, os.MkdirAll(filepath.Join(granted, "data"), 0o755))
	require.NoError(t, os.MkdirAll(outside, 0o755))
	linkDirectory(t, "data", filepath.Join(granted, "inside-link"))
	linkDirectory(t, "inside-link", filepath.Join(granted, "double-link"))
	linkDirectory(t, outside, filepath.Join(granted, "outside-link"))
	linkDirectory(t, granted, filepath.Join(root, "granted-link"))

	grantBackupAccess(t, granted)
	assert.NoError(t, ValidateBackupPath(filepath.Join(granted, "data")))
	assert.NoError(t, ValidateBackupPath(filepath.Join(granted, "inside-link")))
	assert.NoError(t, ValidateBackupPath(filepath.Join(granted, "double-link")))
	assertErrorCode(t, ValidateBackupPath(filepath.Join(granted, "outside-link")), ErrPathNotInGrantedAccess)

	// The target can be granted as well, and a granted path can be a link.
	grantBackupAccess(t, granted, outside)
	assert.NoError(t, ValidateBackupPath(filepath.Join(granted, "outside-link")))
	grantBackupAccess(t, filepath.Join(root, "granted-link"))
	assert.NoError(t, ValidateBackupPath(filepath.Join(root, "granted-link")))
	assert.NoError(t, ValidateBackupPath(filepath.Join(root, "granted-link", "inside-link")))
}
