package config

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/nginx"
)

// skipWithoutPOSIXPaths skips where nginx-ui's own paths are not POSIX ones,
// so a temp directory cannot stand in for a path below /.
func skipWithoutPOSIXPaths(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("process-relative paths are POSIX paths")
	}
}

// processRelativeWriteCases are write statements whose path, as written,
// leads through a magic link of /proc or /dev. Whoever resolves it, nginx-ui,
// a `docker exec` shell, an SSH session or an SFTP server, follows that link
// in its own process, while root nginx opens it in its master, usually from
// "/": /proc/self/cwd<dir> is <dir> for nginx and something harmless for
// the resolver.
func processRelativeWriteCases(confDir string, layout nginxModulesTestLayout) map[string]struct {
	file, directive, content string
} {
	site := filepath.Join(confDir, "sites-available", "x")
	nginxConf := filepath.Join(confDir, "nginx.conf")
	confD := filepath.Join(confDir, "conf.d")
	prefixDepth := len(splitPathComponents(layout.prefix))

	return map[string]struct {
		file, directive, content string
	}{
		"access_log into the modules dir through /proc/self/cwd": {
			site, "access_log", stagingSite("/proc/self/cwd" + layout.modulesDir + "/evil.so"),
		},
		"access_log into conf.d through /proc/self/cwd": {
			site, "access_log", stagingSite("/proc/self/cwd" + confD + "/evil.conf"),
		},
		"client_body_temp_path onto the modules dir through /proc/self/cwd": {
			nginxConf, "client_body_temp_path", "http { client_body_temp_path /proc/self/cwd" + layout.modulesDir + "; }\nevents {}\n",
		},
		"access_log through /proc/self/root": {
			site, "access_log", stagingSite("/proc/self/root" + confD + "/evil.conf"),
		},
		"access_log through /proc/thread-self/cwd": {
			site, "access_log", stagingSite("/proc/thread-self/cwd" + confD + "/evil.conf"),
		},
		"access_log through /proc/1/cwd": {
			site, "access_log", stagingSite("/proc/1/cwd" + confD + "/evil.conf"),
		},
		"error_log through /proc/self/fd": {
			nginxConf, "error_log", "error_log /proc/self/fd/3;\nevents {}\n",
		},
		"access_log to /dev/fd/3":      {site, "access_log", stagingSite("/dev/fd/3")},
		"access_log to /dev/stdin":     {site, "access_log", stagingSite("/dev/stdin")},
		"access_log below /dev/stdout": {site, "access_log", stagingSite("/dev/stdout/x")},
		"access_log with a variable below /proc/self/cwd": {
			site, "access_log", stagingSite("/proc/self/cwd" + layout.modulesDir + "/$host.so"),
		},
		"proxy_temp_path in /sys": {
			nginxConf, "proxy_temp_path", "http { proxy_temp_path /sys/kernel/x; }\nevents {}\n",
		},
		"relative access_log climbing to /proc": {
			site, "access_log", stagingSite(strings.Repeat("../", prefixDepth) + "proc/self/cwd" + confD + "/evil.conf"),
		},
		"access_log with dot segments into /proc": {
			site, "access_log", stagingSite("/dev/../proc/./self/cwd" + confD + "/evil.conf"),
		},
	}
}

// Every write statement naming a path through /proc, /sys or /dev, other
// than /dev/stdout, /dev/stderr and /dev/null, needs the step-up in both
// target views, whatever the resolver reports for it.
func TestProcessRelativeWritePathsAreRestricted(t *testing.T) {
	skipWithoutPOSIXPaths(t)
	forEachTargetView(t, func(t *testing.T) {
		confDir := useDataValidationRoot(t)
		layout := useNginxModulesLayout(t)
		for name, tc := range processRelativeWriteCases(confDir, layout) {
			t.Run(name, func(t *testing.T) {
				requireStepUpRestricted(t, ValidateConfigFile(tc.file, tc.content), tc.directive)
				requireStepUpRestricted(t, ValidateConfigContent(tc.content), tc.directive)
				if err := ValidateConfigFileWithRestricted(tc.file, tc.content, true); err != nil {
					t.Fatalf("step-up save rejected: %v", err)
				}
			})
		}
	})
}

// include and load_module through /proc or /dev are judged the same way:
// nginx would read or dlopen what its own process finds there.
func TestProcessRelativeIncludeAndModulePathsAreRestricted(t *testing.T) {
	skipWithoutPOSIXPaths(t)
	forEachTargetView(t, func(t *testing.T) {
		confDir := useDataValidationRoot(t)
		layout := useNginxModulesLayout(t)
		nginxConf := filepath.Join(confDir, "nginx.conf")
		writeIncludeTestFile(t, filepath.Join(confDir, "x.conf"), "# empty\n")

		for name, tc := range map[string]struct{ directive, content string }{
			"include through /proc/self/cwd": {"include", "include /proc/self/cwd" + confDir + "/x.conf;\nevents {}\n"},
			"include glob through /proc/self/root": {
				"include", "include /proc/self/root" + confDir + "/*.conf;\nevents {}\n",
			},
			"include through /proc/1/root": {"include", "include /proc/1/root" + confDir + "/x.conf;\nevents {}\n"},
			"include of /dev/fd/3":         {"include", "include /dev/fd/3;\nevents {}\n"},
			"include of /dev/stdin":        {"include", "include /dev/stdin;\nevents {}\n"},
			"load_module through /proc/self/root": {
				"load_module", "load_module /proc/self/root" + layout.modulesDir + "/ngx_stream_module.so;\nevents {}\n",
			},
			"load_module through /proc/self/cwd": {
				"load_module", "load_module /proc/self/cwd" + layout.modulesDir + "/ngx_stream_module.so;\nevents {}\n",
			},
			"load_module of /dev/fd/3": {"load_module", "load_module /dev/fd/3;\nevents {}\n"},
		} {
			t.Run(name, func(t *testing.T) {
				requireStepUpRestricted(t, ValidateConfigFile(nginxConf, tc.content), tc.directive)
				// A step-up save still has nginx-ui read what an include
				// names, which for these devices depends on nginx-ui's own
				// file descriptors, so only load_module is checked there.
				if tc.directive != "load_module" {
					return
				}
				if err := ValidateConfigFileWithRestricted(nginxConf, tc.content, true); err != nil {
					t.Fatalf("step-up save rejected: %v", err)
				}
			})
		}

		// The installed module spelled plainly still loads without the
		// step-up.
		plain := "load_module " + layout.modulesDir + "/ngx_stream_module.so;\nevents {}\n"
		if err := ValidateConfigFile(nginxConf, plain); err != nil {
			t.Fatalf("installed module rejected: %v", err)
		}
	})
}

// useRootSymlink places <base>/up, a symlink to "/". A path through it climbs
// into /proc only after resolution, so the resolution itself must refuse it.
func useRootSymlink(t *testing.T, layout nginxModulesTestLayout) string {
	t.Helper()
	up := filepath.Join(layout.base, "up")
	if err := os.Symlink("/", up); err != nil {
		t.Fatal(err)
	}
	return up
}

// A path that reaches /proc through a symlink rather than as written is
// refused as well: locally the resolution stops at /proc, and on the target
// the report runs from "/" and a result in /proc is refused.
func TestSymlinkIntoProcIsRestricted(t *testing.T) {
	skipWithoutPOSIXPaths(t)
	forEachTargetView(t, func(t *testing.T) {
		confDir := useDataValidationRoot(t)
		layout := useNginxModulesLayout(t)
		up := useRootSymlink(t, layout)
		site := filepath.Join(confDir, "sites-available", "x")
		logs := filepath.Join(layout.base, "var", "log", "nginx")
		if err := os.MkdirAll(logs, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("/proc/1/fd/1", filepath.Join(logs, "pid1.log")); err != nil {
			t.Fatal(err)
		}

		for name, target := range map[string]string{
			"through a symlink to /":        up + "/proc/self/cwd" + confDir + "/conf.d/evil.conf",
			"log symlinked to /proc/1/fd/1": filepath.Join(logs, "pid1.log"),
		} {
			t.Run(name, func(t *testing.T) {
				requireStepUpRestricted(t, ValidateConfigFile(site, stagingSite(target)), "access_log")
			})
		}

		requireRefused(t, ValidateConfigWritePath(up+"/proc/self/cwd"+layout.modulesDir+"/x.so"),
			ErrPathIsProcessRelative, ErrPathInNginxModulesDir)
	})
}

// nginx-ui's own writes refuse a path through /proc, /sys or /dev outright.
func TestProcessRelativeConfigWritePathsAreRefused(t *testing.T) {
	skipWithoutPOSIXPaths(t)
	forEachTargetView(t, func(t *testing.T) {
		confDir := useDataValidationRoot(t)
		layout := useNginxModulesLayout(t)
		for _, path := range []string{
			"/proc/self/cwd" + confDir + "/conf.d/x.conf",
			"/proc/self/cwd" + layout.modulesDir + "/x.so",
			"/proc/self/root" + confDir + "/x.conf",
			"/proc/thread-self/cwd" + confDir + "/x.conf",
			"/proc/1/cwd" + confDir + "/x.conf",
			"/dev/fd/3",
			"/sys/kernel/x",
			"/dev/../proc/self/cwd" + confDir + "/x.conf",
		} {
			requireRefused(t, ValidateConfigWritePath(path), ErrPathIsProcessRelative)
		}
		if err := ValidateConfigWritePath(filepath.Join(confDir, "conf.d", "x.conf")); err != nil {
			t.Fatalf("plain write into the configuration directory refused: %v", err)
		}
	})
}

// useStockNginxLogs lays out /var/log/nginx the way the official nginx image
// does, with access.log -> /dev/stdout and error.log -> /dev/stderr, plus a
// log that reaches /dev/stdout through a second, relative symlink.
func useStockNginxLogs(t *testing.T, layout nginxModulesTestLayout) string {
	t.Helper()
	logs := filepath.Join(layout.base, "var", "log", "nginx")
	if err := os.MkdirAll(logs, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, target := range map[string]string{
		"access.log":  "/dev/stdout",
		"error.log":   "/dev/stderr",
		"null.log":    "/dev/null",
		"chained.log": "access.log",
	} {
		if err := os.Symlink(target, filepath.Join(logs, name)); err != nil {
			t.Fatal(err)
		}
	}
	return logs
}

// The official nginx image logs to /dev/stdout and /dev/stderr through its
// /var/log/nginx symlinks, and configurations name those devices directly
// too. Both keep validating without the step-up in both target views, even
// though the devices lead into /proc/self/fd of whoever resolves them.
func TestStockNginxImageLogsStayUnrestricted(t *testing.T) {
	skipWithoutPOSIXPaths(t)
	forEachTargetView(t, func(t *testing.T) {
		confDir := useDataValidationRoot(t)
		layout := useNginxModulesLayout(t)
		logs := useStockNginxLogs(t, layout)
		writeIncludeTestFile(t, filepath.Join(confDir, "mime.types"), "types { text/html html; }\n")
		writeIncludeTestFile(t, filepath.Join(confDir, "conf.d", "default.conf"), strings.Join([]string{
			"server {",
			"    listen 80;",
			"    server_name localhost;",
			"    location / { root /usr/share/nginx/html; index index.html; }",
			"}",
		}, "\n")+"\n")

		nginxConf := filepath.Join(confDir, "nginx.conf")
		content := strings.Join([]string{
			"user  nginx;",
			"worker_processes  auto;",
			"error_log  " + logs + "/error.log notice;",
			"error_log  /var/log/nginx/error.log notice;",
			"error_log  /dev/stderr;",
			"pid        /run/nginx.pid;",
			"events { worker_connections  1024; }",
			"http {",
			"    include       " + confDir + "/mime.types;",
			"    default_type  application/octet-stream;",
			`    log_format  main  '$remote_addr - $remote_user [$time_local] "$request" '`,
			`                      '$status $body_bytes_sent "$http_referer" '`,
			`                      '"$http_user_agent" "$http_x_forwarded_for"';`,
			"    access_log  " + logs + "/access.log  main;",
			"    access_log  " + logs + "/chained.log  main;",
			"    access_log  " + logs + "/null.log;",
			"    access_log  /var/log/nginx/access.log  main;",
			"    access_log  /dev/stdout  main;",
			"    access_log  /dev/null;",
			"    sendfile        on;",
			"    keepalive_timeout  65;",
			"    include " + confDir + "/conf.d/*.conf;",
			"}",
		}, "\n") + "\n"

		if err := ValidateConfigFile(nginxConf, content); err != nil {
			t.Fatalf("stock nginx.conf needs the step-up: %v", err)
		}
		if err := ValidateConfigContent(content); err != nil {
			t.Fatalf("stock nginx.conf content needs the step-up: %v", err)
		}

		policy := nginxPathPolicy{}
		resolved, ok := policy.resolveTarget(filepath.Join(logs, "chained.log"), true)
		if !ok || resolved != "/dev/stdout" {
			t.Fatalf("chained log resolved to %q (%v), want /dev/stdout", resolved, ok)
		}
	})
}

// The reviewer's probe: the target resolves /proc/self/cwd in the report
// shell's own working directory, here /root as with `docker run -w /root` or
// an SSH session in the user's home, so the resolution lands somewhere
// harmless. The path as written still needs the step-up.
func TestProcSelfCwdResolvedInTheReportShellIsRestricted(t *testing.T) {
	skipWithoutPOSIXPaths(t)
	confDir := useDataValidationRoot(t)
	layout := useNginxModulesLayout(t)
	useRemoteTargetView(t)
	previous := resolveTargetPaths
	resolveTargetPaths = func(paths []string) (map[string]nginx.ResolvedTargetPath, error) {
		out := map[string]nginx.ResolvedTargetPath{}
		var rest []string
		for _, p := range paths {
			if strings.HasPrefix(p, "/proc/self/cwd/") {
				out[p] = nginx.ResolvedTargetPath{Path: "/root/" + strings.TrimPrefix(p, "/proc/self/cwd/")}
				continue
			}
			rest = append(rest, p)
		}
		resolved, err := previous(rest)
		for k, v := range resolved {
			out[k] = v
		}
		return out, err
	}
	t.Cleanup(func() { resolveTargetPaths = previous })

	for _, target := range []string{
		filepath.Join(layout.modulesDir, "evil.so"),
		filepath.Join(confDir, "conf.d", "evil.conf"),
	} {
		content := "server { listen 80; access_log /proc/self/cwd" + target + "; }\n"
		requireStepUpRestricted(t, ValidateConfigFile(filepath.Join(confDir, "sites-available", "x"), content), "access_log")
		requireStepUpRestricted(t, ValidateConfigContent(content), "access_log")

		content = "http { client_body_temp_path /proc/self/cwd" + filepath.Dir(target) + "; }\n"
		requireStepUpRestricted(t, ValidateConfigContent(content), "client_body_temp_path")
	}
}
