package utils

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/cache"
	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/settings"
)

// remoteLogTargetBase is the directory the stand-in SFTP target keeps its
// files under. It must not exist on the machine running the tests.
const remoteLogTargetBase = "/nginxui-remote-log-target-test"

// TestIsValidLogPathRejectsRemoteDirectorySymlinkOutsideWhitelist shows that
// a log path is not accepted when a directory symlink of the SFTP target,
// inside a whitelisted log directory, leads outside every whitelisted
// directory. The whitelist must be checked against the symlinks of the
// target, not of the local disk, where the remote directories do not exist.
func TestIsValidLogPathRejectsRemoteDirectorySymlinkOutsideWhitelist(t *testing.T) {
	if _, err := os.Lstat(remoteLogTargetBase); err == nil {
		t.Skip("the local disk holds the remote test path")
	}
	cache.InitInMemoryCache()
	t.Cleanup(cache.Shutdown)

	logDir := filepath.Join(remoteLogTargetBase, "var", "log", "nginx")
	outsideDir := filepath.Join(remoteLogTargetBase, "etc")
	previous := *settings.NginxSettings
	settings.NginxSettings.LogDirWhiteList = []string{logDir}
	settings.NginxSettings.AccessLogPath = filepath.Join(logDir, "access.log")
	settings.NginxSettings.ErrorLogPath = filepath.Join(logDir, "error.log")
	t.Cleanup(func() { *settings.NginxSettings = previous })

	t.Cleanup(nginx.UseRootedTargetFilesystemForTesting(t.TempDir()))
	for _, dir := range []string{logDir, outsideDir} {
		if err := nginx.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := nginx.WriteFile(filepath.Join(outsideDir, "shadow"), []byte("root:hash"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := nginx.Symlink(outsideDir, filepath.Join(logDir, "archive")); err != nil {
		t.Fatal(err)
	}

	path := filepath.Join(logDir, "archive", "shadow")
	if IsValidLogPath(path) {
		t.Fatalf("log path %q that leaves the whitelist through a target symlink was accepted", path)
	}
}

// remoteLogModesTargetBase is where the stand-in SFTP target of the mode test
// keeps its files. It must not exist on the machine running the tests.
const remoteLogModesTargetBase = "/nginxui-remote-log-modes-test"

// TestIsValidLogPathMatchesAcrossTargetModes guards that every target mode
// judges log paths the same way: a directory link that stays inside a
// whitelisted log directory, such as a "current" link to a dated directory,
// is followed and accepted, and one that leaves every whitelisted directory
// is refused.
func TestIsValidLogPathMatchesAcrossTargetModes(t *testing.T) {
	cache.InitInMemoryCache()
	t.Cleanup(cache.Shutdown)

	for _, mode := range []struct {
		name          string
		containerName string
		hostMode      string
		accessMode    string
		sftp          bool
	}{
		{name: "local"},
		{name: "container", containerName: "nginx-ui-test-container"},
		{name: "mounted", hostMode: settings.HostModeSSH, accessMode: settings.HostAccessModeMounted},
		{name: "sftp", hostMode: settings.HostModeSSH, accessMode: settings.HostAccessModeSFTP, sftp: true},
	} {
		t.Run(mode.name, func(t *testing.T) {
			previous := *settings.NginxSettings
			t.Cleanup(func() {
				*settings.NginxSettings = previous
				nginx.ResetSSHClient()
			})
			settings.NginxSettings.ContainerName = mode.containerName
			settings.NginxSettings.HostMode = mode.hostMode
			settings.NginxSettings.HostAccessMode = mode.accessMode
			// Keep the SSH client the SSH modes build off the real known_hosts file.
			settings.NginxSettings.HostKnownHostsPath = filepath.Join(t.TempDir(), "known_hosts")

			base := t.TempDir()
			if mode.sftp {
				if _, err := os.Lstat(remoteLogModesTargetBase); err == nil {
					t.Skip("the local disk holds the remote test path")
				}
				t.Cleanup(nginx.UseRootedTargetFilesystemForTesting(base))
				base = remoteLogModesTargetBase
			}

			logDir := filepath.Join(base, "var", "log", "nginx")
			datedDir := filepath.Join(logDir, "2026")
			outsideDir := filepath.Join(base, "etc")
			settings.NginxSettings.LogDirWhiteList = []string{logDir}
			settings.NginxSettings.AccessLogPath = filepath.Join(logDir, "access.log")
			settings.NginxSettings.ErrorLogPath = filepath.Join(logDir, "error.log")

			for _, dir := range []string{datedDir, outsideDir} {
				if err := nginx.MkdirAll(dir, 0o755); err != nil {
					t.Fatal(err)
				}
			}
			for _, file := range []string{filepath.Join(datedDir, "access.log"), filepath.Join(outsideDir, "shadow")} {
				if err := nginx.WriteFile(file, []byte("data\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if err := nginx.Symlink(datedDir, filepath.Join(logDir, "current")); err != nil {
				t.Fatal(err)
			}
			if err := nginx.Symlink(outsideDir, filepath.Join(logDir, "archive")); err != nil {
				t.Fatal(err)
			}

			if path := filepath.Join(logDir, "current", "access.log"); !IsValidLogPath(path) {
				t.Errorf("log path %q behind a link inside the whitelist was refused", path)
			}
			if path := filepath.Join(logDir, "archive", "shadow"); IsValidLogPath(path) {
				t.Errorf("log path %q behind a link out of the whitelist was accepted", path)
			}
		})
	}
}

// TestIsValidLogPathDoesNotCacheUnansweredRefusal guards that a log path
// refused only because the remote target did not answer is accepted again
// once the target answers, instead of staying refused for the cache TTL.
func TestIsValidLogPathDoesNotCacheUnansweredRefusal(t *testing.T) {
	if _, err := os.Lstat(remoteLogModesTargetBase); err == nil {
		t.Skip("the local disk holds the remote test path")
	}
	cache.InitInMemoryCache()
	t.Cleanup(cache.Shutdown)

	logDir := filepath.Join(remoteLogModesTargetBase, "var", "log", "nginx")
	previous := *settings.NginxSettings
	settings.NginxSettings.LogDirWhiteList = []string{logDir}
	settings.NginxSettings.AccessLogPath = filepath.Join(logDir, "access.log")
	settings.NginxSettings.ErrorLogPath = filepath.Join(logDir, "error.log")
	t.Cleanup(func() { *settings.NginxSettings = previous })

	t.Cleanup(nginx.UseRootedTargetFilesystemForTesting(t.TempDir()))
	if err := nginx.MkdirAll(logDir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(logDir, "access.log")
	if err := nginx.WriteFile(path, []byte("data\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	restore := nginx.FailTargetFilesystemForTesting(func(op, _ string) error {
		if op == "Lstat" || op == "EvalSymlinks" {
			return errors.New("connection lost")
		}
		return nil
	})
	if IsValidLogPath(path) {
		restore()
		t.Fatal("a log path was accepted although the target did not answer")
	}
	restore()

	if !IsValidLogPath(path) {
		t.Fatal("a log path stays refused after the target answers again")
	}
}

// TestIsValidLogPathVerdictFollowsTargetChanges guards that a cached verdict
// is not reused after nginx-ui changes the target filesystem: once a
// directory link out of the whitelist is replaced by a real directory, a log
// path below it is accepted at once rather than after the cache TTL.
func TestIsValidLogPathVerdictFollowsTargetChanges(t *testing.T) {
	if _, err := os.Lstat(remoteLogModesTargetBase); err == nil {
		t.Skip("the local disk holds the remote test path")
	}
	cache.InitInMemoryCache()
	t.Cleanup(cache.Shutdown)

	logDir := filepath.Join(remoteLogModesTargetBase, "var", "log", "nginx")
	outsideDir := filepath.Join(remoteLogModesTargetBase, "etc")
	previous := *settings.NginxSettings
	settings.NginxSettings.LogDirWhiteList = []string{logDir}
	settings.NginxSettings.AccessLogPath = filepath.Join(logDir, "access.log")
	settings.NginxSettings.ErrorLogPath = filepath.Join(logDir, "error.log")
	t.Cleanup(func() { *settings.NginxSettings = previous })

	t.Cleanup(nginx.UseRootedTargetFilesystemForTesting(t.TempDir()))
	for _, dir := range []string{logDir, outsideDir} {
		if err := nginx.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(logDir, "vhost")
	if err := nginx.Symlink(outsideDir, link); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(link, "access.log")
	if IsValidLogPath(path) {
		t.Fatal("a log path behind a link out of the whitelist was accepted")
	}

	if err := nginx.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := nginx.MkdirAll(link, 0o755); err != nil {
		t.Fatal(err)
	}
	if !IsValidLogPath(path) {
		t.Fatal("a cached refusal outlived the change of the target filesystem")
	}
}
