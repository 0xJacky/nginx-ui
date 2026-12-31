package config

import (
	"os"
	"path/filepath"
	"runtime"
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
	require.Error(t, err, "nginx does not start without a file named like this")
	require.Empty(t, files)
	for _, pattern := range []string{"missing/*.conf", "*/missing.conf", "missing*"} {
		files, err = reader.Read(pattern)
		require.NoError(t, err, "nginx takes a pattern without a match: %s", pattern)
		require.Empty(t, files)
	}
	if os.Geteuid() != 0 && runtime.GOOS != "windows" {
		hidden := filepath.Join(dir, "hidden")
		require.NoError(t, os.Mkdir(hidden, 0o000))
		t.Cleanup(func() { _ = os.Chmod(hidden, 0o755) })
		_, err = reader.Read("hidden/*")
		require.Error(t, err, "a directory that cannot be listed")
		_, err = reader.Read("hid*/x.conf")
		require.Error(t, err, "a file that cannot be looked at")
	}

	limited := IncludeReader{files: maxIncludeReaderFiles}
	_, err = limited.Read("a.conf")
	require.ErrorIs(t, err, errIncludeReaderLimit)
	limited = IncludeReader{bytes: maxIncludeReaderBytes}
	_, err = limited.Read("a.conf")
	require.Error(t, err)

}

func TestIsSameFile(t *testing.T) {
	dir := t.TempDir()
	path := func(name string) string { return filepath.Join(dir, name) }
	require.NoError(t, os.WriteFile(path("a"), nil, 0o644))
	require.NoError(t, os.WriteFile(path("b"), nil, 0o644))
	if err := os.Symlink(path("a"), path("link")); err != nil {
		if runtime.GOOS == "windows" {
			t.Skip("creating a symbolic link needs a privilege here:", err)
		}
		t.Fatal(err)
	}
	require.NoError(t, os.Link(path("a"), path("hard")))
	for name, want := range map[string]bool{"a": true, "link": true, "hard": true, "b": false} {
		same, err := IsSameFile(path(name), path("a"))
		require.NoError(t, err)
		require.Equal(t, want, same, name)
	}
	if !targetFoldsCase() {
		require.NoError(t, os.WriteFile(path("A"), nil, 0o644))
		same, err := IsSameFile(path("A"), path("a"))
		require.NoError(t, err)
		require.False(t, same, "another file where case matters")
	}
	_, err := IsSameFile(path("a"), path("missing"))
	require.Error(t, err)
}

func TestSeesNginxConfig(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("never on Windows")
	}
	previous := *settings.NginxSettings
	t.Cleanup(func() { *settings.NginxSettings = previous })
	*settings.NginxSettings = settings.Nginx{ConfigDir: "/etc/nginx"}
	require.True(t, SeesNginxConfig("/etc/nginx/nginx.conf"))
	require.False(t, SeesNginxConfig("/usr/local/nginx/conf/nginx.conf"), "relative includes start elsewhere")
	require.False(t, SeesNginxConfig("nginx.conf"))
	settings.NginxSettings.ContainerName = "nginx"
	require.False(t, SeesNginxConfig("/etc/nginx/nginx.conf"), "nginx has a file system of its own")
}
