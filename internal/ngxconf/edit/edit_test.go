package edit_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/ngxconf/edit"
)

func TestParseOffsets(t *testing.T) {
	src := "server {\n  listen 80; # inline\n  location = \"/a b\" {\n    return 200 \"}\";\n  }\n}\n"
	roots, err := edit.Parse(src)
	if err != nil {
		t.Fatalf("Parse error = %v", err)
	}
	if len(roots) != 1 {
		t.Fatalf("len(roots) = %d, want 1", len(roots))
	}

	server := roots[0]
	if server.Name != "server" || server.RawName != "server" {
		t.Fatalf("server name = %q / %q", server.Name, server.RawName)
	}
	if got := src[server.BodyEnd : server.BodyEnd+1]; got != "}" {
		t.Fatalf("src[BodyEnd] = %q, want \"}\"", got)
	}
	if len(server.Children) != 2 {
		t.Fatalf("len(server.Children) = %d, want 2", len(server.Children))
	}
	if got := src[server.Children[0].Start:server.Children[0].End]; got != "listen 80;" {
		t.Fatalf("first child span = %q, want %q", got, "listen 80;")
	}

	location := server.Children[1]
	if !slices.Equal(location.Args, []string{"=", "/a b"}) {
		t.Fatalf("location.Args = %v, want [= \"/a b\"]", location.Args)
	}
	if !slices.Equal(location.RawArgs, []string{"=", `"/a b"`}) {
		t.Fatalf("location.RawArgs = %v", location.RawArgs)
	}
	if got := edit.LocationPath(location); got != "= /a b" {
		t.Fatalf("LocationPath = %q, want %q", got, "= /a b")
	}
	if got := src[location.Children[0].Start:location.Children[0].End]; got != `return 200 "}";` {
		t.Fatalf("return span = %q", got)
	}
}

func TestParseCommentsDetachedAndInline(t *testing.T) {
	src := "# about a\na 1;\n\n# detached\n\nb 2; # inline\nc 3;\nserver { # header\n    listen 80;\n}\n"
	roots, err := edit.Parse(src)
	if err != nil {
		t.Fatalf("Parse error = %v", err)
	}
	if len(roots) != 4 {
		t.Fatalf("len(roots) = %d, want 4", len(roots))
	}
	if len(roots[0].Comments) != 1 || roots[0].Comments[0].Text != "# about a" {
		t.Fatalf("roots[0].Comments = %+v", roots[0].Comments)
	}
	if len(roots[1].Comments) != 0 {
		t.Fatalf("blank line should detach comment, got %+v", roots[1].Comments)
	}
	if len(roots[2].Comments) != 0 {
		t.Fatalf("inline comment should not attach to next directive, got %+v", roots[2].Comments)
	}
	if len(roots[3].Children[0].Comments) != 0 {
		t.Fatalf("block header comment should not attach to first child, got %+v", roots[3].Children[0].Comments)
	}
}

func TestParseLuaBlocksWithCommentsAndLongStrings(t *testing.T) {
	src := `server {
    set $x ${host}a;
    access_by_lua_block {
        -- don't break on apostrophe or { brace
        --[[
            long comment with } and 'quote
        ]]
        local a = [[it's a { long } string]]
        local b = [==[nested ]=] and } and "unclosed]==]
        local t = { k = "{" }
    }
    listen 80;
}
`
	roots, err := edit.Parse(src)
	if err != nil {
		t.Fatalf("Parse error = %v", err)
	}
	var names []string
	for _, st := range roots[0].Children {
		names = append(names, st.Name)
	}
	want := []string{"set", "access_by_lua_block", "listen"}
	if !slices.Equal(names, want) {
		t.Fatalf("names = %v, want %v", names, want)
	}
}

func TestParseLuaBlockWithUnclosedQuote(t *testing.T) {
	src := "server {\n    access_by_lua_block { local a = \" }\n    listen 80;\n    content_by_lua_block { local b = \" } \" }\n    root /srv;\n}\n"
	roots, err := edit.Parse(src)
	if err != nil {
		t.Fatalf("Parse error = %v", err)
	}
	var names []string
	for _, st := range roots[0].Children {
		names = append(names, st.Name)
	}
	want := []string{"access_by_lua_block", "listen", "content_by_lua_block", "root"}
	if !slices.Equal(names, want) {
		t.Fatalf("names = %v, want %v", names, want)
	}
}

func TestParseErrors(t *testing.T) {
	for _, src := range []string{
		"server {",
		"server }",
		"listen 80",
		`a "unterminated;`,
		"}",
		"server { content_by_lua_block { local x = 1 }",
	} {
		_, err := edit.Parse(src)
		if !errors.Is(err, edit.ErrSyntax) {
			t.Fatalf("Parse(%q) error = %v, want ErrSyntax", src, err)
		}
	}
}

func TestRemoveSpansAndInsertParity(t *testing.T) {
	src := "a;\n    b;\nc; d;\n"
	if got := edit.RemoveSpans(src, []edit.Span{{Start: 7, End: 9}}); got != "a;\nc; d;\n" {
		t.Fatalf("RemoveSpans single line = %q", got)
	}
	if got := edit.RemoveSpans(src, []edit.Span{{Start: 13, End: 15}}); got != "a;\n    b;\nc;\n" {
		t.Fatalf("RemoveSpans trailing on shared line = %q", got)
	}

	// All adjacent directives on same line removed cleanly.
	shared := "server {\n    a; b;\n}\n"
	roots, err := edit.Parse(shared)
	if err != nil {
		t.Fatal(err)
	}
	ch := roots[0].Children
	got := edit.RemoveSpans(shared, []edit.Span{
		{Start: ch[0].Start, End: ch[0].End},
		{Start: ch[1].Start, End: ch[1].End},
	})
	if got != "server {\n}\n" {
		t.Fatalf("RemoveSpans all on shared line = %q", got)
	}

	// Nested spans.
	nested := "server {\n    a; b; c;\n}\n"
	got = edit.RemoveSpans(nested, []edit.Span{
		{Start: 13, End: 18},
		{Start: 16, End: 18},
	})
	if got != "server {\n    c;\n}\n" {
		t.Fatalf("RemoveSpans nested = %q", got)
	}

	// InsertLines with comment into single-line block keeps valid Nginx syntax.
	singleLoc := "server {\n    location ^~ /.well-known/acme-challenge/ { root /var/www/html; }\n}\n"
	roots, err = edit.Parse(singleLoc)
	if err != nil {
		t.Fatal(err)
	}
	loc := edit.LocationBlocks(edit.ServerBlocks(roots)[0])[0]
	out := edit.InsertLines(singleLoc, loc, false, nil, []string{"# keep reachable", "allow all;"})
	parsed, err := edit.Parse(out)
	if err != nil {
		t.Fatalf("output invalid:\n%s\nerr: %v", out, err)
	}
	if len(parsed[0].Children[0].Children) != 2 ||
		parsed[0].Children[0].Children[0].Name != "allow" ||
		parsed[0].Children[0].Children[1].Name != "root" {
		t.Fatalf("unexpected children after InsertLines:\n%s", out)
	}

	// InsertBefore with comment on shared line keeps valid Nginx syntax.
	sameLine := "server { listen 80; deny all; }\n"
	roots, err = edit.Parse(sameLine)
	if err != nil {
		t.Fatal(err)
	}
	out = edit.InsertBefore(sameLine, roots[0].Children[1], []string{"# office", "allow 10.0.0.0/8;"})
	parsed, err = edit.Parse(out)
	if err != nil {
		t.Fatalf("output invalid:\n%s\nerr: %v", out, err)
	}
	if len(parsed[0].Children) != 3 ||
		parsed[0].Children[0].Name != "listen" ||
		parsed[0].Children[1].Name != "allow" ||
		parsed[0].Children[2].Name != "deny" {
		t.Fatalf("unexpected children after InsertBefore:\n%s", out)
	}

	// CRLF preservation round-trip.
	crlf := "server {\r\n    listen 80;\r\n    server_name example.com;\r\n}\r\n"
	roots, err = edit.Parse(crlf)
	if err != nil {
		t.Fatal(err)
	}
	srv := edit.ServerBlocks(roots)[0]
	inserted := edit.InsertLines(crlf, srv, false, srv.Children[1], []string{"include blocklists/1.conf;"})
	wantInserted := "server {\r\n    listen 80;\r\n    server_name example.com;\r\n    include blocklists/1.conf;\r\n}\r\n"
	if inserted != wantInserted {
		t.Fatalf("CRLF insert = %q, want %q", inserted, wantInserted)
	}
	roots2, err := edit.Parse(inserted)
	if err != nil {
		t.Fatal(err)
	}
	inc := edit.ServerBlocks(roots2)[0].Children[2]
	restored := edit.RemoveSpans(inserted, []edit.Span{{Start: inc.Start, End: inc.End}})
	if restored != crlf {
		t.Fatalf("CRLF restore = %q, want %q", restored, crlf)
	}
}

func TestWalkArgAndInsertBeforeCases(t *testing.T) {
	src := "http {\n    server {\n        listen 80;\n        # office\n        deny all;\n    }\n}\n"
	roots, err := edit.Parse(src)
	if err != nil {
		t.Fatal(err)
	}

	var visited []string
	edit.Walk(roots, func(st *edit.Statement) {
		visited = append(visited, st.Name)
	})
	if !slices.Equal(visited, []string{"http", "server", "listen", "deny"}) {
		t.Fatalf("Walk visited = %v", visited)
	}

	servers := edit.ServerBlocks(roots)
	if len(servers) != 1 {
		t.Fatalf("expected 1 server inside http")
	}
	listen := servers[0].Children[0]
	if listen.Arg(0) != "80" || listen.Arg(1) != "" || listen.Arg(-1) != "" {
		t.Fatalf("unexpected Arg results")
	}

	// InsertBefore above attached comments on own line.
	deny := servers[0].Children[1]
	got := edit.InsertBefore(src, deny, []string{"allow 10.0.0.0/8;"})
	want := "http {\n    server {\n        listen 80;\n        allow 10.0.0.0/8;\n        # office\n        deny all;\n    }\n}\n"
	if got != want {
		t.Fatalf("InsertBefore =\n%s\nwant:\n%s", got, want)
	}

	// InsertLines with root=true, nil anchor and non-nil anchor.
	body := "proxy_pass http://app;\n"
	bodyRoots, err := edit.Parse(body)
	if err != nil {
		t.Fatal(err)
	}
	if got := edit.InsertLines(body, nil, true, nil, []string{"allow all;"}); got != "allow all;\nproxy_pass http://app;\n" {
		t.Fatalf("InsertLines root prepend = %q", got)
	}
	if got := edit.InsertLines("proxy_pass http://app;", nil, true, bodyRoots[0], []string{"allow all;"}); got != "proxy_pass http://app;\nallow all;\n" {
		t.Fatalf("InsertLines root append = %q", got)
	}
}

func TestParseMaxDepthLimit(t *testing.T) {
	buildNested := func(depth int, inner string) string {
		var b strings.Builder
		for i := 0; i < depth; i++ {
			b.WriteString("a { ")
		}
		b.WriteString(inner)
		for i := 0; i < depth; i++ {
			b.WriteString(" }")
		}
		return b.String()
	}

	if _, err := edit.Parse(buildNested(edit.DefaultMaxDepth, "b 1;")); err != nil {
		t.Fatalf("depth %d should succeed, got %v", edit.DefaultMaxDepth, err)
	}
	if _, err := edit.Parse(buildNested(edit.DefaultMaxDepth+1, "b 1;")); !errors.Is(err, edit.ErrSyntax) {
		t.Fatalf("depth %d error = %v, want ErrSyntax", edit.DefaultMaxDepth+1, err)
	}
	if _, err := edit.Parse(buildNested(edit.DefaultMaxDepth, "content_by_lua_block { ngx.say(1) }")); !errors.Is(err, edit.ErrSyntax) {
		t.Fatalf("lua block at depth %d error = %v, want ErrSyntax", edit.DefaultMaxDepth+1, err)
	}
}

// A line break inside a directive that shares the anchor's line belongs to that
// directive, so the inserted line has to go behind it or stay on the line.
func TestInsertLinesStaysOutsideOtherStatements(t *testing.T) {
	const line = "include x.conf;"
	cases := map[string]struct{ src, want string }{
		"own line": {
			src:  "server {\n    listen 80;\n    root /x;\n}\n",
			want: "server {\n    listen 80;\n    include x.conf;\n    root /x;\n}\n",
		},
		"trailing comment": {
			src:  "server {\n    listen 80; # \"a; {\n    root /x;\n}\n",
			want: "server {\n    listen 80; # \"a; {\n    include x.conf;\n    root /x;\n}\n",
		},
		"directive on the same line": {
			src:  "server {\n    listen 80; server_tokens off;\n    root /x;\n}\n",
			want: "server {\n    listen 80; server_tokens off;\n    include x.conf;\n    root /x;\n}\n",
		},
		"quoted value": {
			src:  "server {\n    listen 80; add_header X \"a;\n        b\";\n    root /x;\n}\n",
			want: "server {\n    listen 80; add_header X \"a;\n        b\";\n    include x.conf;\n    root /x;\n}\n",
		},
		"two quoted values": {
			src:  "server {\n    listen 80; add_header X 'a\n  b'; add_header Y \"c\n  d\"; # note }\n    root /x;\n}\n",
			want: "server {\n    listen 80; add_header X 'a\n  b'; add_header Y \"c\n  d\"; # note }\n    include x.conf;\n    root /x;\n}\n",
		},
		"wrapped arguments": {
			src:  "server {\n    listen 80; ssl_protocols TLSv1.2 # old\n        TLSv1.3;\n    root /x;\n}\n",
			want: "server {\n    listen 80; ssl_protocols TLSv1.2 # old\n        TLSv1.3;\n    include x.conf;\n    root /x;\n}\n",
		},
		"nested block": {
			src:  "server {\n    listen 80; location / {\n        return 200;\n    }\n    root /x;\n}\n",
			want: "server {\n    listen 80; location / {\n        return 200;\n    }\n    include x.conf;\n    root /x;\n}\n",
		},
		"lua block": {
			src:  "server {\n    listen 80; access_by_lua_block {\n        local s = \"}\"\n    }\n    root /x;\n}\n",
			want: "server {\n    listen 80; access_by_lua_block {\n        local s = \"}\"\n    }\n    include x.conf;\n    root /x;\n}\n",
		},
		"nested block closes with the server": {
			src:  "server {\n    listen 80; location / {\n        return 200;\n    } }\n",
			want: "server {\n    listen 80; include x.conf; location / {\n        return 200;\n    } }\n",
		},
		"anchor ends the block": {
			src:  "server {\n    listen 80; }\n",
			want: "server {\n    listen 80; include x.conf; }\n",
		},
		"anchor touches the closing brace": {
			src:  "server {\n    listen 80;}\n",
			want: "server {\n    listen 80;include x.conf; }\n",
		},
		"single line without line break": {
			src:  "server { listen 80; }",
			want: "server { listen 80; include x.conf; }",
		},
		"no anchor, quoted value after the brace": {
			src:  "server { add_header X \"a\n  b\";\n    root /x;\n}\n",
			want: "server { add_header X \"a\n  b\";\n    include x.conf;\n    root /x;\n}\n",
		},
		"no anchor, empty block": {
			src:  "server {}\n",
			want: "server {include x.conf; }\n",
		},
	}
	for name, tc := range cases {
		for ending, eol := range map[string]string{"lf": "\n", "crlf": "\r\n"} {
			t.Run(name+" "+ending, func(t *testing.T) {
				src := strings.ReplaceAll(tc.src, "\n", eol)
				want := strings.ReplaceAll(tc.want, "\n", eol)
				server := mustParse(t, src)[0]
				var anchor *edit.Statement
				for _, st := range server.Children {
					if st.Name == "listen" {
						anchor = st
					}
				}

				got := edit.InsertLines(src, server, false, anchor, []string{line})
				if got != want {
					t.Fatalf("InsertLines = %q, want %q", got, want)
				}
				if back := edit.RemoveSpans(got, includeSpans(t, got)); back != src {
					t.Fatalf("RemoveSpans = %q, want %q", back, src)
				}
			})
		}
	}
}

func TestInsertLinesIntoBodyStaysOutsideOtherStatements(t *testing.T) {
	cases := map[string]struct{ src, want string }{
		"followed by a line": {
			src:  "include x.conf; add_header X \"a\n  b\";\nproxy_pass http://app;\n",
			want: "include x.conf; add_header X \"a\n  b\";\nallow all;\nproxy_pass http://app;\n",
		},
		"end of the body": {
			src:  "include x.conf; add_header X \"a\n  b\";",
			want: "include x.conf; add_header X \"a\n  b\";\nallow all;\n",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			roots := mustParse(t, tc.src)
			block := &edit.Statement{BodyEnd: len(tc.src), Children: roots}
			for _, body := range []*edit.Statement{block, nil} {
				if got := edit.InsertLines(tc.src, body, true, roots[0], []string{"allow all;"}); got != tc.want {
					t.Fatalf("InsertLines = %q, want %q", got, tc.want)
				}
			}
		})
	}
}

func TestInsertLinesWithCommentKeepsMultiLineValue(t *testing.T) {
	src := "location /x { return 200 \"a\n  b\"; }\n"
	want := "location /x {\n    # note\n    allow all;\n    return 200 \"a\n  b\";\n}\n"
	if got := edit.InsertLines(src, mustParse(t, src)[0], false, nil, []string{"# note", "allow all;"}); got != want {
		t.Fatalf("InsertLines = %q, want %q", got, want)
	}
}

func mustParse(t *testing.T, src string) []*edit.Statement {
	t.Helper()
	roots, err := edit.Parse(src)
	if err != nil {
		t.Fatalf("Parse(%q) error = %v", src, err)
	}
	return roots
}

func includeSpans(t *testing.T, src string) []edit.Span {
	t.Helper()
	var spans []edit.Span
	edit.Walk(mustParse(t, src), func(st *edit.Statement) {
		if st.Name == "include" {
			spans = append(spans, edit.Span{Start: st.Start, End: st.End})
		}
	})
	return spans
}
