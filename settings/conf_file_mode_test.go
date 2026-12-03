package settings

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uozi-tech/cosy/logger"
	cosysettings "github.com/uozi-tech/cosy/settings"
)

func skipOnWindows(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no owner, group and other permission bits")
	}
}

func requireConfFileMode(t *testing.T, path string, want os.FileMode) {
	t.Helper()
	info, err := os.Stat(path)
	require.NoError(t, err)
	assert.Equal(t, want, info.Mode().Perm(), "mode of %s", path)
}

// requireOnlyAppIni checks that no temp file was left next to app.ini.
func requireOnlyAppIni(t *testing.T, confPath string) {
	t.Helper()
	entries, err := os.ReadDir(filepath.Dir(confPath))
	require.NoError(t, err)
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	assert.Equal(t, []string{filepath.Base(confPath)}, names)
}

func TestSaveWritesAppIniOwnerOnly(t *testing.T) {
	skipOnWindows(t)
	confPath := useTempConf(t)
	// A file written world-readable by an earlier version. The save replaces
	// it with a new file, so its mode must not carry over.
	require.NoError(t, os.Chmod(confPath, 0o644))

	require.NoError(t, Save())

	requireConfFileMode(t, confPath, 0o600)
	requireOnlyAppIni(t, confPath)
}

func TestUpdateWritesAppIniOwnerOnly(t *testing.T) {
	skipOnWindows(t)
	confPath := useTempConf(t)
	require.NoError(t, os.Chmod(confPath, 0o644))

	require.NoError(t, Update(func() { NodeSettings.Name = "node-1" }))

	requireConfFileMode(t, confPath, 0o600)
	requireOnlyAppIni(t, confPath)
}

func TestSaveConfAtomicallyRemovesTempFileWhenRenameFails(t *testing.T) {
	confPath := useTempConf(t)
	// A directory in place of app.ini makes the final rename fail.
	require.NoError(t, os.Remove(confPath))
	require.NoError(t, os.Mkdir(confPath, 0o700))

	require.Error(t, saveConfAtomically(cosysettings.Conf, confPath))

	requireOnlyAppIni(t, confPath)
}

func TestInitRestrictsWorldReadableAppIni(t *testing.T) {
	skipOnWindows(t)
	confPath := useTempConf(t)
	snapshot := snapshotSettings()
	t.Cleanup(func() {
		snapshot.restore()
		logger.Init("debug")
	})
	require.NoError(t, os.Chmod(confPath, 0o644))
	// A temp file an interrupted save of an earlier version left behind.
	require.NoError(t, os.WriteFile(confPath+".tmp", []byte("[app]\n"), 0o644))

	Init(confPath)

	requireConfFileMode(t, confPath, 0o600)
	requireOnlyAppIni(t, confPath)
}

func TestRestrictConfFileAccessKeepsOwnerBits(t *testing.T) {
	skipOnWindows(t)
	confPath := useTempConf(t)

	cases := map[os.FileMode]os.FileMode{
		0o666: 0o600,
		0o640: 0o600,
		0o604: 0o600,
		0o600: 0o600,
		0o444: 0o400,
		0o400: 0o400,
	}
	for from, want := range cases {
		require.NoError(t, os.Chmod(confPath, from))
		restrictConfFileAccess(confPath)
		requireConfFileMode(t, confPath, want)
	}
}

func TestRestrictConfFileAccessIgnoresMissingFile(t *testing.T) {
	confPath := useTempConf(t)
	require.NoError(t, os.Remove(confPath))

	restrictConfFileAccess(confPath)

	_, err := os.Stat(confPath)
	assert.ErrorIs(t, err, os.ErrNotExist)
}
