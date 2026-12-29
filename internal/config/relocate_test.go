package config

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/testdb"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// setupRelocateTest returns a configuration directory and the file that gets a
// line for every reload. The configuration test passes while testCmd succeeds
// in that directory.
func setupRelocateTest(t *testing.T, testCmd string) (dir, reloads string) {
	t.Helper()

	db, err := gorm.Open(sqlite.Open(testdb.DSN(t)), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.Config{}, &model.ConfigBackup{}, &model.LLMSession{}, &model.Node{}))
	model.Use(db)
	query.Use(db)
	query.SetDefault(db)

	dir = t.TempDir()
	reloads = filepath.Join(t.TempDir(), "reloads")
	original := *settings.NginxSettings
	t.Cleanup(func() { *settings.NginxSettings = original })
	settings.NginxSettings.ConfigDir = dir
	settings.NginxSettings.TestConfigCmd = "cd '" + dir + "' && " + testCmd
	settings.NginxSettings.ReloadCmd = "echo reload >> '" + reloads + "'"
	settings.NginxSettings.RestartCmd = settings.NginxSettings.ReloadCmd
	return dir, reloads
}

func writeRelocateFile(t *testing.T, path string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte("# test\n"), 0o644))
	require.NoError(t, model.UseDB().Create(&model.Config{Name: filepath.Base(path), Filepath: path}).Error)
	require.NoError(t, model.UseDB().Create(&model.ConfigBackup{Name: filepath.Base(path), FilePath: path}).Error)
}

func recordedPaths(t *testing.T) (configs, backups []string) {
	t.Helper()
	require.NoError(t, model.UseDB().Model(&model.Config{}).Order("filepath").Pluck("filepath", &configs).Error)
	require.NoError(t, model.UseDB().Model(&model.ConfigBackup{}).Order("filepath").Pluck("filepath", &backups).Error)
	return configs, backups
}

func TestDeleteDirectoryKeepsRecordsOfSiblings(t *testing.T) {
	dir, reloads := setupRelocateTest(t, "true")
	writeRelocateFile(t, filepath.Join(dir, "my_app", "a.conf"))
	// "_" matches any character in a LIKE pattern.
	siblings := []string{
		filepath.Join(dir, "my-app", "b.conf"),
		filepath.Join(dir, "my_app.conf"),
		filepath.Join(dir, "my_app2", "c.conf"),
	}
	for _, path := range siblings {
		writeRelocateFile(t, path)
	}

	require.NoError(t, Delete(filepath.Join(dir, "my_app"), true))

	configs, backups := recordedPaths(t)
	require.Equal(t, siblings, configs)
	require.Equal(t, siblings, backups)
	require.FileExists(t, reloads)

	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, entries, 3, "nothing may be left of the deleted directory")
}

func TestDeletePutsBackFileNginxNeeds(t *testing.T) {
	dir, reloads := setupRelocateTest(t, "test -e needed.conf")
	path := filepath.Join(dir, "needed.conf")
	writeRelocateFile(t, path)

	require.Error(t, Delete(path, false))

	require.FileExists(t, path)
	require.NoFileExists(t, reloads)
	configs, _ := recordedPaths(t)
	require.Equal(t, []string{path}, configs)
}

func TestDeleteWorksWhileConfigurationIsAlreadyBroken(t *testing.T) {
	dir, reloads := setupRelocateTest(t, "false")
	path := filepath.Join(dir, "broken.conf")
	writeRelocateFile(t, path)

	require.NoError(t, Delete(path, false))

	require.NoFileExists(t, path)
	require.NoFileExists(t, reloads)
}

func TestRenameReloadsNginxAndMovesRecords(t *testing.T) {
	dir, reloads := setupRelocateTest(t, "true")
	from, to := filepath.Join(dir, "a.conf"), filepath.Join(dir, "b.conf")
	writeRelocateFile(t, from)

	require.NoError(t, Rename(context.Background(), from, to, nil))

	require.NoFileExists(t, from)
	require.FileExists(t, to)
	require.FileExists(t, reloads)
	configs, backups := recordedPaths(t)
	require.Equal(t, []string{to}, configs)
	require.Equal(t, []string{to}, backups)
}

func TestRenameIsUndoneWhenNginxRejectsIt(t *testing.T) {
	dir, _ := setupRelocateTest(t, "test -e included.conf")
	from, to := filepath.Join(dir, "included.conf"), filepath.Join(dir, "other.conf")
	writeRelocateFile(t, from)

	require.Error(t, Rename(context.Background(), from, to, nil))

	require.FileExists(t, from)
	require.NoFileExists(t, to)
	configs, _ := recordedPaths(t)
	require.Equal(t, []string{from}, configs)
}

func TestRenameDirectoryMovesRecordsOfItsFilesOnly(t *testing.T) {
	dir, _ := setupRelocateTest(t, "true")
	writeRelocateFile(t, filepath.Join(dir, "app", "a.conf"))
	writeRelocateFile(t, filepath.Join(dir, "app.conf"))

	require.NoError(t, Rename(context.Background(), filepath.Join(dir, "app"), filepath.Join(dir, "web"), nil))

	want := []string{filepath.Join(dir, "app.conf"), filepath.Join(dir, "web", "a.conf")}
	configs, backups := recordedPaths(t)
	require.Equal(t, want, configs)
	require.Equal(t, want, backups)
}
