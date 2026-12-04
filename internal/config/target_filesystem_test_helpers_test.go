package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/settings"
)

// remoteTargetBase is the directory the stand-in SFTP target keeps its
// files under. It must not exist on the machine running the tests, so a
// check that wrongly looks at the local disk finds nothing there.
const remoteTargetBase = "/nginxui-remote-target-test"

var remoteTargetConfDir = filepath.Join(remoteTargetBase, "etc", "nginx")

// useRemoteConfigTarget makes the nginx target filesystem a stand-in for an
// SFTP target holding the configuration in remoteTargetConfDir, and returns
// the local directory that tree lives in.
func useRemoteConfigTarget(t *testing.T) string {
	t.Helper()
	if _, err := os.Lstat(remoteTargetBase); err == nil {
		t.Skip("the local disk holds the remote test path")
	}
	previous := *settings.NginxSettings
	settings.NginxSettings.ConfigDir = remoteTargetConfDir
	settings.NginxSettings.ConfigPath = filepath.Join(remoteTargetConfDir, "nginx.conf")
	t.Cleanup(func() { *settings.NginxSettings = previous })

	root := t.TempDir()
	t.Cleanup(nginx.UseRootedTargetFilesystemForTesting(root))
	for _, dir := range []string{"sites-available", "sites-enabled", "conf.d", "ssl"} {
		mustTargetMkdir(t, filepath.Join(remoteTargetConfDir, dir))
	}
	mustTargetMkdir(t, filepath.Join(remoteTargetBase, "etc", "cron.d"))
	mustTargetWrite(t, filepath.Join(remoteTargetConfDir, "nginx.conf"),
		"events {}\nhttp {\n    include conf.d/*.conf;\n    include sites-enabled/*;\n}\n")
	return root
}

func mustTargetMkdir(t *testing.T, dir string) {
	t.Helper()
	if err := nginx.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
}

func mustTargetWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := nginx.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func mustTargetSymlink(t *testing.T, target, link string) {
	t.Helper()
	if err := nginx.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
}

func mustTargetRead(t *testing.T, path string) string {
	t.Helper()
	content, err := nginx.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}
