package config

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/require"
)

// GetConfigList lists a symlink to a file whether its target is absolute or
// relative to the symlink's directory (the Debian sites-enabled layout), and
// still hides symlinks to directories and dangling ones.
func TestGetConfigListFollowsRelativeSymlinks(t *testing.T) {
	root := t.TempDir()
	originalConfigDir := settings.NginxSettings.ConfigDir
	settings.NginxSettings.ConfigDir = root
	t.Cleanup(func() { settings.NginxSettings.ConfigDir = originalConfigDir })

	available := filepath.Join(root, "sites-available")
	enabled := filepath.Join(root, "sites-enabled")
	require.NoError(t, os.MkdirAll(filepath.Join(available, "dir"), 0o755))
	require.NoError(t, os.MkdirAll(enabled, 0o755))
	for _, name := range []string{"rel.conf", "abs.conf"} {
		require.NoError(t, os.WriteFile(filepath.Join(available, name), []byte("server {}\n"), 0o644))
	}
	require.NoError(t, os.Symlink("../sites-available/rel.conf", filepath.Join(enabled, "rel.conf")))
	require.NoError(t, os.Symlink(filepath.Join(available, "abs.conf"), filepath.Join(enabled, "abs.conf")))
	require.NoError(t, os.Symlink("../sites-available/dir", filepath.Join(enabled, "dir-link")))
	require.NoError(t, os.Symlink("../sites-available/missing.conf", filepath.Join(enabled, "dangling.conf")))

	configs, err := GetConfigList("sites-enabled", nil)
	require.NoError(t, err)
	names := make([]string, 0, len(configs))
	for _, c := range configs {
		names = append(names, c.Name)
	}
	slices.Sort(names)
	require.Equal(t, []string{"abs.conf", "rel.conf"}, names)
}

// GetConfigList follows links the way the file system does. When the listed
// directory is itself a symlink, ".." in a relative target starts from the real
// directory, not from the path the list was requested with.
func TestGetConfigListFollowsRelativeSymlinksInSymlinkedDirectory(t *testing.T) {
	root := t.TempDir()
	originalConfigDir := settings.NginxSettings.ConfigDir
	settings.NginxSettings.ConfigDir = root
	t.Cleanup(func() { settings.NginxSettings.ConfigDir = originalConfigDir })

	live := filepath.Join(root, "vhosts", "live")
	available := filepath.Join(live, "available")
	enabled := filepath.Join(live, "enabled")
	require.NoError(t, os.MkdirAll(filepath.Join(available, "dir"), 0o755))
	require.NoError(t, os.MkdirAll(enabled, 0o755))
	for _, name := range []string{"rel.conf", "abs.conf"} {
		require.NoError(t, os.WriteFile(filepath.Join(available, name), []byte("server {}\n"), 0o644))
	}
	require.NoError(t, os.Symlink("vhosts/live/enabled", filepath.Join(root, "sites-enabled")))
	require.NoError(t, os.Symlink("../available/rel.conf", filepath.Join(enabled, "rel.conf")))
	require.NoError(t, os.Symlink(filepath.Join(available, "abs.conf"), filepath.Join(enabled, "abs.conf")))
	require.NoError(t, os.Symlink("../available/dir", filepath.Join(enabled, "dir-link")))
	require.NoError(t, os.Symlink("../available/missing.conf", filepath.Join(enabled, "dangling.conf")))

	configs, err := GetConfigList("sites-enabled", nil)
	require.NoError(t, err)
	names := make([]string, 0, len(configs))
	for _, c := range configs {
		names = append(names, c.Name)
	}
	slices.Sort(names)
	require.Equal(t, []string{"abs.conf", "rel.conf"}, names)
}
