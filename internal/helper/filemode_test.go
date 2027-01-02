package helper

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRestrictFileAccessRemovesGroupAndOtherBits(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no POSIX permission bits")
	}

	dir := t.TempDir()
	file := filepath.Join(dir, "database.db")
	require.NoError(t, os.WriteFile(file, []byte("data"), 0o644))

	cases := map[os.FileMode]os.FileMode{
		0o666: 0o600,
		0o644: 0o600,
		0o640: 0o600,
		0o604: 0o600,
		0o600: 0o600,
		0o444: 0o400,
		0o400: 0o400,
	}
	for from, want := range cases {
		require.NoError(t, os.Chmod(file, from))
		RestrictFileAccess(file)
		info, err := os.Stat(file)
		require.NoError(t, err)
		assert.Equal(t, want, info.Mode().Perm(), "from %o", from)
	}
}

func TestRestrictFileAccessFollowsSymlinkAndIgnoresMissing(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no POSIX permission bits")
	}

	dir := t.TempDir()
	target := filepath.Join(dir, "real.db")
	link := filepath.Join(dir, "link.db")
	require.NoError(t, os.WriteFile(target, []byte("data"), 0o644))
	require.NoError(t, os.Symlink(target, link))

	RestrictFileAccess(link)

	info, err := os.Stat(target)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())

	// Missing path and empty path are ignored without error.
	RestrictFileAccess(filepath.Join(dir, "missing.db"))
	RestrictFileAccess("")
}

func TestEnsurePrivateSQLiteFileCreatesAndRestrictsSidecars(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no POSIX permission bits")
	}

	dir := t.TempDir()
	dbPath := filepath.Join(dir, "database.db")

	// New database file is pre-created with mode 0600.
	EnsurePrivateSQLiteFile(dbPath)
	info, err := os.Stat(dbPath)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())

	// Existing world-readable database and side files are tightened.
	require.NoError(t, os.Chmod(dbPath, 0o644))
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		sidecar := dbPath + suffix
		require.NoError(t, os.WriteFile(sidecar, []byte("sidecar"), 0o644))
	}

	RestrictSQLiteDatabaseAccess(dbPath)

	for _, path := range []string{dbPath, dbPath + "-wal", dbPath + "-shm", dbPath + "-journal"} {
		info, err := os.Stat(path)
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o600), info.Mode().Perm(), "mode of %s", path)
	}
}

func TestEnsurePrivateSQLiteFileSkipsNonLocalURIs(t *testing.T) {
	EnsurePrivateSQLiteFile("")
	EnsurePrivateSQLiteFile(":memory:")
	EnsurePrivateSQLiteFile("file::memory:?cache=shared")
}
