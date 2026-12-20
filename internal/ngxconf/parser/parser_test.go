package parser_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/0xJacky/Nginx-UI/internal/ngxconf/lexer"
	"github.com/0xJacky/Nginx-UI/internal/ngxconf/parser"
)

func TestParseEmptyAndCommentOnly(t *testing.T) {
	cfg, err := parser.ParseString("")
	if err != nil {
		t.Fatalf("ParseString(\"\") error = %v", err)
	}
	if cfg.Block == nil || len(cfg.Block.Directives) != 0 || len(cfg.Block.TrailingComments) != 0 {
		t.Fatalf("unexpected empty config AST: %+v", cfg.Block)
	}

	cfg, err = parser.ParseString("# header comment\n\n# second comment\n")
	if err != nil {
		t.Fatalf("ParseString(comments) error = %v", err)
	}
	if len(cfg.Block.Directives) != 0 {
		t.Fatalf("expected 0 directives, got %d", len(cfg.Block.Directives))
	}
	if len(cfg.Block.TrailingComments) != 2 {
		t.Fatalf("expected 2 trailing comments, got %d", len(cfg.Block.TrailingComments))
	}
	if !cfg.Block.TrailingComments[0].BlankLineAfter {
		t.Fatalf("expected BlankLineAfter=true on first comment")
	}
}

func TestParseSyntaxErrors(t *testing.T) {
	cases := []struct {
		name     string
		src      string
		sentinel error
	}{
		{name: "unexpected closing brace at root", src: "}", sentinel: parser.ErrUnexpectedToken},
		{name: "unclosed block at EOF", src: "server {\n  listen 80;\n", sentinel: parser.ErrUnexpectedEOF},
		{name: "stray semicolon", src: ";", sentinel: parser.ErrUnexpectedToken},
		{name: "stray semicolon in block", src: "server { ; }", sentinel: parser.ErrUnexpectedToken},
		{name: "block without directive name", src: "{ listen 80; }", sentinel: parser.ErrUnexpectedToken},
		{name: "missing semicolon before brace", src: "server { listen 80 }", sentinel: parser.ErrUnexpectedToken},
		{name: "missing semicolon at EOF", src: "listen 80", sentinel: parser.ErrUnexpectedEOF},
		{name: "unterminated quote", src: `server_name "example.com;`, sentinel: lexer.ErrUnterminatedQuote},
		{name: "unterminated lua block", src: "content_by_lua_block { local x = 1", sentinel: lexer.ErrUnterminatedLuaBlock},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parser.ParseString(tc.src)
			if err == nil {
				t.Fatalf("ParseString(%q) succeeded, want error %v", tc.src, tc.sentinel)
			}
			if !errors.Is(err, tc.sentinel) {
				t.Fatalf("ParseString(%q) error = %v, want errors.Is(..., %v)", tc.src, err, tc.sentinel)
			}
			var synErr *parser.SyntaxError
			if !errors.As(err, &synErr) {
				t.Fatalf("expected *parser.SyntaxError, got %T", err)
			}
			if synErr.Line < 1 || synErr.Column < 1 {
				t.Fatalf("expected valid line/column, got %+v", synErr)
			}
		})
	}
}

func TestParseCommentsNoCrossBlockLeak(t *testing.T) {
	src := `server { # block header
    # leading listen
    listen 80; # inline listen
    # trailing inside server 1
} # end server 1

server {
    listen 443 ssl;
}
# trailing at EOF
`
	cfg, err := parser.ParseString(src)
	if err != nil {
		t.Fatalf("ParseString error = %v", err)
	}
	if len(cfg.Block.Directives) != 2 {
		t.Fatalf("expected 2 servers, got %d", len(cfg.Block.Directives))
	}

	srv1 := cfg.Block.Directives[0]
	srv2 := cfg.Block.Directives[1]

	if srv1.Block.HeaderComment != "# block header" {
		t.Fatalf("HeaderComment = %q, want %q", srv1.Block.HeaderComment, "# block header")
	}
	if srv1.Block.FooterComment != "# end server 1" {
		t.Fatalf("FooterComment = %q, want %q", srv1.Block.FooterComment, "# end server 1")
	}
	if len(srv1.Block.TrailingComments) != 1 || srv1.Block.TrailingComments[0].Raw != "# trailing inside server 1" {
		t.Fatalf("srv1 TrailingComments = %+v", srv1.Block.TrailingComments)
	}
	if len(srv2.LeadingComments) != 0 {
		t.Fatalf("comment leaked into srv2.LeadingComments: %+v", srv2.LeadingComments)
	}
	if len(cfg.Block.TrailingComments) != 1 || cfg.Block.TrailingComments[0].Raw != "# trailing at EOF" {
		t.Fatalf("root TrailingComments = %+v", cfg.Block.TrailingComments)
	}

	listen := srv1.Block.Directives[0]
	if len(listen.LeadingComments) != 1 || listen.LeadingComments[0].Raw != "# leading listen" {
		t.Fatalf("listen LeadingComments = %+v", listen.LeadingComments)
	}
	if len(listen.InlineComments) != 1 || listen.InlineComments[0].Raw != "# inline listen" || listen.InlineComments[0].RelativeLine != 0 {
		t.Fatalf("listen InlineComments = %+v", listen.InlineComments)
	}
}

func TestParseLuaBlocksAndQuotedMapKeys(t *testing.T) {
	src := `map $http_upgrade $connection_upgrade {
    default upgrade;
    '' close;
    "" 0;
}

server {
    set_by_lua_block $res {
        local items = { 1, 2, 3 }
        return #items
    }
    content_by_lua_block {
        ngx.say("ok")
    }
}
`
	cfg, err := parser.ParseString(src)
	if err != nil {
		t.Fatalf("ParseString error = %v", err)
	}

	mapDir := cfg.Block.Directives[0]
	if len(mapDir.Block.Directives) != 3 {
		t.Fatalf("expected 3 map entries, got %d", len(mapDir.Block.Directives))
	}
	if mapDir.Block.Directives[1].Name != "" || mapDir.Block.Directives[1].RawName != "''" || mapDir.Block.Directives[1].Quote != '\'' {
		t.Fatalf("unexpected empty single-quoted map key: %+v", mapDir.Block.Directives[1])
	}
	if mapDir.Block.Directives[2].Name != "" || mapDir.Block.Directives[2].RawName != `""` || mapDir.Block.Directives[2].Quote != '"' {
		t.Fatalf("unexpected empty double-quoted map key: %+v", mapDir.Block.Directives[2])
	}

	srv := cfg.Block.Directives[1]
	setLua := srv.Block.Directives[0]
	if !setLua.IsLuaBlock() || len(setLua.Parameters) != 1 || setLua.Parameters[0].Value != "$res" {
		t.Fatalf("unexpected set_by_lua_block: %+v", setLua)
	}
	if !strings.Contains(setLua.Block.LuaCode, "return #items") {
		t.Fatalf("unexpected LuaCode: %q", setLua.Block.LuaCode)
	}
	contentLua := srv.Block.Directives[1]
	if !contentLua.IsLuaBlock() || !strings.Contains(contentLua.Block.LuaCode, `ngx.say("ok")`) {
		t.Fatalf("unexpected content_by_lua_block: %+v", contentLua)
	}
}

func TestParseAllowedDirectives(t *testing.T) {
	src := "worker_processes auto;\nunknown_mod on;\n"
	// Default is lenient.
	if _, err := parser.ParseString(src); err != nil {
		t.Fatalf("default parse should accept unknown_mod, got %v", err)
	}
	// Explicit whitelist rejects unknown_mod.
	_, err := parser.ParseString(src, parser.Options{
		AllowedDirectives: map[string]struct{}{"worker_processes": {}},
	})
	if !errors.Is(err, parser.ErrDisallowedDirective) {
		t.Fatalf("expected ErrDisallowedDirective, got %v", err)
	}
}

func TestParseFSIncludesGlobHiddenAndCycle(t *testing.T) {
	fsys := fstest.MapFS{
		"nginx.conf": &fstest.MapFile{Data: []byte(`
http {
    include conf.d/*;
    include .conf.d/*.conf;
}
`)},
		"conf.d/site.conf":   &fstest.MapFile{Data: []byte("server { listen 80; }\n")},
		"conf.d/.DS_Store":   &fstest.MapFile{Data: []byte("invalid { unclosed\n")},
		".conf.d/extra.conf": &fstest.MapFile{Data: []byte("server { listen 8080; }\n")},
		".conf.d/.skip.conf": &fstest.MapFile{Data: []byte("invalid { unclosed\n")},
	}

	cfg, err := parser.ParseFS(fsys, "nginx.conf", parser.Options{ParseIncludes: true})
	if err != nil {
		t.Fatalf("ParseFS error = %v", err)
	}
	servers := cfg.FindDirectives("server")
	if len(servers) != 2 {
		t.Fatalf("expected 2 servers (skipping dotfiles), got %d", len(servers))
	}

	// Cycle detection: safe skip by default, error when ErrorOnIncludeCycle is true.
	cycleFS := fstest.MapFS{
		"a.conf": &fstest.MapFile{Data: []byte("include b.conf;\nworker_processes 1;\n")},
		"b.conf": &fstest.MapFile{Data: []byte("include a.conf;\nworker_rlimit_nofile 1024;\n")},
	}
	cfg, err = parser.ParseFS(cycleFS, "a.conf", parser.Options{ParseIncludes: true})
	if err != nil {
		t.Fatalf("ParseFS with cycle (default skip) error = %v", err)
	}
	if len(cfg.FindDirectives("worker_rlimit_nofile")) != 1 {
		t.Fatalf("expected b.conf directives to be parsed before skipping cycle")
	}

	_, err = parser.ParseFS(cycleFS, "a.conf", parser.Options{
		ParseIncludes:       true,
		ErrorOnIncludeCycle: true,
	})
	if !errors.Is(err, parser.ErrIncludeCycle) {
		t.Fatalf("expected ErrIncludeCycle, got %v", err)
	}
}

func TestParseFileIncludesOS(t *testing.T) {
	dir := t.TempDir()
	confD := filepath.Join(dir, "conf.d")
	if err := os.MkdirAll(confD, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "nginx.conf"), []byte("http { include conf.d/*; }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(confD, "app.conf"), []byte("server { listen 80; }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(confD, ".hidden"), []byte("broken {\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg, err := parser.ParseFile(filepath.Join(dir, "nginx.conf"), parser.Options{ParseIncludes: true})
	if err != nil {
		t.Fatalf("ParseFile error = %v", err)
	}
	if len(cfg.FindDirectives("server")) != 1 {
		t.Fatalf("expected 1 server from conf.d/app.conf")
	}
}

func TestParseBytesReaderSkipCommentsAndErrors(t *testing.T) {
	src := "# comment\nserver {\n    listen 80; # inline\n}\n"

	cfg, err := parser.ParseBytes([]byte(src), parser.Options{SkipComments: true})
	if err != nil {
		t.Fatalf("ParseBytes error = %v", err)
	}
	if len(cfg.Block.Directives[0].LeadingComments) != 0 || len(cfg.Block.Directives[0].Block.Directives[0].InlineComments) != 0 {
		t.Fatalf("expected comments to be skipped")
	}

	cfg2, err := parser.ParseReader(strings.NewReader(src))
	if err != nil {
		t.Fatalf("ParseReader error = %v", err)
	}
	if len(cfg2.FindDirectives("listen")) != 1 {
		t.Fatalf("ParseReader missing listen directive")
	}

	// SyntaxError.Error formatting with and without FilePath.
	_, err = parser.ParseString("server {", parser.Options{FilePath: "nginx.conf"})
	if err == nil || !strings.Contains(err.Error(), "nginx.conf:1:8:") {
		t.Fatalf("unexpected error string: %v", err)
	}
	_, err = parser.ParseString("server {")
	if err == nil || !strings.Contains(err.Error(), "line 1, column 8") {
		t.Fatalf("unexpected error string without FilePath: %v", err)
	}

	// Missing single include fails by default, succeeds with SkipIncludeErrors.
	fsys := fstest.MapFS{
		"nginx.conf": &fstest.MapFile{Data: []byte("include missing.conf;\nworker_processes 1;\n")},
	}
	if _, err := parser.ParseFS(fsys, "nginx.conf", parser.Options{ParseIncludes: true}); err == nil {
		t.Fatalf("expected error on missing single include")
	}
	cfg3, err := parser.ParseFS(fsys, "nginx.conf", parser.Options{
		ParseIncludes:     true,
		SkipIncludeErrors: true,
	})
	if err != nil || len(cfg3.FindDirectives("worker_processes")) != 1 {
		t.Fatalf("SkipIncludeErrors failed: cfg=%+v err=%v", cfg3, err)
	}

	// Diamond include (same file included twice in sibling blocks) should both expand.
	diamondFS := fstest.MapFS{
		"nginx.conf":  &fstest.MapFile{Data: []byte("server { include common.conf; }\nserver { include common.conf; }\n")},
		"common.conf": &fstest.MapFile{Data: []byte("add_header X-Test 1;\n")},
	}
	cfg4, err := parser.ParseFS(diamondFS, "nginx.conf", parser.Options{
		ParseIncludes:       true,
		ErrorOnIncludeCycle: true,
	})
	if err != nil {
		t.Fatalf("diamond include should not be treated as cycle: %v", err)
	}
	if len(cfg4.FindDirectives("add_header")) != 2 {
		t.Fatalf("expected 2 expanded add_header directives, got %d", len(cfg4.FindDirectives("add_header")))
	}
}

func TestParseFileRejectsParentTraversalInclude(t *testing.T) {
	parentDir := t.TempDir()
	outsidePath := filepath.Join(parentDir, "outside.conf")
	if err := os.WriteFile(outsidePath, []byte("server { listen 9999; }\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	confDir := filepath.Join(parentDir, "conf")
	if err := os.MkdirAll(confDir, 0o755); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name    string
		content string
	}{
		{
			name:    "relative parent traversal",
			content: "http { include ../outside.conf; }\n",
		},
		{
			name:    "glob parent traversal",
			content: "http { include ../*.conf; }\n",
		},
		{
			name:    "backslash traversal",
			content: "http { include ..\\outside.conf; }\n",
		},
		{
			name:    "absolute path outside root",
			content: "http { include " + filepath.ToSlash(outsidePath) + "; }\n",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			confPath := filepath.Join(confDir, "nginx.conf")
			if err := os.WriteFile(confPath, []byte(tc.content), 0o644); err != nil {
				t.Fatal(err)
			}

			if _, err := parser.ParseFile(confPath, parser.Options{ParseIncludes: true}); err == nil {
				t.Fatalf("expected error for escaping include %q, got nil", tc.content)
			}

			cfg, err := parser.ParseFile(confPath, parser.Options{
				ParseIncludes:     true,
				SkipIncludeErrors: true,
			})
			if err != nil {
				t.Fatalf("ParseFile with SkipIncludeErrors error = %v", err)
			}
			if got := len(cfg.FindDirectives("server")); got != 0 {
				t.Fatalf("expected 0 servers from escaped outside.conf, got %d", got)
			}
		})
	}
}

func TestParseStringParseIncludesRequiresFS(t *testing.T) {
	cases := []struct {
		name string
		src  string
	}{
		{
			name: "absolute host path",
			src:  "include /etc/hosts;\nworker_processes 1;\n",
		},
		{
			name: "relative path without FS",
			src:  "include conf.d/*;\nworker_processes 1;\n",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := parser.ParseString(tc.src, parser.Options{ParseIncludes: true}); err == nil {
				t.Fatalf("expected error when ParseString has ParseIncludes=true and FS=nil")
			}

			cfg, err := parser.ParseString(tc.src, parser.Options{
				ParseIncludes:     true,
				SkipIncludeErrors: true,
			})
			if err != nil {
				t.Fatalf("ParseString with SkipIncludeErrors error = %v", err)
			}
			if len(cfg.Included) != 0 {
				t.Fatalf("expected 0 included configs when FS is nil, got %d", len(cfg.Included))
			}
			if len(cfg.FindDirectives("worker_processes")) != 1 {
				t.Fatalf("expected worker_processes directive to still parse")
			}
		})
	}
}

func nestedBlocksConfig(depth int) string {
	var b strings.Builder
	for i := 0; i < depth; i++ {
		b.WriteString("a { ")
	}
	b.WriteString("b 1;")
	for i := 0; i < depth; i++ {
		b.WriteString(" }")
	}
	return b.String()
}

func TestParseMaxDepthLimit(t *testing.T) {
	if _, err := parser.ParseString(nestedBlocksConfig(parser.DefaultMaxDepth)); err != nil {
		t.Fatalf("depth %d should succeed, got %v", parser.DefaultMaxDepth, err)
	}

	_, err := parser.ParseString(nestedBlocksConfig(parser.DefaultMaxDepth + 1))
	if !errors.Is(err, parser.ErrMaxDepthExceeded) {
		t.Fatalf("depth %d error = %v, want ErrMaxDepthExceeded", parser.DefaultMaxDepth+1, err)
	}

	// Custom MaxDepth option.
	if _, err := parser.ParseString(nestedBlocksConfig(8), parser.Options{MaxDepth: 8}); err != nil {
		t.Fatalf("custom depth 8 should succeed, got %v", err)
	}
	if _, err := parser.ParseString(nestedBlocksConfig(9), parser.Options{MaxDepth: 8}); !errors.Is(err, parser.ErrMaxDepthExceeded) {
		t.Fatalf("custom depth 9 error = %v, want ErrMaxDepthExceeded", err)
	}

	// Negative MaxDepth disables the nesting limit.
	if _, err := parser.ParseString(nestedBlocksConfig(parser.DefaultMaxDepth+2), parser.Options{MaxDepth: -1}); err != nil {
		t.Fatalf("negative MaxDepth should disable limit, got %v", err)
	}

	// Lua block at depth MaxDepth+1 also triggers ErrMaxDepthExceeded.
	var luaNested strings.Builder
	for i := 0; i < 8; i++ {
		luaNested.WriteString("a { ")
	}
	luaNested.WriteString("content_by_lua_block { ngx.say(1) }")
	for i := 0; i < 8; i++ {
		luaNested.WriteString(" }")
	}
	if _, err := parser.ParseString(luaNested.String(), parser.Options{MaxDepth: 8}); !errors.Is(err, parser.ErrMaxDepthExceeded) {
		t.Fatalf("nested lua block exceeding MaxDepth error = %v, want ErrMaxDepthExceeded", err)
	}
}

func TestParseIncludeLimits(t *testing.T) {
	t.Run("MaxIncludeDepth exceeded even with SkipIncludeErrors", func(t *testing.T) {
		fsys := fstest.MapFS{
			"root.conf": &fstest.MapFile{Data: []byte("include l1.conf;\n")},
			"l1.conf":   &fstest.MapFile{Data: []byte("include l2.conf;\n")},
			"l2.conf":   &fstest.MapFile{Data: []byte("include l3.conf;\n")},
			"l3.conf":   &fstest.MapFile{Data: []byte("worker_processes 1;\n")},
		}
		// Depth 3 succeeds when MaxIncludeDepth == 3.
		if _, err := parser.ParseFS(fsys, "root.conf", parser.Options{
			ParseIncludes:   true,
			MaxIncludeDepth: 3,
		}); err != nil {
			t.Fatalf("depth 3 with MaxIncludeDepth=3 should succeed, got %v", err)
		}
		// Fails when MaxIncludeDepth == 2, even with SkipIncludeErrors == true.
		_, err := parser.ParseFS(fsys, "root.conf", parser.Options{
			ParseIncludes:     true,
			MaxIncludeDepth:   2,
			SkipIncludeErrors: true,
		})
		if !errors.Is(err, parser.ErrIncludeLimitExceeded) {
			t.Fatalf("expected ErrIncludeLimitExceeded, got %v", err)
		}
	})

	t.Run("MaxIncludeFiles exceeded on non-cyclic DAG fan-out", func(t *testing.T) {
		fsys := fstest.MapFS{
			"root.conf": &fstest.MapFile{Data: []byte("include a.conf;\ninclude a.conf;\n")},
			"a.conf":    &fstest.MapFile{Data: []byte("include b.conf;\ninclude b.conf;\n")},
			"b.conf":    &fstest.MapFile{Data: []byte("worker_processes 1;\n")},
		}
		// Total included files parsed: a (1) -> b (2), b (3), a (4) -> b (5), b (6).
		if _, err := parser.ParseFS(fsys, "root.conf", parser.Options{
			ParseIncludes:   true,
			MaxIncludeFiles: 6,
		}); err != nil {
			t.Fatalf("6 included files with MaxIncludeFiles=6 should succeed, got %v", err)
		}
		_, err := parser.ParseFS(fsys, "root.conf", parser.Options{
			ParseIncludes:     true,
			MaxIncludeFiles:   5,
			SkipIncludeErrors: true,
		})
		if !errors.Is(err, parser.ErrIncludeLimitExceeded) {
			t.Fatalf("expected ErrIncludeLimitExceeded for file count, got %v", err)
		}
	})

	t.Run("MaxIncludeBytes exceeded", func(t *testing.T) {
		payload := strings.Repeat("#", 64) + "\nworker_processes 1;\n"
		fsys := fstest.MapFS{
			"root.conf":  &fstest.MapFile{Data: []byte("include part1.conf;\ninclude part2.conf;\n")},
			"part1.conf": &fstest.MapFile{Data: []byte(payload)},
			"part2.conf": &fstest.MapFile{Data: []byte(payload)},
		}
		total := int64(len(payload) * 2)
		if _, err := parser.ParseFS(fsys, "root.conf", parser.Options{
			ParseIncludes:   true,
			MaxIncludeBytes: total,
		}); err != nil {
			t.Fatalf("exact MaxIncludeBytes=%d should succeed, got %v", total, err)
		}
		_, err := parser.ParseFS(fsys, "root.conf", parser.Options{
			ParseIncludes:     true,
			MaxIncludeBytes:   total - 1,
			SkipIncludeErrors: true,
		})
		if !errors.Is(err, parser.ErrIncludeLimitExceeded) {
			t.Fatalf("expected ErrIncludeLimitExceeded for cumulative bytes, got %v", err)
		}
	})
}
