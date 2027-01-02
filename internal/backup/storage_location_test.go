package backup

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/testdb"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func useAutoBackupDatabase(t *testing.T) *gorm.DB {
	t.Helper()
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
	return db
}

// storageTask returns a local task that keeps one backup of source in storage.
func storageTask(source, storage string) *model.AutoBackup {
	return &model.AutoBackup{
		Name:           "site",
		BackupType:     model.BackupTypeCustomDir,
		StorageType:    model.StorageTypeLocal,
		BackupPath:     source,
		StoragePath:    storage,
		RetentionCount: 1,
	}
}

// storageFixture has a granted directory with links that lead to other granted
// directories and to directories outside of it.
type storageFixture struct {
	root, granted, outside, source string
}

func newStorageFixture(t *testing.T) storageFixture {
	t.Helper()
	root := t.TempDir()
	fixture := storageFixture{
		root:    root,
		granted: filepath.Join(root, "granted"),
		outside: filepath.Join(root, "outside"),
		source:  filepath.Join(root, "granted", "source"),
	}
	for _, directory := range []string{
		fixture.source,
		filepath.Join(fixture.granted, "backups"),
		filepath.Join(fixture.outside, "nested"),
		filepath.Join(root, "granted-other"),
	} {
		require.NoError(t, os.MkdirAll(directory, 0o755))
	}
	require.NoError(t, os.WriteFile(filepath.Join(fixture.source, "file"), []byte("data"), 0o600))
	linkDirectory(t, filepath.Join(fixture.granted, "backups"), filepath.Join(fixture.granted, "inside"))
	linkDirectory(t, fixture.outside, filepath.Join(fixture.granted, "out"))
	linkDirectory(t, filepath.Join(fixture.granted, "out"), filepath.Join(fixture.granted, "out-twice"))
	linkDirectory(t, filepath.Join(root, "granted-other"), filepath.Join(fixture.granted, "other"))
	linkDirectory(t, fixture.granted, filepath.Join(root, "granted-link"))
	return fixture
}

func TestStorageDirectoryOutsideGrantedPathsIsRefused(t *testing.T) {
	db := useAutoBackupDatabase(t)
	fixture := newStorageFixture(t)
	grantBackupAccess(t, fixture.granted)
	old := []string{"custom_dir_site_100.zip", "custom_dir_site_200.zip"}
	writeTestFiles(t, fixture.outside, old...)
	separator := string(filepath.Separator)

	for _, path := range []string{
		"out",
		"out" + separator,
		"out" + separator + ".",
		"out-twice",
		filepath.Join("out", "nested"),
		filepath.Join("out", "missing"),
		filepath.Join("out-twice", "missing", "deeper") + separator,
		"other",
	} {
		t.Run(path, func(t *testing.T) {
			path := fixture.granted + separator + path
			assertRefused := func(err error) {
				t.Helper()
				assertErrorCode(t, err, ErrPathNotInGrantedAccess)
				assert.NotContains(t, err.Error(), fixture.outside)
				assert.NotContains(t, err.Error(), "granted-other")
			}
			assertRefused(ValidateStoragePath(path))

			task := storageTask(fixture.source, path)
			assertRefused(ValidateAutoBackupConfig(task))
			assertRefused(ValidateAutoBackupUpdate(task, task))

			require.NoError(t, db.Create(task).Error)
			assertRefused(ExecuteAutoBackup(task))
			require.NoError(t, db.First(task, task.ID).Error)
			assert.Equal(t, model.BackupStatusFailed, task.LastBackupStatus)
			assert.Contains(t, task.LastBackupError, "GrantedAccessPath")
		})
	}

	// Nothing was created, written or deleted there.
	assert.Equal(t, append(old, "nested"), listTestDir(t, fixture.outside))
	assert.Empty(t, listTestDir(t, filepath.Join(fixture.outside, "nested")))
	assert.Empty(t, listTestDir(t, filepath.Join(fixture.root, "granted-other")))
}

// runStorageTask runs a task next to an old backup and checks that directory
// then only has the new backup and the files of others.
func runStorageTask(t *testing.T, db *gorm.DB, task *model.AutoBackup, directory string) {
	t.Helper()
	writeTestFiles(t, directory, "custom_dir_site_100.zip", "unrelated.zip")
	require.NoError(t, ValidateAutoBackupConfig(task))
	require.NoError(t, db.Create(task).Error)
	storagePath := task.StoragePath
	require.NoError(t, ExecuteAutoBackup(task))

	// The task itself keeps the path the administrator chose.
	require.NoError(t, db.First(task, task.ID).Error)
	assert.Equal(t, storagePath, task.StoragePath)
	assert.Equal(t, model.BackupStatusSuccess, task.LastBackupStatus)

	files := listTestDir(t, directory)
	require.Len(t, files, 2)
	assert.NotContains(t, files, "custom_dir_site_100.zip")
	assert.Equal(t, map[string]string{"file": "data"}, readZipFiles(t, filepath.Join(directory, files[0])))
	assert.Equal(t, "unrelated.zip", files[1])

	require.NoError(t, os.RemoveAll(directory))
	require.NoError(t, db.Unscoped().Delete(task).Error)
}

func TestStorageDirectoryInsideGrantedPathsIsUsed(t *testing.T) {
	separator := string(filepath.Separator)

	t.Run("links that stay inside", func(t *testing.T) {
		for _, path := range []string{"backups", "backups" + separator, "inside", "inside" + separator, "out" + separator + ".." + separator + "backups"} {
			db := useAutoBackupDatabase(t)
			fixture := newStorageFixture(t)
			grantBackupAccess(t, fixture.granted)
			task := storageTask(fixture.source, fixture.granted+separator+path)
			runStorageTask(t, db, task, filepath.Join(fixture.granted, "backups"))
		}
	})

	t.Run("target is granted as well", func(t *testing.T) {
		db := useAutoBackupDatabase(t)
		fixture := newStorageFixture(t)
		grantBackupAccess(t, fixture.granted, filepath.Join(fixture.outside, "nested"))
		task := storageTask(fixture.source, filepath.Join(fixture.granted, "out-twice", "nested"))
		runStorageTask(t, db, task, filepath.Join(fixture.outside, "nested"))
		assertErrorCode(t, ValidateStoragePath(filepath.Join(fixture.granted, "out")), ErrPathNotInGrantedAccess)
	})

	t.Run("granted path is a link", func(t *testing.T) {
		for _, suffix := range []string{"", separator} {
			db := useAutoBackupDatabase(t)
			fixture := newStorageFixture(t)
			link := filepath.Join(fixture.root, "granted-link")
			grantBackupAccess(t, link+suffix)
			task := storageTask(filepath.Join(link, "source"), filepath.Join(link, "backups")+suffix)
			runStorageTask(t, db, task, filepath.Join(fixture.granted, "backups"))
			assertErrorCode(t, ValidateStoragePath(filepath.Join(link, "out")), ErrPathNotInGrantedAccess)
		}
	})

	t.Run("the link itself is granted", func(t *testing.T) {
		db := useAutoBackupDatabase(t)
		fixture := newStorageFixture(t)
		grantBackupAccess(t, fixture.granted, filepath.Join(fixture.granted, "other"))
		task := storageTask(fixture.source, filepath.Join(fixture.granted, "other"))
		runStorageTask(t, db, task, filepath.Join(fixture.root, "granted-other"))
	})

	t.Run("relative path", func(t *testing.T) {
		db := useAutoBackupDatabase(t)
		fixture := newStorageFixture(t)
		t.Chdir(fixture.root)
		grantBackupAccess(t, "granted")
		task := storageTask(filepath.Join("granted", "source"), filepath.Join("granted", "backups"))
		runStorageTask(t, db, task, filepath.Join(fixture.granted, "backups"))
		assertErrorCode(t, ValidateStoragePath(filepath.Join("granted", "out")), ErrPathNotInGrantedAccess)
	})

	t.Run("root is granted", func(t *testing.T) {
		fixture := newStorageFixture(t)
		grantBackupAccess(t, separator)
		assert.NoError(t, ValidateStoragePath(filepath.Join(fixture.granted, "out", "nested")))
	})
}

func TestMissingStorageDirectoryIsCreated(t *testing.T) {
	fixture := newStorageFixture(t)
	create := func(path, location string) {
		t.Helper()
		require.NoDirExists(t, location)
		require.NoError(t, ValidateStoragePath(path))
		assert.DirExists(t, location)
	}

	grantBackupAccess(t, fixture.granted)
	create(filepath.Join(fixture.granted, "new", "daily"), filepath.Join(fixture.granted, "new", "daily"))
	create(filepath.Join(fixture.granted, "inside", "daily"), filepath.Join(fixture.granted, "backups", "daily"))

	// The granted path does not have to exist either.
	missing := filepath.Join(fixture.root, "missing")
	grantBackupAccess(t, missing)
	create(filepath.Join(missing, "daily"), filepath.Join(missing, "daily"))
	missing = filepath.Join(fixture.root, "granted-link", "volume")
	grantBackupAccess(t, missing)
	create(missing, filepath.Join(fixture.granted, "volume"))

	// A link may be there before the directory it leads to.
	grantBackupAccess(t, fixture.granted)
	later := filepath.Join(fixture.granted, "later")
	separator := string(filepath.Separator)
	if err := os.Symlink("created"+separator+".."+separator+"target", later); err != nil {
		t.Skipf("symbolic links unavailable: %v", err)
	}
	create(filepath.Join(later, "daily"), filepath.Join(fixture.granted, "target", "daily"))
	assert.NoDirExists(t, filepath.Join(fixture.granted, "created"))
	away := filepath.Join(fixture.granted, "away")
	require.NoError(t, os.Symlink(filepath.Join(fixture.outside, "target"), away))
	assertErrorCode(t, ValidateStoragePath(away), ErrPathNotInGrantedAccess)
	assert.NoDirExists(t, filepath.Join(fixture.outside, "target"))
}

func TestStoragePathThatIsAFileIsRefused(t *testing.T) {
	fixture := newStorageFixture(t)
	grantBackupAccess(t, fixture.granted)
	link := filepath.Join(fixture.granted, "file-link")
	if err := os.Symlink(filepath.Join(fixture.source, "file"), link); err != nil {
		t.Skipf("symbolic links unavailable: %v", err)
	}
	err := ValidateStoragePath(link)
	assertErrorCode(t, err, ErrCreateStorageDir)
	assert.Contains(t, err.Error(), link)
	assert.NotContains(t, err.Error(), fixture.source)
}

func TestValidateAutoBackupUpdateChecksPartialStorageChanges(t *testing.T) {
	fixture := newStorageFixture(t)
	grantBackupAccess(t, fixture.granted)
	allowed := filepath.Join(fixture.granted, "backups")
	refused := filepath.Join(fixture.granted, "out")
	local := func(path string) *model.AutoBackup {
		return &model.AutoBackup{Name: "site", StorageType: model.StorageTypeLocal, StoragePath: path}
	}
	s3 := &model.AutoBackup{Name: "site", StorageType: model.StorageTypeS3, StoragePath: refused}

	path := func(path string) *model.AutoBackup { return &model.AutoBackup{Name: "site", StoragePath: path} }
	onlyLocal := &model.AutoBackup{Name: "site", StorageType: model.StorageTypeLocal}
	schedule := &model.AutoBackup{Name: "site", CronExpression: "0 0 * * *"}

	assert.NoError(t, ValidateAutoBackupUpdate(path(allowed), local(refused)))
	assertErrorCode(t, ValidateAutoBackupUpdate(path(refused), local(allowed)), ErrPathNotInGrantedAccess)
	assertErrorCode(t, ValidateAutoBackupUpdate(onlyLocal, s3), ErrPathNotInGrantedAccess)
	// The storage path of other storage is not a local directory.
	assert.NoError(t, ValidateAutoBackupUpdate(path(refused), s3))
	assert.NoError(t, ValidateAutoBackupUpdate(schedule, local(refused)))
}

// TestRetentionRecognizesSharedStorageThroughALink keeps the backups of a task
// that reaches the same directory by another path.
func TestRetentionRecognizesSharedStorageThroughALink(t *testing.T) {
	db := useAutoBackupDatabase(t)
	fixture := newStorageFixture(t)
	grantBackupAccess(t, fixture.granted)
	directory := filepath.Join(fixture.granted, "backups")
	linked := storageTask(fixture.source, filepath.Join(fixture.granted, "inside"))
	direct := storageTask(fixture.source, directory)
	require.NoError(t, db.Create(linked).Error)
	require.NoError(t, db.Create(direct).Error)

	for _, task := range []*model.AutoBackup{linked, direct} {
		writeTestFiles(t, directory, "custom_dir_site_100.zip")
		require.NoError(t, ExecuteAutoBackup(task))
		assert.Contains(t, listTestDir(t, directory), "custom_dir_site_100.zip")
	}
}

func TestStorageMessagesKeepTheConfiguredPath(t *testing.T) {
	db := useAutoBackupDatabase(t)
	fixture := newStorageFixture(t)
	grantBackupAccess(t, fixture.granted, fixture.outside)
	link := filepath.Join(fixture.granted, "out")
	task := storageTask(fixture.source, link)
	require.NoError(t, db.Create(task).Error)

	require.NoError(t, ExecuteAutoBackup(task))
	var notifications []model.Notification
	require.NoError(t, db.Find(&notifications).Error)
	require.Len(t, notifications, 1)
	details, ok := notifications[0].Details.(map[string]any)
	require.True(t, ok)
	path, ok := details["file_path"].(string)
	require.True(t, ok)
	assert.Equal(t, link, filepath.Dir(path))
	assert.FileExists(t, path)

	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("directory permissions are not enforced")
	}
	require.NoError(t, os.Remove(path))
	require.NoError(t, os.Chmod(fixture.outside, 0o555))
	t.Cleanup(func() { _ = os.Chmod(fixture.outside, 0o755) })
	err := ExecuteAutoBackup(task)
	assertErrorCode(t, err, ErrCreateZipArchive)
	assert.Contains(t, err.Error(), link+string(filepath.Separator))
	assert.NotContains(t, err.Error(), fixture.outside)
	require.NoError(t, db.First(task, task.ID).Error)
	assert.Equal(t, err.Error(), task.LastBackupError)
}

func TestShowConfiguredPathOnlyChangesTheBackupFiles(t *testing.T) {
	root := t.TempDir()
	location := filepath.Join(root, "data")
	configured := filepath.Join(root, "backup")
	run := storageTask("", location)
	show := func(path string) string { return showConfiguredPath("open "+path+": denied", run, configured) }

	assert.Equal(t, "open "+filepath.Join(configured, "custom_dir_site_1.zip")+": denied",
		show(filepath.Join(location, "custom_dir_site_1.zip")))
	source := filepath.Join(location, "www", "file")
	assert.Equal(t, "open "+source+": denied", show(source))

	for _, storagePath := range []string{"", "/", "backups", "/backups/"} {
		text := "upload of /tmp/site_1.zip to https://s3.example.com/backups/site_1.zip failed"
		task := &model.AutoBackup{Name: "site", StorageType: model.StorageTypeS3, StoragePath: storagePath}
		assert.Equal(t, text, showConfiguredPath(text, task, storagePath))
	}
}
