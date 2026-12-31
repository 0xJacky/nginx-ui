package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/require"
)

// The reader finds the files nginx would read, relative to nginx.conf, and
// says so when it could not read all of them.
func TestIncludeReader(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	previous := *settings.NginxSettings
	t.Cleanup(func() { *settings.NginxSettings = previous })
	settings.NginxSettings.ConfigDir = t.TempDir()
	settings.NginxSettings.ConfigPath = filepath.Join(dir, "nginx.conf")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "a.conf"), []byte("a"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "c.conf"), []byte("c"), 0o644))

	var reader IncludeReader
	both := []IncludedFile{{Path: filepath.Join(dir, "a.conf"), Content: "a"}, {Path: filepath.Join(dir, "c.conf"), Content: "c"}}
	files, err := reader.Read("*.conf")
	require.NoError(t, err)
	require.Equal(t, both, files)

	require.NoError(t, os.Mkdir(filepath.Join(dir, "b.conf"), 0o755))
	files, err = reader.Read("*.conf")
	require.Error(t, err, "a directory cannot be read")
	require.Equal(t, both, files)

	// The validation refuses a file of this size, nginx does not.
	require.NoError(t, os.WriteFile(filepath.Join(dir, "large"), make([]byte, maxConfigIncludeFileBytes+1), 0o644))
	files, err = reader.Read("large")
	require.NoError(t, err)
	require.Len(t, files, 1)

	files, err = reader.Read("missing.conf")
	require.NoError(t, err)
	require.Empty(t, files)

	require.NoError(t, os.Symlink(filepath.Join(dir, "a.conf"), filepath.Join(dir, "link")))
	require.True(t, IsSameFile(filepath.Join(dir, "link"), filepath.Join(dir, "a.conf")))
	require.False(t, IsSameFile(filepath.Join(dir, "link"), filepath.Join(dir, "c.conf")))
}
