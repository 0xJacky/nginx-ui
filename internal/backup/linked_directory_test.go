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

// backupCustomDirectory archives path into storage and returns the files.
func backupCustomDirectory(t *testing.T, path, storage string, omitCredentials bool) map[string]string {
	t.Helper()
	result, err := createCustomDirectoryBackup(&model.AutoBackup{
		Name:            "links",
		BackupType:      model.BackupTypeCustomDir,
		StorageType:     model.StorageTypeLocal,
		BackupPath:      path,
		StoragePath:     storage,
		OmitCredentials: omitCredentials,
	})
	require.NoError(t, err)
	files := readZipFiles(t, result.FilePath)
	require.NoError(t, os.Remove(result.FilePath))
	return files
}

// TestBackupPathIsCheckedByRealLocation covers the ways to write a path that
// has a link in it.
func TestBackupPathIsCheckedByRealLocation(t *testing.T) {
	root := t.TempDir()
	granted := filepath.Join(root, "granted")
	outside := filepath.Join(root, "outside")
	storage := filepath.Join(granted, "storage")
	for _, directory := range []string{
		storage,
		filepath.Join(granted, "data", "sub"),
		filepath.Join(granted, "sibling"),
		filepath.Join(outside, "nested", "sub"),
		filepath.Join(outside, "sibling"),
		filepath.Join(root, "granted-other"),
	} {
		require.NoError(t, os.MkdirAll(directory, 0o755))
	}
	require.NoError(t, os.WriteFile(filepath.Join(granted, "data", "file"), []byte("data"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(granted, "data", "sub", "file"), []byte("sub"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(granted, "sibling", "file"), []byte("sibling"), 0o600))
	linkDirectory(t, "data", filepath.Join(granted, "inside"))
	linkDirectory(t, "inside", filepath.Join(granted, "inside-twice"))
	linkDirectory(t, filepath.Join(outside, "nested"), filepath.Join(granted, "out"))
	linkDirectory(t, "out", filepath.Join(granted, "out-twice"))
	linkDirectory(t, filepath.Join(root, "granted-other"), filepath.Join(granted, "other"))
	// From its own directory the target is outside/sibling. Joined to the path
	// it is reached by, it would be granted/sibling.
	linkDirectory(t, filepath.Join("..", "sibling"), filepath.Join(outside, "nested", "up"))
	linkDirectory(t, filepath.Join(granted, "data"), filepath.Join(outside, "nested", "back"))
	linkDirectory(t, granted, filepath.Join(root, "granted-link"))
	separator := string(filepath.Separator)
	data := map[string]string{"file": "data", "sub/file": "sub"}
	sub := map[string]string{"file": "sub"}
	up := filepath.Join("..", "..", "sibling")
	symlinks := os.Symlink(up, filepath.Join(granted, "data", "sub", "up")) == nil
	if symlinks {
		// A link inside the tree is stored as a link.
		data["sub/up"], sub["up"] = up, up
	}

	t.Run("accepted", func(t *testing.T) {
		grantBackupAccess(t, granted)
		for path, expected := range map[string]map[string]string{
			"data":                         data,
			"data" + separator:             data,
			"data" + separator + ".":       data,
			"inside":                       data,
			"inside" + separator:           data,
			"inside" + separator + ".":     data,
			"inside-twice":                 data,
			"inside-twice" + separator:     data,
			filepath.Join("inside", "sub"): sub,
			filepath.Join("out", "back"):   data,
			"out" + separator + ".." + separator + "data": data,
		} {
			path = granted + separator + path
			assert.NoError(t, ValidateBackupPath(path), path)
			assert.Equal(t, expected, backupCustomDirectory(t, path, storage, false), path)
		}
	})

	t.Run("relative link below a link", func(t *testing.T) {
		if !symlinks {
			t.Skip("symbolic links unavailable")
		}
		grantBackupAccess(t, granted)
		path := filepath.Join(granted, "inside", "sub", "up")
		assert.Equal(t, map[string]string{"file": "sibling"}, backupCustomDirectory(t, path, storage, false))
	})

	t.Run("target in another letter case", func(t *testing.T) {
		target := filepath.Join(root, "GRANTED", "DATA")
		if _, err := os.Stat(target); err != nil {
			t.Skip("the file system is case-sensitive")
		}
		link := filepath.Join(granted, "case")
		linkDirectory(t, target, link)
		grantBackupAccess(t, granted)
		assert.Equal(t, data, backupCustomDirectory(t, link, storage, false))
	})

	t.Run("refused", func(t *testing.T) {
		grantBackupAccess(t, granted)
		for _, path := range []string{
			"out",
			"out" + separator,
			"out" + separator + ".",
			"out" + separator + separator,
			"out-twice",
			"out-twice" + separator,
			filepath.Join("out", "sub"),
			filepath.Join("out", "sub") + separator,
			filepath.Join("out-twice", "sub"),
			filepath.Join("out", "up"),
			filepath.Join("out", "up") + separator,
			"other",
		} {
			path = granted + separator + path
			err := ValidateBackupPath(path)
			assertErrorCode(t, err, ErrPathNotInGrantedAccess)
			assert.NotContains(t, err.Error(), outside, path)
			assert.NotContains(t, err.Error(), "granted-other", path)
			_, err = createCustomDirectoryBackup(&model.AutoBackup{
				Name:        "links",
				BackupType:  model.BackupTypeCustomDir,
				StorageType: model.StorageTypeLocal,
				BackupPath:  path,
				StoragePath: storage,
			})
			assertErrorCode(t, err, ErrPathNotInGrantedAccess)
		}
		archives, err := os.ReadDir(storage)
		require.NoError(t, err)
		assert.Empty(t, archives)
	})

	t.Run("granted path is a link", func(t *testing.T) {
		link := filepath.Join(root, "granted-link")
		for _, grant := range []string{link, link + separator} {
			grantBackupAccess(t, grant)
			assert.Equal(t, data, backupCustomDirectory(t, filepath.Join(link, "data"), filepath.Join(link, "storage"), false))
			assert.Equal(t, data, backupCustomDirectory(t, filepath.Join(link, "inside"), filepath.Join(link, "storage"), false))
			assertErrorCode(t, ValidateBackupPath(filepath.Join(link, "out", "sub")), ErrPathNotInGrantedAccess)
		}
	})

	t.Run("granted path with a parent element", func(t *testing.T) {
		// Written like this, the granted path means "granted".
		grantBackupAccess(t, filepath.Join(root, "granted", "out")+separator+".."+separator+".."+separator+"granted")
		assert.NoError(t, ValidateBackupPath(filepath.Join(granted, "data")))
		grantBackupAccess(t, granted+separator+"out"+separator+".."+separator+"sibling")
		linkDirectory(t, filepath.Join(outside, "sibling"), filepath.Join(granted, "sibling", "out"))
		assert.NoError(t, ValidateBackupPath(filepath.Join(granted, "sibling")))
		assertErrorCode(t, ValidateBackupPath(filepath.Join(granted, "sibling", "out")), ErrPathNotInGrantedAccess)
	})

	t.Run("target is granted as well", func(t *testing.T) {
		grantBackupAccess(t, filepath.Join(root, "missing"), granted, filepath.Join(outside, "nested"))
		assert.NoError(t, ValidateBackupPath(filepath.Join(granted, "out")))
		assert.NoError(t, ValidateBackupPath(filepath.Join(granted, "out-twice", "sub")))
		assertErrorCode(t, ValidateBackupPath(filepath.Join(granted, "out", "up")), ErrPathNotInGrantedAccess)
		grantBackupAccess(t, separator)
		assert.NoError(t, ValidateBackupPath(filepath.Join(granted, "out", "up")))
	})
}

// TestLinkedDirectoryBackupKeepsExclusions checks that a path with a link still
// leaves out the credentials and the archive being written.
func TestLinkedDirectoryBackupKeepsExclusions(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source")
	require.NoError(t, os.MkdirAll(filepath.Join(source, "app", "storage"), 0o755))
	useInstallation(t, filepath.Join(source, "app"), exporterAppINI, "exporter-crypto-secret")
	require.NoError(t, os.WriteFile(filepath.Join(source, "app", "notes.txt"), []byte("notes"), 0o600))
	link := filepath.Join(root, "link")
	linkDirectory(t, source, link)
	grantBackupAccess(t, root)

	for _, path := range []string{link, link + string(filepath.Separator), filepath.Join(link, "app")} {
		prefix := ""
		if filepath.Base(path) == "link" {
			prefix = "app/"
		}
		storage := filepath.Join(link, "app", "storage")
		full := backupCustomDirectory(t, path, storage, false)
		assert.Contains(t, full, prefix+"app.ini", path)
		assert.Len(t, full, 2, path)
		assert.Equal(t, map[string]string{prefix + "notes.txt": "notes"}, backupCustomDirectory(t, path, storage, true), path)
	}
}

func TestRealLocation(t *testing.T) {
	root, err := realLocation(t.TempDir())
	require.NoError(t, err)
	require.NoError(t, os.Mkdir(filepath.Join(root, "directory"), 0o755))
	linkDirectory(t, filepath.Join(root, "directory"), filepath.Join(root, "link"))

	location, err := realLocation(filepath.Join(root, "link"))
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(root, "directory"), location)

	_, err = realLocation(filepath.Join(root, "link", "missing"))
	assert.ErrorIs(t, err, os.ErrNotExist)

	location, err = realLocation(string(filepath.Separator))
	require.NoError(t, err)
	assert.Equal(t, filepath.Dir(location), location)

	if os.Symlink("loop-b", filepath.Join(root, "loop-a")) == nil {
		require.NoError(t, os.Symlink("loop-a", filepath.Join(root, "loop-b")))
		_, err = realLocation(filepath.Join(root, "loop-a"))
		assert.ErrorContains(t, err, "too many links")
	}
}
