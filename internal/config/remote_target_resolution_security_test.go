package config

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/nginx"
)

// useMergedUsr links <base>/lib to usr/lib, as on Debian 12 and later,
// Ubuntu, Fedora, RHEL and the official nginx Docker image, and returns the
// modules directory spelled through that alias.
func useMergedUsr(t *testing.T, layout nginxModulesTestLayout) string {
	t.Helper()
	if err := os.Symlink(filepath.Join("usr", "lib"), filepath.Join(layout.base, "lib")); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(layout.base, "lib", "nginx", "modules")
}

// A write path spelled through the merged-/usr alias of the modules
// directory reaches it: root nginx would create a root owned file there that
// a later load_module trusts. The target resolves the alias in both views.
func TestMergedUsrAliasWritesAreRestricted(t *testing.T) {
	forEachTargetView(t, func(t *testing.T) {
		confDir := useDataValidationRoot(t)
		layout := useNginxModulesLayout(t)
		alias := useMergedUsr(t, layout)
		site := filepath.Join(confDir, "sites-available", "stage")
		nginxConf := filepath.Join(confDir, "nginx.conf")

		for name, tc := range map[string]struct {
			file, directive, content string
		}{
			"access_log raw request body": {
				site, "access_log",
				"log_format raw escape=none '$request_body';\nserver { access_log " + alias + "/zz.so raw; }\n",
			},
			"access_log with variable": {site, "access_log", stagingSite(alias + "/$host.so")},
			"access_log relative to alias": {
				site, "access_log", stagingSite(filepath.Join(layout.base, "lib", "nginx") + "/modules/zz.so"),
			},
			"error_log": {nginxConf, "error_log", "error_log " + alias + "/zz.so;\nevents {}\n"},
			"client_body_temp_path": {
				nginxConf, "client_body_temp_path", "http { client_body_temp_path " + alias + "; }\nevents {}\n",
			},
			"proxy_cache_path below the alias": {
				nginxConf, "proxy_cache_path", "http { proxy_cache_path " + alias + "/cache keys_zone=c:1m; }\nevents {}\n",
			},
			"temp path onto an ancestor through the alias": {
				nginxConf, "proxy_temp_path", "http { proxy_temp_path " + filepath.Join(layout.base, "lib", "nginx") + "; }\nevents {}\n",
			},
		} {
			t.Run(name, func(t *testing.T) {
				requireStepUpRestricted(t, ValidateConfigFile(tc.file, tc.content), tc.directive)
				requireStepUpRestricted(t, ValidateConfigContent(tc.content), tc.directive)
				if err := ValidateConfigFileWithRestricted(tc.file, tc.content, true); err != nil {
					t.Fatalf("step-up save rejected: %v", err)
				}
			})
		}

		// nginx-ui's own writes through the alias are refused as well.
		requireCosyError(t, ValidateConfigWritePath(alias+"/x.conf"), ErrPathInNginxModulesDir)
		requireCosyError(t, ValidateConfigWritePath(filepath.Join(layout.base, "lib", "nginx")), ErrPathHoldsNginxModulesDir)
	})
}

// An include whose directory lies in a trusted one as written but leads
// elsewhere through a symlink reads whatever is there, such as a log nginx
// fills with request data. Spelled through an alias into a trusted
// directory, it stays trusted.
func TestIncludeThroughAliasIsJudgedByItsTarget(t *testing.T) {
	forEachTargetView(t, func(t *testing.T) {
		confDir := useDataValidationRoot(t)
		layout := useNginxModulesLayout(t)
		available := filepath.Join(layout.base, "usr", "share", "nginx", "modules-available")
		useTrustedIncludeDirs(t, available)
		writeIncludeTestFile(t, filepath.Join(available, "mod-stream.conf"), "load_module modules/ngx_stream_module.so;\n")
		logs := filepath.Join(layout.base, "var", "log", "nginx")
		if err := os.MkdirAll(logs, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(logs, filepath.Join(available, "logs")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("usr/share", filepath.Join(layout.base, "share")); err != nil {
			t.Fatal(err)
		}
		nginxConf := filepath.Join(confDir, "nginx.conf")

		for _, pattern := range []string{
			filepath.Join(available, "logs") + "/*.log",
			filepath.Join(available, "logs", "access.log"),
			filepath.Join(layout.base, "share", "nginx", "modules-available", "logs") + "/*.log",
		} {
			requireStepUpRestricted(t, ValidateConfigFile(nginxConf, "include "+pattern+";\nevents {}\n"), "include")
		}

		trusted := filepath.Join(layout.base, "share", "nginx", "modules-available") + "/*.conf"
		if err := ValidateConfigFile(nginxConf, "include "+trusted+";\nevents {}\n"); err != nil {
			t.Fatalf("include of a trusted directory through an alias rejected: %v", err)
		}
	})
}

// A path the target cannot resolve, a failed report and a malformed one all
// fail closed: every write and include statement needs the step-up. nginx-ui's
// own writes fall back to the lexical check, so the step-up can still save.
func TestRemotePathResolutionFailureIsRestricted(t *testing.T) {
	for name, resolve := range map[string]func([]string) (map[string]nginx.ResolvedTargetPath, error){
		"report fails": func([]string) (map[string]nginx.ResolvedTargetPath, error) {
			return nil, errors.New("container is gone")
		},
		"report is empty": func([]string) (map[string]nginx.ResolvedTargetPath, error) {
			return map[string]nginx.ResolvedTargetPath{}, nil
		},
		"report is malformed": func(paths []string) (map[string]nginx.ResolvedTargetPath, error) {
			return nginx.ResolveTargetPathsVia(func(context.Context, string) (string, error) {
				return "R\t1\t0\t/var/log/nginx\nR\t2\tx\t/etc/nginx\t.\nR\t1\t0\tvar/log\t.\n", nil
			}, paths)
		},
	} {
		t.Run(name, func(t *testing.T) {
			confDir := useDataValidationRoot(t)
			useNginxModulesLayout(t)
			useRemoteTargetView(t)
			previous := resolveTargetPaths
			resolveTargetPaths = resolve
			t.Cleanup(func() { resolveTargetPaths = previous })

			site := filepath.Join(confDir, "sites-available", "example.com")
			nginxConf := filepath.Join(confDir, "nginx.conf")
			if err := ValidateConfigFile(site, "server { listen 80; }\n"); err != nil {
				t.Fatalf("plain site refused while the target report is unavailable: %v", err)
			}
			if err := ValidateConfigWritePath(filepath.Join(confDir, "conf.d")); err != nil {
				t.Fatalf("mkdir in the config directory refused while the target report is unavailable: %v", err)
			}
			requireRefused(t, ValidateConfigWritePath(filepath.Join(confDir, "sites-available")+"/../x.conf"), ErrPathNotResolvedOnNginxTarget)
			requireStepUpRestricted(t, ValidateConfigContent("server { access_log /var/log/nginx/access.log; }\n"), "access_log")
			requireStepUpRestricted(t, ValidateConfigContent("http { client_body_temp_path /var/cache/nginx/client_temp; }\n"), "client_body_temp_path")
			requireStepUpRestricted(t, ValidateConfigContent("http { include "+confDir+"/conf.d/*.conf; }\n"), "include")
			logs := "events {}\nhttp { access_log /var/log/nginx/access.log; }\n"
			requireStepUpRestricted(t, ValidateConfigFile(nginxConf, logs), "access_log")
			if err := ValidateConfigFileWithRestricted(nginxConf, logs, true); err != nil {
				t.Fatalf("step-up save refused while the target report is unavailable: %v", err)
			}
		})
	}
}

// nginxQuote writes s as one double-quoted nginx word.
func nginxQuote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

// Shell syntax in a path is only data on its way to the target, and a path
// that cannot be passed there unambiguously is not resolved.
func TestRemotePathResolutionKeepsShellSyntaxInert(t *testing.T) {
	forEachTargetView(t, func(t *testing.T) {
		confDir := useDataValidationRoot(t)
		layout := useNginxModulesLayout(t)
		alias := useMergedUsr(t, layout)
		logs := t.TempDir()
		allowNginxWriteDirs(t, logs)
		// The report runs in the test's working directory, where a command
		// smuggled into a path would leave the marker.
		const marker = "pwned-by-write-path"
		t.Cleanup(func() { _ = os.Remove(marker) })
		nginxConf := filepath.Join(confDir, "nginx.conf")

		for _, name := range []string{
			`a'b"c`,
			"$(touch " + marker + ")",
			"`touch " + marker + "`",
			"x;touch " + marker + ";y",
			"x|touch " + marker + "&",
		} {
			outside := "http { client_body_temp_path " + nginxQuote(filepath.Join(logs, name)) + "; }\nevents {}\n"
			if err := ValidateConfigFile(nginxConf, outside); err != nil {
				t.Fatalf("temp path %q outside every protected directory rejected: %v", name, err)
			}
			inside := "http { client_body_temp_path " + nginxQuote(filepath.Join(alias, name)) + "; }\nevents {}\n"
			requireStepUpRestricted(t, ValidateConfigFile(nginxConf, inside), "client_body_temp_path")
		}
		if _, err := os.Lstat(marker); err == nil {
			t.Fatal("a path was run as a command")
		}

		// nginx reads "\n" in a quoted word as a line feed.
		content := `http { client_body_temp_path "` + logs + `/a\nb"; }` + "\nevents {}\n"
		err := ValidateConfigFile(nginxConf, content)
		if targetFilesystemMatchesNginx() {
			if err != nil {
				t.Fatalf("line feed in a local path rejected: %v", err)
			}
			return
		}
		requireStepUpRestricted(t, err, "client_body_temp_path")
	})
}

// The stock layouts keep saving without the step-up in the target report
// view, and one save asks the target a single time however many files it
// includes.
func TestRemoteStockConfigsResolveInOneReport(t *testing.T) {
	confDir := useDataValidationRoot(t)
	layout := useNginxModulesLayout(t)
	useMergedUsr(t, layout)
	useRemoteTargetView(t)
	reports := useLocalTargetPathResolver(t)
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
	writeIncludeTestFile(t, filepath.Join(confDir, "conf.d", "default.conf"), "server { listen 80; access_log /var/log/nginx/host.access.log main; }\n")
	writeIncludeTestFile(t, filepath.Join(confDir, "sites-enabled", "default"), debianDefaultSite)
	nginxConf := filepath.Join(confDir, "nginx.conf")

	for name, content := range map[string]string{
		"nginx.org image": nginxOrgDockerConf,
		"debian":          ubuntuNginxConf,
		"logs":            "pid /run/nginx.pid;\nerror_log /var/log/nginx/error.log;\nevents {}\nhttp { access_log /var/log/nginx/$host.log; client_body_temp_path /var/cache/nginx/client_temp; }\n",
	} {
		t.Run(name, func(t *testing.T) {
			content = strings.ReplaceAll(content, "/etc/nginx", confDir)
			*reports = 0
			if err := ValidateConfigFile(nginxConf, content); err != nil {
				t.Fatalf("stock nginx.conf rejected: %v", err)
			}
			if *reports != 1 {
				t.Fatalf("one save asked the target %d times", *reports)
			}
			if found, complete := FindRestrictedDirectives(nginxConf, content); !complete || len(found) != 0 {
				t.Fatalf("stock nginx.conf offered for confirmation: %v (complete=%v)", found, complete)
			}
		})
	}
}

// nginx-ui's own write path is judged as given: a ".." after a symlink is
// followed where paths are resolved, refused where the target resolves
// them, and the cleaned spelling a caller may write to is checked too.
func TestConfigWritePathDotDotIsJudgedAsGiven(t *testing.T) {
	forEachTargetView(t, func(t *testing.T) {
		confDir := useDataValidationRoot(t)
		layout := useNginxModulesLayout(t)
		if err := os.MkdirAll(filepath.Join(layout.modulesDir, "sub"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(layout.modulesDir, "sub"), filepath.Join(confDir, "linked")); err != nil {
			t.Fatal(err)
		}

		// Where the target resolves paths, every ".." is refused before
		// anything else.
		want := ErrPathNotResolvedOnNginxTarget
		if targetFilesystemMatchesNginx() {
			want = ErrPathInNginxModulesDir
		}
		// The kernel reaches <modules>/x.conf, the cleaned spelling
		// <conf>/x.conf.
		requireCosyError(t, ValidateConfigWritePath(filepath.Join(confDir, "linked")+"/../x.conf"), want)
		// Cleaned, this lands in the modules directory.
		requireCosyError(t, ValidateConfigWritePath(filepath.Join(confDir, "missing")+"/../linked/x.conf"), want)
		requireCosyError(t, ValidateConfigWritePath(filepath.Join(confDir, "linked", "x.conf")), ErrPathInNginxModulesDir)

		plain := filepath.Join(confDir, "sites-available") + "/../conf.d/x.conf"
		err := ValidateConfigWritePath(plain)
		if targetFilesystemMatchesNginx() {
			if err != nil {
				t.Fatalf("resolvable dot-dot refused: %v", err)
			}
			return
		}
		requireCosyError(t, err, ErrPathNotResolvedOnNginxTarget)
	})
}

// A target without /bin/sh, such as a distroless or Chainguard nginx image,
// or with a readlink lacking -f, answers no report at all. Nothing is
// trusted then: every load_module, write and include statement needs the
// step-up, so a token, cluster sync or MCP cannot save one. nginx-ui's own
// writes, which every caller confines to the configuration directory, fall
// back to the lexical check: ".." is refused, and the protected directories
// and the "modules" aliases are compared as written.
func TestRemoteTargetWithoutShellKeepsStepUpSaves(t *testing.T) {
	for name, failure := range map[string]error{
		"no shell":         errors.New(`exec: "/bin/sh": stat /bin/sh: no such file or directory`),
		"readlink lacks f": nil,
	} {
		t.Run(name, func(t *testing.T) {
			confDir := useDataValidationRoot(t)
			layout := useNginxModulesLayout(t)
			useRemoteTargetView(t)
			previousInspect, previousResolve := inspectTargetModules, resolveTargetPaths
			inspectTargetModules = func(string, []string) (nginx.ModulesInspection, error) {
				if failure != nil {
					return nginx.ModulesInspection{}, failure
				}
				return nginx.ModulesInspection{}, nginx.ErrModulesDirNotInspected
			}
			resolveTargetPaths = func([]string) (map[string]nginx.ResolvedTargetPath, error) {
				if failure != nil {
					return nil, failure
				}
				return map[string]nginx.ResolvedTargetPath{}, nil
			}
			t.Cleanup(func() { inspectTargetModules, resolveTargetPaths = previousInspect, previousResolve })
			resetTargetModulesCache()

			site := filepath.Join(confDir, "sites-available", "example.com")
			for directive, content := range map[string]string{
				"access_log":            "server { listen 80; access_log /var/log/nginx/example.log; }\n",
				"client_body_temp_path": "server { listen 80; client_body_temp_path /var/cache/nginx/client_temp; }\n",
				"include":               "server { listen 80; include " + confDir + "/snippets/*.conf; }\n",
			} {
				requireStepUpRestricted(t, ValidateConfigFile(site, content), directive)
				if err := ValidateConfigFileWithRestricted(site, content, true); err != nil {
					t.Fatalf("%s: step-up save refused: %v", directive, err)
				}
			}
			nginxConf := filepath.Join(confDir, "nginx.conf")
			module := "load_module modules/ngx_stream_module.so;\nevents {}\n"
			requireStepUpRestricted(t, ValidateConfigFile(nginxConf, module), "load_module")
			if err := ValidateConfigFileWithRestricted(nginxConf, module, true); err != nil {
				t.Fatalf("step-up load_module refused: %v", err)
			}
			if err := ValidateConfigFile(site, "server { listen 80; }\n"); err != nil {
				t.Fatalf("plain site refused: %v", err)
			}

			for _, path := range []string{
				filepath.Join(confDir, "conf.d"),
				filepath.Join(confDir, "sites-available", "renamed.conf"),
				filepath.Join(confDir, "ssl", "example.com", "fullchain.cer"),
			} {
				if err := ValidateConfigWritePath(path); err != nil {
					t.Fatalf("%s refused: %v", path, err)
				}
			}
			for _, path := range []string{
				filepath.Join(layout.modulesDir, "x.conf"),
				filepath.Join(layout.prefix, "modules", "x.conf"),
				filepath.Join(confDir, "modules", "x.so"),
				"/usr/lib/nginx/modules/x.conf",
			} {
				requireCosyError(t, ValidateConfigWritePath(path), ErrPathInNginxModulesDir)
			}
			requireCosyError(t, ValidateConfigWritePath(filepath.Join(layout.base, "usr", "lib")), ErrPathHoldsNginxModulesDir)
			requireCosyError(t, ValidateConfigWritePath(filepath.Join(confDir, "conf.d")+"/../x.conf"), ErrPathNotResolvedOnNginxTarget)
		})
	}
}

// A report that resolves the configuration directory is available: a path
// it leaves out is still refused rather than judged as written.
func TestRemoteReportLeavingOutAPathRefusesIt(t *testing.T) {
	confDir := useDataValidationRoot(t)
	useRemoteTargetView(t)
	hidden := filepath.Join(confDir, "conf.d", "x.conf")
	previous := resolveTargetPaths
	resolveTargetPaths = func(paths []string) (map[string]nginx.ResolvedTargetPath, error) {
		resolved, err := nginx.ResolveTargetPathsVia(localShell, paths)
		delete(resolved, filepath.ToSlash(hidden))
		return resolved, err
	}
	t.Cleanup(func() { resolveTargetPaths = previous })

	requireCosyError(t, ValidateConfigWritePath(hidden), ErrPathNotResolvedOnNginxTarget)
	if err := ValidateConfigWritePath(filepath.Join(confDir, "conf.d", "y.conf")); err != nil {
		t.Fatalf("resolved path refused: %v", err)
	}
}
