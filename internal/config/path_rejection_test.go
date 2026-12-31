package config

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/uozi-tech/cosy"
)

// pathRejectionCase is a statement refused for the path or address it names.
type pathRejectionCase struct {
	directive string
	path      string
	// statement is what the configuration holds, "<directive> <path>;" when
	// it is empty.
	statement string
	// want is the error for the edited file, wantIncluded the one for an
	// included file.
	want         error
	wantIncluded error
}

func (tc pathRejectionCase) text() string {
	if tc.statement != "" {
		return tc.statement
	}
	return tc.directive + " " + tc.path + ";"
}

func pathRejectionCases(confDir string) []pathRejectionCase {
	inConfDir := func(name string) string { return filepath.Join(confDir, "logs", name) }
	protectedLog := func(directive string) pathRejectionCase {
		return pathRejectionCase{directive: directive, path: inConfDir("private-name.log"),
			want: ErrConfigLogPathProtected, wantIncluded: ErrIncludedLogPathNotAllowed}
	}
	protectedWrite := func(directive, suffix string) pathRejectionCase {
		path := inConfDir("private-name")
		return pathRejectionCase{directive: directive, path: path, statement: directive + " " + path + suffix + ";",
			want: ErrConfigWritePathProtected, wantIncluded: ErrIncludedPathNotAllowed}
	}
	state := inConfDir("private-name.keyval")

	return []pathRejectionCase{
		protectedLog("access_log"),
		protectedLog("error_log"),
		protectedLog("ssl_key_log"),
		protectedLog("proxy_ssl_key_log"),
		protectedWrite("pid", ""),
		protectedWrite("lock_file", ""),
		protectedWrite("working_directory", ""),
		protectedWrite("google_perftools_profiles", ""),
		protectedWrite("proxy_store", ""),
		protectedWrite("fastcgi_store", ""),
		protectedWrite("uwsgi_store", ""),
		protectedWrite("scgi_store", ""),
		protectedWrite("state", ""),
		protectedWrite("state_path", ""),
		protectedWrite("client_body_temp_path", " 1 2"),
		protectedWrite("proxy_temp_path", ""),
		protectedWrite("proxy_cache_path", " levels=1:2 keys_zone=z:1m"),
		{directive: "keyval_zone", path: state, statement: "keyval_zone zone=one:32k state=" + state + ";",
			want: ErrConfigWritePathProtected, wantIncluded: ErrIncludedPathNotAllowed},
		{directive: "access_log", path: "/data/private-name/site.log",
			want: ErrConfigWritePathNotAllowed, wantIncluded: ErrIncludedLogPathNotAllowed},
		{directive: "proxy_cache_path", path: "/data/private-name/cache", statement: "proxy_cache_path /data/private-name/cache keys_zone=z:1m;",
			want: ErrConfigWritePathNotAllowed, wantIncluded: ErrIncludedPathNotAllowed},
		{directive: "include", path: "/data/private-name/*.conf",
			want: ErrConfigIncludePathNotTrusted, wantIncluded: ErrIncludedPathNotAllowed},
		{directive: "load_module", path: "/data/private-name/module.so",
			want: ErrConfigModulePathNotTrusted, wantIncluded: ErrIncludedPathNotAllowed},
	}
}

// requirePathRejection checks the error a caller that cannot step up gets,
// and that the step-up is still offered for the same directive and file.
func requirePathRejection(t *testing.T, err error, want error, params []string, found RestrictedDirective) string {
	t.Helper()
	restricted, ok := errors.AsType[*RestrictedDirectiveError](err)
	if !ok || restricted.Found != found {
		t.Fatalf("expected the step-up for %v, got %T %v", found, err, err)
	}
	got, ok := errors.AsType[*cosy.Error](err)
	if !ok || !isCosyError(got, want) || !slices.Equal(got.Params, params) {
		t.Fatalf("expected %v with %q, got %v", want, params, err)
	}
	return err.Error()
}

// A statement refused for its path says so (#2374): reading "restricted nginx
// directive: access_log", users took the directive itself to be forbidden.
func TestPathRejectionNamesThePath(t *testing.T) {
	forEachTargetView(t, func(t *testing.T) {
		confDir := useDataValidationRoot(t)
		useNginxModulesLayout(t)
		nginxConf := filepath.Join(confDir, "nginx.conf")

		for _, tc := range pathRejectionCases(confDir) {
			t.Run(tc.directive+" "+filepath.Base(tc.path), func(t *testing.T) {
				text := requirePathRejection(t, ValidateConfigFile(nginxConf, tc.text()+"\n"), tc.want,
					[]string{tc.directive, tc.path}, RestrictedDirective{Directive: tc.directive, File: nginxConf})
				if !strings.Contains(text, tc.directive) || !strings.Contains(text, tc.path) || strings.Contains(text, "restricted nginx directive") {
					t.Fatalf("the message must be about the path: %q", text)
				}
				if tc.want == ErrConfigLogPathProtected && !strings.Contains(text, "usually /var/log/nginx/") {
					t.Fatalf("the message must say where logs may go: %q", text)
				}

				if err := ValidateConfigFileWithRestricted(nginxConf, tc.text()+"\n", true); err != nil {
					t.Fatalf("step-up save rejected: %v", err)
				}
			})
		}
	})
}

// In an included file the message names the file and the directive but not
// the path: the caller did not send it and may not be able to read the file.
func TestIncludedPathRejectionLeavesOutThePath(t *testing.T) {
	forEachTargetView(t, func(t *testing.T) {
		confDir := useDataValidationRoot(t)
		useNginxModulesLayout(t)
		nginxConf := filepath.Join(confDir, "nginx.conf")
		included := filepath.Join(confDir, "conf.d", "paths.conf")
		content := "include conf.d/paths.conf;\n"

		for _, tc := range pathRejectionCases(confDir) {
			t.Run(tc.directive+" "+filepath.Base(tc.path), func(t *testing.T) {
				writeIncludeTestFile(t, included, tc.text()+"\n")
				text := requirePathRejection(t, ValidateConfigFile(nginxConf, content), tc.wantIncluded,
					[]string{included, tc.directive}, RestrictedDirective{Directive: tc.directive, File: included})
				if strings.Contains(text, "private-name") {
					t.Fatalf("the message reveals the path of the included file: %q", text)
				}
				if !strings.Contains(text, "path") || !strings.Contains(text, tc.directive) || !strings.Contains(text, included) {
					t.Fatalf("the message must name the file and the directive and be about the path: %q", text)
				}

				if err := ValidateConfigFileWithRestricted(nginxConf, content, true); err != nil {
					t.Fatalf("step-up save rejected: %v", err)
				}
			})
		}
	})
}

// A container runtime's control socket is refused for the address, which the
// message says without repeating it: a URI may follow the socket.
func TestContainerSocketRejectionSaysWhy(t *testing.T) {
	confDir := useDataValidationRoot(t)
	useNginxModulesLayout(t)
	nginxConf := filepath.Join(confDir, "nginx.conf")
	content := "location / { proxy_pass http://unix:/var/run/docker.sock:/private-name; }\n"

	text := requirePathRejection(t, ValidateConfigFile(nginxConf, content), ErrConfigContainerSocketNotAllowed,
		[]string{"proxy_pass"}, RestrictedDirective{Directive: "proxy_pass", File: nginxConf})
	if strings.Contains(text, "private-name") {
		t.Fatalf("unexpected address in %q", text)
	}

	included := filepath.Join(confDir, "conf.d", "docker.conf")
	writeIncludeTestFile(t, included, content)
	text = requirePathRejection(t, ValidateConfigFile(nginxConf, "include conf.d/docker.conf;\n"), ErrIncludedPathNotAllowed,
		[]string{included, "proxy_pass"}, RestrictedDirective{Directive: "proxy_pass", File: included})
	if strings.Contains(text, "private-name") {
		t.Fatalf("unexpected address in %q", text)
	}
}

// A directive refused whatever its arguments keeps the message about the
// directive, in the edited file and in an included one.
func TestDirectiveRejectionStaysAboutTheDirective(t *testing.T) {
	confDir := useDataValidationRoot(t)
	layout := useNginxModulesLayout(t)
	nginxConf := filepath.Join(confDir, "nginx.conf")
	included := filepath.Join(confDir, "conf.d", "directive.conf")

	for directive, statement := range map[string]string{
		"js_import":        "js_import main from /var/log/nginx/main.js;",
		"perl_modules":     "perl_modules /var/log/nginx;",
		"lua_package_path": `lua_package_path "/var/log/nginx/?.lua;;";`,
		"init_by_lua_file": "init_by_lua_file /var/log/nginx/init.lua;",
		"exec":             "exec /usr/bin/true;",
		"ssl_engine":       "ssl_engine pkcs11;",
		"master_process":   "master_process off;",
		"user":             "user nginx docker;",
	} {
		t.Run(directive, func(t *testing.T) {
			requirePathRejection(t, ValidateConfigFile(nginxConf, statement+"\n"), ErrConfigDirectiveNotAllowed,
				[]string{directive}, RestrictedDirective{Directive: directive, File: nginxConf})
			writeIncludeTestFile(t, included, statement+"\n")
			requirePathRejection(t, ValidateConfigFile(nginxConf, "include conf.d/directive.conf;\n"), ErrIncludedDirectiveNotAllowed,
				[]string{included, directive}, RestrictedDirective{Directive: directive, File: included})
		})
	}

	// The njs module is refused by name even where it is installed.
	requirePathRejection(t, ValidateConfigFile(nginxConf, "load_module "+layout.modulesDir+"/ngx_http_js_module.so;\n"), ErrConfigDirectiveNotAllowed,
		[]string{"load_module"}, RestrictedDirective{Directive: "load_module", File: nginxConf})
}
