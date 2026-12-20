package lexer

import (
	"errors"
	"strings"
	"testing"
)

func collectStatements(t *testing.T, src string, opts ...Options) [][]Token {
	t.Helper()
	tokens, err := ScanAll(src, opts...)
	if err != nil {
		t.Fatalf("ScanAll(%q) unexpected error: %v", src, err)
	}
	var stmts [][]Token
	var cur []Token
	for _, tok := range tokens {
		switch tok.Kind {
		case Word:
			cur = append(cur, tok)
		case Semicolon, BlockStart, BlockEnd:
			if len(cur) > 0 {
				stmts = append(stmts, cur)
				cur = nil
			}
		case Comment, LuaCode:
			// Comments and Lua bodies do not belong to Nginx directive headers.
		}
	}
	if len(cur) > 0 {
		stmts = append(stmts, cur)
	}
	return stmts
}

func hasStatementDirective(stmts [][]Token, wantDirective string) bool {
	for _, st := range stmts {
		if len(st) > 0 && strings.EqualFold(st[0].StrictValue(), wantDirective) {
			return true
		}
	}
	return false
}

// TestSecurityAttackCases mirrors every attack vector from
// internal/config/validation_tokenizer_security_test.go to guarantee 100%
// ngx_conf_read_token compatibility.
func TestSecurityAttackCases(t *testing.T) {
	cases := []struct {
		name          string
		content       string
		wantDirective string
	}{
		{"hash mid-token hides load_module njs", "env A#; load_module modules/ngx_http_js_module.so;\nevents {}\n", "load_module"},
		{"hash mid-token hides load_module perl", "env A#; load_module modules/ngx_http_perl_module.so;\nevents {}\n", "load_module"},
		{"hash mid-token hides user root", "env A#; user root;\nevents {}\n", "user"},
		{"hash mid-token hides njs import", "server { location / { add_header X a#; js_import m from conf.d/m.js; js_content m.main; } }\n", "js_import"},
		{"hash mid-token hides perl_set", "server { set $v a#; perl_set $x 'sub { return 1; }'; }\n", "perl_set"},
		{"hash mid-token hides perl_modules", "http { charset a#; perl_modules \"/tmp/perl\"; }\n", "perl_modules"},
		{"hash after variable", "server { set $v $host#; js_content m.main; }\n", "js_content"},
		{"hash with suffix mid-token", "server { add_header X-A a#b; js_import m.js; }\n", "js_import"},
		{"hash mid-token before tab", "server {\n\tset $v a#;\tjs_import m.js;\n}\n", "js_import"},
		{"hash mid-token with CRLF", "server {\r\n    set $v a#; js_import m.js;\r\n}\r\n", "js_import"},
		{"hash after non-breaking space", "env A\u00a0#; load_module modules/ngx_http_js_module.so;\nevents {}\n", "load_module"},
		{"hash after mid-token quote", "server { set $v a'#; js_import m.js; #'\n}\n", "js_import"},
		{"hash after escaped backslash", "server { set $v a\\\\#; js_import m.js; }\n", "js_import"},
		{"hash after escaped hash at token start", "server { add_header X \\##; js_import m.js; }\n", "js_import"},
		{"hash after escaped semicolon", "server { add_header X a\\;#; js_import m.js; }\n", "js_import"},
		{"brace mid-token njs import", "server { js_import a}b.js; }\n", "js_import"},
		{"brace then hash mid-token", "server { add_header X a}#; js_content m.main; }\n", "js_content"},
		{"brace then quote mid-token", "server { add_header X a}\"; js_import m.js; #\"\n}\n", "js_import"},
		{"dollar-brace then hash", "server { set $v ${host}#; js_content m.main; }\n", "js_content"},
		{"dollar-brace then quote", "server { default_type ${\"; js_import m.js; #\"\n}\n", "js_import"},
		{"dollar-brace in directive position", "${a}#; js_import m.js;\n", "js_import"},
		{"comment continues past CR", "# note\r\"\njs_import m.js; #\"\n", "js_import"},
		{"statement before closing brace", "server { js_import m.js }\n", "js_import"},
		{"after lua block with brace in string", "server { location / { content_by_lua_block { ngx.say(\"}\") } js_import m.js; } }\n", "js_import"},
		{"after lua block with long bracket", "server { location / { content_by_lua_block { local s = [==[ } ]==] } js_import m.js; } }\n", "js_import"},
		{"after lua block with comment", "server { location / { content_by_lua_block { -- } not the end\n ngx.say(1) } user root; } }\n", "user"},
		{"after nested lua tables", "server { location / { access_by_lua_block { local t = { a = { 1 } } } load_module modules/ngx_http_js_module.so; } }\n", "load_module"},
		{"hash directly after closing quote does not start comment", "server { add_header X \"a\"#; js_import m.js; }\n", "js_import"},
		{"unclosed quote inside lua block exposes following statement", "server { location / { content_by_lua_block { ngx.say(\"unclosed } js_import m.js; }\n}\n", "js_import"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stmts := collectStatements(t, tc.content)
			if !hasStatementDirective(stmts, tc.wantDirective) {
				t.Fatalf("directive %q was hidden! statements=%v", tc.wantDirective, stmts)
			}
		})
	}
}

// TestSecurityLegitimateCases mirrors every legitimate config case from
// internal/config/validation_tokenizer_security_test.go, ensuring none of the
// restricted directives mentioned in comments, strings, or Lua bodies leak as
// Nginx statements.
func TestSecurityLegitimateCases(t *testing.T) {
	restricted := []string{"js_import", "load_module", "user", "perl_compat"}

	cases := []struct {
		name    string
		content string
	}{
		{"full-line comment mentioning restricted directive", "# js_import m.js; load_module modules/ngx_http_js_module.so;\nserver { listen 80; }\n"},
		{"comment after whitespace", "server {\n    listen 80; # js_import app.js;\n}\n"},
		{"comment straight after semicolon", "server { listen 80;# js_import app.js;\n}\n"},
		{"comment straight after open brace", "server {# js_import app.js;\n    listen 80;\n}\n"},
		{"comment straight after close brace", "server { listen 80; }# js_import app.js;\n"},
		{"comment after tab", "server {\n\tlisten 80;\t# user root;\n}\n"},
		{"comment with CRLF line endings", "server {\r\n    listen 80; # js_import app.js;\r\n}\r\n"},
		{"comment containing CR before LF", "# user root;\r more comment js_import a.js;\nserver { listen 80; }\n"},
		{"hash inside double quotes", "server { add_header X \"a#b; js_import m.js;\"; }\n"},
		{"hash inside single quotes", "server { add_header X 'a#b; js_import m.js;'; }\n"},
		{"escaped quote then hash inside quotes", "server { add_header X \"a\\\"#b\"; }\n"},
		{"color value in quotes", "server { add_header X-Color \"#fff\"; }\n"},
		{"quoted URL with fragment", "server { return 301 \"https://example.com/#/home\"; }\n"},
		{"unquoted URL with fragment", "server { return 302 https://example.com/app#/home; }\n"},
		{"proxy_pass then fragment redirect", "server { location / { proxy_pass http://127.0.0.1:8080; } location /a { return 302 /b#c; } }\n"},
		{"variable followed by hash", "server { set $key $host#$uri; }\n"},
		{"dollar-brace variables", "server { set $a \"${host}_x\"; set $b ${host}suffix; return 200 ${scheme}://${host}; }\n"},
		{"regex location with hash", "server { location ~ ^/a#b$ { return 204; } }\n"},
		{"quoted regex location with braces", "server { location ~ \"^/(?<id>[0-9]{1,3})$\" { return 204; } }\n"},
		{"regex location with closing brace mid-token", "server { location ~ ^/x}y$ { return 204; } }\n"},
		{"rewrite with hash", "server { rewrite ^/old#(.*)$ /new/$1 last; }\n"},
		{"brace mid-token value", "server { add_header X-Brace a}b; }\n"},
		{"log_format with hash", "http { log_format main '$remote_addr #$status'; }\n"},
		{"map block", "http {\n    map $http_upgrade $connection_upgrade {\n        default upgrade;\n        '' close;\n    }\n    map $uri $flag { ~^/a#b 1; default 0; }\n}\n"},
		{"if blocks", "server {\n    if ($request_uri ~* \"#\") { return 403; }\n    if ($host = \"a\") { return 404; }\n    if ($http_x) { return 410; }\n}\n"},
		{"try_files", "server { location / { try_files $uri $uri/ /index.php?$args; } }\n"},
		{"escaped space", "server { add_header X a\\ b; }\n"},
		{"existing quoted and escaped semicolons", "server { listen 80; add_header X-Test \"safe; js_import app.js;\"; add_header X-Test safe\\;js_import; }\n"},
		{"lua block directives", "server {\n    listen 443 ssl;\n    ssl_certificate_by_lua_block {\n        auto_ssl:ssl_certificate()\n    }\n    location / {\n        access_by_lua_block {\n            if ngx.var.x == \"#\" then return ngx.exit(403) end\n            local t = {1, 2}\n        }\n        content_by_lua_block { ngx.say(\"#hash\") }\n    }\n}\n"},
		{"lua table field named like restricted directive", "server { location / { content_by_lua_block {\n local cfg = {\n js_enabled = true\n }\n ngx.say(cfg.js_enabled)\n } } }\n"},
		{"lua call named like restricted directive", "server { location / { content_by_lua_block { perl_compat.run() } } }\n"},
		{"lua string with semicolon and restricted word", "server { location / { content_by_lua_block { ngx.say(\"x;js_ok\") } } }\n"},
		{"lua string glued to a comma", "server { location / { content_by_lua_block { ngx.say(\"a \", 1) } add_header X \"y\"; } }\n"},
		{"lua length operator and comments", "server { location / { content_by_lua_block {\n local t = {1, 2} -- it's a table; js_import x;\n ngx.say(#t)\n --[[ load_module x.so; } ]]\n } } }\n"},
		{"lua long string", "server { location / { content_by_lua_block { ngx.say([[ user root; } ]]) } } }\n"},
		{"set_by_lua_block with variable", "server { set_by_lua_block $res { return \"}\" } return 200 $res; }\n"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stmts := collectStatements(t, tc.content)
			for _, bad := range restricted {
				if hasStatementDirective(stmts, bad) {
					t.Fatalf("unexpected restricted directive %q surfaced in legitimate config", bad)
				}
			}
		})
	}
}

func TestValueVsStrictValue(t *testing.T) {
	tests := []struct {
		name       string
		src        string
		wantQuote  byte
		wantValue  string
		wantStrict string
	}{
		{
			name:       "quoted tab escape",
			src:        `"a\tb"`,
			wantQuote:  '"',
			wantValue:  "a\tb",
			wantStrict: "atb",
		},
		{
			name:       "quoted CR and LF escapes",
			src:        `'a\r\nb'`,
			wantQuote:  '\'',
			wantValue:  "a\r\nb",
			wantStrict: "arnb",
		},
		{
			name:       "unquoted escaped semicolon",
			src:        `a\;b`,
			wantQuote:  0,
			wantValue:  `a\;b`,
			wantStrict: `a;b`,
		},
		{
			name:       "obfuscated directive with backslashes",
			src:        `\l\o\a\d`,
			wantQuote:  0,
			wantValue:  `\l\o\a\d`,
			wantStrict: `load`,
		},
		{
			name:       "quoted escaped backslash",
			src:        `"foo\\"`,
			wantQuote:  '"',
			wantValue:  `foo\`,
			wantStrict: `foo\`,
		},
		{
			name:       "windows-like path unquoted",
			src:        `c:\nginx\conf`,
			wantQuote:  0,
			wantValue:  "c:\nginx\\conf",
			wantStrict: `c:nginxconf`,
		},
		{
			name:       "quoted escaped quotes",
			src:        `"a\"b\'c"`,
			wantQuote:  '"',
			wantValue:  `a"b'c`,
			wantStrict: `a"b'c`,
		},
		{
			name:       "unquoted escaped space",
			src:        `a\ b`,
			wantQuote:  0,
			wantValue:  `a\ b`,
			wantStrict: `a b`,
		},
		{
			name:       "trailing lone backslash at EOF",
			src:        `foo\`,
			wantQuote:  0,
			wantValue:  `foo\`,
			wantStrict: `foo\`,
		},
		{
			name:       "backtick is ordinary character never a quote",
			src:        "`hello`",
			wantQuote:  0,
			wantValue:  "`hello`",
			wantStrict: "`hello`",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tokens, err := ScanAll(tc.src)
			if err != nil {
				t.Fatalf("ScanAll(%q) error: %v", tc.src, err)
			}
			if len(tokens) != 1 {
				t.Fatalf("got %d tokens, want 1: %+v", len(tokens), tokens)
			}
			tok := tokens[0]
			if tok.Kind != Word {
				t.Fatalf("Kind = %v, want Word", tok.Kind)
			}
			if tok.Quote != tc.wantQuote {
				t.Fatalf("Quote = %q, want %q", tok.Quote, tc.wantQuote)
			}
			if tok.Raw != tc.src {
				t.Fatalf("Raw = %q, want %q", tok.Raw, tc.src)
			}
			if tok.Value != tc.wantValue {
				t.Fatalf("Value = %q, want %q", tok.Value, tc.wantValue)
			}
			if got := tok.StrictValue(); got != tc.wantStrict {
				t.Fatalf("StrictValue() = %q, want %q", got, tc.wantStrict)
			}
		})
	}
}

func TestLuaBlockUniformTokenStreamAndPositions(t *testing.T) {
	src := "server {\n" +
		"    set_by_lua_block $res # comment\n" +
		"    {\n" +
		"        local x = \"}\"\n" +
		"        return x\n" +
		"    }\n" +
		"    return 200 $res;\n" +
		"}\n"

	tokens, err := ScanAll(src)
	if err != nil {
		t.Fatalf("ScanAll error: %v", err)
	}

	type wantTok struct {
		kind Kind
		raw  string
		line int
		col  int
	}
	want := []wantTok{
		{Word, "server", 1, 1},
		{BlockStart, "{", 1, 8},
		{Word, "set_by_lua_block", 2, 5},
		{Word, "$res", 2, 22},
		{Comment, "# comment", 2, 27},
		{BlockStart, "{", 3, 5},
		{LuaCode, "\n        local x = \"}\"\n        return x\n    ", 3, 6},
		{BlockEnd, "}", 6, 5},
		{Word, "return", 7, 5},
		{Word, "200", 7, 12},
		{Word, "$res", 7, 16},
		{Semicolon, ";", 7, 20},
		{BlockEnd, "}", 8, 1},
	}

	if len(tokens) != len(want) {
		t.Fatalf("token count = %d, want %d\ngot: %+v", len(tokens), len(want), tokens)
	}
	for i, w := range want {
		got := tokens[i]
		if got.Kind != w.kind || got.Raw != w.raw || got.Line != w.line || got.Column != w.col {
			t.Errorf("token[%d] = {%v %q L%d:C%d}, want {%v %q L%d:C%d}",
				i, got.Kind, got.Raw, got.Line, got.Column, w.kind, w.raw, w.line, w.col)
		}
		if src[got.Start:got.End] != got.Raw {
			t.Errorf("token[%d] span mismatch: src[%d:%d]=%q != Raw=%q", i, got.Start, got.End, src[got.Start:got.End], got.Raw)
		}
	}
}

func TestEmptyLuaBlockAndDisableLuaBlocksOption(t *testing.T) {
	src := `content_by_lua_block {}`

	// Default mode: emits BlockStart, empty LuaCode, BlockEnd.
	tokens, err := ScanAll(src)
	if err != nil {
		t.Fatalf("ScanAll error: %v", err)
	}
	if len(tokens) != 4 || tokens[1].Kind != BlockStart || tokens[2].Kind != LuaCode || tokens[2].Raw != "" || tokens[3].Kind != BlockEnd {
		t.Fatalf("unexpected tokens for empty lua block: %+v", tokens)
	}

	// DisableLuaBlocks mode: no LuaCode token emitted.
	tokens2, err := ScanAll(`content_by_lua_block { a; }`, Options{DisableLuaBlocks: true})
	if err != nil {
		t.Fatalf("ScanAll DisableLuaBlocks error: %v", err)
	}
	for _, tok := range tokens2 {
		if tok.Kind == LuaCode {
			t.Fatalf("unexpected LuaCode token when DisableLuaBlocks=true: %+v", tok)
		}
	}
}

func TestSkipCommentsOption(t *testing.T) {
	src := "# header\nlisten 80; # inline\n"
	tokens, err := ScanAll(src, Options{SkipComments: true})
	if err != nil {
		t.Fatalf("ScanAll error: %v", err)
	}
	if len(tokens) != 3 {
		t.Fatalf("got %d tokens, want 3: %+v", len(tokens), tokens)
	}
	if tokens[0].Value != "listen" || tokens[0].Line != 2 || tokens[0].Column != 1 {
		t.Fatalf("unexpected first token after skipped comment: %+v", tokens[0])
	}
}

func TestUnterminatedErrorsAndAllowUnterminated(t *testing.T) {
	t.Run("unterminated double quote", func(t *testing.T) {
		src := "server {\n    add_header X \"unclosed"
		tokens, err := ScanAll(src)
		if !errors.Is(err, ErrUnterminatedQuote) {
			t.Fatalf("expected ErrUnterminatedQuote, got %v", err)
		}
		var se *SyntaxError
		if !errors.As(err, &se) {
			t.Fatalf("expected *SyntaxError, got %T", err)
		}
		if se.Line != 2 || se.Column != 18 || se.Error() == "" {
			t.Fatalf("unexpected SyntaxError: %+v (%s)", se, se.Error())
		}
		if len(tokens) == 0 || tokens[len(tokens)-1].Value != "unclosed" {
			t.Fatalf("expected partial token in slice, got %+v", tokens)
		}

		// With AllowUnterminated: no error.
		tokens2, err2 := ScanAll(src, Options{AllowUnterminated: true})
		if err2 != nil {
			t.Fatalf("AllowUnterminated unexpected error: %v", err2)
		}
		last := tokens2[len(tokens2)-1]
		if last.Value != "unclosed" || last.StrictValue() != "unclosed" {
			t.Fatalf("unexpected partial token: %+v", last)
		}
	})

	t.Run("unterminated quote ending with escaped quote", func(t *testing.T) {
		src := `add_header X "\"`
		tokens, err := ScanAll(src, Options{AllowUnterminated: true})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		last := tokens[len(tokens)-1]
		if last.Value != `"` || last.StrictValue() != `"` {
			t.Fatalf("got Value=%q StrictValue=%q, want '\"'", last.Value, last.StrictValue())
		}
	})

	t.Run("unterminated lua block", func(t *testing.T) {
		src := "content_by_lua_block {\n    ngx.say(1)"
		tokens, err := ScanAll(src)
		if !errors.Is(err, ErrUnterminatedLuaBlock) {
			t.Fatalf("expected ErrUnterminatedLuaBlock, got %v", err)
		}
		var se *SyntaxError
		if !errors.As(err, &se) || se.Line != 1 || se.Column != 23 {
			t.Fatalf("unexpected SyntaxError: %+v", se)
		}
		if len(tokens) != 3 || tokens[2].Kind != LuaCode {
			t.Fatalf("expected partial LuaCode token, got %+v", tokens)
		}

		// With AllowUnterminated: no error.
		tokens2, err2 := ScanAll(src, Options{AllowUnterminated: true})
		if err2 != nil {
			t.Fatalf("AllowUnterminated unexpected error: %v", err2)
		}
		if len(tokens2) != 3 || tokens2[2].Kind != LuaCode {
			t.Fatalf("unexpected tokens: %+v", tokens2)
		}
	})
}

func TestClosingBraceImmediatelyAfterQuoteAndDollarConsecutiveBraces(t *testing.T) {
	t.Run("closing brace right after quote", func(t *testing.T) {
		tokens, err := ScanAll(`server { return 200 "ok"}`)
		if err != nil {
			t.Fatalf("ScanAll error: %v", err)
		}
		if len(tokens) != 6 || tokens[4].Value != "ok" || tokens[5].Kind != BlockEnd {
			t.Fatalf("unexpected tokens: %+v", tokens)
		}
	})

	t.Run("dollar followed by consecutive braces", func(t *testing.T) {
		tokens, err := ScanAll(`set $v ${{host}};`)
		if err != nil {
			t.Fatalf("ScanAll error: %v", err)
		}
		if len(tokens) != 4 || tokens[2].Value != `${{host}}` || tokens[3].Kind != Semicolon {
			t.Fatalf("unexpected tokens: %+v", tokens)
		}
	})

	t.Run("multiline quoted string updates line and column", func(t *testing.T) {
		src := "add_header X \"line1\nline2\";\nlisten 80;"
		tokens, err := ScanAll(src)
		if err != nil {
			t.Fatalf("ScanAll error: %v", err)
		}
		// tokens: add_header, X, "line1\nline2", ;, listen, 80, ;
		if tokens[3].Kind != Semicolon || tokens[3].Line != 2 || tokens[3].Column != 7 {
			t.Fatalf("semicolon position = L%d:C%d, want L2:C7", tokens[3].Line, tokens[3].Column)
		}
		if tokens[4].Value != "listen" || tokens[4].Line != 3 || tokens[4].Column != 1 {
			t.Fatalf("listen position = L%d:C%d, want L3:C1", tokens[4].Line, tokens[4].Column)
		}
	})

	t.Run("escaped newline inside unquoted word updates line tracking", func(t *testing.T) {
		src := "add_header X a\\\nb;\nlisten 80;"
		tokens, err := ScanAll(src)
		if err != nil {
			t.Fatalf("ScanAll error: %v", err)
		}
		if tokens[4].Value != "listen" || tokens[4].Line != 3 || tokens[4].Column != 1 {
			t.Fatalf("listen position = L%d:C%d, want L3:C1", tokens[4].Line, tokens[4].Column)
		}
	})
}

func TestKindStringAndStrictValueNonWordAndIsLuaBlockDirective(t *testing.T) {
	kinds := []struct {
		k    Kind
		want string
	}{
		{EOF, "EOF"},
		{Word, "Word"},
		{Semicolon, "Semicolon"},
		{BlockStart, "BlockStart"},
		{BlockEnd, "BlockEnd"},
		{Comment, "Comment"},
		{LuaCode, "LuaCode"},
		{Kind(99), "Kind(99)"},
	}
	for _, tc := range kinds {
		if got := tc.k.String(); got != tc.want {
			t.Errorf("Kind(%d).String() = %q, want %q", tc.k, got, tc.want)
		}
	}

	tok := Token{Kind: Comment, Raw: "# hi", Value: "# hi"}
	if tok.StrictValue() != "# hi" {
		t.Fatalf("non-Word StrictValue = %q, want %q", tok.StrictValue(), "# hi")
	}

	emptyQuoted := Token{Kind: Word, Quote: '"', Raw: ""}
	if emptyQuoted.StrictValue() != "" {
		t.Fatalf("empty quoted StrictValue = %q, want empty", emptyQuoted.StrictValue())
	}

	if !IsLuaBlockDirective("content_by_lua_block") || !IsLuaBlockDirective("SET_BY_LUA_BLOCK") {
		t.Fatal("expected IsLuaBlockDirective to match *_by_lua_block case-insensitively")
	}
	if IsLuaBlockDirective("lua") || IsLuaBlockDirective("content_by_lua_file") {
		t.Fatal("unexpected IsLuaBlockDirective match")
	}
}
