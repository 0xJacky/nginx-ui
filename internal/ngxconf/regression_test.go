package ngxconf_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/0xJacky/Nginx-UI/internal/ngxconf/dumper"
	"github.com/0xJacky/Nginx-UI/internal/ngxconf/edit"
	"github.com/0xJacky/Nginx-UI/internal/ngxconf/parser"
)

// TestRegression_NginxUI_307_699_866_EmptyAndTrailingComments verifies empty
// files, comment-only files, and trailing comments before '}' and EOF.
func TestRegression_NginxUI_307_699_866_EmptyAndTrailingComments(t *testing.T) {
	t.Run("empty config", func(t *testing.T) {
		cfg, err := parser.ParseString("")
		if err != nil {
			t.Fatalf("ParseString(\"\") error = %v", err)
		}
		if got := dumper.DumpConfig(cfg, dumper.IndentedStyle); got != "" {
			t.Fatalf("DumpConfig(\"\") = %q, want empty", got)
		}
	})

	t.Run("comment-only config", func(t *testing.T) {
		src := "# placeholder config\n# managed manually\n"
		cfg, err := parser.ParseString(src)
		if err != nil {
			t.Fatalf("ParseString(comments) error = %v", err)
		}
		if len(cfg.Block.Directives) != 0 {
			t.Fatalf("expected 0 directives, got %d", len(cfg.Block.Directives))
		}
		if len(cfg.Block.TrailingComments) != 2 {
			t.Fatalf("expected 2 trailing comments, got %d", len(cfg.Block.TrailingComments))
		}
		got := dumper.DumpConfig(cfg, dumper.IndentedStyle)
		if got != strings.TrimRight(src, "\n") {
			t.Fatalf("DumpConfig() =\n%s\nwant:\n%s", got, strings.TrimRight(src, "\n"))
		}
	})

	t.Run("trailing comments before closing brace and EOF do not leak", func(t *testing.T) {
		src := `server {
    listen 80;
    # trailing inside server 1
}
server {
    listen 443 ssl;
    # trailing inside server 2
}
# trailing at EOF`
		cfg, err := parser.ParseString(src)
		if err != nil {
			t.Fatalf("ParseString error = %v", err)
		}
		if len(cfg.Block.Directives) != 2 {
			t.Fatalf("expected 2 servers, got %d", len(cfg.Block.Directives))
		}
		if len(cfg.Block.Directives[1].LeadingComments) != 0 {
			t.Fatalf("server 1 trailing comment leaked into server 2: %+v", cfg.Block.Directives[1].LeadingComments)
		}
		got := dumper.DumpConfig(cfg, dumper.IndentedStyle)
		if got != src {
			t.Fatalf("DumpConfig() =\n%s\nwant:\n%s", got, src)
		}
	})
}

// TestRegression_NginxUI_2015_InlineComments verifies "# managed by Certbot"
// and inline comments across directives, upstreams, if blocks, and locations.
func TestRegression_NginxUI_2015_InlineComments(t *testing.T) {
	src := `upstream backend {
    server 10.0.0.1:8080; # primary node
}
server {
    listen 443 ssl; # managed by Certbot
    ssl_certificate /etc/letsencrypt/live/example.com/fullchain.pem; # managed by Certbot
    if ($host = example.com) {
        return 301 https://$host$request_uri; # redirect to https
    }
    location / {
        proxy_pass http://backend; # app server
    }
}`
	cfg, err := parser.ParseString(src)
	if err != nil {
		t.Fatalf("ParseString error = %v", err)
	}
	got := dumper.DumpConfig(cfg, dumper.IndentedStyle)
	if got != src {
		t.Fatalf("DumpConfig() =\n%s\nwant:\n%s", got, src)
	}
	// Verify space between ';' and '#' (no ";#").
	if strings.Contains(got, ";#") {
		t.Fatalf("inline comment missing space after semicolon:\n%s", got)
	}
}

// TestRegression_NginxUI_2038_2044_TopLevelDirectivesBesideServer verifies
// top-level upstream, map, and limit_req_zone are preserved alongside servers.
func TestRegression_NginxUI_2038_2044_TopLevelDirectivesBesideServer(t *testing.T) {
	src := `limit_req_zone $binary_remote_addr zone=api:10m rate=10r/s;
map $http_upgrade $connection_upgrade {
    default upgrade;
    '' close;
}
upstream app {
    server 127.0.0.1:8080;
}
server {
    listen 80;
    location / {
        limit_req zone=api burst=20;
        proxy_pass http://app;
    }
}`
	cfg, err := parser.ParseString(src)
	if err != nil {
		t.Fatalf("ParseString error = %v", err)
	}
	if len(cfg.Block.Directives) != 4 {
		t.Fatalf("expected 4 top-level directives, got %d", len(cfg.Block.Directives))
	}
	got := dumper.DumpConfig(cfg, dumper.IndentedStyle)
	if got != src {
		t.Fatalf("DumpConfig() =\n%s\nwant:\n%s", got, src)
	}
}

// TestRegression_NginxUI_2068_LuaBlocksRoundTripAndFormat verifies
// ssl_certificate_by_lua_block and set_by_lua_block with parameter and '#' len.
func TestRegression_NginxUI_2068_LuaBlocksRoundTripAndFormat(t *testing.T) {
	src := `server {
    listen 443 ssl;
    server_name example.com;
    ssl_certificate_by_lua_block {
        auto_ssl:ssl_certificate()
    }
    set_by_lua_block $res {
        local items={1,2,3}
        return #items
    }
    location / {
        return 204;
    }
}`
	cfg, err := parser.ParseString(src)
	if err != nil {
		t.Fatalf("ParseString error = %v", err)
	}
	got := dumper.DumpConfig(cfg, dumper.IndentedStyle)
	want := `server {
    listen 443 ssl;
    server_name example.com;
    ssl_certificate_by_lua_block {
        auto_ssl:ssl_certificate()
    }
    set_by_lua_block $res {
        local items = { 1, 2, 3 }
        return #items
    }
    location / {
        return 204;
    }
}`
	if got != want {
		t.Fatalf("DumpConfig() =\n%s\nwant:\n%s", got, want)
	}
	// Re-parse dumped output to confirm idempotency.
	cfg2, err := parser.ParseString(got)
	if err != nil {
		t.Fatalf("re-parse error = %v", err)
	}
	if got2 := dumper.DumpConfig(cfg2, dumper.IndentedStyle); got2 != want {
		t.Fatalf("second dump not idempotent:\n%s", got2)
	}
}

// TestRegression_NginxUI_2084_2089_CommentedAndThirdPartyDirectives verifies
// commented load_module is not parsed as an active directive, and third-party
// module directives parse cleanly without "unknown directive" errors.
func TestRegression_NginxUI_2084_2089_CommentedAndThirdPartyDirectives(t *testing.T) {
	src := `# load_module modules/ngx_http_perl_module.so;
load_module modules/ngx_http_js_module.so;
rtmp {
    server {
        listen 1935;
        application live {
            live on;
        }
    }
}
http {
    js_import main from http.js;
    perl_modules perl/lib;
    server {
        listen 80;
        more_set_headers "Server: Custom";
        js_content main.hello;
    }
}`
	cfg, err := parser.ParseString(src)
	if err != nil {
		t.Fatalf("ParseString error = %v", err)
	}
	loadModules := cfg.FindDirectives("load_module")
	if len(loadModules) != 1 {
		t.Fatalf("expected 1 active load_module directive, got %d", len(loadModules))
	}
	if loadModules[0].ParamValues()[0] != "modules/ngx_http_js_module.so" {
		t.Fatalf("unexpected load_module param: %v", loadModules[0].ParamValues())
	}
	for _, name := range []string{"rtmp", "js_import", "perl_modules", "more_set_headers", "js_content"} {
		if len(cfg.FindDirectives(name)) != 1 {
			t.Fatalf("expected directive %q to be parsed", name)
		}
	}
}

// TestRegression_NginxUI_2151_MultipleDirectivesOneLine verifies multiple
// directives sharing a single line parse cleanly in both parser and edit.
func TestRegression_NginxUI_2151_MultipleDirectivesOneLine(t *testing.T) {
	src := `upstream app { server a:80; server b:80; }
server { listen 80; location /api/ { proxy_pass http://127.0.0.1:3000; } }
`
	cfg, err := parser.ParseString(src)
	if err != nil {
		t.Fatalf("parser.ParseString error = %v", err)
	}
	if len(cfg.Block.Directives) != 2 {
		t.Fatalf("expected 2 top-level blocks, got %d", len(cfg.Block.Directives))
	}
	if len(cfg.Block.Directives[0].Block.Directives) != 2 {
		t.Fatalf("expected 2 upstream servers, got %d", len(cfg.Block.Directives[0].Block.Directives))
	}
	locs := cfg.FindDirectives("location")
	if len(locs) != 1 || len(locs[0].Block.Directives) != 1 || locs[0].Block.Directives[0].Name != "proxy_pass" {
		t.Fatalf("unexpected location AST: %+v", locs)
	}

	roots, err := edit.Parse(src)
	if err != nil {
		t.Fatalf("edit.Parse error = %v", err)
	}
	if len(roots) != 2 || len(roots[0].Children) != 2 || len(roots[1].Children) != 2 {
		t.Fatalf("unexpected edit.Parse structure: %+v", roots)
	}
}

// TestRegression_NginxUI_2198_EditSharedLineAndSingleLineBlockComments guards
// RemoveSpans on shared lines, nested spans, and InsertLines / InsertBefore
// with comments inside single-line blocks.
func TestRegression_NginxUI_2198_EditSharedLineAndSingleLineBlockComments(t *testing.T) {
	t.Run("remove shared-line directives", func(t *testing.T) {
		src := "server {\n    a; b;\n}\n"
		roots, err := edit.Parse(src)
		if err != nil {
			t.Fatal(err)
		}
		ch := roots[0].Children
		got := edit.RemoveSpans(src, []edit.Span{
			{Start: ch[0].Start, End: ch[0].End},
			{Start: ch[1].Start, End: ch[1].End},
		})
		if got != "server {\n}\n" {
			t.Fatalf("RemoveSpans = %q, want %q", got, "server {\n}\n")
		}
	})

	t.Run("remove nested spans", func(t *testing.T) {
		src := "server {\n    a; b; c;\n}\n"
		got := edit.RemoveSpans(src, []edit.Span{
			{Start: 13, End: 18},
			{Start: 16, End: 18},
		})
		if got != "server {\n    c;\n}\n" {
			t.Fatalf("RemoveSpans = %q, want %q", got, "server {\n    c;\n}\n")
		}
	})

	t.Run("InsertLines with comment in single-line block does not swallow closing brace", func(t *testing.T) {
		src := "server {\n    location / { root /var/www; }\n}\n"
		roots, err := edit.Parse(src)
		if err != nil {
			t.Fatal(err)
		}
		loc := edit.LocationBlocks(edit.ServerBlocks(roots)[0])[0]
		out := edit.InsertLines(src, loc, false, nil, []string{"# managed rule", "allow all;"})
		if _, err := parser.ParseString(out); err != nil {
			t.Fatalf("InsertLines produced invalid Nginx:\n%s\nerr: %v", out, err)
		}
		if _, err := edit.Parse(out); err != nil {
			t.Fatalf("edit.Parse failed on InsertLines output:\n%s\nerr: %v", out, err)
		}
	})

	t.Run("InsertBefore with comment in single-line block does not swallow closing brace", func(t *testing.T) {
		src := "server { listen 80; location / { root /var/www; } }\n"
		roots, err := edit.Parse(src)
		if err != nil {
			t.Fatal(err)
		}
		loc := roots[0].Children[1]
		out := edit.InsertBefore(src, loc, []string{"# guard", "deny 1.2.3.4;"})
		if _, err := parser.ParseString(out); err != nil {
			t.Fatalf("InsertBefore produced invalid Nginx:\n%s\nerr: %v", out, err)
		}
	})
}

// TestRegression_Gonginx_1_3_42_65_QuotingEscapesAndBackticks verifies empty
// quoted keys, quoted paths with spaces, trailing escaped backslashes, and
// backticks in sub_filter / regex parameters.
func TestRegression_Gonginx_1_3_42_65_QuotingEscapesAndBackticks(t *testing.T) {
	src := "map $http_upgrade $connection_upgrade {\n" +
		"    '' close;\n" +
		"    \"\" 0;\n" +
		"}\n" +
		"server {\n" +
		"    root \"/var/www/my site\";\n" +
		"    set $trail \"foo\\\\\";\n" +
		"    sub_filter `old` `new`;\n" +
		"}"

	cfg, err := parser.ParseString(src)
	if err != nil {
		t.Fatalf("ParseString error = %v", err)
	}

	srv := cfg.Block.Directives[1]
	if got := srv.Block.Directives[0].ParamValues()[0]; got != "/var/www/my site" {
		t.Fatalf("quoted path Value = %q, want %q", got, "/var/www/my site")
	}
	if got := srv.Block.Directives[1].ParamValues()[1]; got != `foo\` {
		t.Fatalf("trailing backslash Value = %q, want %q", got, `foo\`)
	}
	if got := srv.Block.Directives[2].ParamValues(); len(got) != 2 || got[0] != "`old`" || got[1] != "`new`" {
		t.Fatalf("backtick sub_filter params = %v", got)
	}

	dumped := dumper.DumpConfig(cfg, dumper.IndentedStyle)
	if dumped != src {
		t.Fatalf("DumpConfig() =\n%s\nwant:\n%s", dumped, src)
	}
}

// TestRegression_Gonginx_13_20_22_26_73_LuaFormatter verifies Lua '#' length
// operator, braces inside Lua strings/long-strings/comments, table computed
// keys { [k] = exp }, chained calls foo():bar().baz, and inline '--' comments.
func TestRegression_Gonginx_13_20_22_26_73_LuaFormatter(t *testing.T) {
	src := `server {
    content_by_lua_block {
        -- comment with } and { braces
        --[[
            long comment with } brace
        ]]
        local s1 = "brace } inside string"
        local s2 = [[long string } with { braces]]
        local t = { [k] = exp }
        local n = #t -- length operator must stay #t
        local v = foo():bar().baz
        ngx.say(n, v, s1, s2, t)
    }
}`
	cfg, err := parser.ParseString(src)
	if err != nil {
		t.Fatalf("ParseString error = %v", err)
	}
	got := dumper.DumpConfig(cfg, dumper.IndentedStyle)
	for _, wantSub := range []string{
		"local n = #t -- length operator must stay #t",
		"local t = { [k] = exp }",
		"local v = foo():bar().baz",
		`local s1 = "brace } inside string"`,
		"local s2 = [[long string } with { braces]]",
	} {
		if !strings.Contains(got, wantSub) {
			t.Fatalf("dumped Lua missing %q:\n%s", wantSub, got)
		}
	}
	if strings.Contains(got, "--t") {
		t.Fatalf("Lua length operator #t was mangled into comment:\n%s", got)
	}
}

// TestRegression_Gonginx_16_17_48_VariableBraces verifies ${host}suffix,
// "${var}", and ${var}} in unquoted and quoted parameters.
func TestRegression_Gonginx_16_17_48_VariableBraces(t *testing.T) {
	src := `server {
    set $a ${host}suffix;
    set $b "${var}";
    set $c ${var}};
}`
	cfg, err := parser.ParseString(src)
	if err != nil {
		t.Fatalf("ParseString error = %v", err)
	}
	dirs := cfg.Block.Directives[0].Block.Directives
	if len(dirs) != 3 {
		t.Fatalf("expected 3 set directives, got %d", len(dirs))
	}
	if dirs[0].ParamValues()[1] != "${host}suffix" {
		t.Fatalf("param 0 = %q", dirs[0].ParamValues()[1])
	}
	if dirs[1].ParamValues()[1] != "${var}" || dirs[1].ParamRaws()[1] != `"${var}"` {
		t.Fatalf("param 1 = %q / %q", dirs[1].ParamValues()[1], dirs[1].ParamRaws()[1])
	}
	if dirs[2].ParamValues()[1] != "${var}}" {
		t.Fatalf("param 2 = %q", dirs[2].ParamValues()[1])
	}
	if got := dumper.DumpConfig(cfg, dumper.IndentedStyle); got != src {
		t.Fatalf("DumpConfig() =\n%s\nwant:\n%s", got, src)
	}
}

// TestRegression_Gonginx_27_50_54_MultilineLogFormat verifies multi-line
// log_format preserves relative line breaks and per-line inline comments.
func TestRegression_Gonginx_27_50_54_MultilineLogFormat(t *testing.T) {
	src := `http {
    log_format main '$remote_addr - $remote_user [$time_local] "$request" ' # client & request
        '$status $body_bytes_sent "$http_referer" ' # response
        '"$http_user_agent" "$http_x_forwarded_for"'; # client headers
}`
	cfg, err := parser.ParseString(src)
	if err != nil {
		t.Fatalf("ParseString error = %v", err)
	}
	lf := cfg.FindDirectives("log_format")[0]
	if len(lf.Parameters) != 4 {
		t.Fatalf("expected 4 log_format params, got %d", len(lf.Parameters))
	}
	if lf.Parameters[0].RelativeLine != 0 || lf.Parameters[1].RelativeLine != 0 ||
		lf.Parameters[2].RelativeLine != 1 || lf.Parameters[3].RelativeLine != 2 {
		t.Fatalf("unexpected RelativeLines: %+v", lf.Parameters)
	}
	if got := dumper.DumpConfig(cfg, dumper.IndentedStyle); got != src {
		t.Fatalf("DumpConfig() =\n%s\nwant:\n%s", got, src)
	}
}

// TestRegression_Gonginx_30_43_44_MimeTypes verifies mime.types blocks with
// slash-containing MIME type directive names parse and dump cleanly.
func TestRegression_Gonginx_30_43_44_MimeTypes(t *testing.T) {
	src := `types {
    text/html html htm shtml;
    application/octet-stream bin exe dll;
    application/vnd.ms-fontobject eot;
}`
	cfg, err := parser.ParseString(src)
	if err != nil {
		t.Fatalf("ParseString error = %v", err)
	}
	typesBlock := cfg.Block.Directives[0].Block
	if len(typesBlock.Directives) != 3 {
		t.Fatalf("expected 3 mime directives, got %d", len(typesBlock.Directives))
	}
	if typesBlock.Directives[0].Name != "text/html" {
		t.Fatalf("got %q, want text/html", typesBlock.Directives[0].Name)
	}
	if got := dumper.DumpConfig(cfg, dumper.IndentedStyle); got != src {
		t.Fatalf("DumpConfig() =\n%s\nwant:\n%s", got, src)
	}
}

// TestRegression_Gonginx_53_64_67_76_IncludesHiddenAndCycles verifies ParseFS
// and ParseFile wildcard include parity (skipping dotfiles on conf.d/* while
// allowing .conf.d/*) and include cycle protection.
func TestRegression_Gonginx_53_64_67_76_IncludesHiddenAndCycles(t *testing.T) {
	t.Run("ParseFS hidden dotfiles and explicit dot dir", func(t *testing.T) {
		fsys := fstest.MapFS{
			"nginx.conf": &fstest.MapFile{Data: []byte(`
http {
    include conf.d/*;
    include .conf.d/*;
}
`)},
			"conf.d/a.conf":    &fstest.MapFile{Data: []byte("server { listen 80; }\n")},
			"conf.d/.DS_Store": &fstest.MapFile{Data: []byte("{{{ broken\n")},
			".conf.d/b.conf":   &fstest.MapFile{Data: []byte("server { listen 81; }\n")},
			".conf.d/.swp":     &fstest.MapFile{Data: []byte("{{{ broken\n")},
		}
		cfg, err := parser.ParseFS(fsys, "nginx.conf", parser.Options{ParseIncludes: true})
		if err != nil {
			t.Fatalf("ParseFS error = %v", err)
		}
		if got := len(cfg.FindDirectives("server")); got != 2 {
			t.Fatalf("expected 2 servers, got %d", got)
		}
	})

	t.Run("ParseFile cycle detection", func(t *testing.T) {
		dir := t.TempDir()
		aPath := filepath.Join(dir, "a.conf")
		bPath := filepath.Join(dir, "b.conf")
		if err := os.WriteFile(aPath, []byte("include b.conf;\nworker_processes 2;\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(bPath, []byte("include a.conf;\nworker_connections 512;\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		// Default: skips cycle safely without looping.
		cfg, err := parser.ParseFile(aPath, parser.Options{ParseIncludes: true})
		if err != nil {
			t.Fatalf("ParseFile cycle skip error = %v", err)
		}
		if len(cfg.FindDirectives("worker_connections")) != 1 {
			t.Fatalf("expected b.conf directive to be included")
		}

		// Strict cycle error mode.
		_, err = parser.ParseFile(aPath, parser.Options{
			ParseIncludes:       true,
			ErrorOnIncludeCycle: true,
		})
		if !errors.Is(err, parser.ErrIncludeCycle) {
			t.Fatalf("expected ErrIncludeCycle, got %v", err)
		}
	})
}

// TestRegression_DeepLuaNestingLinearOutput verifies that deeply nested Lua
// constructs inside *_by_lua_block fall back to Reindent instead of producing
// quadratic indentation growth, remain valid Nginx, and dump idempotently.
func TestRegression_DeepLuaNestingLinearOutput(t *testing.T) {
	const depth = 4000
	var b strings.Builder
	b.WriteString("server {\n    content_by_lua_block {\n")
	for i := 0; i < depth; i++ {
		b.WriteString("do\n")
	}
	b.WriteString("ngx.say(1)\n")
	for i := 0; i < depth; i++ {
		b.WriteString("end\n")
	}
	b.WriteString("    }\n}\n")
	src := b.String()

	cfg, err := parser.ParseString(src)
	if err != nil {
		t.Fatalf("ParseString error = %v", err)
	}

	dumped := dumper.DumpConfig(cfg, dumper.IndentedStyle)
	const maxExpectedBytes = 200 * 1024
	if len(dumped) >= maxExpectedBytes {
		t.Fatalf("dumped output grew unexpectedly large: %d bytes (limit %d)", len(dumped), maxExpectedBytes)
	}

	cfg2, err := parser.ParseString(dumped)
	if err != nil {
		t.Fatalf("re-parse of dumped deep Lua block failed: %v", err)
	}
	dumped2 := dumper.DumpConfig(cfg2, dumper.IndentedStyle)
	if dumped2 != dumped {
		t.Fatalf("second dump of deep Lua block not idempotent (len1=%d, len2=%d)", len(dumped), len(dumped2))
	}
}

// FuzzParseAndDump verifies that arbitrary input never panics or hangs in
// parser.ParseString, dumper.DumpConfig, or edit.Parse, and that every
// successfully parsed configuration dumps to valid Nginx syntax that re-parses
// without error.
func FuzzParseAndDump(f *testing.F) {
	seeds := []string{
		"",
		"# only a comment\n",
		"server { listen 80; # inline\n}\n",
		"server { # hdr\n  listen 443 ssl;\n  # trail\n} # ftr\n",
		"map $a $b { '' close; \"\" 0; }\n",
		"http { log_format main 'a' # c1\n 'b'; # c2\n }\n",
		"foo # comment\n;\n",
		"listen 80 # c1\n; # c2\nserver_name example.com;\n",
		"bar # comment\n{\n}\n",
		"content_by_lua_block # c\n{\n    ngx.say(1)\n}\n",
		"set_by_lua_block $res # c\n{\n    return 1\n}\n",
		"server { set_by_lua_block $x { local t = { [k] = 1 } return #t } }\n",
		"server { content_by_lua_block { local a = \" }\n listen 80; }\n",
		"types { text/html html htm; }\n",
		"set $x ${host}suffix;\n",
		"server { listen 80 }",
		"server { \"unterminated",
		"0{''\";}",
		"0{''#a;}",
	}
	for _, s := range seeds {
		f.Add(s)
	}

	f.Fuzz(func(t *testing.T, src string) {
		// edit.Parse must never panic or hang on any input.
		_, _ = edit.Parse(src)

		cfg, err := parser.ParseString(src)
		if err != nil {
			return
		}

		dumped := dumper.DumpConfig(cfg, dumper.IndentedStyle)
		cfg2, err := parser.ParseString(dumped)
		if err != nil {
			t.Fatalf("dumped config failed to re-parse:\nsrc=%q\ndumped=%q\nerr=%v", src, dumped, err)
		}
		if _, err := edit.Parse(dumped); err != nil {
			t.Fatalf("dumped config failed edit.Parse:\nsrc=%q\ndumped=%q\nerr=%v", src, dumped, err)
		}

		// Second dump must be strictly identical to first dump (first-pass idempotency).
		dumped2 := dumper.DumpConfig(cfg2, dumper.IndentedStyle)
		if dumped2 != dumped {
			t.Fatalf("dump not idempotent on first pass:\nsrc=%q\ndumped=%q\ndumped2=%q", src, dumped, dumped2)
		}
	})
}
