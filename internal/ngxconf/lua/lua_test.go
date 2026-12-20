package lua

import (
	"errors"
	"strings"
	"testing"
)

func TestScanBlock(t *testing.T) {
	tests := []struct {
		name     string
		src      string
		pos      int
		wantBody string
		wantNext int
		wantOK   bool
	}{
		{
			name:     "simple body",
			src:      `{ ngx.say("ok") }`,
			pos:      1,
			wantBody: ` ngx.say("ok") `,
			wantNext: 17,
			wantOK:   true,
		},
		{
			name:     "empty body",
			src:      `{}`,
			pos:      1,
			wantBody: ``,
			wantNext: 2,
			wantOK:   true,
		},
		{
			name:     "nested lua tables",
			src:      `{ local t = { a = { 1, 2 }, b = {} } } trailing`,
			pos:      1,
			wantBody: ` local t = { a = { 1, 2 }, b = {} } `,
			wantNext: 38,
			wantOK:   true,
		},
		{
			name:     "braces in double and single quoted strings",
			src:      `{ local a = "}"; local b = '}' } next`,
			pos:      1,
			wantBody: ` local a = "}"; local b = '}' `,
			wantNext: 32,
			wantOK:   true,
		},
		{
			name:     "escaped quotes and backslashes inside strings",
			src:      `{ local a = "\"}"; local b = "\\"; local c = '\'' }`,
			pos:      1,
			wantBody: ` local a = "\"}"; local b = "\\"; local c = '\'' `,
			wantNext: 51,
			wantOK:   true,
		},
		{
			name:     "unclosed quote on line does NOT swallow closing brace",
			src:      "{ ngx.say(\"unclosed } js_import m.js;\n}",
			pos:      1,
			wantBody: " ngx.say(\"unclosed ",
			wantNext: 21,
			wantOK:   true,
		},
		{
			name:     "unclosed quote with backslash before newline does NOT swallow brace",
			src:      "{ local s = \"foo} \\\nbar\" }",
			pos:      1,
			wantBody: " local s = \"foo",
			wantNext: 17,
			wantOK:   true,
		},
		{
			name:     "unclosed quote with backslash at EOF does NOT swallow brace",
			src:      `{ local s = "foo} \`,
			pos:      1,
			wantBody: ` local s = "foo`,
			wantNext: 17,
			wantOK:   true,
		},
		{
			name:     "unclosed single quote before EOF does NOT swallow brace",
			src:      `{ local s = 'foo } bar`,
			pos:      1,
			wantBody: ` local s = 'foo `,
			wantNext: 18,
			wantOK:   true,
		},
		{
			name:     "line comment with brace",
			src:      "{ -- } not closing\n ngx.say(1) }",
			pos:      1,
			wantBody: " -- } not closing\n ngx.say(1) ",
			wantNext: 32,
			wantOK:   true,
		},
		{
			name:     "long block comment level 0 and level 2",
			src:      "{ --[[ } ]] --[==[ ]=] } ]==] ngx.say(1) }",
			pos:      1,
			wantBody: " --[[ } ]] --[==[ ]=] } ]==] ngx.say(1) ",
			wantNext: 42,
			wantOK:   true,
		},
		{
			name:     "long string with overlapping non-matching brackets",
			src:      "{ local s = [==[ ]===] } ]==] }",
			pos:      1,
			wantBody: " local s = [==[ ]===] } ]==] ",
			wantNext: 31,
			wantOK:   true,
		},
		{
			name:     "long string level 1 with overlapping close",
			src:      "{ local s = [=[ ]]==] } ]=] }",
			pos:      1,
			wantBody: " local s = [=[ ]]==] } ]=] ",
			wantNext: 29,
			wantOK:   true,
		},
		{
			name:     "long string level 1 closes immediately on ]]=]",
			src:      "{ local s = [=[ ]]=] } trailing",
			pos:      1,
			wantBody: " local s = [=[ ]]=] ",
			wantNext: 22,
			wantOK:   true,
		},
		{
			name:     "hash is length operator NOT a comment",
			src:      "{ local n = #t } after",
			pos:      1,
			wantBody: " local n = #t ",
			wantNext: 16,
			wantOK:   true,
		},
		{
			name:     "unclosed long comment reaches EOF",
			src:      "{ --[[ } never closed }",
			pos:      1,
			wantBody: " --[[ } never closed }",
			wantNext: 23,
			wantOK:   false,
		},
		{
			name:     "unclosed long string reaches EOF",
			src:      "{ local s = [=[ } never closed }",
			pos:      1,
			wantBody: " local s = [=[ } never closed }",
			wantNext: 32,
			wantOK:   false,
		},
		{
			name:     "unclosed block at EOF",
			src:      "{ local t = { 1, 2 }",
			pos:      1,
			wantBody: " local t = { 1, 2 }",
			wantNext: 20,
			wantOK:   false,
		},
		{
			name:     "pos at len(src)",
			src:      "{",
			pos:      1,
			wantBody: "",
			wantNext: 1,
			wantOK:   false,
		},
		{
			name:     "negative pos clamped to 0",
			src:      "ngx.say(1) }",
			pos:      -5,
			wantBody: "ngx.say(1) ",
			wantNext: 12,
			wantOK:   true,
		},
		{
			name:     "bracket not starting long bracket",
			src:      "{ local x = t[1] + t[=x] }",
			pos:      1,
			wantBody: " local x = t[1] + t[=x] ",
			wantNext: 26,
			wantOK:   true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			bodyEnd, nextPos, ok := ScanBlock(tc.src, tc.pos)
			if ok != tc.wantOK {
				t.Fatalf("ok = %v, want %v (bodyEnd=%d, nextPos=%d)", ok, tc.wantOK, bodyEnd, nextPos)
			}
			start := tc.pos
			if start < 0 {
				start = 0
			}
			gotBody := tc.src[start:bodyEnd]
			if gotBody != tc.wantBody {
				t.Fatalf("body = %q, want %q", gotBody, tc.wantBody)
			}
			if nextPos != tc.wantNext {
				t.Fatalf("nextPos = %d, want %d", nextPos, tc.wantNext)
			}
		})
	}
}

func TestReindent(t *testing.T) {
	tests := []struct {
		name        string
		code        string
		startIndent string
		indentUnit  string
		want        string
	}{
		{
			name:        "empty and whitespace only",
			code:        "   \n\t\n  ",
			startIndent: "\t",
			indentUnit:  "\t",
			want:        "",
		},
		{
			name:        "empty string",
			code:        "",
			startIndent: "\t",
			indentUnit:  "\t",
			want:        "",
		},
		{
			name: "strips common spaces and applies tab prefix",
			code: "\n" +
				"        local x = 1\n" +
				"        if x == 1 then\n" +
				"            ngx.say(x)\n" +
				"        end\n" +
				"    \n",
			startIndent: "\t",
			indentUnit:  "\t",
			want: "\t\tlocal x = 1\n" +
				"\t\tif x == 1 then\n" +
				"\t\t    ngx.say(x)\n" +
				"\t\tend",
		},
		{
			name: "preserves interior lines of multiline long string verbatim",
			code: "        local sql = [[\n" +
				"SELECT *\n" +
				"  FROM users\n" +
				"]]\n" +
				"        return sql",
			startIndent: "    ",
			indentUnit:  "    ",
			want: "        local sql = [[\n" +
				"SELECT *\n" +
				"  FROM users\n" +
				"]]\n" +
				"        return sql",
		},
		{
			name: "preserves interior lines of multiline long comment verbatim",
			code: "    --[=[\n" +
				"raw comment line\n" +
				"  indented line\n" +
				"]=]\n" +
				"    ngx.say(1)",
			startIndent: "\t",
			indentUnit:  "",
			want: "\t--[=[\n" +
				"raw comment line\n" +
				"  indented line\n" +
				"]=]\n" +
				"\tngx.say(1)",
		},
		{
			name:        "preserves blank line without trailing spaces and handles CRLF",
			code:        "    local a = 1\r\n   \r\n    local b = 2\r\n",
			startIndent: "\t",
			indentUnit:  "",
			want:        "\tlocal a = 1\n\n\tlocal b = 2",
		},
		{
			name:        "mixed tabs and spaces with no common prefix",
			code:        "\tlocal a = 1\n    local b = 2",
			startIndent: "  ",
			indentUnit:  "",
			want:        "  \tlocal a = 1\n      local b = 2",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := Reindent(tc.code, tc.startIndent, tc.indentUnit)
			if got != tc.want {
				t.Fatalf("Reindent mismatch:\ngot:\n%q\nwant:\n%q", got, tc.want)
			}
		})
	}
}

func TestFormat(t *testing.T) {
	tests := []struct {
		name string
		in   string
		opts Options
		want string
	}{
		{
			name: "empty and whitespace only",
			in:   "  \n\t\n ",
			want: "",
		},
		{
			name: "chained calls and accessors",
			in:   `auto_ssl : ssl_certificate ( ) ; foo ( ) : bar ( ) . baz ; a . b : c ( 1 ) [ 2 ] . d`,
			want: `auto_ssl:ssl_certificate(); foo():bar().baz; a.b:c(1)[2].d`,
		},
		{
			name: "string and table call sugar",
			in:   "local cjson = require\"cjson\"\nlocal r = require(\"resty.core\")\nf{a=1,b=2}\nf{}\ng[[raw]]",
			want: "local cjson = require \"cjson\"\nlocal r = require(\"resty.core\")\nf { a = 1, b = 2 }\nf {}\ng [[raw]]",
		},
		{
			name: "unary hash and unary vs binary minus",
			in: strings.Join([]string{
				"local n = # t + #( a . b )",
				"if # list > 0 and not empty then",
				"return - 1 , # t - 1 , f ( - 1 , - 2 ) , t [ - 1 ]",
				"end",
				"local a = - b",
				"local c = a - b",
				"local d = f ( ) - 1",
				"local e = t [ i ] - 1",
				"local g = - - x",
			}, "\n"),
			want: strings.Join([]string{
				"local n = #t + #(a.b)",
				"if #list > 0 and not empty then",
				"    return -1, #t - 1, f(-1, -2), t[-1]",
				"end",
				"local a = -b",
				"local c = a - b",
				"local d = f() - 1",
				"local e = t[i] - 1",
				"local g = - -x",
			}, "\n"),
		},
		{
			name: "luajit numbers labels goto and operators",
			in: strings.Join([]string{
				"local a = 1e-5 + 1.5E+3 + 0xff + 0x1.fp10 + 123LL + 123ULL + 0xffULL + 12i + .5",
				"local b = 1..2",
				"local c = ~x + (a ~= b and 1 // 2 or 3 % 2 ^ 4)",
				":: retry ::",
				"if not (a == b) then",
				"goto retry",
				"end",
			}, "\n"),
			want: strings.Join([]string{
				"local a = 1e-5 + 1.5E+3 + 0xff + 0x1.fp10 + 123LL + 123ULL + 0xffULL + 12i + .5",
				"local b = 1 .. 2",
				"local c = ~x + (a ~= b and 1 // 2 or 3 % 2 ^ 4)",
				"::retry::",
				"if not (a == b) then",
				"    goto retry",
				"end",
			}, "\n"),
		},
		{
			name: "if elseif else end and nested blocks",
			in: strings.Join([]string{
				"if a then",
				"x=1",
				"elseif b then",
				"for i=1,10 do",
				"while running do",
				"do",
				"work(i)",
				"end",
				"end",
				"end",
				"else",
				"repeat",
				"x=x+1",
				"until x>10",
				"end",
			}, "\n"),
			want: strings.Join([]string{
				"if a then",
				"    x = 1",
				"elseif b then",
				"    for i = 1, 10 do",
				"        while running do",
				"            do",
				"                work(i)",
				"            end",
				"        end",
				"    end",
				"else",
				"    repeat",
				"        x = x + 1",
				"    until x > 10",
				"end",
			}, "\n"),
		},
		{
			name: "single-line blocks preserved cleanly",
			in: strings.Join([]string{
				`if ngx.var.x=="#" then return ngx.exit(403) end`,
				`local fn=function(x) return x+1 end`,
				`repeat i=i+1 until i>3`,
			}, "\n"),
			want: strings.Join([]string{
				`if ngx.var.x == "#" then return ngx.exit(403) end`,
				`local fn = function(x) return x + 1 end`,
				`repeat i = i + 1 until i > 3`,
			}, "\n"),
		},
		{
			name: "anonymous function inside call with StartIndent and tab Indent",
			in: strings.Join([]string{
				"ngx.timer.at(0, function(premature)",
				"if premature then",
				"return",
				"end",
				`ngx.log(ngx.INFO, "tick")`,
				"end)",
			}, "\n"),
			opts: Options{StartIndent: "\t\t", Indent: "\t"},
			want: strings.Join([]string{
				"\t\tngx.timer.at(0, function(premature)",
				"\t\t\tif premature then",
				"\t\t\t\treturn",
				"\t\t\tend",
				"\t\t\tngx.log(ngx.INFO, \"tick\")",
				"\t\tend)",
			}, "\n"),
		},
		{
			name: "local function and method definition with multiline params",
			in: strings.Join([]string{
				"local function add(",
				"a,",
				"b",
				")",
				"return a+b",
				"end",
				"function M:run(...)",
				"return add(...)",
				"end",
			}, "\n"),
			want: strings.Join([]string{
				"local function add(",
				"    a,",
				"    b",
				")",
				"    return a + b",
				"end",
				"function M:run(...)",
				"    return add(...)",
				"end",
			}, "\n"),
		},
		{
			name: "single-line and multi-line tables",
			in: strings.Join([]string{
				`local t1 = {[k]=exp,a=1,"x"}`,
				`local t2 = {}`,
				`local t3 = {`,
				`a=1,`,
				`nested={`,
				`b=2,`,
				`},`,
				`handler=function(req)`,
				`return req.uri`,
				`end,`,
				`}`,
				`local t4 = { [ [[key]] ] = 1 }`,
			}, "\n"),
			want: strings.Join([]string{
				`local t1 = { [k] = exp, a = 1, "x" }`,
				`local t2 = {}`,
				`local t3 = {`,
				`    a = 1,`,
				`    nested = {`,
				`        b = 2,`,
				`    },`,
				`    handler = function(req)`,
				`        return req.uri`,
				`    end,`,
				`}`,
				`local t4 = { [ [[key]] ] = 1 }`,
			}, "\n"),
		},
		{
			name: "multiline table normalized when opener shares line with first item",
			in:   "local t = { a = 1,\nb = 2 }",
			want: "local t = {\n    a = 1,\n    b = 2\n}",
		},
		{
			name: "multiline call arguments without double indenting table arg",
			in: strings.Join([]string{
				"foo({",
				"a=1,",
				"})",
				"ngx.log(",
				"ngx.ERR,",
				`"failed"`,
				")",
			}, "\n"),
			want: strings.Join([]string{
				"foo({",
				"    a = 1,",
				"})",
				"ngx.log(",
				"    ngx.ERR,",
				`    "failed"`,
				")",
			}, "\n"),
		},
		{
			name: "comments standalone inline and long comments plus blank line collapse",
			in: strings.Join([]string{
				"",
				"",
				"-- top comment",
				"local x = 1 -- inline comment",
				"",
				"",
				"",
				"--[[",
				"multiline comment",
				"  preserved verbatim",
				"]]",
				"if x == 1 then -- check",
				"    -- body comment",
				"    ngx.say(x)",
				"end -- done",
				"",
				"",
			}, "\n"),
			opts: Options{StartIndent: "    "},
			want: strings.Join([]string{
				"    -- top comment",
				"    local x = 1 -- inline comment",
				"",
				"    --[[",
				"multiline comment",
				"  preserved verbatim",
				"]]",
				"    if x == 1 then -- check",
				"        -- body comment",
				"        ngx.say(x)",
				"    end -- done",
			}, "\n"),
		},
		{
			name: "long string interior lines preserved verbatim",
			in: "local s = [[\n" +
				"line 1\n" +
				"  line 2\n" +
				"]]\n" +
				"ngx.say(s)",
			opts: Options{StartIndent: "\t"},
			want: "\tlocal s = [[\n" +
				"line 1\n" +
				"  line 2\n" +
				"]]\n" +
				"\tngx.say(s)",
		},
		{
			name: "quoted string with backslash z multiline escape",
			in:   "local s = \"hello \\z\n    world\"\nreturn s",
			opts: Options{StartIndent: "  "},
			want: "  local s = \"hello \\z\n    world\"\n  return s",
		},
		{
			name: "multiline continuation expressions",
			in: strings.Join([]string{
				"local x = a",
				"+ b",
				"local res = client",
				":connect()",
				":send()",
			}, "\n"),
			want: strings.Join([]string{
				"local x = a",
				"    + b",
				"local res = client",
				"    :connect()",
				"    :send()",
			}, "\n"),
		},
		{
			name: "inline block comment inside call",
			in:   "f(--[[arg]] 1, 2)",
			want: "f(--[[arg]] 1, 2)",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Format(tc.in, tc.opts)
			if err != nil {
				t.Fatalf("Format returned unexpected error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("Format mismatch:\ngot:\n%s\n---\nwant:\n%s", got, tc.want)
			}

			// Formatting must always be idempotent.
			got2, err2 := Format(got, tc.opts)
			if err2 != nil {
				t.Fatalf("second Format returned unexpected error: %v", err2)
			}
			if got2 != got {
				t.Fatalf("Format is not idempotent:\nfirst:\n%s\n---\nsecond:\n%s", got, got2)
			}
		})
	}
}

func TestFormatSyntaxErrorsFallbackToReindent(t *testing.T) {
	badInputs := []struct {
		name string
		code string
	}{
		{"unterminated double quote", "    local s = \"hello\n    ngx.say(s)"},
		{"unterminated single quote", "    local s = 'hello"},
		{"unterminated long string", "    local s = [==[ hello"},
		{"unterminated long comment", "    --[[ unclosed"},
		{"unmatched end", "    local x = 1\n    end"},
		{"unclosed if", "    if a then\n        x = 1"},
		{"unclosed brace", "    local t = { 1, 2"},
		{"unclosed paren", "    ngx.say(1, 2"},
		{"unclosed bracket", "    local x = t[1"},
		{"mismatched delimiters", "    local t = { ( 1 } )"},
		{"else without if", "    else\n        x = 1\n    end"},
		{"elseif after else", "    if a then x = 1 else x = 2 elseif b then x = 3 end"},
		{"duplicate else", "    if a then x = 1 else x = 2 else x = 3 end"},
		{"then without if", "    then x = 1 end"},
		{"until without repeat", "    until true"},
		{"end closing repeat", "    repeat x = 1 end"},
		{"invalid label", "    ::123::"},
		{"unclosed label", "    ::foo"},
		{"malformed number exponent", "    local x = 1e"},
		{"malformed hex literal", "    local x = 0x"},
		{"malformed hex exponent", "    local x = 0x1p"},
		{"malformed number trailing ident", "    local x = 123abc"},
		{"invalid character", "    local x = @foo"},
		{"function missing parens", "    function foo end"},
		{"for missing do", "    for i = 1, 10 end"},
		{"while missing do", "    while true end"},
	}

	opts := Options{StartIndent: "\t\t", Indent: "\t"}
	for _, tc := range badInputs {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Format(tc.code, opts)
			if !errors.Is(err, ErrSyntax) {
				t.Fatalf("expected ErrSyntax, got %v (out=%q)", err, got)
			}
			want := Reindent(tc.code, opts.StartIndent, "")
			if got != want {
				t.Fatalf("fallback output mismatch:\ngot:\n%q\nwant:\n%q", got, want)
			}
		})
	}
}

func buildNestedLuaDo(depth int) string {
	var b strings.Builder
	for i := 0; i < depth; i++ {
		b.WriteString("do\n")
	}
	b.WriteString("local x = 1\n")
	for i := 0; i < depth; i++ {
		b.WriteString("end\n")
	}
	return b.String()
}

func TestFormatMaxDepthFallbackToReindent(t *testing.T) {
	opts := Options{StartIndent: "    ", Indent: "    "}

	t.Run("default max depth succeeds and indents normally", func(t *testing.T) {
		code := buildNestedLuaDo(DefaultMaxDepth)
		got, err := Format(code, opts)
		if err != nil {
			t.Fatalf("depth %d should succeed, got err = %v", DefaultMaxDepth, err)
		}
		wantInner := strings.Repeat("    ", DefaultMaxDepth+1) + "local x = 1"
		if !strings.Contains(got, wantInner) {
			t.Fatalf("expected inner line to be indented %d levels", DefaultMaxDepth+1)
		}
		got2, err2 := Format(got, opts)
		if err2 != nil || got2 != got {
			t.Fatalf("depth %d output not idempotent: err2=%v", DefaultMaxDepth, err2)
		}
	})

	t.Run("exceeding default max depth falls back to Reindent and stays idempotent", func(t *testing.T) {
		code := buildNestedLuaDo(DefaultMaxDepth + 1)
		got, err := Format(code, opts)
		if !errors.Is(err, ErrMaxDepthExceeded) {
			t.Fatalf("depth %d error = %v, want ErrMaxDepthExceeded", DefaultMaxDepth+1, err)
		}
		want := Reindent(code, opts.StartIndent, "")
		if got != want {
			t.Fatalf("fallback mismatch: len(got)=%d len(want)=%d", len(got), len(want))
		}
		got2, err2 := Format(got, opts)
		if !errors.Is(err2, ErrMaxDepthExceeded) {
			t.Fatalf("second Format error = %v, want ErrMaxDepthExceeded", err2)
		}
		if got2 != got {
			t.Fatalf("fallback output not idempotent")
		}
	})

	t.Run("custom positive and negative MaxDepth options", func(t *testing.T) {
		customOpts := Options{StartIndent: "    ", Indent: "    ", MaxDepth: 8}
		if _, err := Format(buildNestedLuaDo(8), customOpts); err != nil {
			t.Fatalf("custom depth 8 should succeed, got %v", err)
		}
		got, err := Format(buildNestedLuaDo(9), customOpts)
		if !errors.Is(err, ErrMaxDepthExceeded) {
			t.Fatalf("custom depth 9 error = %v, want ErrMaxDepthExceeded", err)
		}
		if got != Reindent(buildNestedLuaDo(9), customOpts.StartIndent, "") {
			t.Fatalf("custom depth 9 fallback mismatch")
		}

		unlimitedOpts := Options{StartIndent: "    ", Indent: "    ", MaxDepth: -1}
		if _, err := Format(buildNestedLuaDo(DefaultMaxDepth+2), unlimitedOpts); err != nil {
			t.Fatalf("negative MaxDepth should disable limit, got %v", err)
		}
	})
}
