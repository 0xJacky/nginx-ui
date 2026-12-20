package dumper_test

import (
	"strings"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/ngxconf/ast"
	"github.com/0xJacky/Nginx-UI/internal/ngxconf/dumper"
	"github.com/0xJacky/Nginx-UI/internal/ngxconf/lua"
	"github.com/0xJacky/Nginx-UI/internal/ngxconf/parser"
)

func TestDumpBasicAndInlineComments(t *testing.T) {
	src := `server { # main server
    # listen port
    listen 443 ssl; # managed by Certbot
    server_name example.com;
    # trailing server comment
} # end server
`
	cfg, err := parser.ParseString(src)
	if err != nil {
		t.Fatalf("ParseString error = %v", err)
	}
	got := dumper.DumpConfig(cfg, dumper.IndentedStyle)
	want := strings.TrimRight(src, "\n")
	if got != want {
		t.Fatalf("DumpConfig() =\n%s\nwant:\n%s", got, want)
	}
}

func TestDumpMultilineParametersAndComments(t *testing.T) {
	src := `http {
    log_format main '$remote_addr - $remote_user [$time_local] "$request" ' # line 1
        '$status $body_bytes_sent "$http_referer" ' # line 2
        '"$http_user_agent" "$http_x_forwarded_for"'; # line 3
}`
	cfg, err := parser.ParseString(src)
	if err != nil {
		t.Fatalf("ParseString error = %v", err)
	}
	got := dumper.DumpConfig(cfg, dumper.IndentedStyle)
	if got != src {
		t.Fatalf("DumpConfig() =\n%s\nwant:\n%s", got, src)
	}
}

func TestDumpLuaAutoFormatAndDisable(t *testing.T) {
	src := `server {
    set_by_lua_block $res {
        local items={1,2,3}
        if #items>0 then
        return #items
        end
    }
}`
	cfg, err := parser.ParseString(src)
	if err != nil {
		t.Fatalf("ParseString error = %v", err)
	}

	gotFormatted := dumper.DumpConfig(cfg, dumper.IndentedStyle)
	wantFormatted := `server {
    set_by_lua_block $res {
        local items = { 1, 2, 3 }
        if #items > 0 then
            return #items
        end
    }
}`
	if gotFormatted != wantFormatted {
		t.Fatalf("auto-formatted Lua =\n%s\nwant:\n%s", gotFormatted, wantFormatted)
	}

	gotRaw := dumper.DumpConfig(cfg, &dumper.Style{
		Indent:               "    ",
		DisableLuaFormatting: true,
	})
	if !strings.Contains(gotRaw, "local items={1,2,3}") {
		t.Fatalf("DisableLuaFormatting should preserve spacing, got:\n%s", gotRaw)
	}
}

func TestDumpTabStyleAndSortAndSpaceBeforeBlocks(t *testing.T) {
	src := `server {
    server_name example.com;
    listen 80;
    location / {
        return 200 "ok";
    }
}`
	cfg, err := parser.ParseString(src)
	if err != nil {
		t.Fatalf("ParseString error = %v", err)
	}
	style := &dumper.Style{
		Indent:            "\t",
		SpaceBeforeBlocks: true,
		SortDirectives:    true,
	}
	got := dumper.DumpConfig(cfg, style)
	want := "server {\n\tlisten 80;\n\n\tlocation / {\n\t\treturn 200 \"ok\";\n\t}\n\tserver_name example.com;\n}"
	if got != want {
		t.Fatalf("DumpConfig() =\n%q\nwant:\n%q", got, want)
	}
}

func TestDumpEdgeCasesCommentsAndNilSafety(t *testing.T) {
	if dumper.DumpConfig(nil, nil) != "" || dumper.DumpBlock(nil, nil) != "" || dumper.DumpDirective(nil, nil) != "" {
		t.Fatalf("nil inputs should dump to empty string")
	}

	// Comment before ';' and comment before '{' must produce valid Nginx.
	src := "foo # before semi\n    # line 2\n;\nbar # before brace\n{\n    baz 1;\n}\n"
	cfg, err := parser.ParseString(src)
	if err != nil {
		t.Fatalf("ParseString error = %v", err)
	}
	dumped := dumper.DumpConfig(cfg, nil)
	if _, err := parser.ParseString(dumped); err != nil {
		t.Fatalf("dumped edge-case config invalid:\n%s\nerr: %v", dumped, err)
	}

	// Comment between multi-line parameters.
	src2 := "log_format main\n    # mid comment\n    '$remote_addr'\n    '$status';\n"
	cfg2, err := parser.ParseString(src2)
	if err != nil {
		t.Fatalf("ParseString error = %v", err)
	}
	dumped2 := dumper.DumpConfig(cfg2, dumper.IndentedStyle)
	if !strings.Contains(dumped2, "# mid comment") {
		t.Fatalf("expected mid comment preserved:\n%s", dumped2)
	}
	if _, err := parser.ParseString(dumped2); err != nil {
		t.Fatalf("dumped2 invalid:\n%s\nerr: %v", dumped2, err)
	}
}

func TestDumpLuaBlockPreBraceComments(t *testing.T) {
	cases := []struct {
		name      string
		src       string
		want      string
		wantLua   string
		forbidSub string
	}{
		{
			name:      "single comment before lua block brace",
			src:       "content_by_lua_block # c\n{\n    ngx.say(1)\n}",
			want:      "content_by_lua_block # c\n{\n    ngx.say(1)\n}",
			wantLua:   "ngx.say(1)",
			forbidSub: "# c",
		},
		{
			name:      "lua block with parameter and pre-brace comment",
			src:       "set_by_lua_block $res # c\n{\n    return 1\n}",
			want:      "set_by_lua_block $res # c\n{\n    return 1\n}",
			wantLua:   "return 1",
			forbidSub: "# c",
		},
		{
			name:      "multiple pre-brace comments before lua block",
			src:       "content_by_lua_block # c1\n    # c2\n{\n    ngx.say(1)\n}",
			want:      "content_by_lua_block # c1\n    # c2\n{\n    ngx.say(1)\n}",
			wantLua:   "ngx.say(1)",
			forbidSub: "# c",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := parser.ParseString(tc.src)
			if err != nil {
				t.Fatalf("ParseString error = %v", err)
			}
			dumped := dumper.DumpConfig(cfg, dumper.IndentedStyle)
			if dumped != tc.want {
				t.Fatalf("DumpConfig() =\n%s\nwant:\n%s", dumped, tc.want)
			}

			cfg2, err := parser.ParseString(dumped)
			if err != nil {
				t.Fatalf("re-parse error = %v", err)
			}
			luaDir := cfg2.Block.Directives[0]
			if !luaDir.IsLuaBlock() {
				t.Fatalf("expected Lua block directive after re-parse")
			}
			if strings.Contains(luaDir.Block.LuaCode, tc.forbidSub) {
				t.Fatalf("comment leaked into LuaCode: %q", luaDir.Block.LuaCode)
			}
			if !strings.Contains(luaDir.Block.LuaCode, tc.wantLua) {
				t.Fatalf("LuaCode missing %q: %q", tc.wantLua, luaDir.Block.LuaCode)
			}
			if _, err := lua.Format(luaDir.Block.LuaCode, lua.Options{}); err != nil {
				t.Fatalf("re-parsed LuaCode failed lua.Format: %v (code=%q)", err, luaDir.Block.LuaCode)
			}
			if dumped2 := dumper.DumpConfig(cfg2, dumper.IndentedStyle); dumped2 != dumped {
				t.Fatalf("not idempotent:\npass1:\n%s\npass2:\n%s", dumped, dumped2)
			}
		})
	}

	t.Run("programmatic lua block with synthetic HeaderComment never emits comment after brace", func(t *testing.T) {
		d := ast.NewDirective("content_by_lua_block")
		d.Block = &ast.Block{
			Parent:        d,
			IsLuaBlock:    true,
			HeaderComment: "# synthetic header",
			LuaCode:       "ngx.say(1)",
		}
		dumped := dumper.DumpDirective(d, dumper.IndentedStyle)
		want := "content_by_lua_block # synthetic header\n{\n    ngx.say(1)\n}"
		if dumped != want {
			t.Fatalf("DumpDirective() =\n%s\nwant:\n%s", dumped, want)
		}
		cfg, err := parser.ParseString(dumped)
		if err != nil {
			t.Fatalf("re-parse error = %v", err)
		}
		if strings.Contains(cfg.Block.Directives[0].Block.LuaCode, "# synthetic header") {
			t.Fatalf("HeaderComment leaked into LuaCode: %q", cfg.Block.Directives[0].Block.LuaCode)
		}
		if dumped2 := dumper.DumpConfig(cfg, dumper.IndentedStyle); dumped2 != dumped {
			t.Fatalf("not idempotent:\npass1:\n%s\npass2:\n%s", dumped, dumped2)
		}
	})
}

func TestDumpPreAndPostSemicolonCommentIdempotency(t *testing.T) {
	src := "listen 80 # c1\n; # c2\nserver_name example.com;"
	want := "listen 80 # c1\n    ; # c2\nserver_name example.com;"

	cfg, err := parser.ParseString(src)
	if err != nil {
		t.Fatalf("ParseString error = %v", err)
	}
	dumped := dumper.DumpConfig(cfg, dumper.IndentedStyle)
	if dumped != want {
		t.Fatalf("pass 1 DumpConfig() =\n%s\nwant:\n%s", dumped, want)
	}

	cfg2, err := parser.ParseString(dumped)
	if err != nil {
		t.Fatalf("re-parse error = %v", err)
	}
	dumped2 := dumper.DumpConfig(cfg2, dumper.IndentedStyle)
	if dumped2 != dumped {
		t.Fatalf("pass 2 not idempotent:\npass1:\n%s\npass2:\n%s", dumped, dumped2)
	}
}
