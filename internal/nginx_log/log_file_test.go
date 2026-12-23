package nginx_log

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A log can have any name, so the paths the configuration writes logs to count
// as well, under every name that leads to them.
func TestLogFileMatcher(t *testing.T) {
	dir := t.TempDir()
	write := func(name string) string {
		path := filepath.Join(dir, name)
		require.NoError(t, os.WriteFile(path, nil, 0o600))
		return path
	}
	declared, rotated := write("requests.txt"), write("requests.txt.1")
	conf, named := write("nginx.conf"), write("access.log")
	link := filepath.Join(dir, "link.conf")
	require.NoError(t, os.Symlink(declared, link))
	namedLink := filepath.Join(dir, "other.conf")
	require.NoError(t, os.Symlink(named, namedLink))

	assert.False(t, newLogFileMatcher()(declared))
	hardLink := filepath.Join(dir, "hard.conf")
	require.NoError(t, os.Link(declared, hardLink))
	const source = "is-log-file-test.conf"
	AddLogPath(declared, "access", "requests.txt", source)
	t.Cleanup(func() { RemoveLogPathsFromConfig(source) })

	for _, path := range []string{declared, rotated, link, named, namedLink, hardLink} {
		assert.True(t, newLogFileMatcher()(path), path)
	}
	assert.False(t, newLogFileMatcher()(conf))
}
