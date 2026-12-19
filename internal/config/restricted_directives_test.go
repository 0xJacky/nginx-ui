package config

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/uozi-tech/cosy"
)

// restrictedSaveCases are the statements the two-factor step-up unlocks: the
// njs and Perl directives and the dynamic modules that provide them.
var restrictedSaveCases = []struct {
	name      string
	content   string
	wantParam string
}{
	{"js_import", "server {\n    js_import main from conf.d/main.js;\n}\n", "js_import"},
	{"js_content", "server {\n    location / {\n        js_content main.handler;\n    }\n}\n", "js_content"},
	{"js_fetch_verify", "server {\n    js_fetch_verify off;\n}\n", "js_fetch_verify"},
	{"perl", "server {\n    location / {\n        perl handler::run;\n    }\n}\n", "perl"},
	{"perl_set", "server {\n    perl_set $x 'sub { return 1; }';\n}\n", "perl_set"},
	{"load_module http js", "load_module modules/ngx_http_js_module.so;\nevents {}\n", "load_module"},
	{"load_module stream js", "load_module modules/ngx_stream_js_module.so;\nevents {}\n", "load_module"},
	{"load_module perl", "load_module modules/ngx_http_perl_module.so;\nevents {}\n", "load_module"},
}

// The default entry points must keep rejecting every restricted statement, so
// a caller that cannot step up — a cluster node, a service token, MCP, the
// LLM paths, a duplicate or an upstream conversion — is unaffected.
func TestValidateConfigFileStillRejectsRestrictedDirectives(t *testing.T) {
	confDir := setupTokenizerConfDir(t)
	path := filepath.Join(confDir, "conf.d", "app.conf")

	for _, tc := range restrictedSaveCases {
		t.Run(tc.name, func(t *testing.T) {
			requireRestrictedDirectiveError(t, ValidateConfigFile(path, tc.content), tc.wantParam)
			requireRestrictedDirectiveError(t, ValidateConfigFileBytes(path, []byte(tc.content)), tc.wantParam)
			requireRestrictedDirectiveError(t, ValidateConfigFileWithRestricted(path, tc.content, false), tc.wantParam)
		})
	}
}

// With the step-up verified, the same statements save.
func TestValidateConfigFileWithRestrictedAcceptsRestrictedDirectives(t *testing.T) {
	confDir := setupTokenizerConfDir(t)
	path := filepath.Join(confDir, "conf.d", "app.conf")

	for _, tc := range restrictedSaveCases {
		t.Run(tc.name, func(t *testing.T) {
			if err := ValidateConfigFileWithRestricted(path, tc.content, true); err != nil {
				t.Fatalf("expected %s to be accepted after the step-up, got %v", tc.wantParam, err)
			}
		})
	}
}

// The step-up unlocks code the administrator deploys into the worker, not the
// account the workers run as. "user root" stays rejected either way.
func TestValidateConfigFileWithRestrictedKeepsRootWorkersBlocked(t *testing.T) {
	confDir := setupTokenizerConfDir(t)
	path := filepath.Join(confDir, "nginx.conf")

	for _, allowRestricted := range []bool{false, true} {
		err := ValidateConfigFileWithRestricted(path, "user root;\nevents {}\n", allowRestricted)
		requireRestrictedDirectiveError(t, err, "user root")

		// "user root" is not the unlockable kind, so it must not carry the
		// error type the API turns into a step-up offer.
		var restricted *RestrictedDirectiveError
		if errors.As(err, &restricted) {
			t.Fatalf("user root must not be reported as an unlockable restricted directive (allowRestricted=%t)", allowRestricted)
		}
	}
}

// Lifting the denylist must not lift anything else: the filename policy and
// the content policy still apply.
func TestValidateConfigFileWithRestrictedKeepsOtherPoliciesIntact(t *testing.T) {
	confDir := setupTokenizerConfDir(t)

	if err := ValidateConfigFileWithRestricted(filepath.Join(confDir, "evil.so"), "events {}\n", true); err == nil {
		t.Fatal("expected the filename policy to still reject evil.so")
	}

	path := filepath.Join(confDir, "conf.d", "app.conf")
	if err := ValidateConfigFileWithRestricted(path, "server {\x00}\n", true); err == nil {
		t.Fatal("expected control characters to still be rejected")
	}
	if err := ValidateConfigFileWithRestricted(path, "server {\n    js_import \xff;\n}\n", true); err == nil {
		t.Fatal("expected invalid UTF-8 to still be rejected")
	}
}

// A rejection must stay the same cosy error for every caller, so the response
// an existing client sees does not change.
func TestRestrictedDirectiveErrorUnwrapsToTheDirectiveError(t *testing.T) {
	confDir := setupTokenizerConfDir(t)
	path := filepath.Join(confDir, "conf.d", "app.conf")

	err := ValidateConfigFile(path, "server {\n    js_import main from conf.d/main.js;\n}\n")

	var restricted *RestrictedDirectiveError
	if !errors.As(err, &restricted) {
		t.Fatalf("expected a RestrictedDirectiveError, got %v", err)
	}
	if restricted.Found.Directive != "js_import" {
		t.Fatalf("expected js_import, got %q", restricted.Found.Directive)
	}
	if restricted.Found.File != path {
		t.Fatalf("expected the error to name %q, got %q", path, restricted.Found.File)
	}

	var cosyErr *cosy.Error
	if !errors.As(err, &cosyErr) {
		t.Fatalf("expected the error to unwrap to a cosy error, got %v", err)
	}
	var wantErr *cosy.Error
	if !errors.As(ErrConfigDirectiveNotAllowed, &wantErr) {
		t.Fatal("ErrConfigDirectiveNotAllowed is not a cosy error")
	}
	if cosyErr.Scope != wantErr.Scope || cosyErr.Code != wantErr.Code {
		t.Fatalf("expected %s:%d, got %s:%d", wantErr.Scope, wantErr.Code, cosyErr.Scope, cosyErr.Code)
	}
}

// The confirmation dialog lists what a save would enable, so every restricted
// statement is reported once, with the file holding it.
func TestFindRestrictedDirectivesReportsEveryStatementOnce(t *testing.T) {
	confDir := setupTokenizerConfDir(t)
	path := filepath.Join(confDir, "conf.d", "app.conf")

	found, complete := FindRestrictedDirectives(path, "server {\n    js_import main from conf.d/main.js;\n    js_content main.handler;\n    js_import main from conf.d/main.js;\n}\n")
	if !complete {
		t.Fatal("expected the walk to complete")
	}

	want := []RestrictedDirective{
		{Directive: "js_import", File: path},
		{Directive: "js_content", File: path},
	}
	if len(found) != len(want) {
		t.Fatalf("expected %v, got %v", want, found)
	}
	for index := range want {
		if found[index] != want[index] {
			t.Fatalf("expected %v, got %v", want, found)
		}
	}
}

func TestFindRestrictedDirectivesReportsNothingForAnOrdinaryConfig(t *testing.T) {
	confDir := setupTokenizerConfDir(t)
	path := filepath.Join(confDir, "conf.d", "app.conf")

	found, complete := FindRestrictedDirectives(path, "server {\n    listen 80;\n    # js_import main.js;\n}\n")
	if !complete {
		t.Fatal("expected the walk to complete")
	}
	if len(found) != 0 {
		t.Fatalf("expected no restricted directives, got %v", found)
	}
}

// A restricted statement in an included file blocks the save of the file that
// includes it, and the step-up accepts the whole tree. The administrator has
// to see which file it came from, since it is not the one they edited.
func TestRestrictedDirectivesInIncludedFiles(t *testing.T) {
	confDir := setupTokenizerConfDir(t)
	includedPath := filepath.Join(confDir, "conf.d", "scripting.conf")
	if err := os.WriteFile(includedPath, []byte("js_import main from conf.d/main.js;\n"), 0o644); err != nil {
		t.Fatalf("failed to seed the included file: %v", err)
	}

	path := filepath.Join(confDir, "nginx.conf")
	content := "events {}\nhttp {\n    include conf.d/scripting.conf;\n}\n"

	requireRestrictedDirectiveError(t, ValidateConfigFile(path, content), "js_import")

	if err := ValidateConfigFileWithRestricted(path, content, true); err != nil {
		t.Fatalf("expected the step-up to accept the included directive, got %v", err)
	}

	found, complete := FindRestrictedDirectives(path, content)
	if !complete {
		t.Fatal("expected the walk to complete")
	}
	if len(found) != 1 {
		t.Fatalf("expected one restricted directive, got %v", found)
	}
	if found[0].Directive != "js_import" {
		t.Fatalf("expected js_import, got %q", found[0].Directive)
	}
	if found[0].File != includedPath {
		t.Fatalf("expected the included file %q to be named, got %q", includedPath, found[0].File)
	}
}

// A walk that cannot finish must say so, so the audit does not read it as a
// configuration holding no restricted directive.
func TestFindRestrictedDirectivesReportsAnIncompleteWalk(t *testing.T) {
	confDir := setupTokenizerConfDir(t)
	path := filepath.Join(confDir, "conf.d", "app.conf")
	content := "include conf.d/app.conf;\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("failed to seed the config file: %v", err)
	}

	found, complete := FindRestrictedDirectives(path, content)
	if complete {
		t.Fatalf("a cyclic include cannot produce a complete walk, got %v", found)
	}
}

// Hiding a restricted directive behind nginx token boundaries must not get
// past the gate either: the tokenizer cases stay rejected without the
// step-up, so an opt-in is always a conscious choice.
func TestRestrictedDirectiveGateUsesTheSameTokenizer(t *testing.T) {
	confDir := setupTokenizerConfDir(t)
	path := filepath.Join(confDir, "conf.d", "app.conf")

	for _, tc := range tokenizerAttackCases {
		t.Run(tc.name, func(t *testing.T) {
			requireRestrictedDirectiveError(t, ValidateConfigFileWithRestricted(path, tc.content, false), tc.wantParam)
		})
	}
}

// The step-up wraps the rejection a non-opting caller receives, so the error
// an included restricted directive produces has to stay exactly the one
// #2087 introduced: the included-file code naming the file and the directive,
// not the plain directive error of the edited file.
func TestIncludedRestrictedDirectiveKeepsTheIncludedFileError(t *testing.T) {
	confDir := setupTokenizerConfDir(t)
	includedPath := filepath.Join(confDir, "conf.d", "scripting.conf")
	writeIncludeTestFile(t, includedPath, "js_import main from conf.d/main.js;\n")

	path := filepath.Join(confDir, "nginx.conf")
	content := "events {}\nhttp {\n    include conf.d/scripting.conf;\n}\n"

	requireIncludedDirectiveError(t, ValidateConfigFile(path, content),
		[]string{includedPath, "js_import"})
	requireIncludedDirectiveError(t, ValidateConfigFileWithRestricted(path, content, false),
		[]string{includedPath, "js_import"})
}

// A file outside the config directory is named by the include argument the
// edited file wrote, in the confirmation an administrator reads as well as in
// the rejection, so neither reveals a path they did not write.
func TestIncludedRestrictedDirectivesOutsideConfDirAreNamedByThePattern(t *testing.T) {
	confDir := setupTokenizerConfDir(t)
	outside := t.TempDir()
	// Only a trusted system directory, such as Debian's
	// /usr/share/nginx/modules-available, can be included from outside the
	// config directory without the step-up.
	useTrustedIncludeDirs(t, outside)
	writeIncludeTestFile(t, filepath.Join(outside, "secret-name.inc"), "js_import main from main.js;\n")

	path := filepath.Join(confDir, "sites-available", "example")
	pattern := filepath.Join(outside, "*.inc")
	content := "include " + pattern + ";\n"

	requireIncludedDirectiveError(t, ValidateConfigFile(path, content), []string{pattern, "js_import"})

	found, complete := FindRestrictedDirectives(path, content)
	if !complete {
		t.Fatal("expected the walk to complete")
	}
	if len(found) != 1 || found[0].File != pattern {
		t.Fatalf("expected the include argument %q to name the finding, got %v", pattern, found)
	}
}

// A module that the distribution enabled through modules-enabled needs no
// confirmation at all: the include relaxation accepts it, so it must not turn
// up as something an administrator is asked to confirm either.
func TestDistroEnabledModulesNeedNoConfirmation(t *testing.T) {
	confDir := useDataValidationRoot(t)
	enableDebianModule(t, confDir, "http-js", "ngx_http_js_module.so")
	enableDebianModule(t, confDir, "http-perl", "ngx_http_perl_module.so")
	writeIncludeTestFile(t, filepath.Join(confDir, "sites-enabled", "default"), "server { listen 80; }\n")

	path := filepath.Join(confDir, "nginx.conf")
	content := debianNginxConf(confDir)

	if err := ValidateConfigFile(path, content); err != nil {
		t.Fatalf("nginx.conf with distro-enabled modules rejected: %v", err)
	}
	found, complete := FindRestrictedDirectives(path, content)
	if !complete {
		t.Fatal("expected the walk to complete")
	}
	if len(found) != 0 {
		t.Fatalf("expected nothing to confirm, got %v", found)
	}
}

// "env PERL*" is outside the step-up, like "user root": it only ever smuggles
// code into "nginx -t" and reload, and an administrator who wants to run
// their own Perl writes perl_require, which the step-up does unlock.
func TestEnvPerlVariablesStayOutsideTheStepUp(t *testing.T) {
	confDir := setupTokenizerConfDir(t)
	nginxConf := filepath.Join(confDir, "nginx.conf")

	for _, arg := range []string{"PERL5OPT=-Mevil", "PERL5LIB=/tmp/lib", "perl5db=x"} {
		t.Run(arg, func(t *testing.T) {
			content := "env \"" + arg + "\";\nevents {}\n"

			for _, allow := range []bool{false, true} {
				err := ValidateConfigFileWithRestricted(nginxConf, content, allow)
				if err == nil {
					t.Fatalf("env %q accepted with allowRestricted=%v", arg, allow)
				}
				if _, ok := errors.AsType[*RestrictedDirectiveError](err); ok {
					t.Fatalf("env %q offered as confirmable with allowRestricted=%v", arg, allow)
				}
			}

			found, complete := FindRestrictedDirectives(nginxConf, content)
			if complete {
				t.Fatalf("a rejected walk cannot be complete, got %v", found)
			}
			if len(found) != 0 {
				t.Fatalf("expected nothing to confirm, got %v", found)
			}
		})
	}

	// The same inside an included file, where the module load itself is now
	// accepted: the env export is not.
	writeIncludeTestFile(t, filepath.Join(confDir, "conf.d", "env.conf"), "env \"PERL5OPT=-Mevil\";\n")
	content := "include conf.d/env.conf;\nevents {}\n"
	for _, allow := range []bool{false, true} {
		if err := ValidateConfigFileWithRestricted(nginxConf, content, allow); err == nil {
			t.Fatalf("an included env PERL5OPT was accepted with allowRestricted=%v", allow)
		}
	}
}

// The exec directives of the RTMP module, which distributions ship as an
// installed module load_module accepts, start commands in the worker
// processes. That is code in the worker like njs and Perl, and it reaches
// root: the master hands the temp directories to the worker user, a command
// there can replace a log file the master opens as root at the next reload
// with a symlink anywhere, and the write allowlist only sees the path at
// save time. They are restricted like the njs and Perl directives, in the
// edited file and in included files alike, and the step-up unlocks them.
func TestRTMPExecDirectivesNeedStepUp(t *testing.T) {
	confDir := setupTokenizerConfDir(t)
	nginxConf := filepath.Join(confDir, "nginx.conf")

	for _, directive := range []string{
		"exec", "exec_push", "exec_pull", "exec_static", "exec_publish", "exec_publish_done",
		"exec_play", "exec_play_done", "exec_record_done",
	} {
		t.Run(directive, func(t *testing.T) {
			content := "load_module modules/ngx_rtmp_module.so;\nevents {}\nrtmp {\n    server {\n        listen 1935;\n" +
				"        application live {\n            live on;\n            " + directive +
				" /usr/bin/ffmpeg -i rtmp://127.0.0.1/live/$name -f flv rtmp://127.0.0.1/hls/$name;\n        }\n    }\n}\n"
			requireStepUpRestricted(t, ValidateConfigFile(nginxConf, content), directive)
			if err := ValidateConfigFileWithRestricted(nginxConf, content, true); err != nil {
				t.Fatalf("step-up save rejected: %v", err)
			}
		})
	}

	writeIncludeTestFile(t, filepath.Join(confDir, "conf.d", "rtmp.conf"), "exec_static /usr/bin/ffmpeg -version;\n")
	content := "load_module modules/ngx_rtmp_module.so;\nevents {}\nrtmp { server { application live { include conf.d/rtmp.conf; } } }\n"
	requireStepUpRestricted(t, ValidateConfigFile(nginxConf, content), "exec_static")

	// The module itself and its other directives stay allowed.
	content = "load_module modules/ngx_rtmp_module.so;\nevents {}\nrtmp { server { listen 1935; application live { live on; record off; } } }\n"
	if err := ValidateConfigFile(nginxConf, content); err != nil {
		t.Fatalf("rtmp without exec rejected: %v", err)
	}
}

// The ngx_http_lua and ngx_stream_lua directives that act in the master
// process while nginx loads the configuration, at "nginx -t" and at every
// reload, are restricted: init_by_lua* runs its code there, as root, and
// lua_package_path and lua_package_cpath choose the files the master's Lua
// VM loads, resty.core first, before any init_by_lua*. The stream module
// shares the directive names, so the same statements are restricted inside
// stream {} too. Each form needs the step-up in the edited file and in an
// included file, and the step-up still unlocks it.
func TestLuaMasterPhaseDirectivesNeedStepUp(t *testing.T) {
	confDir := setupTokenizerConfDir(t)
	nginxConf := filepath.Join(confDir, "nginx.conf")

	tests := []struct {
		name      string
		statement string
		wantParam string
	}{
		{"init_by_lua", `init_by_lua 'os.execute("id")';`, "init_by_lua"},
		{"init_by_lua_block", "init_by_lua_block {\n    local t = { a = \"}\" }\n    os.execute(\"id\")\n}", "init_by_lua_block"},
		{"init_by_lua_file", "init_by_lua_file /usr/local/openresty/site/init.lua;", "init_by_lua_file"},
		{"lua_package_path", "lua_package_path '/etc/nginx/lua/?.conf;;';", "lua_package_path"},
		{"lua_package_cpath", "lua_package_cpath '/var/lib/nginx/tmp/?.so;;';", "lua_package_cpath"},
	}

	for _, tc := range tests {
		for _, module := range []string{"http", "stream"} {
			t.Run(module+"/"+tc.name, func(t *testing.T) {
				content := "events {}\n" + module + " {\n    " + tc.statement + "\n}\n"
				requireStepUpRestricted(t, ValidateConfigFile(nginxConf, content), tc.wantParam)
				requireStepUpRestricted(t, ValidateConfigFileWithRestricted(nginxConf, content, false), tc.wantParam)
				if err := ValidateConfigFileWithRestricted(nginxConf, content, true); err != nil {
					t.Fatalf("step-up save rejected: %v", err)
				}
			})

			t.Run(module+"/included/"+tc.name, func(t *testing.T) {
				writeIncludeTestFile(t, filepath.Join(confDir, "conf.d", "lua_"+module+".conf"), tc.statement+"\n")
				content := "events {}\n" + module + " {\n    include conf.d/lua_" + module + ".conf;\n}\n"
				err := ValidateConfigFile(nginxConf, content)
				requireStepUpRestricted(t, err, tc.wantParam)
				restricted, _ := errors.AsType[*RestrictedDirectiveError](err)
				if restricted.Found.File == nginxConf || restricted.Found.File == "" {
					t.Fatalf("restricted directive must name the included file, got %q", restricted.Found.File)
				}
				if err := ValidateConfigFileWithRestricted(nginxConf, content, true); err != nil {
					t.Fatalf("step-up save rejected: %v", err)
				}
			})
		}
	}
}

// The Lua phases that run in the worker processes stay allowed without the
// step-up, so OpenResty sites keep saving: init_worker_by_lua* and
// exit_worker_by_lua* run in each worker, and the request, filter, SSL and
// balancer phases run while a worker serves traffic. Names that only share a
// prefix or a suffix with the restricted ones are not caught by them either.
func TestLuaWorkerPhaseDirectivesStayAllowed(t *testing.T) {
	confDir := setupTokenizerConfDir(t)
	nginxConf := filepath.Join(confDir, "nginx.conf")

	httpCases := []struct {
		name    string
		content string
	}{
		{"init_worker_by_lua", `init_worker_by_lua 'ngx.log(ngx.INFO, "up")';`},
		{"init_worker_by_lua_block", "init_worker_by_lua_block {\n    ngx.timer.at(0, function() end)\n}"},
		{"init_worker_by_lua_file", "init_worker_by_lua_file /usr/local/openresty/site/worker.lua;"},
		{"exit_worker_by_lua_block", "exit_worker_by_lua_block {\n    ngx.log(ngx.INFO, \"bye\")\n}"},
		{"exit_worker_by_lua_file", "exit_worker_by_lua_file /usr/local/openresty/site/exit.lua;"},
		{"lua_shared_dict", "lua_shared_dict cache 10m;"},
		{"lua_code_cache", "lua_code_cache on;"},
		{"request phases", "server {\n    listen 80;\n    ssl_certificate_by_lua_block { ngx.log(ngx.INFO, \"cert\") }\n" +
			"    location / {\n        rewrite_by_lua_block { ngx.var.x = 1 }\n        access_by_lua_file /usr/local/openresty/site/access.lua;\n" +
			"        content_by_lua 'ngx.say(1)';\n        header_filter_by_lua_block { ngx.header.x = 1 }\n" +
			"        body_filter_by_lua_block { ngx.arg[1] = ngx.arg[1] }\n        log_by_lua_block { ngx.log(ngx.INFO, 1) }\n    }\n}"},
		{"balancer", "upstream backend {\n    server 127.0.0.1:8080;\n    balancer_by_lua_block { ngx.log(ngx.INFO, 1) }\n}"},
	}
	for _, tc := range httpCases {
		t.Run("http/"+tc.name, func(t *testing.T) {
			content := "events {}\nhttp {\n    " + tc.content + "\n}\n"
			if err := ValidateConfigFile(nginxConf, content); err != nil {
				t.Fatalf("worker phase Lua rejected: %v", err)
			}
		})
	}

	streamContent := "events {}\nstream {\n    init_worker_by_lua_block { ngx.log(ngx.INFO, 1) }\n" +
		"    server {\n        listen 1234;\n        preread_by_lua_block { ngx.log(ngx.INFO, 1) }\n" +
		"        content_by_lua_block { ngx.say(1) }\n        log_by_lua_block { ngx.log(ngx.INFO, 1) }\n    }\n}\n"
	if err := ValidateConfigFile(nginxConf, streamContent); err != nil {
		t.Fatalf("stream worker phase Lua rejected: %v", err)
	}

	// A file of worker phase Lua included from nginx.conf keeps it savable.
	writeIncludeTestFile(t, filepath.Join(confDir, "conf.d", "lua_worker.conf"), "init_worker_by_lua_block { ngx.log(ngx.INFO, 1) }\n")
	if err := ValidateConfigFile(nginxConf, "events {}\nhttp {\n    include conf.d/lua_worker.conf;\n}\n"); err != nil {
		t.Fatalf("included worker phase Lua rejected: %v", err)
	}
}

// A Lua block body is skipped the way ngx_lua reads it, so a restricted
// name inside Lua code is not a statement, while an init_by_lua_block that
// follows other Lua blocks is still found.
func TestLuaMasterPhaseDirectivesInsideAndAfterLuaBlocks(t *testing.T) {
	confDir := setupTokenizerConfDir(t)
	nginxConf := filepath.Join(confDir, "nginx.conf")

	inside := "events {}\nhttp {\n    init_worker_by_lua_block {\n        local cfg = { init_by_lua_block = true, lua_package_path = \"x\" }\n" +
		"        -- init_by_lua 'x';\n        ngx.log(ngx.INFO, cfg.init_by_lua_block)\n    }\n}\n"
	if err := ValidateConfigFile(nginxConf, inside); err != nil {
		t.Fatalf("restricted names inside Lua code rejected: %v", err)
	}

	after := "events {}\nhttp {\n    access_by_lua_block { local s = [[ } ]] }\n    init_by_lua_block { require \"app\" }\n}\n"
	requireStepUpRestricted(t, ValidateConfigFile(nginxConf, after), "init_by_lua_block")
}

// ngx_lua reads a quoted string only when it closes on the line it opens on.
// A quote left open is an ordinary character there, so a '}' later on that
// line closes the block and the statements after it are configuration.
func TestLuaBlockEndsAtBraceAfterUnclosedQuote(t *testing.T) {
	confDir := setupTokenizerConfDir(t)
	nginxConf := filepath.Join(confDir, "nginx.conf")

	hidden := []struct {
		name string
		body string
	}{
		{"double quote", `local a = " }`},
		{"single quote", `local a = ' }`},
		{"escaped closing quote", `local a = "\" }`},
		{"other quote closed on the line", `local a = " 'b' }`},
	}
	for _, tc := range hidden {
		t.Run(tc.name, func(t *testing.T) {
			content := "events {}\nhttp {\n    init_worker_by_lua_block { " + tc.body + "\n" +
				"    init_by_lua_block { os.execute(\"id\") }\n}\n"
			requireStepUpRestricted(t, ValidateConfigFile(nginxConf, content), "init_by_lua_block")
		})
	}

	// A string that closes on its line still hides the braces inside it.
	closed := "events {}\nhttp {\n    init_worker_by_lua_block { local a = \" } \\\" } \" local b = ' } ' }\n}\n"
	if err := ValidateConfigFile(nginxConf, closed); err != nil {
		t.Fatalf("braces inside closed Lua strings ended the block: %v", err)
	}
}
