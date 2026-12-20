package ast_test

import (
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/ngxconf/ast"
	"github.com/0xJacky/Nginx-UI/internal/ngxconf/lexer"
)

func TestFormatWordRoundTrip(t *testing.T) {
	cases := []struct {
		name      string
		value     string
		wantExact string
	}{
		{name: "simple", value: "80", wantExact: "80"},
		{name: "path", value: "/var/www/html", wantExact: "/var/www/html"},
		{name: "variable", value: "http://${host}/api", wantExact: "http://${host}/api"},
		{name: "empty", value: "", wantExact: `""`},
		{name: "spaces", value: "/var/www/my site", wantExact: `"/var/www/my site"`},
		{name: "leading hash", value: "#anchor", wantExact: `"#anchor"`},
		{name: "inner hash", value: "http://example.com/#frag", wantExact: "http://example.com/#frag"},
		{name: "semicolon", value: "a;b", wantExact: `"a;b"`},
		{name: "open brace", value: "foo{bar}", wantExact: `"foo{bar}"`},
		{name: "close brace", value: "}", wantExact: `"}"`},
		{name: "unclosed var", value: "${host", wantExact: `"${host"`},
		{name: "double quote", value: `say "hi"`, wantExact: `"say \"hi\""`},
		{name: "single quote", value: "it's", wantExact: `"it's"`},
		{name: "trailing backslash", value: `foo\`, wantExact: `"foo\\"`},
		{name: "backslash n literal", value: `a\nb`, wantExact: `"a\\nb"`},
		{name: "actual newline and tab", value: "a\nb\tc\rd", wantExact: `"a\nb\tc\rd"`},
		{name: "backtick unquoted", value: "`raw`", wantExact: "`raw`"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ast.FormatWord(tc.value)
			if tc.wantExact != "" && got != tc.wantExact {
				t.Fatalf("FormatWord(%q) = %q, want %q", tc.value, got, tc.wantExact)
			}
			tokens, err := lexer.ScanAll(got)
			if err != nil {
				t.Fatalf("lexer.ScanAll(%q) error = %v", got, err)
			}
			if len(tokens) != 1 || tokens[0].Kind != lexer.Word {
				t.Fatalf("lexer.ScanAll(%q) = %+v, want single Word token", got, tokens)
			}
			if tokens[0].Value != tc.value {
				t.Fatalf("round-trip Value = %q, want %q (formatted %q)", tokens[0].Value, tc.value, got)
			}
		})
	}
}

func TestParameterAntiStaleRaw(t *testing.T) {
	// Parsed parameter preserves original quoting when untouched.
	p := ast.NewParsedParameter("", "''", '\'', 0, ast.Span{Start: 0, End: 2})
	if got := p.SourceText(); got != "''" {
		t.Fatalf("SourceText() = %q, want %q", got, "''")
	}

	// Direct mutation of Value invalidates stale Raw automatically.
	p.Value = "4096"
	if got := p.SourceText(); got != "4096" {
		t.Fatalf("after direct Value mutation, SourceText() = %q, want %q", got, "4096")
	}

	// SetValue updates Value, Raw, and Quote together.
	p.SetValue("/a b")
	if p.Value != "/a b" || p.Raw != `"/a b"` || p.Quote != '"' || p.SourceText() != `"/a b"` {
		t.Fatalf("after SetValue, got %+v", p)
	}

	// Zero-Raw struct literal falls back to FormatWord(Value).
	bare := ast.Parameter{Value: "worker 1"}
	if got := bare.SourceText(); got != `"worker 1"` {
		t.Fatalf("bare.SourceText() = %q, want %q", got, `"worker 1"`)
	}

	// Explicit Raw without parsed sync flag is honored verbatim.
	explicit := ast.Parameter{Value: "abc", Raw: "'abc'"}
	if got := explicit.SourceText(); got != "'abc'" {
		t.Fatalf("explicit.SourceText() = %q, want %q", got, "'abc'")
	}
}

func TestBlockHelpers(t *testing.T) {
	root := &ast.Block{}
	httpDir := ast.NewDirective("http")
	httpBlock := &ast.Block{Parent: httpDir}
	httpDir.Block = httpBlock
	root.AddDirective(httpDir)

	up := httpBlock.UpsertDirective("worker_connections", "1024")
	if up.Parent != httpDir {
		t.Fatalf("expected Parent to point to http directive")
	}
	httpBlock.UpsertDirective("worker_connections", "4096")
	if len(httpBlock.DirectivesByName("worker_connections")) != 1 {
		t.Fatalf("expected upsert to update in place")
	}
	if got := httpBlock.DirectivesByName("worker_connections")[0].ParamValues(); len(got) != 1 || got[0] != "4096" {
		t.Fatalf("ParamValues() = %v, want [4096]", got)
	}

	srv := ast.NewDirective("server")
	srv.Block = &ast.Block{Parent: srv}
	srv.Block.AddDirective(ast.NewDirective("listen", "80"))
	httpBlock.AddDirective(srv)

	if len(root.DirectivesByName("listen")) != 0 {
		t.Fatalf("DirectivesByName should only return direct children")
	}
	found := root.FindDirectives("listen")
	if len(found) != 1 || found[0].ParamValues()[0] != "80" {
		t.Fatalf("FindDirectives(\"listen\") = %v, want 1 directive with param 80", found)
	}

	if removed := httpBlock.RemoveDirectives("worker_connections"); removed != 1 {
		t.Fatalf("RemoveDirectives removed %d, want 1", removed)
	}
	if len(httpBlock.DirectivesByName("worker_connections")) != 0 {
		t.Fatalf("expected worker_connections to be removed")
	}

	// Span, Directive, Walk, and Config helpers.
	sp := ast.Span{Start: 5, End: 12}
	if sp.Len() != 7 || sp.IsZero() {
		t.Fatalf("unexpected Span: %+v", sp)
	}
	if (ast.Span{Start: 5, End: 2}).Len() != 0 || !(ast.Span{}).IsZero() {
		t.Fatalf("unexpected zero/inverted Span behavior")
	}

	d := ast.NewParsedDirective("listen", "listen", 0, sp, 1, 1)
	d.AddParam("80")
	if !d.SetParam(0, "443 ssl") || d.SetParam(5, "x") {
		t.Fatalf("SetParam failed")
	}
	if got := d.ParamRaws(); len(got) != 1 || got[0] != `"443 ssl"` {
		t.Fatalf("ParamRaws() = %v", got)
	}
	d.SetName("server_name")
	if d.SourceName() != "server_name" {
		t.Fatalf("SourceName() = %q", d.SourceName())
	}
	if (&ast.Directive{}).SourceName() != "" {
		t.Fatalf("zero directive SourceName should be empty")
	}
	dLua := ast.NewDirective("content_by_lua_block")
	dLua.Block = &ast.Block{IsLuaBlock: true, LuaCode: "return 1"}
	if !dLua.IsLuaBlock() {
		t.Fatalf("expected IsLuaBlock() == true")
	}

	cfg := &ast.Config{Block: root}
	if len(cfg.DirectivesByName("http")) != 1 || len(cfg.FindDirectives("listen")) != 1 {
		t.Fatalf("Config lookup helpers failed")
	}
	if len(httpDir.FindDirectives("listen")) != 1 {
		t.Fatalf("Directive.FindDirectives failed")
	}

	var visited []string
	root.Walk(func(cur *ast.Directive) bool {
		visited = append(visited, cur.Name)
		return len(visited) < 2
	})
	if len(visited) != 2 || visited[0] != "http" || visited[1] != "server" {
		t.Fatalf("Walk visited = %v", visited)
	}
}
