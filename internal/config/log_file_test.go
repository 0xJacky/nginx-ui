package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Read-only callers get neither the content of a log nor search results that
// tell what it holds.
func TestReadOnlyConfigReadsWithholdLogs(t *testing.T) {
	previous := *settings.NginxSettings
	t.Cleanup(func() { *settings.NginxSettings = previous })
	root := t.TempDir()
	settings.NginxSettings.ConfigDir = root
	settings.NginxSettings.ConfigPath = filepath.Join(root, "nginx.conf")
	require.NoError(t, os.WriteFile(settings.NginxSettings.ConfigPath, []byte("events {}\n"), 0o600))
	dir := filepath.Join(root, "log")
	require.NoError(t, os.Mkdir(dir, 0o700))
	for _, name := range []string{"access.log.1", "site.conf"} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte("entry\n"), 0o600))
	}

	listed, err := os.ReadDir(dir)
	require.NoError(t, err)
	readable := readableListedFiles("log", listed, true)
	assert.Contains(t, readable, filepath.Join(dir, "site.conf"))
	assert.NotContains(t, readable, filepath.Join(dir, "access.log.1"))

	guard := SecretFileGuard(true)
	assert.NoError(t, guard.Check(filepath.Join(dir, "site.conf"), []byte("entry\n")))
	assert.ErrorIs(t, guard.Check(filepath.Join(dir, "access.log.1"), []byte("entry\n")), ErrSecretFileHiddenFromReadOnly)
}
