package nginx

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/0xJacky/Nginx-UI/settings"
)

func TestTargetFilesystemMatchesNginx(t *testing.T) {
	original := *settings.NginxSettings
	t.Cleanup(func() { *settings.NginxSettings = original })

	for _, tc := range []struct {
		name                                string
		containerName, hostMode, accessMode string
		want                                bool
	}{
		{"local", "", "", "", true},
		{"external container", "nginx", "", "", false},
		{"ssh over sftp", "", settings.HostModeSSH, settings.HostAccessModeSFTP, true},
		{"ssh mounted", "", settings.HostModeSSH, settings.HostAccessModeMounted, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			settings.NginxSettings.ContainerName = tc.containerName
			settings.NginxSettings.HostMode = tc.hostMode
			settings.NginxSettings.HostAccessMode = tc.accessMode
			if got := TargetFilesystemMatchesNginx(); got != tc.want {
				t.Fatalf("TargetFilesystemMatchesNginx() = %v, want %v", got, tc.want)
			}
		})
	}
}

// localScript runs a target script on this machine the way the SSH runner
// does on its host: fed to /bin/sh on stdin.
func localScript(ctx context.Context, script string) (string, error) {
	cmd := exec.CommandContext(ctx, "/bin/sh", "-s")
	cmd.Stdin = strings.NewReader(script)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// The inspection script runs with whichever stat the machine has; here it
// runs on the test host against a temp layout.
func TestInspectModulesDirReportsTheTargetView(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	modules := filepath.Join(base, "lib", "modules")
	if err := os.MkdirAll(filepath.Join(modules, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(modules, "a.so"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("a.so", filepath.Join(modules, "b.so")); err != nil {
		t.Fatal(err)
	}
	prefix := filepath.Join(base, "share")
	if err := os.MkdirAll(prefix, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(modules, filepath.Join(prefix, "modules")); err != nil {
		t.Fatal(err)
	}

	inspection, err := InspectModulesDirVia(localScript, filepath.Join(prefix, "modules"), []string{filepath.Join(prefix, "modules"), filepath.Join(base, "missing")})
	if err != nil {
		t.Fatal(err)
	}
	if inspection.Dir != modules {
		t.Fatalf("Dir = %q, want %q", inspection.Dir, modules)
	}
	if got := inspection.Aliases[filepath.Join(prefix, "modules")]; got != modules {
		t.Fatalf("alias resolves to %q, want %q", got, modules)
	}
	want := map[string]ModulesEntryKind{
		modules:                        ModulesEntryDir,
		filepath.Join(modules, "sub"):  ModulesEntryDir,
		filepath.Join(modules, "a.so"): ModulesEntryFile,
		filepath.Join(modules, "b.so"): ModulesEntrySymlink,
	}
	for path, kind := range want {
		entry, ok := inspection.Entries[path]
		if !ok || entry.Kind != kind {
			t.Fatalf("entry %s = %+v (present %v), want kind %v", path, entry, ok, kind)
		}
	}
	if entry := inspection.Entries[filepath.Join(modules, "a.so")]; entry.Perm != 0o644 || entry.UID != os.Getuid() {
		t.Fatalf("a.so = %+v, want mode 644 owned by %d", entry, os.Getuid())
	}
	if target := inspection.Entries[filepath.Join(modules, "b.so")].Target; target != filepath.Join(modules, "a.so") {
		t.Fatalf("b.so target = %q", target)
	}

	if _, err := InspectModulesDirVia(localScript, filepath.Join(base, "missing"), nil); !errors.Is(err, ErrModulesDirNotInspected) {
		t.Fatalf("missing modules dir: err = %v, want ErrModulesDirNotInspected", err)
	}
}

// GNU and BusyBox stat print "%u %a %F", BSD stat "%u %Lp %HT"; stray
// output, such as a login banner, is ignored.
func TestParseModulesInspectionReadsBothStatDialects(t *testing.T) {
	out := "Welcome to the host\n" +
		"M\t/usr/lib/nginx/modules\n" +
		"A\t/etc/nginx/modules\t/usr/lib/nginx/modules\n" +
		"E\t/usr/lib/nginx/modules\t0 755 directory\t\n" +
		"E\t/usr/lib/nginx/modules/a.so\t0 644 regular file\t\n" +
		"E\t/usr/lib/nginx/modules/e.so\t0 644 regular empty file\t\n" +
		"E\t/usr/lib/nginx/modules/b.so\t501 644 Regular File\t\n" +
		"E\t/usr/lib/nginx/modules/l.so\t0 777 Symbolic Link\t/usr/lib/nginx/modules/a.so\n" +
		"E\t/usr/lib/nginx/modules/bad\tnot a stat line\t\n"
	inspection, err := parseModulesInspection(out)
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]ModulesEntry{
		"/usr/lib/nginx/modules":      {Kind: ModulesEntryDir, UID: 0, Perm: 0o755},
		"/usr/lib/nginx/modules/a.so": {Kind: ModulesEntryFile, UID: 0, Perm: 0o644},
		"/usr/lib/nginx/modules/e.so": {Kind: ModulesEntryFile, UID: 0, Perm: 0o644},
		"/usr/lib/nginx/modules/b.so": {Kind: ModulesEntryFile, UID: 501, Perm: 0o644},
		"/usr/lib/nginx/modules/l.so": {Kind: ModulesEntrySymlink, UID: 0, Perm: 0o777, Target: "/usr/lib/nginx/modules/a.so"},
	} {
		if got := inspection.Entries[path]; got != want {
			t.Fatalf("%s = %+v, want %+v", path, got, want)
		}
	}
	if _, ok := inspection.Entries["/usr/lib/nginx/modules/bad"]; ok {
		t.Fatal("an unreadable stat line was kept")
	}
	if _, err := parseModulesInspection("Welcome\n"); !errors.Is(err, ErrModulesDirNotInspected) {
		t.Fatalf("err = %v, want ErrModulesDirNotInspected", err)
	}
}

type countingVRunner struct {
	calls atomic.Int32
	out   string
	err   error
}

func (r *countingVRunner) Exec(context.Context, string, ...string) (string, error) {
	r.calls.Add(1)
	return r.out, r.err
}
func (r *countingVRunner) Stat(string) bool { return false }
func (r *countingVRunner) GOOS() string     { return "linux" }

// A failed `nginx -V` is remembered for a while, so validating many files
// against an unreachable target does not run it once per file, and a later
// success is used as soon as the wait is over.
func TestNginxVFailureIsRememberedBriefly(t *testing.T) {
	originalResolve := resolveRunner
	originalV := nginxVOutputCache.value
	originalPrefix := nginxPrefixCache.value
	originalSbin := settings.NginxSettings.SbinPath
	t.Cleanup(func() {
		resolveRunner = originalResolve
		nginxVOutputCache.set(originalV)
		nginxPrefixCache.set(originalPrefix)
		settings.NginxSettings.SbinPath = originalSbin
	})

	runner := &countingVRunner{err: errors.New("unreachable")}
	resolveRunner = func() Runner { return runner }
	settings.NginxSettings.SbinPath = "/usr/sbin/nginx"
	nginxVOutputCache.set("")
	nginxPrefixCache.set("")

	for range 5 {
		if got := GetInstalledModulesPath(); got != "" {
			t.Fatalf("GetInstalledModulesPath() = %q during an outage, want empty", got)
		}
		if got := GetPrefix(); got != "/usr/local/nginx" {
			t.Fatalf("GetPrefix() = %q during an outage, want the default", got)
		}
	}
	if got := runner.calls.Load(); got != 1 {
		t.Fatalf("nginx -V ran %d times within the retry window, want 1", got)
	}

	// Once the window is over, the recovered output is used, and the
	// default prefix guessed during the outage was not cached.
	runner.out, runner.err = "configure arguments: --prefix=/etc/nginx --modules-path=/usr/lib/nginx/modules", nil
	nginxVOutputCache.mutex.Lock()
	nginxVOutputCache.failedAt = nginxVOutputCache.failedAt.Add(-nginxVRetryAfter)
	nginxVOutputCache.mutex.Unlock()
	if got := GetInstalledModulesPath(); got != "/usr/lib/nginx/modules" {
		t.Fatalf("GetInstalledModulesPath() = %q after recovery", got)
	}
	if got := GetPrefix(); got != "/etc/nginx" {
		t.Fatalf("GetPrefix() = %q after recovery, want /etc/nginx", got)
	}
}
