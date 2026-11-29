package config

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// includeReadDeadline is how long a validation may take before a test reads
// it as stuck in a read that never ends.
const includeReadDeadline = 10 * time.Second

// withinDeadline runs fn and fails the test when it does not return in
// includeReadDeadline, which is what an unbounded or blocking include read
// looks like.
func withinDeadline[T any](t *testing.T, fn func() T) T {
	t.Helper()
	done := make(chan T, 1)
	go func() { done <- fn() }()
	select {
	case result := <-done:
		return result
	case <-time.After(includeReadDeadline):
		t.Fatal("include validation did not return; it is reading a file without bound or blocking")
		panic("unreachable")
	}
}

type includeReadResults struct {
	plain      error
	stepUp     error
	complete   bool
	statements []string
}

// validateIncludeEverywhere runs every path that reads include targets on
// content: the plain validation, the step-up save, the restricted directive
// scan and the prefetch walk.
func validateIncludeEverywhere(t *testing.T, path, content string) includeReadResults {
	t.Helper()
	return withinDeadline(t, func() includeReadResults {
		_, complete := FindRestrictedDirectives(path, content)
		return includeReadResults{
			plain:      ValidateConfigFile(path, content),
			stepUp:     ValidateConfigFileWithRestricted(path, content, true),
			complete:   complete,
			statements: collectIncludedStatements(path, content),
		}
	})
}

// /dev/zero reports size 0 and never ends. Named directly it needs the
// step-up, and the step-up save, the scan and the walk refuse to read it;
// reached through a symlink in the configuration directory it is refused
// for everyone.
func TestIncludeOfDevZeroIsRefusedWithoutReading(t *testing.T) {
	skipWithoutPOSIXPaths(t)
	if info, err := os.Stat("/dev/zero"); err != nil || info.Mode().IsRegular() {
		t.Skip("/dev/zero is not available")
	}
	forEachTargetView(t, func(t *testing.T) {
		confDir := useDataValidationRoot(t)
		nginxConf := filepath.Join(confDir, "nginx.conf")

		direct := validateIncludeEverywhere(t, nginxConf, "events {}\ninclude /dev/zero;\n")
		requireStepUpRestricted(t, direct.plain, "include")
		requireRefused(t, direct.stepUp, ErrPathIsProcessRelative)
		if direct.complete {
			t.Fatal("restricted directive scan reported a walk over /dev/zero as complete")
		}

		if err := os.MkdirAll(filepath.Join(confDir, "conf.d"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("/dev/zero", filepath.Join(confDir, "conf.d", "zero.conf")); err != nil {
			t.Fatal(err)
		}
		linked := validateIncludeEverywhere(t, nginxConf, "events {}\nhttp { include conf.d/*.conf; }\n")
		requireRefused(t, linked.plain, ErrPathIsProcessRelative)
		requireRefused(t, linked.stepUp, ErrPathIsProcessRelative)
		if linked.complete {
			t.Fatal("restricted directive scan reported a walk over a /dev/zero symlink as complete")
		}
	})
}

// A regular include above the per-file limit is refused without reading it,
// and the prefetch walk skips it.
func TestOversizedIncludeIsRefused(t *testing.T) {
	forEachTargetView(t, func(t *testing.T) {
		confDir := useDataValidationRoot(t)
		big := filepath.Join(confDir, "conf.d", "big.conf")
		writeIncludeTestFile(t, big, "")
		// Sparse, so the test writes almost nothing to disk.
		if err := os.Truncate(big, maxConfigIncludeFileBytes+1); err != nil {
			t.Fatal(err)
		}
		nginxConf := filepath.Join(confDir, "nginx.conf")

		results := validateIncludeEverywhere(t, nginxConf, "events {}\nhttp { include conf.d/*.conf; }\n")
		requireRefused(t, results.plain, ErrConfigIncludeLimitExceeded)
		requireRefused(t, results.stepUp, ErrConfigIncludeLimitExceeded)
		if results.complete {
			t.Fatal("restricted directive scan reported a walk over an oversized include as complete")
		}
		if want := []string{"0:events", "0:http", "0:include conf.d/*.conf"}; !slices.Equal(results.statements, want) {
			t.Fatalf("walk read the oversized include: got %v, want %v", results.statements, want)
		}
	})
}

// A /proc path is refused before anything is opened, as written or reached
// through a symlink.
func TestProcIncludeIsNotRead(t *testing.T) {
	skipWithoutPOSIXPaths(t)
	useDataValidationRoot(t)

	for _, path := range []string{"/proc/self/status", "/proc/self/fd/0", "/sys/kernel/x", "/dev/../proc/1/environ"} {
		if _, err := readIncludedFile(path, maxConfigIncludeBytes); !errors.Is(err, errProcessRelativePath) {
			t.Fatalf("%s: got %v, want errProcessRelativePath", path, err)
		}
	}

	if _, err := os.Stat("/proc/self/status"); err != nil {
		t.Skip("no /proc to link to")
	}
	forEachTargetView(t, func(t *testing.T) {
		confDir := useDataValidationRoot(t)
		if err := os.MkdirAll(filepath.Join(confDir, "conf.d"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("/proc/self/status", filepath.Join(confDir, "conf.d", "status.conf")); err != nil {
			t.Fatal(err)
		}
		results := validateIncludeEverywhere(t, filepath.Join(confDir, "nginx.conf"), "events {}\nhttp { include conf.d/*.conf; }\n")
		requireRefused(t, results.plain, ErrPathIsProcessRelative)
		requireRefused(t, results.stepUp, ErrPathIsProcessRelative)
		if results.complete {
			t.Fatal("restricted directive scan reported a walk over /proc as complete")
		}
	})
}

// A resolution that ends on a /dev node other than /dev/stdout, /dev/stderr
// and /dev/null is process-relative like one ending in /proc.
func TestResolvedDevPathsAreProcessRelative(t *testing.T) {
	for path, want := range map[string]bool{
		"/dev/zero":          true,
		"/dev/sda":           true,
		"/dev/shm/x":         true,
		"/dev":               true,
		"/dev/stdout":        false,
		"/dev/stderr":        false,
		"/dev/null":          false,
		"/proc/1/fd/1":       true,
		"/sys/kernel/x":      true,
		"/var/log/nginx/x":   false,
		"/etc/nginx/x.conf":  false,
		"/device/not-in-dev": false,
	} {
		if got := isResolvedProcessRelativePath(path); got != want {
			t.Errorf("isResolvedProcessRelativePath(%q) = %v, want %v", path, got, want)
		}
	}
}

// A log symlinked to a /dev node other than the standard streams and the
// null device needs the step-up in both target views, and nginx-ui's own
// writes refuse it.
func TestSymlinkToDevNodeIsRestricted(t *testing.T) {
	skipWithoutPOSIXPaths(t)
	if _, err := os.Stat("/dev/zero"); err != nil {
		t.Skip("/dev/zero is not available")
	}
	forEachTargetView(t, func(t *testing.T) {
		confDir := useDataValidationRoot(t)
		layout := useNginxModulesLayout(t)
		logs := filepath.Join(layout.base, "var", "log", "nginx")
		if err := os.MkdirAll(logs, 0o755); err != nil {
			t.Fatal(err)
		}
		zeroLog := filepath.Join(logs, "zero.log")
		if err := os.Symlink("/dev/zero", zeroLog); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("/dev/stdout", filepath.Join(logs, "access.log")); err != nil {
			t.Fatal(err)
		}

		site := filepath.Join(confDir, "sites-available", "x")
		requireStepUpRestricted(t, ValidateConfigFile(site, stagingSite(zeroLog)), "access_log")
		requireRefused(t, ValidateConfigWritePath(zeroLog), ErrPathIsProcessRelative)

		// The official image's /dev/stdout log stays unrestricted.
		if err := ValidateConfigFile(site, stagingSite(filepath.Join(logs, "access.log"))); err != nil {
			t.Fatalf("log symlinked to /dev/stdout needs the step-up: %v", err)
		}
	})
}

// The includes of stock configurations are regular files well within the
// limits, so validation, the scan and the walk read every one of them
// without the step-up.
func TestStockIncludesAreStillRead(t *testing.T) {
	forEachTargetView(t, func(t *testing.T) {
		confDir := useDataValidationRoot(t)
		layout := useNginxModulesLayout(t)
		available := filepath.Join(layout.base, "usr", "share", "nginx", "modules-available")
		useTrustedIncludeDirs(t, available)

		writeIncludeTestFile(t, filepath.Join(available, "mod-stream.conf"), "load_module modules/ngx_stream_module.so;\n")
		if err := os.MkdirAll(filepath.Join(confDir, "modules-enabled"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(available, "mod-stream.conf"), filepath.Join(confDir, "modules-enabled", "50-mod-stream.conf")); err != nil {
			t.Fatal(err)
		}
		writeIncludeTestFile(t, filepath.Join(confDir, "mime.types"), "types { text/html html; }\n")
		writeIncludeTestFile(t, filepath.Join(confDir, "conf.d", "gzip.conf"), "gzip on;\n")
		writeIncludeTestFile(t, filepath.Join(confDir, "snippets", "headers.conf"), "add_header X-Frame-Options SAMEORIGIN;\n")
		writeIncludeTestFile(t, filepath.Join(confDir, "sites-available", "default"), "server { listen 80; include snippets/headers.conf; }\n")
		if err := os.MkdirAll(filepath.Join(confDir, "sites-enabled"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(confDir, "sites-available", "default"), filepath.Join(confDir, "sites-enabled", "default")); err != nil {
			t.Fatal(err)
		}

		nginxConf := filepath.Join(confDir, "nginx.conf")
		content := strings.Join([]string{
			"include modules-enabled/*.conf;",
			"events {}",
			"http {",
			"    include mime.types;",
			"    include conf.d/*.conf;",
			"    include sites-enabled/*;",
			"}",
		}, "\n") + "\n"

		results := validateIncludeEverywhere(t, nginxConf, content)
		if results.plain != nil {
			t.Fatalf("stock includes rejected: %v", results.plain)
		}
		if results.stepUp != nil {
			t.Fatalf("stock includes rejected on a step-up save: %v", results.stepUp)
		}
		if !results.complete {
			t.Fatal("restricted directive scan did not finish over stock includes")
		}
		for _, want := range []string{
			"1:load_module modules/ngx_stream_module.so",
			"1:types",
			"1:gzip on",
			"1:server",
			"2:add_header X-Frame-Options SAMEORIGIN",
		} {
			if !slices.ContainsFunc(results.statements, func(got string) bool { return strings.HasPrefix(got, want) }) {
				t.Errorf("walk did not read %q: %v", want, results.statements)
			}
		}
	})
}
