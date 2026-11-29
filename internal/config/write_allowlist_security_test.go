package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/uozi-tech/cosy"
)

// allowNginxWriteDirs adds dirs to the log directory whitelist, the setting
// an administrator uses to let nginx write logs somewhere else.
func allowNginxWriteDirs(t *testing.T, dirs ...string) {
	t.Helper()
	previous := settings.NginxSettings.LogDirWhiteList
	settings.NginxSettings.LogDirWhiteList = append(append([]string{}, previous...), dirs...)
	t.Cleanup(func() { settings.NginxSettings.LogDirWhiteList = previous })
}

// useNginxConfigureArgs makes `nginx -V` report args. Call it after
// SetNginxPathLayoutForTesting, which reports none.
func useNginxConfigureArgs(t *testing.T, args map[string]string) {
	t.Helper()
	nginxPathLayoutMutex.Lock()
	previous := nginxConfigureArg
	nginxConfigureArg = func(flag string) string { return args[flag] }
	nginxPathLayoutMutex.Unlock()
	t.Cleanup(func() {
		nginxPathLayoutMutex.Lock()
		nginxConfigureArg = previous
		nginxPathLayoutMutex.Unlock()
	})
}

// requireWritePathRestricted checks that err is the step-up rejection for a
// write path outside nginx's log and temp directories.
func requireWritePathRestricted(t *testing.T, err error, directive, path string) {
	t.Helper()
	if err == nil {
		t.Fatalf("%s %s accepted without the step-up", directive, path)
	}
	restricted, ok := errors.AsType[*RestrictedDirectiveError](err)
	if !ok || restricted.Found.Directive != directive {
		t.Fatalf("%s %s must be offered as a step-up, got %T %v", directive, path, err, err)
	}
	cosyErr, ok := errors.AsType[*cosy.Error](err)
	if !ok || !isCosyError(cosyErr, ErrConfigWritePathNotAllowed) {
		t.Fatalf("%s %s: expected ErrConfigWritePathNotAllowed, got %v", directive, path, err)
	}
	if len(cosyErr.Params) != 2 || cosyErr.Params[0] != directive || cosyErr.Params[1] != path {
		t.Fatalf("expected params [%q %q], got %v", directive, path, cosyErr.Params)
	}
}

// requireRootWriteRestricted checks that err is a step-up rejection of
// directive: ErrConfigWritePathNotAllowed, or the plain restricted directive
// error of a path that already fails the protected directory check, as a
// ".." or a symlink does where the target report cannot resolve it.
func requireRootWriteRestricted(t *testing.T, err error, directive, path string) {
	t.Helper()
	if cosyErr, ok := errors.AsType[*cosy.Error](err); ok && isCosyError(cosyErr, ErrConfigDirectiveNotAllowed) {
		requireStepUpRestricted(t, err, directive)
		return
	}
	requireWritePathRestricted(t, err, directive, path)
}

// masterWriteStatement is a statement that makes the root master process
// create or write path.
func masterWriteStatement(directive, path string) string {
	switch {
	case strings.HasSuffix(directive, "_cache_path"):
		return directive + " " + path + " levels=1:2 keys_zone=z:1m;"
	case directive == "keyval_zone":
		return "keyval_zone zone=one:32k state=" + path + ";"
	}
	return directive + " " + path + ";"
}

// masterWriteDirectives are the statements whose path the master process
// opens or creates as root.
var masterWriteDirectives = []string{
	"access_log", "error_log", "pid", "lock_file",
	"client_body_temp_path", "proxy_temp_path", "proxy_cache_path", "fastcgi_cache_path",
	"ssl_key_log", "proxy_ssl_key_log", "state", "state_path", "keyval_zone",
}

// Before the allowlist, every sample path outside the configuration, modules
// and trusted include directories was accepted without the step-up for each
// of these directives, in both views, apart from the ".." spellings the
// target report cannot resolve. The root master process would have opened or
// created all of them.
func TestRootWritePathsOutsideLogAndTempDirsNeedStepUp(t *testing.T) {
	forEachTargetView(t, func(t *testing.T) {
		confDir := useDataValidationRoot(t)
		layout := useNginxModulesLayout(t)
		nginxConf := filepath.Join(confDir, "nginx.conf")

		// An allowed log directory holding a symlink out of it, which the
		// system, not a configuration, would have placed.
		logs := filepath.Join(layout.base, "wwwlogs")
		if err := os.MkdirAll(logs, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("/etc/cron.d", filepath.Join(logs, "cron")); err != nil {
			t.Fatal(err)
		}
		allowNginxWriteDirs(t, logs)

		for _, tc := range []struct {
			name    string
			path    string
			allowed bool
		}{
			{"nginx log dir", "/var/log/nginx/x.log", true},
			{"nginx cache dir", "/var/cache/nginx/x", true},
			{"prefix logs", "logs/x.log", true},
			{"prefix temp", "proxy_temp", true},
			{"whitelisted log dir", filepath.Join(logs, "site.log"), true},
			{"cron.d", "/etc/cron.d/x", false},
			{"root ssh", "/root/.ssh/authorized_keys", false},
			{"sudoers.d", "/etc/sudoers.d/x", false},
			{"systemd unit", "/etc/systemd/system/x.service", false},
			{"profile.d", "/etc/profile.d/x.sh", false},
			{"tmp", "/tmp/x", false},
			{"prefix itself", "html/x.log", false},
			{"sibling of log dir", "/var/log/nginx-x/x.log", false},
			{"parent of log dir", "/var/log/x.log", false},
			{"relative dotdot", "../../../../etc/cron.d/x", false},
			{"dotdot out of log dir", "/var/log/nginx/../../../etc/cron.d/x", false},
			{"symlink out of log dir", filepath.Join(logs, "cron", "x"), false},
			{"dotdot out of whitelisted dir", logs + "/../x.log", false},
		} {
			for _, directive := range masterWriteDirectives {
				t.Run(tc.name+"/"+directive, func(t *testing.T) {
					content := masterWriteStatement(directive, tc.path) + "\n"
					err := ValidateConfigFile(nginxConf, content)
					if tc.allowed {
						if err != nil {
							t.Fatalf("%s rejected: %v", content, err)
						}
						return
					}
					requireRootWriteRestricted(t, err, directive, tc.path)
					if err := ValidateConfigFileWithRestricted(nginxConf, content, true); err != nil {
						t.Fatalf("step-up save rejected: %v", err)
					}
					if directive != "access_log" {
						return
					}
					requireRootWriteRestricted(t, ValidateConfigContent(content), directive, tc.path)
					found, complete := FindRestrictedDirectives(nginxConf, content)
					if !complete || len(found) != 1 || found[0].Directive != directive {
						t.Fatalf("confirmation lists %v (complete=%v), want %s", found, complete, directive)
					}
				})
			}
		}
	})
}

// Keywords and the standard streams name no file nginx creates.
func TestLogKeywordsAndStandardStreamsStayAllowed(t *testing.T) {
	forEachTargetView(t, func(t *testing.T) {
		confDir := useDataValidationRoot(t)
		useNginxModulesLayout(t)
		content := strings.Join([]string{
			"error_log stderr;",
			"error_log memory:32m debug;",
			"error_log syslog:server=unix:/dev/log;",
			"error_log /dev/stderr warn;",
			"http {",
			"    access_log off;",
			"    access_log syslog:server=127.0.0.1,tag=nginx;",
			"    access_log /dev/stdout main;",
			"    access_log /dev/null;",
			"    acme_issuer le { state_path off; }",
			"}",
		}, "\n") + "\n"
		if err := ValidateConfigFile(filepath.Join(confDir, "nginx.conf"), content); err != nil {
			t.Fatalf("keywords rejected: %v", err)
		}
	})
}

// Paths only a worker process opens are bounded by the worker user and are
// not held to the allowlist; the protected directories still are.
func TestWorkerWritePathsAreNotHeldToTheAllowlist(t *testing.T) {
	forEachTargetView(t, func(t *testing.T) {
		confDir := useDataValidationRoot(t)
		useNginxModulesLayout(t)
		nginxConf := filepath.Join(confDir, "nginx.conf")
		content := strings.Join([]string{
			"working_directory /var/tmp/nginx;",
			"http {",
			"    access_log /srv/logs/$host.log;",
			"    access_log $log_path;",
			"    server {",
			"        location / { proxy_store /data/www$uri; proxy_pass http://127.0.0.1:8080; }",
			"        location /f { fastcgi_store /data/www/static; fastcgi_pass 127.0.0.1:9000; }",
			"    }",
			"}",
		}, "\n") + "\n"
		if err := ValidateConfigFile(nginxConf, content); err != nil {
			t.Fatalf("worker write paths rejected: %v", err)
		}
		requireStepUpRestricted(t, ValidateConfigFile(nginxConf, "http { access_log "+confDir+"/$host.conf; }\n"), "access_log")
	})
}

// The directories `nginx -V` names are allowed: those holding its log files
// and temp directories. Its pid and lock files are allowed as exact files,
// since their directory is shared with other services.
func TestNginxBuildPathsAreAllowed(t *testing.T) {
	forEachTargetView(t, func(t *testing.T) {
		confDir := useDataValidationRoot(t)
		layout := useNginxModulesLayout(t)
		nginxConf := filepath.Join(confDir, "nginx.conf")
		build := filepath.Join(layout.base, "build")
		useNginxConfigureArgs(t, map[string]string{
			"--http-log-path":              filepath.Join(build, "log", "access.log"),
			"--error-log-path":             filepath.Join(build, "errors", "error.log"),
			"--http-client-body-temp-path": filepath.Join(build, "lib", "nginx", "body"),
			"--pid-path":                   filepath.Join(build, "run", "nginx.pid"),
			// Relative to the prefix, as nginx's installer reads it.
			"--lock-path": "var/nginx.lock",
		})

		for _, statement := range []string{
			"access_log " + filepath.Join(build, "log", "site.log") + ";",
			"error_log " + filepath.Join(build, "errors", "site.log") + ";",
			"proxy_cache_path " + filepath.Join(build, "lib", "nginx", "cache") + " keys_zone=z:1m;",
			"client_body_temp_path " + filepath.Join(build, "lib", "nginx", "body") + ";",
			"pid " + filepath.Join(build, "run", "nginx.pid") + ";",
			"lock_file var/nginx.lock;",
		} {
			if err := ValidateConfigFile(nginxConf, statement+"\n"); err != nil {
				t.Fatalf("%s rejected: %v", statement, err)
			}
		}

		for directive, path := range map[string]string{
			"pid":        filepath.Join(build, "run", "other.pid"),
			"access_log": filepath.Join(build, "run", "nginx.pid"),
			"error_log":  filepath.Join(build, "lib", "x.log"),
			"lock_file":  "var/other.lock",
		} {
			requireWritePathRestricted(t, ValidateConfigFile(nginxConf, directive+" "+path+";\n"), directive, path)
		}
	})
}

// The log settings an administrator configured are allowed, a filesystem
// root among them is ignored.
func TestConfiguredLogSettingsAreAllowed(t *testing.T) {
	forEachTargetView(t, func(t *testing.T) {
		confDir := useDataValidationRoot(t)
		layout := useNginxModulesLayout(t)
		nginxConf := filepath.Join(confDir, "nginx.conf")
		settings.NginxSettings.AccessLogPath = filepath.Join(layout.base, "access", "access.log")
		settings.NginxSettings.ErrorLogPath = filepath.Join(layout.base, "error", "error.log")
		settings.NginxSettings.PIDPath = filepath.Join(layout.base, "pid", "nginx.pid")
		allowNginxWriteDirs(t, "/")

		for _, statement := range []string{
			"access_log " + filepath.Join(layout.base, "access", "site.log") + ";",
			"error_log " + filepath.Join(layout.base, "error", "site.log") + ";",
			"pid " + settings.NginxSettings.PIDPath + ";",
		} {
			if err := ValidateConfigFile(nginxConf, statement+"\n"); err != nil {
				t.Fatalf("%s rejected: %v", statement, err)
			}
		}
		requireWritePathRestricted(t, ValidateConfigFile(nginxConf, "access_log /etc/cron.d/x;\n"), "access_log", "/etc/cron.d/x")
	})
}

// In SSH mode the host's log directory is where nginx logs.
func TestHostLogDirIsAllowedInSSHMode(t *testing.T) {
	confDir := useDataValidationRoot(t)
	layout := useNginxModulesLayout(t)
	useRemoteTargetView(t)
	setNginxControlModeForTest(t, "", settings.HostModeSSH, settings.HostAccessModeMounted)
	hostLogs := filepath.Join(layout.base, "host", "log", "nginx")
	settings.NginxSettings.HostLogDir = hostLogs
	nginxConf := filepath.Join(confDir, "nginx.conf")

	if err := ValidateConfigFile(nginxConf, "access_log "+hostLogs+"/site.log;\n"); err != nil {
		t.Fatalf("host log dir rejected: %v", err)
	}
	requireWritePathRestricted(t, ValidateConfigFile(nginxConf, "access_log /etc/cron.d/x;\n"), "access_log", "/etc/cron.d/x")
}

// A write path in an included file is reported by directive and file, like
// any other restricted directive there, and confirmed the same way.
func TestIncludedRootWritePathNeedsStepUp(t *testing.T) {
	forEachTargetView(t, func(t *testing.T) {
		confDir := useDataValidationRoot(t)
		useNginxModulesLayout(t)
		included := filepath.Join(confDir, "conf.d", "logs.conf")
		writeIncludeTestFile(t, included, "access_log /etc/cron.d/x;\n")
		nginxConf := filepath.Join(confDir, "nginx.conf")
		content := "http { include conf.d/*.conf; }\n"

		err := ValidateConfigFile(nginxConf, content)
		requireStepUpRestricted(t, err, "access_log")
		cosyErr, _ := errors.AsType[*cosy.Error](err)
		if !isCosyError(cosyErr, ErrIncludedDirectiveNotAllowed) || cosyErr.Params[0] != included {
			t.Fatalf("expected the included file to be named, got %v", err)
		}
		if err := ValidateConfigFileWithRestricted(nginxConf, content, true); err != nil {
			t.Fatalf("step-up save rejected: %v", err)
		}
		found, complete := FindRestrictedDirectives(nginxConf, content)
		if !complete || len(found) != 1 || found[0] != (RestrictedDirective{Directive: "access_log", File: included}) {
			t.Fatalf("confirmation lists %v (complete=%v)", found, complete)
		}
	})
}

// On a case-sensitive filesystem a differently cased spelling names another
// directory, so it must not match an allowed one: proxy_temp_path would have
// the root master create it next to the allowed directory and hand it to the
// worker user. Only where the target's own filesystem folds case, as on
// macOS and Windows, is it the allowed directory itself. The target report
// stands for a Linux container or SSH host, which never folds case.
func TestWriteAllowlistDoesNotFoldCaseOnCaseSensitiveTargets(t *testing.T) {
	forEachTargetView(t, func(t *testing.T) {
		confDir := useDataValidationRoot(t)
		layout := useNginxModulesLayout(t)
		nginxConf := filepath.Join(confDir, "nginx.conf")
		allowNginxWriteDirs(t, filepath.Join(layout.base, "wwwlogs"))
		variant := filepath.Join(layout.base, "WWWLOGS")
		foldsCase := targetFilesystemMatchesNginx() && targetFoldsCase()

		for directive, path := range map[string]string{
			"proxy_temp_path": variant,
			"error_log":       filepath.Join(variant, "x.log"),
		} {
			err := ValidateConfigFile(nginxConf, directive+" "+path+";\n")
			if foldsCase {
				if err != nil {
					t.Fatalf("%s %s rejected where the filesystem folds case: %v", directive, path, err)
				}
				continue
			}
			requireWritePathRestricted(t, err, directive, path)
		}
		if err := ValidateConfigFile(nginxConf, "error_log "+filepath.Join(layout.base, "wwwlogs", "x.log")+";\n"); err != nil {
			t.Fatalf("allowed directory rejected: %v", err)
		}
	})
}

// A configure argument at the top level of the prefix, such as
// --error-log-path=error.log, or one climbing out of it, lies in a directory
// that holds the prefix. Its directory must not become an allowed one, or
// every file below the prefix, /usr in builds such as Gentoo's, would be.
func TestConfigureArgsNeverAllowThePrefix(t *testing.T) {
	forEachTargetView(t, func(t *testing.T) {
		confDir := useDataValidationRoot(t)
		layout := useNginxModulesLayout(t)
		nginxConf := filepath.Join(confDir, "nginx.conf")
		useNginxConfigureArgs(t, map[string]string{
			"--error-log-path":             "error.log",
			"--http-client-body-temp-path": "client_body_temp",
			"--http-proxy-temp-path":       "../proxy_temp",
			"--http-log-path":              filepath.Join(layout.prefix, "access.log"),
		})

		for _, path := range []string{
			"html/x.log",
			"x.log",
			filepath.Join(layout.prefix, "sbin", "x"),
			filepath.Join(filepath.Dir(layout.prefix), "x.log"),
		} {
			requireWritePathRestricted(t, ValidateConfigFile(nginxConf, "access_log "+path+";\n"), "access_log", path)
		}
		for _, statement := range []string{"access_log logs/x.log;", "client_body_temp_path client_body_temp;"} {
			if err := ValidateConfigFile(nginxConf, statement+"\n"); err != nil {
				t.Fatalf("%s rejected: %v", statement, err)
			}
		}
	})
}
