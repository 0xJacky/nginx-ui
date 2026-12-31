package nginx

import (
	"context"
	"fmt"
	"path/filepath"
	"runtime"
	"sync"
	"testing"

	"github.com/0xJacky/Nginx-UI/settings"
)

func TestExtractConfigureArg(t *testing.T) {
	t.Parallel()

	output := `
nginx version: nginx/1.25.2
configure arguments: --prefix="/Program Files/Nginx" --conf-path='/Program Files/Nginx/conf/nginx.conf' --pid-path=/var/run/nginx.pid
`

	tests := []struct {
		name string
		flag string
		want string
	}{
		{
			name: "double quoted conf path",
			flag: "--conf-path",
			want: "/Program Files/Nginx/conf/nginx.conf",
		},
		{
			name: "single quoted conf path alias",
			flag: "conf-path",
			want: "/Program Files/Nginx/conf/nginx.conf",
		},
		{
			name: "unquoted pid path",
			flag: "pid-path",
			want: "/var/run/nginx.pid",
		},
		{
			name: "missing flag",
			flag: "--http-log-path",
			want: "",
		},
		{
			name: "prefix parsing",
			flag: "prefix",
			want: "/Program Files/Nginx",
		},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			if got := ExtractConfigureArg(output, tt.flag); got != tt.want {
				t.Fatalf("ExtractConfigureArg(%q) = %q, want %q", tt.flag, got, tt.want)
			}
		})
	}
}

// The official Windows build reports an empty --prefix=, which must not read
// the next argument as its value (#2208).
func TestExtractConfigureArgEmptyValue(t *testing.T) {
	t.Parallel()

	output := `
nginx version: nginx/1.29.7
built by cl 19.44.35217 for x86
configure arguments: --with-cc=cl --builddir=objs.msvc8 --with-debug --prefix= --conf-path=conf/nginx.conf --pid-path=logs/nginx.pid --http-log-path=logs/access.log --error-log-path=logs/error.log --sbin-path=nginx.exe --http-client-body-temp-path=
`

	tests := []struct {
		flag string
		want string
	}{
		{flag: "prefix", want: ""},
		{flag: "conf-path", want: "conf/nginx.conf"},
		{flag: "pid-path", want: "logs/nginx.pid"},
		{flag: "http-log-path", want: "logs/access.log"},
		{flag: "sbin-path", want: "nginx.exe"},
		{flag: "http-client-body-temp-path", want: ""},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.flag, func(t *testing.T) {
			t.Parallel()
			if got := ExtractConfigureArg(output, tt.flag); got != tt.want {
				t.Fatalf("ExtractConfigureArg(%q) = %q, want %q", tt.flag, got, tt.want)
			}
		})
	}
}

// A warm lookup cache must not shadow the configured path, otherwise changing
// the nginx binary in settings only takes effect after a restart.
func TestGetSbinPathPrefersSettingsOverWarmCache(t *testing.T) {
	originalSbinPath := settings.NginxSettings.SbinPath
	originalCache := nginxSbinPathCache.value

	t.Cleanup(func() {
		settings.NginxSettings.SbinPath = originalSbinPath
		nginxSbinPathCache.set(originalCache)
	})

	settings.NginxSettings.SbinPath = ""
	nginxSbinPathCache.set("/discovered/bin/nginx")

	settings.NginxSettings.SbinPath = "/usr/sbin/nginx"

	if got := GetSbinPath(); got != "/usr/sbin/nginx" {
		t.Fatalf("GetSbinPath() = %q, want the configured path", got)
	}
}

// GetPrefix must resolve through the serialized cache. A plain package level
// string here races under concurrent cold callers such as the log indexer and
// the log path whitelist.
func TestGetPrefixSerializesColdLoad(t *testing.T) {
	originalNginxVOutput := nginxVOutputCache.value
	originalPrefix := nginxPrefixCache.value

	t.Cleanup(func() {
		nginxVOutputCache.set(originalNginxVOutput)
		nginxPrefixCache.set(originalPrefix)
	})

	nginxVOutputCache.set(`
nginx version: nginx/1.25.2
configure arguments: --prefix=/opt/nginx-prefix
`)
	nginxPrefixCache.set("")

	const callers = 32
	results := make([]string, callers)
	var waitGroup sync.WaitGroup

	for i := range callers {
		waitGroup.Add(1)
		go func() {
			defer waitGroup.Done()
			results[i] = GetPrefix()
		}()
	}
	waitGroup.Wait()

	if results[0] == "" {
		t.Fatal("GetPrefix() = empty, want the configured prefix")
	}
	for i, got := range results {
		if got != results[0] {
			t.Fatalf("GetPrefix() call %d = %q, want %q", i, got, results[0])
		}
	}
}

// An empty --prefix= falls back to nginx's default prefix (the directory of
// nginx.exe on Windows) instead of naming the next argument (#2208).
func TestGetPrefixWithEmptyPrefixArgument(t *testing.T) {
	originalSbinPath := settings.NginxSettings.SbinPath
	originalNginxVOutput := nginxVOutputCache.value
	originalPrefix := nginxPrefixCache.value

	t.Cleanup(func() {
		settings.NginxSettings.SbinPath = originalSbinPath
		nginxVOutputCache.set(originalNginxVOutput)
		nginxPrefixCache.set(originalPrefix)
	})

	settings.NginxSettings.SbinPath = filepath.Join(t.TempDir(), "nginx.exe")
	nginxVOutputCache.set(`
nginx version: nginx/1.29.7
configure arguments: --with-cc=cl --builddir=objs.msvc8 --with-debug --prefix= --conf-path=conf/nginx.conf --pid-path=logs/nginx.pid --sbin-path=nginx.exe
`)
	nginxPrefixCache.set("")

	if got, want := GetPrefix(), defaultNginxPrefix(); got != want {
		t.Fatalf("GetPrefix() = %q, want the default prefix %q", got, want)
	}
}

func TestGetConfAndPidPathsHandleSpaces(t *testing.T) {
	originalConfigDir := settings.NginxSettings.ConfigDir
	originalConfigPath := settings.NginxSettings.ConfigPath
	originalPIDPath := settings.NginxSettings.PIDPath
	originalNginxVOutput := nginxVOutputCache.value
	originalPIDCache := nginxPIDPathCache.value

	t.Cleanup(func() {
		settings.NginxSettings.ConfigDir = originalConfigDir
		settings.NginxSettings.ConfigPath = originalConfigPath
		settings.NginxSettings.PIDPath = originalPIDPath
		nginxVOutputCache.set(originalNginxVOutput)
		nginxPIDPathCache.set(originalPIDCache)
	})

	settings.NginxSettings.ConfigDir = ""
	settings.NginxSettings.ConfigPath = ""
	settings.NginxSettings.PIDPath = ""
	nginxPIDPathCache.set("")

	sampleConf := "/Program Files/nginx/conf/nginx.conf"
	samplePID := "/Program Files/nginx/logs/nginx.pid"

	nginxVOutputCache.set(fmt.Sprintf(`
nginx version: nginx/1.25.2
configure arguments: --conf-path="%s" --pid-path="%s"
`, sampleConf, samplePID))

	confDir := GetConfPath()
	expectedConfDir := filepath.Dir(sampleConf)
	if confDir != expectedConfDir {
		t.Fatalf("GetConfPath() = %q, want %q", confDir, expectedConfDir)
	}

	confEntry := GetConfEntryPath()
	if confEntry != sampleConf {
		t.Fatalf("GetConfEntryPath() = %q, want %q", confEntry, sampleConf)
	}

	pidPath := GetPIDPath()
	if pidPath != samplePID {
		t.Fatalf("GetPIDPath() = %q, want %q", pidPath, samplePID)
	}
}

type countingStatRunner struct {
	mutex sync.Mutex
	stats int
}

func (r *countingStatRunner) Exec(context.Context, string, ...string) (string, error) {
	return "", nil
}

func (r *countingStatRunner) Stat(string) bool {
	r.mutex.Lock()
	defer r.mutex.Unlock()
	r.stats++
	return true
}

func (r *countingStatRunner) GOOS() string { return "linux" }

func (r *countingStatRunner) count() int {
	r.mutex.Lock()
	defer r.mutex.Unlock()
	return r.stats
}

// In SSH mode every probe is a remote exec, so the discovered PID path must be
// served from the cache until the control target changes.
func TestGetPIDPathIsMemoizedUntilTargetChanges(t *testing.T) {
	originalSettings := *settings.NginxSettings
	originalRunner := resolveRunner
	originalNginxVOutput := nginxVOutputCache.value
	originalNginxTOutput := nginxTOutputCache.value
	originalPIDPath := nginxPIDPathCache.value
	t.Cleanup(func() {
		*settings.NginxSettings = originalSettings
		resolveRunner = originalRunner
		nginxVOutputCache.set(originalNginxVOutput)
		nginxTOutputCache.set(originalNginxTOutput)
		nginxPIDPathCache.set(originalPIDPath)
	})

	runner := &countingStatRunner{}
	resolveRunner = func() Runner { return runner }
	*settings.NginxSettings = settings.Nginx{HostMode: settings.HostModeSSH}
	// nginx -T has no pid directive, so the compiled default is probed on the target.
	nginxTOutputCache.set("events {}")
	nginxVOutputCache.set("configure arguments: --pid-path=/remote/run/nginx.pid")
	nginxPIDPathCache.set("")

	const want = "/remote/run/nginx.pid"
	for i := range 3 {
		if got := GetPIDPath(); got != want {
			t.Fatalf("GetPIDPath() call %d = %q, want %q", i, got, want)
		}
	}
	if got := runner.count(); got != 1 {
		t.Fatalf("runner.Stat called %d times, want 1 (cached after the first resolution)", got)
	}

	// A settings override bypasses the cache without touching it.
	settings.NginxSettings.PIDPath = "/override/nginx.pid"
	if got := GetPIDPath(); got != "/override/nginx.pid" {
		t.Fatalf("GetPIDPath() = %q, want the configured override", got)
	}
	settings.NginxSettings.PIDPath = ""

	// Switching targets must drop the memoized path and probe again.
	ResetHostNginxState()
	nginxTOutputCache.set("events {}")
	nginxVOutputCache.set("configure arguments: --pid-path=/other/run/nginx.pid")
	if got := GetPIDPath(); got != "/other/run/nginx.pid" {
		t.Fatalf("GetPIDPath() after reset = %q, want the new target's path", got)
	}
	if got := runner.count(); got != 2 {
		t.Fatalf("runner.Stat called %d times, want 2 (one probe per target)", got)
	}
}

// GetInstalledModulesPath follows what nginx installs: --modules-path,
// relative to the prefix when it is relative, and "modules" under the prefix
// when it is absent. Without `nginx -V` it reports nothing rather than guess.
func TestGetInstalledModulesPath(t *testing.T) {
	originalNginxVOutput := nginxVOutputCache.value
	originalPrefix := nginxPrefixCache.value
	originalSbin := settings.NginxSettings.SbinPath
	t.Cleanup(func() {
		nginxVOutputCache.set(originalNginxVOutput)
		nginxPrefixCache.set(originalPrefix)
		settings.NginxSettings.SbinPath = originalSbin
	})

	prefix := filepath.Join(t.TempDir(), "nginx")
	for _, tc := range []struct{ arguments, want string }{
		{"--prefix=" + prefix + " --modules-path=/usr/lib/nginx/modules", "/usr/lib/nginx/modules"},
		{"--prefix=" + prefix + " --modules-path=lib/modules", filepath.Join(prefix, "lib", "modules")},
		{"--prefix=" + prefix, filepath.Join(prefix, "modules")},
	} {
		nginxVOutputCache.set("nginx version: nginx/1.27.0\nconfigure arguments: " + tc.arguments + "\n")
		nginxPrefixCache.set("")
		if got := GetInstalledModulesPath(); got != filepath.Clean(tc.want) {
			t.Fatalf("GetInstalledModulesPath() with %q = %q, want %q", tc.arguments, got, tc.want)
		}
	}

	nginxVOutputCache.set("")
	nginxPrefixCache.set("")
	settings.NginxSettings.SbinPath = filepath.Join(t.TempDir(), "missing-nginx")
	if got := GetInstalledModulesPath(); got != "" {
		t.Fatalf("GetInstalledModulesPath() without nginx -V = %q, want empty", got)
	}
}

// GetCompiledAccessLogPath is the log nginx was built with. The access log
// setting tells Nginx UI where to read and has no say in it.
func TestGetCompiledAccessLogPath(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the path rules of nginx on Windows are not followed")
	}
	originalNginxVOutput := nginxVOutputCache.value
	originalPrefix := nginxPrefixCache.value
	original := *settings.NginxSettings
	t.Cleanup(func() {
		nginxVOutputCache.set(originalNginxVOutput)
		nginxPrefixCache.set(originalPrefix)
		*settings.NginxSettings = original
	})
	settings.NginxSettings.AccessLogPath = "/somewhere/else.log"

	prefix := filepath.Join(t.TempDir(), "nginx")
	for _, tc := range []struct{ arguments, want string }{
		{"--prefix=" + prefix + " --http-log-path=/var/log/nginx/access.log", "/var/log/nginx/access.log"},
		{"--prefix=" + prefix + " --http-log-path=log/a.log", filepath.Join(prefix, "log", "a.log")},
		{"--prefix=" + prefix, filepath.Join(prefix, "logs", "access.log")},
		{"--prefix=" + prefix + "/", filepath.Join(prefix, "logs", "access.log")},
		{"--with-stream", "/usr/local/nginx/logs/access.log"},
		{"--prefix=relative", ""},
		{"--prefix=" + prefix + " --http-log-path=link/../access.log", ""},
		{"--prefix=/opt/link/../nginx", ""},
	} {
		nginxVOutputCache.set("nginx version: nginx/1.27.0\nconfigure arguments: " + tc.arguments + "\n")
		nginxPrefixCache.set("")
		if got := GetCompiledAccessLogPath(); got != tc.want {
			t.Fatalf("GetCompiledAccessLogPath() with %q = %q, want %q", tc.arguments, got, tc.want)
		}
	}

	nginxVOutputCache.set("nginx version: nginx/1.27.0\nconfigure arguments: --prefix=" + prefix + "\n")
	previousRunner := resolveRunner
	resolveRunner = func() Runner { return windowsRunner{previousRunner()} }
	got := GetCompiledAccessLogPath()
	resolveRunner = previousRunner
	if got != "" {
		t.Fatalf("GetCompiledAccessLogPath() of a Windows target = %q, want empty", got)
	}

	nginxVOutputCache.set("")
	nginxPrefixCache.set("")
	settings.NginxSettings.SbinPath = filepath.Join(t.TempDir(), "missing-nginx")
	if got := GetCompiledAccessLogPath(); got != "" {
		t.Fatalf("GetCompiledAccessLogPath() without nginx -V = %q, want empty", got)
	}
}

// windowsRunner is a runner whose target runs Windows.
type windowsRunner struct{ Runner }

func (windowsRunner) GOOS() string { return "windows" }
