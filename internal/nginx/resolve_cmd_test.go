package nginx

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"github.com/0xJacky/Nginx-UI/settings"
)

// countingTRunner answers `nginx -V` without log paths and counts the runs of
// `nginx -T`, which answers with out or fails with err.
type countingTRunner struct {
	mutex sync.Mutex
	runs  int
	out   string
	err   error
}

func (r *countingTRunner) Exec(_ context.Context, _ string, args ...string) (string, error) {
	if !slices.Contains(args, "-T") {
		return "nginx version: nginx/1.27.0\nconfigure arguments: --prefix=/usr/local/nginx\n", nil
	}
	r.mutex.Lock()
	defer r.mutex.Unlock()
	r.runs++
	return r.out, r.err
}
func (r *countingTRunner) Stat(string) bool { return false }
func (r *countingTRunner) GOOS() string     { return "linux" }

func (r *countingTRunner) answer(out string, err error) {
	r.mutex.Lock()
	defer r.mutex.Unlock()
	r.out, r.err = out, err
}

func (r *countingTRunner) count() int {
	r.mutex.Lock()
	defer r.mutex.Unlock()
	return r.runs
}

// A failed `nginx -T` is remembered for a while, as a failed `nginx -V` is:
// the default log paths are looked up whenever a log is opened, which would
// otherwise run it each time. A fixed configuration is used once the wait is
// over, or at once when nginx-ui changes a file on the target or the control
// target is reset.
func TestNginxTFailureIsRememberedBriefly(t *testing.T) {
	originalResolve := resolveRunner
	originalV := nginxVOutputCache.value
	originalT := nginxTOutputCache.value
	originalPrefix := nginxPrefixCache.value
	originalPID := nginxPIDPathCache.value
	originalSettings := *settings.NginxSettings
	t.Cleanup(func() {
		resolveRunner = originalResolve
		nginxVOutputCache.set(originalV)
		nginxTOutputCache.set(originalT)
		nginxPrefixCache.set(originalPrefix)
		nginxPIDPathCache.set(originalPID)
		*settings.NginxSettings = originalSettings
	})

	dir := t.TempDir()
	accessLog, errorLog := filepath.Join(dir, "access.log"), filepath.Join(dir, "error.log")
	for _, path := range []string{accessLog, errorLog} {
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	fixed := "error_log " + errorLog + ";\nhttp {\n    access_log " + accessLog + ";\n}\n"
	broken := errors.New("nginx: [emerg] unexpected end of file")

	runner := &countingTRunner{err: broken}
	resolveRunner = func() Runner { return runner }
	settings.NginxSettings.SbinPath = "/usr/sbin/nginx"
	settings.NginxSettings.HostMode = ""
	settings.NginxSettings.ContainerName = ""
	settings.NginxSettings.AccessLogPath = ""
	settings.NginxSettings.ErrorLogPath = ""
	nginxVOutputCache.set("")
	nginxTOutputCache.set("")
	nginxPrefixCache.set("")

	requireLogPaths := func(wantAccess, wantError string, wantRuns int) {
		t.Helper()
		for range 5 {
			if got := GetAccessLogPath(); got != wantAccess {
				t.Fatalf("GetAccessLogPath() = %q, want %q", got, wantAccess)
			}
			if got := GetErrorLogPath(); got != wantError {
				t.Fatalf("GetErrorLogPath() = %q, want %q", got, wantError)
			}
		}
		if got := runner.count(); got != wantRuns {
			t.Fatalf("nginx -T ran %d times in all, want %d", got, wantRuns)
		}
	}

	// Asked ten times while the configuration is broken, nginx -T runs once.
	requireLogPaths("", "", 1)

	// The configuration is fixed: it is used once the wait is over.
	runner.answer(fixed, nil)
	requireLogPaths("", "", 1)
	nginxTOutputCache.mutex.Lock()
	nginxTOutputCache.failedAt = nginxTOutputCache.failedAt.Add(-nginxTRetryAfter)
	nginxTOutputCache.mutex.Unlock()
	requireLogPaths(accessLog, errorLog, 2)

	// Resetting the control target forgets a failure as well as an output.
	runner.answer("", broken)
	ResetHostNginxState()
	requireLogPaths("", "", 3)
	runner.answer(fixed, nil)
	ResetHostNginxState()
	requireLogPaths(accessLog, errorLog, 4)

	// A configuration fixed through nginx-ui is used at once.
	runner.answer("", broken)
	ResetHostNginxState()
	requireLogPaths("", "", 5)
	runner.answer(fixed, nil)
	if err := WriteFile(filepath.Join(dir, "nginx.conf"), []byte(fixed), 0o600); err != nil {
		t.Fatal(err)
	}
	requireLogPaths(accessLog, errorLog, 6)
}
