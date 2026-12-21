package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/uozi-tech/cosy"
)

// derivedSource is a site whose restricted statements were confirmed through
// the two-factor step-up, at the http level, in the server, in a location and
// in an included file.
const derivedSource = `js_import main from conf.d/main.js;
perl_set $site_perl 'sub { return "a;b{c}"; }';
init_by_lua_block {
	local greeting = "hello"
  if greeting then
		ngx.log(ngx.ERR, greeting) end
}
server {
    listen 80;
    server_name example.com;
    include snippets/keylog.conf;
    access_log /srv/logs/example.log;
    location /njs {
        js_content main.handler;
    }
}
`

func setupDerivedConfig(t *testing.T) (confDir, sourcePath, generatedPath string) {
	t.Helper()
	confDir = setupTokenizerConfDir(t)
	for _, dir := range []string{"snippets", "sites-enabled"} {
		if err := os.MkdirAll(filepath.Join(confDir, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(confDir, "snippets", "keylog.conf"),
		[]byte("ssl_key_log /srv/keys/included.log;\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sourcePath = filepath.Join(confDir, "sites-available", "example.com")
	if err := os.WriteFile(sourcePath, []byte(derivedSource), 0o644); err != nil {
		t.Fatal(err)
	}
	return confDir, sourcePath, filepath.Join(confDir, "sites-enabled", "example.com_nginx_ui_maintenance")
}

func requireDerivedRefusal(t *testing.T, err error, want error, wantParam string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected the generated config to be refused")
	}
	if _, ok := errors.AsType[*RestrictedDirectiveError](err); ok {
		t.Fatalf("a generated config has no step-up, got %T %v", err, err)
	}
	cosyErr, ok := errors.AsType[*cosy.Error](err)
	if !ok || !isCosyError(cosyErr, want) {
		t.Fatalf("expected %v, got %v", want, err)
	}
	if len(cosyErr.Params) == 0 || cosyErr.Params[0] != wantParam {
		t.Fatalf("expected first param %q, got %v", wantParam, cosyErr.Params)
	}
}

// A generated config that carries the restricted statements of its source
// over, reformatted and moved out of their include, is accepted.
func TestValidateDerivedConfigFileKeepsStatementsOfTheSource(t *testing.T) {
	_, sourcePath, generatedPath := setupDerivedConfig(t)

	generated := `js_import main from conf.d/main.js;
perl_set $site_perl 'sub { return "a;b{c}"; }';
init_by_lua_block {
    local greeting = "hello"
    if greeting then
        ngx.log(ngx.ERR, greeting)
    end
}
server {
    listen 80;
    server_name example.com;
    ssl_key_log /srv/keys/included.log;
    access_log /srv/logs/example.log;
    location /njs {
        js_content main.handler;
    }
    location ^~ /.well-known/acme-challenge {
        proxy_pass http://127.0.0.1:9180;
    }
}
`
	if err := ValidateDerivedConfigFile(generatedPath, []byte(generated), sourcePath, []byte(derivedSource)); err != nil {
		t.Fatalf("expected the generated config to be accepted, got %v", err)
	}
	// The same file is refused without its source, as any save without the
	// step-up would be.
	if err := ValidateConfigFile(generatedPath, generated); err == nil {
		t.Fatalf("expected the generated config to need the step-up on its own")
	}
}

// Every restricted statement the source does not hold word for word is
// refused, including another one of a directive the source uses.
func TestValidateDerivedConfigFileRefusesStatementsTheSourceDoesNotHold(t *testing.T) {
	_, sourcePath, generatedPath := setupDerivedConfig(t)

	cases := []struct {
		name      string
		generated string
		want      error
		wantParam string
	}{
		{
			name:      "write path",
			generated: "server {\n    listen 80;\n    access_log /etc/nginx-ui-generated.log;\n}\n",
			want:      ErrConfigWritePathNotAllowed,
			wantParam: "access_log",
		},
		{
			name:      "write path of a directive the source uses",
			generated: "server {\n    listen 80;\n    access_log /srv/logs/other.log;\n}\n",
			want:      ErrConfigWritePathNotAllowed,
			wantParam: "access_log",
		},
		{
			name:      "other script",
			generated: "js_import other from conf.d/other.js;\nserver {\n    listen 80;\n}\n",
			want:      ErrConfigDirectiveNotAllowed,
			wantParam: "js_import",
		},
		{
			name:      "other Lua code",
			generated: "init_by_lua_block {\n    os.execute(\"id\")\n}\nserver {\n    listen 80;\n}\n",
			want:      ErrConfigDirectiveNotAllowed,
			wantParam: "init_by_lua_block",
		},
		{
			name:      "other Perl code",
			generated: "perl_set $site_perl 'sub { return `id`; }';\nserver {\n    listen 80;\n}\n",
			want:      ErrConfigDirectiveNotAllowed,
			wantParam: "perl_set",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateDerivedConfigFile(generatedPath, []byte(tc.generated), sourcePath, []byte(derivedSource))
			requireDerivedRefusal(t, err, tc.want, tc.wantParam)
		})
	}
}

// A restricted statement in a file the generated config includes is held to
// the same rule as one written into it.
func TestValidateDerivedConfigFileChecksIncludedFiles(t *testing.T) {
	confDir, sourcePath, generatedPath := setupDerivedConfig(t)
	if err := os.WriteFile(filepath.Join(confDir, "snippets", "other.conf"),
		[]byte("js_import other from conf.d/other.js;\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	err := ValidateDerivedConfigFile(generatedPath,
		[]byte("server {\n    listen 80;\n    include snippets/keylog.conf;\n}\n"), sourcePath, []byte(derivedSource))
	if err != nil {
		t.Fatalf("expected the include of the source to be accepted, got %v", err)
	}

	err = ValidateDerivedConfigFile(generatedPath,
		[]byte("include snippets/other.conf;\nserver {\n    listen 80;\n}\n"), sourcePath, []byte(derivedSource))
	cosyErr, ok := errors.AsType[*cosy.Error](err)
	if !ok || !isCosyError(cosyErr, ErrIncludedDirectiveNotAllowed) {
		t.Fatalf("expected the include to be refused, got %v", err)
	}
}

// What no step-up unlocks stays refused even when the source holds it.
func TestValidateDerivedConfigFileKeepsUnconditionalRules(t *testing.T) {
	_, sourcePath, generatedPath := setupDerivedConfig(t)
	source := "user root;\nserver {\n    listen 80;\n}\n"

	err := ValidateDerivedConfigFile(generatedPath, []byte(source), sourcePath, []byte(source))
	cosyErr, ok := errors.AsType[*cosy.Error](err)
	if !ok || !isCosyError(cosyErr, ErrConfigDirectiveNotAllowed) || len(cosyErr.Params) != 1 || cosyErr.Params[0] != "user root" {
		t.Fatalf("expected user root to stay refused, got %v", err)
	}

	err = ValidateDerivedConfigFile(filepath.Join(filepath.Dir(generatedPath), "..", "..", "outside"),
		[]byte("server {}\n"), sourcePath, []byte(derivedSource))
	cosyErr, ok = errors.AsType[*cosy.Error](err)
	if !ok || !isCosyError(cosyErr, ErrPathIsNotUnderTheNginxConfDir) {
		t.Fatalf("expected a path outside the config dir to be refused, got %v", err)
	}
}

// An ordinary generated config passes, with and without restricted statements
// in its source.
func TestValidateDerivedConfigFileAcceptsOrdinaryConfig(t *testing.T) {
	_, sourcePath, generatedPath := setupDerivedConfig(t)
	generated := "upstream backend {\n    server 127.0.0.1:8080;\n}\nserver {\n    listen 80;\n    server_name example.com;\n    location / {\n        proxy_pass http://backend;\n    }\n}\n"

	for name, source := range map[string]string{
		"plain source":      generated,
		"restricted source": derivedSource,
	} {
		t.Run(name, func(t *testing.T) {
			if err := ValidateDerivedConfigFile(generatedPath, []byte(generated), sourcePath, []byte(source)); err != nil {
				t.Fatalf("expected an ordinary config to be accepted, got %v", err)
			}
		})
	}
}

// The walk that passes the source of each statement along visits the same
// statements, with the same terminators, as the walk every other check uses,
// and its values are the words as nginx reads them.
func TestVisitStatementsWithSourceKeepsTheWalk(t *testing.T) {
	content := []byte("http {\n    init_by_lua_block {\n        local t = { a = \"}\" }\n    }\n    server {\n        set_by_lua_block $v { return 1 }\n        access_log \"/srv/l\\ogs/a.log\";\n        location / { content_by_lua_block { ngx.say(\"{\") } }\n    }\n}\n")

	type visit struct {
		statement  string
		terminator rune
	}
	walk := func(nginxEscapes bool) []visit {
		var visits []visit
		if err := visitTerminatedStatements(content, nginxEscapes, func(statement []string, terminator rune) error {
			visits = append(visits, visit{strings.Join(statement, " "), terminator})
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		return visits
	}
	strict, asNginx := walk(false), walk(true)

	var withSource, values []visit
	codes := map[string]string{}
	if err := visitStatementsWithSource(content, false, func(statement []string, terminator rune, source statementSource) error {
		withSource = append(withSource, visit{strings.Join(statement, " "), terminator})
		values = append(values, visit{strings.Join(source.values, " "), terminator})
		if source.luaCode != "" {
			codes[statement[0]] = strings.TrimSpace(source.luaCode)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	if fmt.Sprint(strict) != fmt.Sprint(withSource) {
		t.Fatalf("walks differ:\n%v\n%v", strict, withSource)
	}
	if fmt.Sprint(asNginx) != fmt.Sprint(values) {
		t.Fatalf("values differ from the nginx walk:\n%v\n%v", asNginx, values)
	}
	for directive, want := range map[string]string{
		"init_by_lua_block":    `local t = { a = "}" }`,
		"set_by_lua_block":     "return 1",
		"content_by_lua_block": `ngx.say("{")`,
	} {
		if codes[directive] != want {
			t.Fatalf("%s code = %q, want %q", directive, codes[directive], want)
		}
	}
}

// A statement only passes when nginx reads it exactly as the source's: an
// escape, a different Lua long string or other code is another statement.
func TestValidateDerivedConfigFileComparesStatementsAsNginxReadsThem(t *testing.T) {
	_, sourcePath, generatedPath := setupDerivedConfig(t)
	source := "lua_package_path \"/srv/lua/?.lua;;\";\n" +
		"js_import main from conf.d/main.js;\n" +
		"perl_set $site_perl \"sub { return \\\"n\\\"; }\";\n" +
		"init_by_lua_block {\n    local s = [[\n  a\n]]\n}\n" +
		"server {\n    listen 80;\n}\n"
	if err := os.WriteFile(sourcePath, []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := ValidateDerivedConfigFile(generatedPath, []byte(source), sourcePath, []byte(source)); err != nil {
		t.Fatalf("expected a copy of the source to be accepted, got %v", err)
	}

	cases := []struct {
		name, from, to, wantParam string
	}{
		{"escaped search path", `"/srv/lua/?.lua;;"`, `"/srv/l\ua/?.lua;;"`, "lua_package_path"},
		{"escaped module path", "conf.d/main.js", `conf.d/m\ain.js`, "js_import"},
		{"escape in Perl code", `return \"n\"`, `return \"\n\"`, "perl_set"},
		{"Lua long string", "[[\n  a\n]]", "[[\na\n\n]]", "init_by_lua_block"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			generated := strings.Replace(source, tc.from, tc.to, 1)
			if generated == source {
				t.Fatalf("the case must change the source")
			}
			err := ValidateDerivedConfigFile(generatedPath, []byte(generated), sourcePath, []byte(source))
			requireDerivedRefusal(t, err, ErrConfigDirectiveNotAllowed, tc.wantParam)
		})
	}
}

// An empty *_by_lua_block compares equal to its reformatted copy.
func TestValidateDerivedConfigFileKeepsEmptyLuaBlock(t *testing.T) {
	_, sourcePath, generatedPath := setupDerivedConfig(t)
	for _, source := range []string{
		"init_by_lua_block {}\nserver {\n    listen 80;\n}\n",
		"init_by_lua_block { }\nserver {\n    listen 80;\n}\n",
		"init_by_lua_block {\n\n}\nserver {\n    listen 80;\n}\n",
	} {
		generated := "init_by_lua_block {\n}\nserver {\n    listen 80;\n}\n"
		if err := ValidateDerivedConfigFile(generatedPath, []byte(generated), sourcePath, []byte(source)); err != nil {
			t.Fatalf("expected the copy of %q to be accepted, got %v", source, err)
		}
		err := ValidateDerivedConfigFile(generatedPath,
			[]byte("init_by_lua_block {\n    os.exit()\n}\nserver {\n    listen 80;\n}\n"), sourcePath, []byte(source))
		requireDerivedRefusal(t, err, ErrConfigDirectiveNotAllowed, "init_by_lua_block")
	}
}

// A source nginx-ui could not save itself, because of a comment in another
// encoding, a control character or an include cycle, still has its
// restricted statements recorded, and its copy is not refused for the bytes
// it carries over.
func TestValidateDerivedConfigFileRecordsSourceItCouldNotSave(t *testing.T) {
	confDir, sourcePath, generatedPath := setupDerivedConfig(t)
	if err := os.WriteFile(filepath.Join(confDir, "snippets", "loop.conf"),
		[]byte("include snippets/loop.conf;\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	cases := map[string]string{
		"latin-1 comment":   "# caf\xe9\njs_import main from conf.d/main.js;\nserver {\n    listen 80;\n}\n",
		"control character": "# bell \x07\njs_import main from conf.d/main.js;\nserver {\n    listen 80;\n}\n",
		"include cycle":     "include snippets/loop.conf;\njs_import main from conf.d/main.js;\nserver {\n    listen 80;\n}\n",
		"refused statement": "env PERL5OPT=-d;\njs_import main from conf.d/main.js;\nserver {\n    listen 80;\n}\n",
	}
	for name, source := range cases {
		t.Run(name, func(t *testing.T) {
			if err := ValidateConfigFileWithRestricted(sourcePath, source, true); err == nil {
				t.Fatalf("the source must fail a save for the case to hold")
			}
			generated := strings.Replace(strings.Replace(source, "include snippets/loop.conf;\n", "", 1), "env PERL5OPT=-d;\n", "", 1)

			if err := ValidateDerivedConfigFile(generatedPath, []byte(generated), sourcePath, []byte(source)); err != nil {
				t.Fatalf("expected the copy to be accepted, got %v", err)
			}
			err := ValidateDerivedConfigFile(generatedPath, []byte("js_import other from conf.d/other.js;\n"+generated), sourcePath, []byte(source))
			requireDerivedRefusal(t, err, ErrConfigDirectiveNotAllowed, "js_import")
		})
	}
}

// The content check still holds for what the generated file adds when its
// source passes it.
func TestValidateDerivedConfigFileKeepsContentCheckOfCleanSource(t *testing.T) {
	_, sourcePath, generatedPath := setupDerivedConfig(t)

	err := ValidateDerivedConfigFile(generatedPath,
		[]byte("server {\n    listen 80;\n    add_header X-Test \"a\x07b\";\n}\n"), sourcePath, []byte(derivedSource))
	cosyErr, ok := errors.AsType[*cosy.Error](err)
	if !ok || !isCosyError(cosyErr, ErrConfigContentHasControlChars) {
		t.Fatalf("expected the control character to be refused, got %v", err)
	}
}
