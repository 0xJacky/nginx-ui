package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/uozi-tech/cosy"
)

// installedTestModules are the module files the fake modules directory holds,
// standing in for what distribution packages install.
var installedTestModules = []string{
	"ngx_stream_module.so",
	"ngx_rtmp_module.so",
	"ngx_http_geoip_module.so",
	"ngx_http_js_module.so",
	"ngx_stream_js_module.so",
	"ngx_http_perl_module.so",
}

type nginxModulesTestLayout struct {
	base       string
	prefix     string
	modulesDir string
}

// useNginxModulesLayout gives validation a Debian style nginx layout in a
// temp dir: the modules live in <base>/usr/lib/nginx/modules, and the prefix
// <base>/usr/share/nginx reaches them through a "modules" symlink, as
// /usr/share/nginx/modules does on Debian. Validation never asks the host's
// nginx for its layout while it is in place.
func useNginxModulesLayout(t *testing.T) nginxModulesTestLayout {
	t.Helper()
	base := t.TempDir()
	layout := nginxModulesTestLayout{
		base:       base,
		prefix:     filepath.Join(base, "usr", "share", "nginx"),
		modulesDir: filepath.Join(base, "usr", "lib", "nginx", "modules"),
	}
	for _, module := range installedTestModules {
		writeTestModule(t, filepath.Join(layout.modulesDir, module))
	}
	if err := os.MkdirAll(layout.prefix, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(layout.modulesDir, filepath.Join(layout.prefix, "modules")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(SetNginxPathLayoutForTesting(layout.prefix, layout.modulesDir))
	return layout
}

func writeTestModule(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("\x7fELF synthetic test module"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func requireStepUpRestricted(t *testing.T, err error, wantParam string) {
	t.Helper()
	requireRestrictedDirectiveError(t, err, wantParam)
	if _, ok := errors.AsType[*RestrictedDirectiveError](err); !ok {
		t.Fatalf("%s must be offered as a step-up, got %T", wantParam, err)
	}
}

func requireCosyError(t *testing.T, err error, want error) {
	t.Helper()
	cosyErr, ok := errors.AsType[*cosy.Error](err)
	if !ok {
		t.Fatalf("expected cosy error %v, got %v", want, err)
	}
	if !isCosyError(cosyErr, want) {
		t.Fatalf("expected %v, got %s:%d %v", want, cosyErr.Scope, cosyErr.Code, cosyErr.Params)
	}
}

// moduleLoadAttackCases returns load_module arguments that name a file nginx
// would dlopen from outside the modules directory. Every target exists, so
// nothing but the location decides.
func moduleLoadAttackCases(t *testing.T, confDir string, layout nginxModulesTestLayout) map[string]string {
	t.Helper()

	staged := filepath.Join(confDir, "staged", "0000000001")
	writeTestModule(t, staged)

	// A relative name resolves against the prefix, not the config directory.
	writeTestModule(t, filepath.Join(layout.prefix, "staged", "0000000001"))

	// "modules/.." leaves through the symlink the way the kernel walks it: to
	// the parent of the real modules directory, not back to the prefix.
	writeTestModule(t, filepath.Join(filepath.Dir(layout.modulesDir), "staged", "0000000001"))

	if err := os.Symlink(staged, filepath.Join(layout.modulesDir, "linked.so")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Dir(staged), filepath.Join(layout.modulesDir, "linked-dir")); err != nil {
		t.Fatal(err)
	}

	return map[string]string{
		"reported absolute path":          "/etc/nginx/staged/0000000001",
		"absolute path in config dir":     staged,
		"relative path outside":           "staged/0000000001",
		"relative dotdot escape":          "modules/../staged/0000000001",
		"absolute dotdot escape":          layout.modulesDir + "/../staged/0000000001",
		"symlink in modules dir":          "modules/linked.so",
		"symlinked directory":             filepath.Join(layout.modulesDir, "linked-dir", "0000000001"),
		"quoted outside path":             `"` + staged + `"`,
		"modules directory itself":        "modules",
		"missing file in modules dir":     "modules/ngx_missing_module.so",
		"escaped dotdot outside":          `modules/\.\./staged/0000000001`,
		"case-folded prefix escape":       "MODULES/../staged/0000000001",
		"second argument outside the dir": "modules/ngx_stream_module.so " + staged,
	}
}

func TestLoadModuleOutsideModulesDirIsRestricted(t *testing.T) {
	confDir := useDataValidationRoot(t)
	layout := useNginxModulesLayout(t)
	nginxConf := filepath.Join(confDir, "nginx.conf")

	for name, target := range moduleLoadAttackCases(t, confDir, layout) {
		t.Run(name, func(t *testing.T) {
			content := "load_module " + target + ";\nevents {}\n"
			requireStepUpRestricted(t, ValidateConfigFile(nginxConf, content), "load_module")
			requireStepUpRestricted(t, ValidateConfigFileWithRestricted(nginxConf, content, false), "load_module")
			requireStepUpRestricted(t, ValidateConfigContent(content), "load_module")
		})
	}
}

// An included file used to skip the load_module check entirely.
func TestIncludedLoadModuleOutsideModulesDirIsRestricted(t *testing.T) {
	confDir := useDataValidationRoot(t)
	layout := useNginxModulesLayout(t)
	nginxConf := filepath.Join(confDir, "nginx.conf")
	included := filepath.Join(confDir, "conf.d", "mod.conf")

	for name, target := range moduleLoadAttackCases(t, confDir, layout) {
		t.Run(name, func(t *testing.T) {
			writeIncludeTestFile(t, included, "load_module "+target+";\n")
			requireIncludedDirectiveError(t, ValidateConfigFile(nginxConf, "include conf.d/*.conf;\nevents {}\n"),
				[]string{included, "load_module"})
			requireStepUpRestricted(t, ValidateConfigFile(nginxConf, debianNginxConf(confDir)+"include "+included+";\n"), "load_module")
		})
	}

	// The same through a modules-enabled symlink, the way a distribution
	// enables a module.
	available := filepath.Join(confDir, "modules-available", "mod-evil.conf")
	writeIncludeTestFile(t, available, "load_module "+filepath.Join(confDir, "staged", "0000000001")+";\n")
	if err := os.MkdirAll(filepath.Join(confDir, "modules-enabled"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(available, filepath.Join(confDir, "modules-enabled", "50-mod-evil.conf")); err != nil {
		t.Fatal(err)
	}
	requireStepUpRestricted(t, ValidateConfigFile(nginxConf, debianNginxConf(confDir)), "load_module")
}

// Without a known modules directory nothing can be shown to be installed, so
// every load_module needs the step-up.
func TestLoadModuleFailsClosedWithoutModulesDir(t *testing.T) {
	confDir := useDataValidationRoot(t)
	t.Cleanup(SetNginxPathLayoutForTesting("", ""))
	nginxConf := filepath.Join(confDir, "nginx.conf")

	content := "load_module modules/ngx_stream_module.so;\nevents {}\n"
	requireStepUpRestricted(t, ValidateConfigFile(nginxConf, content), "load_module")
	if err := ValidateConfigFileWithRestricted(nginxConf, content, true); err != nil {
		t.Fatalf("a step-up save must still load modules: %v", err)
	}

	// Paths cannot point into an unknown directory, so they stay allowed.
	if err := ValidateConfigFile(nginxConf, "client_body_temp_path /var/cache/nginx/client_temp;\nevents {}\n"); err != nil {
		t.Fatalf("temp path rejected without a modules directory: %v", err)
	}
}

// writePathAttackStatements are statements that make nginx create files in
// the directory dir. The cache paths take their zone as an extra argument.
func writePathAttackStatements(dir string) map[string]string {
	statements := map[string]string{}
	for _, directive := range []string{
		"client_body_temp_path", "proxy_temp_path", "fastcgi_temp_path", "uwsgi_temp_path", "scgi_temp_path",
	} {
		statements[directive] = directive + " " + dir + "/tmp 1 2;"
	}
	for _, directive := range []string{"proxy_cache_path", "fastcgi_cache_path", "uwsgi_cache_path", "scgi_cache_path"} {
		statements[directive] = directive + " " + dir + "/cache levels=1:2 keys_zone=z:1m;"
	}
	for _, directive := range []string{
		"access_log", "error_log", "pid", "lock_file", "working_directory", "google_perftools_profiles",
		"proxy_store", "fastcgi_store", "uwsgi_store", "scgi_store",
	} {
		statements[directive] = directive + " " + dir + "/0000000001;"
	}
	return statements
}

func TestNginxWritePathsIntoModulesDirAreRestricted(t *testing.T) {
	confDir := useDataValidationRoot(t)
	layout := useNginxModulesLayout(t)
	nginxConf := filepath.Join(confDir, "nginx.conf")
	included := filepath.Join(confDir, "conf.d", "paths.conf")

	// The official nginx image links /etc/nginx/modules to the modules dir.
	if err := os.Symlink(layout.modulesDir, filepath.Join(confDir, "modules")); err != nil {
		t.Fatal(err)
	}

	spellings := map[string]string{
		"absolute":           layout.modulesDir,
		"relative to prefix": "modules",
		"conf dir symlink":   filepath.Join(confDir, "modules"),
		"dotdot into dir":    filepath.Join(confDir, "staged") + "/../modules",
		"case-folded":        filepath.Join(filepath.Dir(layout.modulesDir), "MODULES"),
		"trailing variable":  layout.modulesDir + "/$host",
	}

	for spelling, dir := range spellings {
		for directive, statement := range writePathAttackStatements(dir) {
			t.Run(spelling+"/"+directive, func(t *testing.T) {
				content := "http {\n    " + statement + "\n}\n"
				requireStepUpRestricted(t, ValidateConfigFile(nginxConf, content), directive)
				requireStepUpRestricted(t, ValidateConfigContent(content), directive)

				writeIncludeTestFile(t, included, statement+"\n")
				requireIncludedDirectiveError(t, ValidateConfigFile(nginxConf, "http { include conf.d/paths.conf; }\n"),
					[]string{included, directive})

				// An administrator who passed the step-up keeps full control.
				if err := ValidateConfigFileWithRestricted(nginxConf, content, true); err != nil {
					t.Fatalf("step-up save rejected: %v", err)
				}
			})
		}
	}
}

// nginx-ui's own writers must not place files in the modules directory either.
func TestConfigWritesIntoModulesDirAreRefused(t *testing.T) {
	confDir := useDataValidationRoot(t)
	layout := useNginxModulesLayout(t)
	if err := os.Symlink(layout.modulesDir, filepath.Join(confDir, "modules")); err != nil {
		t.Fatal(err)
	}

	targets := []string{
		filepath.Join(confDir, "modules", "evil.conf"),
		filepath.Join(confDir, "modules", "mime.types"),
		filepath.Join(confDir, "modules", "evil.pem"),
		filepath.Join(confDir, "modules", "sub", "evil.conf"),
	}
	// A local symlink out of the config directory was already refused as
	// leaving it; the modules check names the reason on every target
	// filesystem, including SFTP, where that local resolution sees nothing.
	refusals := []error{ErrPathInNginxModulesDir, ErrPathIsNotUnderTheNginxConfDir}
	for _, target := range targets {
		t.Run("symlink/"+filepath.Base(target), func(t *testing.T) {
			requireCosyError(t, ValidateConfigWritePath(target), ErrPathInNginxModulesDir)
			requireRefused(t, ValidateConfigFilename(target), refusals...)
			for _, allow := range []bool{false, true} {
				requireRefused(t, ValidateConfigFileWithRestricted(target, "events {}\n", allow), refusals...)
			}
		})
	}
	requireCosyError(t, ValidateConfigWritePath(filepath.Join(confDir, "modules", "newdir")), ErrPathInNginxModulesDir)
	requireCosyError(t, ValidateConfigWritePath(filepath.Join(confDir, "modules")), ErrPathInNginxModulesDir)

	// A build without --modules-path keeps its modules under the prefix,
	// which may be the config directory itself: nothing but the modules
	// check stands in the way there.
	modulesDir := filepath.Join(confDir, "modules-real")
	writeTestModule(t, filepath.Join(modulesDir, "ngx_stream_module.so"))
	t.Cleanup(SetNginxPathLayoutForTesting(confDir, modulesDir))
	for _, name := range []string{"x.conf", "mime.types", "a.pem", filepath.Join("sub", "x.conf")} {
		target := filepath.Join(modulesDir, name)
		t.Run("inside/"+name, func(t *testing.T) {
			requireCosyError(t, ValidateConfigFilename(target), ErrPathInNginxModulesDir)
			for _, allow := range []bool{false, true} {
				requireRefused(t, ValidateConfigFileWithRestricted(target, "events {}\n", allow), ErrPathInNginxModulesDir)
			}
		})
	}
}

// requireRefused checks that err is one of the want cosy errors and not a
// restricted directive the step-up could unlock.
func requireRefused(t *testing.T, err error, want ...error) {
	t.Helper()
	cosyErr, ok := errors.AsType[*cosy.Error](err)
	if !ok {
		t.Fatalf("expected a refusal, got %v", err)
	}
	if _, ok := errors.AsType[*RestrictedDirectiveError](err); ok {
		t.Fatal("a write into the modules dir must not be offered as a step-up")
	}
	for _, candidate := range want {
		if isCosyError(cosyErr, candidate) {
			return
		}
	}
	t.Fatalf("expected one of %v, got %s:%d %v", want, cosyErr.Scope, cosyErr.Code, cosyErr.Params)
}

func TestInstalledModulesLoadWithoutStepUp(t *testing.T) {
	confDir := useDataValidationRoot(t)
	layout := useNginxModulesLayout(t)
	nginxConf := filepath.Join(confDir, "nginx.conf")

	// A versioned module linked to another file of the modules dir.
	if err := os.Symlink("ngx_stream_module.so", filepath.Join(layout.modulesDir, "ngx_stream_module-1.so")); err != nil {
		t.Fatal(err)
	}

	for _, target := range []string{
		"modules/ngx_stream_module.so",
		`"modules/ngx_stream_module.so"`,
		filepath.Join(layout.modulesDir, "ngx_stream_module.so"),
		filepath.Join(layout.prefix, "modules", "ngx_http_geoip_module.so"),
		"modules/ngx_stream_module-1.so",
		"./modules/ngx_stream_module.so",
	} {
		t.Run(target, func(t *testing.T) {
			content := "load_module " + target + ";\nevents {}\n"
			if err := ValidateConfigFile(nginxConf, content); err != nil {
				t.Fatalf("installed module rejected: %v", err)
			}
			found, complete := FindRestrictedDirectives(nginxConf, content)
			if !complete || len(found) != 0 {
				t.Fatalf("installed module offered for confirmation: %v (complete=%v)", found, complete)
			}
		})
	}

	// The njs and Perl modules keep their restriction in the edited file.
	requireStepUpRestricted(t, ValidateConfigFile(nginxConf, "load_module modules/ngx_http_js_module.so;\nevents {}\n"), "load_module")
}

// Debian's libnginx-mod-* packages write relative names; RHEL style snippets
// name the modules directory absolutely. Both keep nginx.conf editable.
func TestDistroModuleSnippetsKeepPassing(t *testing.T) {
	confDir := useDataValidationRoot(t)
	layout := useNginxModulesLayout(t)
	enableDebianModule(t, confDir, "stream", "ngx_stream_module.so")
	enableDebianModule(t, confDir, "http-perl", "ngx_http_perl_module.so")
	writeIncludeTestFile(t, filepath.Join(confDir, "modules-enabled", "60-geoip.conf"),
		"load_module "+filepath.Join(layout.modulesDir, "ngx_http_geoip_module.so")+";\n")
	writeIncludeTestFile(t, filepath.Join(confDir, "sites-enabled", "default"), "server { listen 80; }\n")

	nginxConf := filepath.Join(confDir, "nginx.conf")
	if err := ValidateConfigFile(nginxConf, debianNginxConf(confDir)); err != nil {
		t.Fatalf("distro module snippets rejected: %v", err)
	}
	if found, complete := FindRestrictedDirectives(nginxConf, debianNginxConf(confDir)); !complete || len(found) != 0 {
		t.Fatalf("distro module snippets offered for confirmation: %v (complete=%v)", found, complete)
	}
}

// An administrator who passed the step-up may still load a module from
// anywhere, and the confirmation names it.
func TestStepUpAllowsModuleOutsideModulesDir(t *testing.T) {
	confDir := useDataValidationRoot(t)
	useNginxModulesLayout(t)
	nginxConf := filepath.Join(confDir, "nginx.conf")
	custom := filepath.Join(confDir, "custom", "ngx_custom_module.so")
	writeTestModule(t, custom)

	content := "load_module " + custom + ";\nevents {}\n"
	requireStepUpRestricted(t, ValidateConfigFile(nginxConf, content), "load_module")
	if err := ValidateConfigFileWithRestricted(nginxConf, content, true); err != nil {
		t.Fatalf("step-up save rejected: %v", err)
	}
	found, complete := FindRestrictedDirectives(nginxConf, content)
	if !complete || len(found) != 1 || found[0] != (RestrictedDirective{Directive: "load_module", File: nginxConf}) {
		t.Fatalf("FindRestrictedDirectives = %v (complete=%v)", found, complete)
	}

	writeIncludeTestFile(t, filepath.Join(confDir, "modules-enabled", "70-custom.conf"), "load_module "+custom+";\n")
	if err := ValidateConfigFileWithRestricted(nginxConf, debianNginxConf(confDir), true); err != nil {
		t.Fatalf("step-up save with an included custom module rejected: %v", err)
	}
}

// Paths outside the modules directory keep working for every caller.
func TestOrdinaryWritePathsStayAllowed(t *testing.T) {
	confDir := useDataValidationRoot(t)
	layout := useNginxModulesLayout(t)
	nginxConf := filepath.Join(confDir, "nginx.conf")

	content := strings.Join([]string{
		"pid /run/nginx.pid;",
		"error_log logs/error.log warn;",
		"error_log stderr;",
		"error_log syslog:server=unix:/dev/log;",
		"error_log memory:32m debug;",
		"lock_file logs/nginx.lock;",
		"working_directory /var/tmp/nginx;",
		"events {}",
		"http {",
		"    access_log /var/log/nginx/access.log combined buffer=32k;",
		"    access_log /var/log/nginx/$host.access.log;",
		"    access_log $log_path;",
		"    access_log off;",
		"    access_log syslog:server=127.0.0.1;",
		"    client_body_temp_path /var/cache/nginx/client_temp 1 2;",
		"    proxy_temp_path " + filepath.Join(layout.base, "usr", "lib", "nginx", "proxy_temp") + ";",
		"    proxy_temp_path " + layout.modulesDir + "-tmp;",
		"    fastcgi_temp_path fastcgi_temp;",
		"    proxy_cache_path /var/cache/nginx/proxy levels=1:2 keys_zone=one:10m;",
		"    server {",
		"        listen 80;",
		"        location / { proxy_store on; proxy_pass http://127.0.0.1:8080; }",
		"        location /m { proxy_store /data/www$uri; proxy_pass http://127.0.0.1:8080; }",
		"    }",
		"}",
	}, "\n") + "\n"

	if err := ValidateConfigFile(nginxConf, content); err != nil {
		t.Fatalf("ordinary paths rejected: %v", err)
	}
	if found, complete := FindRestrictedDirectives(nginxConf, content); !complete || len(found) != 0 {
		t.Fatalf("ordinary paths offered for confirmation: %v (complete=%v)", found, complete)
	}

	site := filepath.Join(confDir, "sites-available", "example.com")
	if err := ValidateConfigFile(site, "server {\n    listen 80;\n    access_log /var/log/nginx/example.access.log;\n    root /var/www/html;\n}\n"); err != nil {
		t.Fatalf("site rejected: %v", err)
	}
}
