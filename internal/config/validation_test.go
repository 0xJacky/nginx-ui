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

func TestValidateConfigFilename(t *testing.T) {
	confDir := t.TempDir()
	for _, dir := range []string{
		"conf.d",
		"snippets",
		"sites-available",
		"sites-enabled",
		"streams-available",
		"streams-enabled",
	} {
		if err := os.MkdirAll(filepath.Join(confDir, dir), 0o755); err != nil {
			t.Fatalf("failed to create %s: %v", dir, err)
		}
	}

	originalConfigDir := settings.NginxSettings.ConfigDir
	settings.NginxSettings.ConfigDir = confDir
	t.Cleanup(func() {
		settings.NginxSettings.ConfigDir = originalConfigDir
	})

	tests := []struct {
		name    string
		path    string
		wantErr bool
	}{
		{
			name: "allow root nginx conf",
			path: filepath.Join(confDir, "nginx.conf"),
		},
		{
			name: "allow standard root text file",
			path: filepath.Join(confDir, "mime.types"),
		},
		{
			name: "allow conf file anywhere",
			path: filepath.Join(confDir, "conf.d", "app.conf"),
		},
		{
			name: "allow site hostname",
			path: filepath.Join(confDir, "sites-available", "example.com"),
		},
		{
			name: "allow stream bare name",
			path: filepath.Join(confDir, "streams-enabled", "tcp_proxy"),
		},
		{
			name: "allow certificate outside managed dirs",
			path: filepath.Join(confDir, "ssl", "site.pem"),
		},
		{
			name: "allow private key outside managed dirs",
			path: filepath.Join(confDir, "conf.d", "site.key"),
		},
		{
			name:    "reject certificate extension inside sites-available with blocked ext",
			path:    filepath.Join(confDir, "sites-available", "evil.pl"),
			wantErr: true,
		},
		{
			name:    "reject shared library",
			path:    filepath.Join(confDir, "evil.so"),
			wantErr: true,
		},
		{
			name:    "reject non-conf bare name outside managed dirs",
			path:    filepath.Join(confDir, "conf.d", "evil"),
			wantErr: true,
		},
		{
			name:    "reject dangerous managed extension",
			path:    filepath.Join(confDir, "sites-available", "evil.pl"),
			wantErr: true,
		},
		{
			name:    "reject dangerous snippet extension",
			path:    filepath.Join(confDir, "snippets", "evil.pl"),
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateConfigFilename(tt.path)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("ValidateConfigFilename(%q) expected error", tt.path)
				}
				var cosyErr *cosy.Error
				if !errors.As(err, &cosyErr) {
					t.Fatalf("ValidateConfigFilename(%q) expected cosy error, got %v", tt.path, err)
				}
				return
			}

			if err != nil {
				t.Fatalf("ValidateConfigFilename(%q) unexpected error: %v", tt.path, err)
			}
		})
	}
}

func TestValidateConfigContentBytes(t *testing.T) {
	tests := []struct {
		name    string
		content []byte
		wantErr bool
	}{
		{
			name:    "allow nginx text",
			content: []byte("server {\n\tlisten 80;\n}\n"),
		},
		{
			name:    "reject invalid utf8",
			content: []byte{0xff, 0xfe, 0xfd},
			wantErr: true,
		},
		{
			name:    "reject null byte",
			content: []byte("server {\x00}\n"),
			wantErr: true,
		},
		{
			name:    "reject control byte",
			content: []byte("server {\x01}\n"),
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateConfigContentBytes(tt.content)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("ValidateConfigContentBytes(%q) expected error", tt.content)
				}
				var cosyErr *cosy.Error
				if !errors.As(err, &cosyErr) {
					t.Fatalf("ValidateConfigContentBytes(%q) expected cosy error, got %v", tt.content, err)
				}
				return
			}

			if err != nil {
				t.Fatalf("ValidateConfigContentBytes(%q) unexpected error: %v", tt.content, err)
			}
		})
	}
}

func TestValidateConfigDirectivesRejectsStatementSeparatedRestrictedDirectives(t *testing.T) {
	tests := []struct {
		name      string
		content   string
		wantParam string
	}{
		{
			name:      "reject same-line perl modules path after safe directive",
			content:   `http { gzip on; perl_modules "/tmp/perl"; }`,
			wantParam: "perl_modules",
		},
		{
			name:      "reject same-line njs import after safe directive",
			content:   "server { listen 80; js_import app.js; }\n",
			wantParam: "js_import",
		},
		{
			name:      "reject njs import after comment and whitespace",
			content:   "server {\n    listen 80; # safe listener\n \t js_import app.js;\n}\n",
			wantParam: "js_import",
		},
		{
			name:      "reject escaped njs directive name",
			content:   `server { listen 80; js\_import app.js; }`,
			wantParam: "js_import",
		},
		{
			name:      "reject root worker after same-line safe directive",
			content:   "worker_processes auto; user root;\nevents {}\n",
			wantParam: "user root",
		},
		{
			name:      "reject restricted module after same-line safe directive",
			content:   "pid nginx.pid; load_module modules/ngx_http_js_module.so;\nevents {}\n",
			wantParam: "load_module",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateConfigContent(tt.content)
			requireRestrictedDirectiveError(t, err, tt.wantParam)
		})
	}
}

func TestValidateConfigDirectivesAllowsSafeStatementsAndQuotedSemicolons(t *testing.T) {
	tests := []struct {
		name    string
		content string
	}{
		{
			name: "allow safe same-line config",
			content: `server { listen 80; location / { proxy_pass http://127.0.0.1:8080; } }
`,
		},
		{
			name:    "allow restricted directive text inside quotes",
			content: `server { listen 80; add_header X-Test "safe; js_import app.js;"; }`,
		},
		{
			name:    "allow escaped semicolon inside safe directive argument",
			content: `server { listen 80; add_header X-Test safe\;js_import; }`,
		},
		{
			name: "allow restricted directive text inside comments",
			content: `server {
    listen 80; # js_import app.js;
}
`,
		},
		{
			name: "allow existing lua block directives",
			content: `server {
    listen 443 ssl;
    ssl_certificate_by_lua_block {
        auto_ssl:ssl_certificate()
    }
}
`,
		},
		{
			name: "allow lua worker phase directives",
			content: `lua_shared_dict crowdsec_cache 50m;
init_worker_by_lua_block {
    ngx.log(ngx.INFO, "worker started")
}
exit_worker_by_lua_block {
    ngx.log(ngx.INFO, "worker exiting")
}
access_by_lua_block {
    local cs = require "crowdsec"
    cs.Allow(ngx.var.remote_addr)
}
`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := ValidateConfigContent(tt.content); err != nil {
				t.Fatalf("ValidateConfigContent(%q) unexpected error: %v", tt.content, err)
			}
		})
	}
}

func requireRestrictedDirectiveError(t *testing.T, err error, wantParam string) {
	t.Helper()

	if err == nil {
		t.Fatalf("expected restricted directive error")
	}

	var cosyErr *cosy.Error
	if !errors.As(err, &cosyErr) {
		t.Fatalf("expected cosy error, got %v", err)
	}

	// A directive found in an included file is reported with the file name
	// in front of it; either way the directive must be the expected one. A
	// statement refused for its path has an error of its own, which
	// path_rejection_test.go checks in detail.
	for _, included := range []error{ErrIncludedDirectiveNotAllowed, ErrIncludedLogPathNotAllowed, ErrIncludedPathNotAllowed} {
		if isCosyError(cosyErr, included) {
			if len(cosyErr.Params) != 2 || cosyErr.Params[1] != wantParam {
				t.Fatalf("expected params [<file> %q], got %v", wantParam, cosyErr.Params)
			}
			return
		}
	}

	if isCosyError(cosyErr, ErrConfigDirectiveNotAllowed) {
		if len(cosyErr.Params) != 1 || cosyErr.Params[0] != wantParam {
			t.Fatalf("expected params [%q], got %v", wantParam, cosyErr.Params)
		}
		return
	}

	if !isProtectedPathError(cosyErr) {
		t.Fatalf("expected a restricted directive error, got %s:%d", cosyErr.Scope, cosyErr.Code)
	}
	if len(cosyErr.Params) == 0 || cosyErr.Params[0] != wantParam {
		t.Fatalf("expected params [%q ...], got %v", wantParam, cosyErr.Params)
	}
}

// isProtectedPathError reports an error of a statement refused for the path
// or address it names, other than ErrConfigWritePathNotAllowed.
func isProtectedPathError(got *cosy.Error) bool {
	for _, want := range []error{
		ErrConfigLogPathProtected,
		ErrConfigWritePathProtected,
		ErrConfigIncludePathNotTrusted,
		ErrConfigModulePathNotTrusted,
		ErrConfigContainerSocketNotAllowed,
	} {
		if isCosyError(got, want) {
			return true
		}
	}
	return false
}

func isCosyError(got *cosy.Error, want error) bool {
	var wantErr *cosy.Error
	if !errors.As(want, &wantErr) {
		return false
	}

	return got.Scope == wantErr.Scope && got.Code == wantErr.Code
}

func TestValidateConfigFileAcceptsPEMContent(t *testing.T) {
	confDir := t.TempDir()
	originalConfigDir := settings.NginxSettings.ConfigDir
	settings.NginxSettings.ConfigDir = confDir
	t.Cleanup(func() {
		settings.NginxSettings.ConfigDir = originalConfigDir
	})

	pem := "-----BEGIN CERTIFICATE-----\nMIIB\n-----END CERTIFICATE-----\n"
	if err := ValidateConfigFile(filepath.Join(confDir, "ssl", "a.pem"), pem); err != nil {
		t.Fatalf("PEM must not be parsed as directives: %v", err)
	}
	if err := ValidateConfigFile(filepath.Join(confDir, "ssl", "a.pem"), "a\x00b"); err == nil {
		t.Fatal("control characters must still be rejected")
	}
}

// The CrowdSec bouncer sets lua_package_path and runs init_by_lua_block,
// both of which act in the root master process while nginx loads the
// configuration. The bouncer config therefore needs the step-up: a caller
// that cannot take it is refused with the restricted directive error, and an
// interactive administrator who passed it still saves the config unchanged.
func TestValidateConfigContentCrowdSecBouncerNeedsStepUp(t *testing.T) {
	err := ValidateConfigContent(crowdsecBouncerConf)
	requireRestrictedDirectiveError(t, err, "lua_package_path")
	if _, ok := errors.AsType[*RestrictedDirectiveError](err); !ok {
		t.Fatalf("lua_package_path must be offered as a step-up, got %T", err)
	}

	if err := validateConfigContent([]byte(crowdsecBouncerConf), validateOptions{allowRestricted: true}); err != nil {
		t.Fatalf("step-up save of the CrowdSec bouncer config rejected: %v", err)
	}
}

// crowdsecBouncerConf has the shape of the CrowdSec nginx bouncer's
// crowdsec_nginx.conf, which sets lua_package_path for its Lua modules.
const crowdsecBouncerConf = `lua_package_path '/usr/lib/crowdsec/lua/?.lua;;';
lua_package_cpath '/usr/local/lib/lua/5.1/?.so;;';
lua_shared_dict crowdsec_cache 50m;
init_by_lua_block {
    cs = require "crowdsec"
    local ok, err = cs.init("/etc/crowdsec/bouncers/crowdsec-nginx-bouncer.conf", "crowdsec-nginx-bouncer/v1.0.8")
}
access_by_lua_block {
    local cs = require "crowdsec"
    cs.Allow(ngx.var.remote_addr)
}
`

// Saving nginx.conf validates every file it includes, so a bouncer config in
// conf.d makes the main config need the step-up as well: without it the save
// is refused with the restricted error naming the included file's directive,
// and with it the main config stays savable.
func TestValidateConfigFileIncludedCrowdSecBouncerNeedsStepUp(t *testing.T) {
	root := useDataValidationRoot(t)
	writeIncludeTestFile(t, filepath.Join(root, "conf.d", "crowdsec_nginx.conf"), crowdsecBouncerConf)

	nginxConf := filepath.Join(root, "nginx.conf")
	content := "events {}\nhttp {\n    include conf.d/*.conf;\n}\n"
	requireStepUpRestricted(t, ValidateConfigFile(nginxConf, content), "lua_package_path")
	if err := ValidateConfigFileWithRestricted(nginxConf, content, true); err != nil {
		t.Fatalf("ValidateConfigFileWithRestricted(nginx.conf) unexpected error: %v", err)
	}

	found, complete := FindRestrictedDirectives(nginxConf, content)
	if !complete {
		t.Fatal("restricted directive walk did not complete")
	}
	var directives []string
	for _, directive := range found {
		directives = append(directives, directive.Directive)
	}
	want := []string{"lua_package_path", "lua_package_cpath", "init_by_lua_block"}
	if strings.Join(directives, ",") != strings.Join(want, ",") {
		t.Fatalf("restricted directives = %v, want %v", directives, want)
	}
}
