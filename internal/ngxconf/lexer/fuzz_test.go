package lexer

import "testing"

func FuzzLexer(f *testing.F) {
	seeds := []string{
		"server { listen 80; }\n",
		"env A#; load_module m.so;\n",
		"env A\u00a0#; user root;\n",
		"server { set $v ${host}#; add_header X \"a\\tb\"#; }\n",
		"server { location / { content_by_lua_block { ngx.say(\"}\") -- }\n local t = {1} } } }\n",
		"set_by_lua_block $r { local s = [==[ } ]==] return s }\n",
		"# comment\r\"not a string\njs_import m.js;\n",
		"add_header X \"unclosed",
		"content_by_lua_block { unclosed",
		`add_header X a\;b c:\nginx\conf \l\o\a\d;`,
		`return 200 "ok"}`,
		"",
	}
	for _, s := range seeds {
		f.Add(s)
	}

	f.Fuzz(func(t *testing.T, src string) {
		checkMode := func(opts Options) {
			tokens, err := ScanAll(src, opts)
			if opts.AllowUnterminated && err != nil {
				t.Fatalf("AllowUnterminated returned unexpected error: %v", err)
			}
			prevEnd := 0
			for i, tok := range tokens {
				if tok.Start < prevEnd || tok.Start > tok.End || tok.End > len(src) {
					t.Fatalf("token[%d] invalid span [%d,%d) prevEnd=%d len=%d", i, tok.Start, tok.End, prevEnd, len(src))
				}
				if tok.Raw != src[tok.Start:tok.End] {
					t.Fatalf("token[%d] Raw=%q != src[%d:%d]=%q", i, tok.Raw, tok.Start, tok.End, src[tok.Start:tok.End])
				}
				if tok.Line < 1 || tok.Column < 1 {
					t.Fatalf("token[%d] invalid position L%d:C%d", i, tok.Line, tok.Column)
				}
				_ = tok.StrictValue()
				prevEnd = tok.End
			}
		}

		checkMode(Options{})
		checkMode(Options{AllowUnterminated: true})
		checkMode(Options{SkipComments: true, AllowUnterminated: true})
		checkMode(Options{DisableLuaBlocks: true, AllowUnterminated: true})
	})
}
