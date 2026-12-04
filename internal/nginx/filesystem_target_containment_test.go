package nginx_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/nginx"
)

// remoteConfDir is where the configuration lives on the stand-in SFTP target.
// It must not exist on the machine running the tests, so a check that
// wrongly looks at the local disk finds nothing there.
const remoteConfDir = "/nginxui-remote-target-test/etc/nginx"

func useRemoteTarget(t *testing.T) string {
	t.Helper()
	if _, err := os.Lstat("/nginxui-remote-target-test"); err == nil {
		t.Skip("the local disk holds the remote test path")
	}
	root := t.TempDir()
	t.Cleanup(nginx.UseRootedTargetFilesystemForTesting(root))
	for _, dir := range []string{"sites-available", "sites-enabled", "conf.d"} {
		if err := nginx.MkdirAll(filepath.Join(remoteConfDir, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := nginx.MkdirAll("/nginxui-remote-target-test/etc/cron.d", 0o755); err != nil {
		t.Fatal(err)
	}
	return root
}

// A symlink that exists only on the target is judged by where it points
// there: out of the directory it is refused, within it it is allowed.
func TestIsUnderDirectoryFollowsTargetSymlinks(t *testing.T) {
	useRemoteTarget(t)
	outside := "/nginxui-remote-target-test/etc/cron.d/marker"
	if err := nginx.WriteFile(outside, []byte("ORIGINAL\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	site := filepath.Join(remoteConfDir, "sites-available", "site")
	if err := nginx.WriteFile(site, []byte("server {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	links := map[string]string{
		"sites-enabled/escape":   outside,
		"sites-enabled/absolute": site,
		"sites-enabled/relative": "../sites-available/site",
		"conf.d/outside-dir":     "/nginxui-remote-target-test/etc/cron.d",
	}
	for name, target := range links {
		if err := nginx.Symlink(target, filepath.Join(remoteConfDir, name)); err != nil {
			t.Fatal(err)
		}
	}

	for path, want := range map[string]bool{
		"sites-enabled/escape":         false,
		"conf.d/outside-dir/new.conf":  false,
		"conf.d/outside-dir":           false,
		"sites-enabled/absolute":       true,
		"sites-enabled/relative":       true,
		"sites-available/new-site":     true,
		"conf.d/new-dir/new-file.conf": true,
		"../outside.conf":              false,
	} {
		if got := nginx.IsUnderDirectory(filepath.Join(remoteConfDir, path), remoteConfDir); got != want {
			t.Errorf("IsUnderDirectory(%s) = %v, want %v", path, got, want)
		}
	}
}

// Only operations the target did not answer are counted as failures.
func TestTargetFailuresCountUnansweredOperations(t *testing.T) {
	useRemoteTarget(t)

	before := nginx.TargetFailures()
	if _, err := nginx.Stat(filepath.Join(remoteConfDir, "missing.conf")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected a missing file, got %v", err)
	}
	if nginx.TargetFailures() != before {
		t.Fatal("a missing file was counted as a failure to reach the target")
	}

	t.Cleanup(nginx.FailTargetFilesystemForTesting(func(op, path string) error {
		return errors.New("connection lost")
	}))
	if _, err := nginx.Stat(filepath.Join(remoteConfDir, "nginx.conf")); err == nil {
		t.Fatal("expected the stat to fail")
	}
	if nginx.TargetFailures() == before {
		t.Fatal("a lost connection was not counted")
	}
	if nginx.IsUnderDirectory(filepath.Join(remoteConfDir, "nginx.conf"), remoteConfDir) {
		t.Fatal("a path that cannot be resolved on the target was accepted")
	}
}

// Every change nginx-ui makes on the target moves the generation.
func TestTargetGenerationMovesOnChanges(t *testing.T) {
	useRemoteTarget(t)
	path := filepath.Join(remoteConfDir, "conf.d", "app.conf")
	for _, step := range []struct {
		name   string
		change func() error
	}{
		{"write", func() error { return nginx.WriteFile(path, []byte("x"), 0o644) }},
		{"rename", func() error { return nginx.Rename(path, path+".new") }},
		{"remove", func() error { return nginx.Remove(path + ".new") }},
		{"mkdir", func() error { return nginx.Mkdir(filepath.Join(remoteConfDir, "extra"), 0o755) }},
		{"link", func() error { return nginx.Symlink("../extra", filepath.Join(remoteConfDir, "conf.d", "l")) }},
	} {
		before := nginx.TargetGeneration()
		if err := step.change(); err != nil {
			t.Fatalf("%s: %v", step.name, err)
		}
		if nginx.TargetGeneration() == before {
			t.Fatalf("%s did not move the generation", step.name)
		}
	}
	before := nginx.TargetGeneration()
	if _, err := nginx.ReadFile(filepath.Join(remoteConfDir, "conf.d", "missing")); err == nil {
		t.Fatal("expected the read to fail")
	}
	if nginx.TargetGeneration() != before {
		t.Fatal("a read moved the generation")
	}
}
