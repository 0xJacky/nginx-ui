package config

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/nginx"
)

// useNginxModulesOwnerUID makes uid the owner the modules directory must
// have for its files to be trusted, until the test ends.
func useNginxModulesOwnerUID(t *testing.T, uid int) {
	t.Helper()
	nginxPathLayoutMutex.Lock()
	previous := nginxModulesOwnerUID
	nginxModulesOwnerUID = uid
	nginxPathLayoutMutex.Unlock()
	t.Cleanup(func() {
		nginxPathLayoutMutex.Lock()
		nginxModulesOwnerUID = previous
		nginxPathLayoutMutex.Unlock()
	})
}

// shallowSymlinkTree builds <top>/var/run -> <top>/run, as /var/run -> /run
// on most distributions, and returns a spelling of each path that climbs out
// of that symlink with "..". Read lexically it names a path below <top>/var;
// the kernel follows the symlink first and reaches the path itself.
func shallowSymlinkTree(t *testing.T) (top string, via func(path string) string) {
	t.Helper()
	top = t.TempDir()
	for _, dir := range []string{"var", "run"} {
		if err := os.MkdirAll(filepath.Join(top, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(top, "run"), filepath.Join(top, "var", "run")); err != nil {
		t.Fatal(err)
	}
	return top, func(path string) string {
		relative, err := filepath.Rel(top, path)
		if err != nil {
			t.Fatal(err)
		}
		return filepath.Join(top, "var", "run") + "/../" + filepath.ToSlash(relative)
	}
}

// A ".." after a symlink to a shallower directory escapes a lexical
// comparison, so where paths are compared lexically every write path holding
// ".." needs the step-up. Each case names a protected directory only once
// the symlink is followed.
func TestDotDotWritePathsAfterShallowSymlinkAreRestricted(t *testing.T) {
	forEachTargetView(t, func(t *testing.T) {
		confDir := useDataValidationRoot(t)
		layout := useNginxModulesLayout(t)
		_, via := shallowSymlinkTree(t)
		site := filepath.Join(confDir, "sites-available", "stage")
		nginxConf := filepath.Join(confDir, "nginx.conf")

		for name, tc := range map[string]struct {
			file, directive, content string
		}{
			"access_log into modules-enabled": {
				site, "access_log", stagingSite(via(filepath.Join(confDir, "modules-enabled", "zz.conf"))),
			},
			"access_log with variable": {
				site, "access_log", stagingSite(via(confDir) + "/modules-enabled/$host.conf"),
			},
			"client_body_temp_path onto modules dir": {
				nginxConf, "client_body_temp_path", "http { client_body_temp_path " + via(layout.modulesDir) + "; }\nevents {}\n",
			},
			"proxy_temp_path onto conf dir": {
				nginxConf, "proxy_temp_path", "http { proxy_temp_path " + via(confDir) + "; }\nevents {}\n",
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
	})
}

// Alpine's prefix is /var/lib/nginx with logs -> /var/log/nginx, so
// "logs/../../../etc/nginx/..." leaves through the symlink's target.
func TestRelativeDotDotWritePathThroughPrefixSymlinkIsRestricted(t *testing.T) {
	forEachTargetView(t, func(t *testing.T) {
		confDir := useDataValidationRoot(t)
		layout := useNginxModulesLayout(t)
		top := t.TempDir()
		prefix := filepath.Join(top, "var", "lib", "nginx")
		logs := filepath.Join(top, "var", "log", "nginx")
		for _, dir := range []string{prefix, logs} {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.Symlink(logs, filepath.Join(prefix, "logs")); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(SetNginxPathLayoutForTesting(prefix, layout.modulesDir))

		relative, err := filepath.Rel(top, filepath.Join(confDir, "modules", "zz.conf"))
		if err != nil {
			t.Fatal(err)
		}
		site := filepath.Join(confDir, "sites-available", "stage")
		content := stagingSite("logs/../../../" + filepath.ToSlash(relative))

		requireStepUpRestricted(t, ValidateConfigFile(site, content), "access_log")
		if err := ValidateConfigFileWithRestricted(site, content, true); err != nil {
			t.Fatalf("step-up save rejected: %v", err)
		}
		// The same prefix without ".." is an ordinary log location.
		if err := ValidateConfigFile(site, stagingSite("logs/access.log")); err != nil {
			t.Fatalf("plain relative log rejected: %v", err)
		}
	})
}

// Write paths without ".." keep their usual treatment in both views, and a
// ".." that stays clear of every protected directory is only restricted
// where it cannot be resolved.
func TestWritePathsWithoutDotDotStillPass(t *testing.T) {
	forEachTargetView(t, func(t *testing.T) {
		confDir := useDataValidationRoot(t)
		useNginxModulesLayout(t)
		logs := t.TempDir()
		allowNginxWriteDirs(t, logs)
		site := filepath.Join(confDir, "sites-available", "example.com")

		for _, content := range []string{
			"server { access_log " + filepath.Join(logs, "access.log") + "; }\n",
			"server { access_log " + filepath.Join(logs, "$host.log") + "; }\n",
			"server { error_log " + filepath.Join(logs, "error.log") + " warn; }\n",
			"server { access_log logs/access.log; }\n",
			"http { client_body_temp_path " + filepath.Join(logs, "client_temp") + " 1 2; }\n",
			"http { proxy_cache_path " + filepath.Join(logs, "cache") + " levels=1:2 keys_zone=c:10m; }\n",
		} {
			if err := ValidateConfigFile(site, content); err != nil {
				t.Fatalf("%q rejected: %v", content, err)
			}
		}
	})

	logs := t.TempDir()
	content := "server { access_log " + logs + "/../" + filepath.Base(logs) + "/access.log; }\n"
	t.Run("dot-dot/target filesystem", func(t *testing.T) {
		confDir := useDataValidationRoot(t)
		allowNginxWriteDirs(t, logs)
		if err := ValidateConfigFile(filepath.Join(confDir, "sites-available", "a"), content); err != nil {
			t.Fatalf("resolvable dot-dot rejected: %v", err)
		}
	})
	t.Run("dot-dot/target report", func(t *testing.T) {
		confDir := useDataValidationRoot(t)
		useRemoteTargetView(t)
		requireStepUpRestricted(t, ValidateConfigFile(filepath.Join(confDir, "sites-available", "a"), content), "access_log")
	})
}

// A temp or cache path pointed at the modules directory makes nginx chown it
// to the worker user, and the worker's request body files there then share
// the directory's owner. Only a modules directory owned by root is trusted,
// so once it belongs to anyone else no module in it loads without the
// step-up.
func TestModulesDirNotOwnedByRootIsNotTrusted(t *testing.T) {
	forEachTargetView(t, func(t *testing.T) {
		if runtime.GOOS == "windows" && targetFilesystemMatchesNginx() {
			t.Skip("Windows reports no owners")
		}
		confDir := useDataValidationRoot(t)
		layout := useNginxModulesLayout(t)
		writeTestModule(t, filepath.Join(layout.modulesDir, "0000000001"))
		nginxConf := filepath.Join(confDir, "nginx.conf")

		for _, name := range []string{"ngx_stream_module.so", "0000000001"} {
			content := "load_module " + filepath.Join(layout.modulesDir, name) + ";\nevents {}\n"
			if err := ValidateConfigFile(nginxConf, content); err != nil {
				t.Fatalf("%s in a modules directory owned by the trusted owner rejected: %v", name, err)
			}
		}

		// The test user stands in for root; any other owner is the worker.
		useNginxModulesOwnerUID(t, os.Getuid()+1)
		resetTargetModulesCache()
		for _, name := range []string{"ngx_stream_module.so", "0000000001"} {
			content := "load_module " + filepath.Join(layout.modulesDir, name) + ";\nevents {}\n"
			requireStepUpRestricted(t, ValidateConfigFile(nginxConf, content), "load_module")
			if err := ValidateConfigFileWithRestricted(nginxConf, content, true); err != nil {
				t.Fatalf("step-up save rejected: %v", err)
			}
		}
	})
}

// The target's report is held to the same owner: a modules directory it
// reports as chowned to the worker trusts none of its files.
func TestReportedModulesDirOwnedByWorkerIsNotTrusted(t *testing.T) {
	confDir := useDataValidationRoot(t)
	t.Cleanup(SetNginxPathLayoutForTesting("/usr/share/nginx", "/usr/lib/nginx/modules"))
	useNginxModulesOwnerUID(t, 0)
	previousMatches, previousInspect := targetFilesystemMatchesNginx, inspectTargetModules
	t.Cleanup(func() {
		targetFilesystemMatchesNginx, inspectTargetModules = previousMatches, previousInspect
		resetTargetModulesCache()
	})
	resetTargetModulesCache()
	targetFilesystemMatchesNginx = func() bool { return false }
	useLocalTargetPathResolver(t)
	inspectTargetModules = func(string, []string) (nginx.ModulesInspection, error) {
		return nginx.ModulesInspection{
			Dir:     "/usr/lib/nginx/modules",
			Aliases: map[string]string{"/usr/share/nginx/modules": "/usr/lib/nginx/modules"},
			Entries: map[string]nginx.ModulesEntry{
				"/usr/lib/nginx/modules":                      {Kind: nginx.ModulesEntryDir, UID: 33, Perm: 0o755},
				"/usr/lib/nginx/modules/ngx_stream_module.so": {Kind: nginx.ModulesEntryFile, UID: 0, Perm: 0o644},
				"/usr/lib/nginx/modules/0000000001":           {Kind: nginx.ModulesEntryFile, UID: 33, Perm: 0o600},
			},
		}, nil
	}

	nginxConf := filepath.Join(confDir, "nginx.conf")
	for _, name := range []string{"ngx_stream_module.so", "0000000001"} {
		requireStepUpRestricted(t, ValidateConfigFile(nginxConf, "load_module /usr/lib/nginx/modules/"+name+";\nevents {}\n"), "load_module")
	}
}
