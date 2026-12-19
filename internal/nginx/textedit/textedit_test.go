package textedit

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseOffsets(t *testing.T) {
	src := "server {\n  listen 80; # inline\n  location = \"/a b\" {\n    return 200 \"}\";\n  }\n}\n"
	roots, err := Parse(src)
	require.NoError(t, err)
	require.Len(t, roots, 1)

	server := roots[0]
	assert.Equal(t, "server", server.Name)
	assert.Equal(t, "}", src[server.BodyEnd:server.BodyEnd+1])
	require.Len(t, server.Children, 2)
	assert.Equal(t, "listen 80;", src[server.Children[0].Start:server.Children[0].End])

	location := server.Children[1]
	assert.Equal(t, []string{"=", "/a b"}, location.Args)
	assert.Equal(t, "return 200 \"}\";", src[location.Children[0].Start:location.Children[0].End])
}

func TestParseComments(t *testing.T) {
	src := "# about a\na 1;\n\n# detached\n\nb 2; # inline\nc 3;\n"
	roots, err := Parse(src)
	require.NoError(t, err)
	require.Len(t, roots, 3)
	require.Len(t, roots[0].Comments, 1)
	assert.Equal(t, "# about a", roots[0].Comments[0].Text)
	assert.Empty(t, roots[1].Comments, "a blank line detaches a comment")
	assert.Empty(t, roots[2].Comments, "an inline comment belongs to the line above")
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
	roots, err := Parse(src)
	require.NoError(t, err)
	require.Len(t, roots, 1)

	names := make([]string, 0, len(roots[0].Children))
	for _, st := range roots[0].Children {
		names = append(names, st.Name)
	}
	assert.Equal(t, []string{"set", "access_by_lua_block", "listen"}, names)
}

// A quote that does not close on its line is an ordinary character to
// ngx_lua, so the brace after it closes the block.
func TestParseLuaBlockWithUnclosedQuote(t *testing.T) {
	src := "server {\n    access_by_lua_block { local a = \" }\n    listen 80;\n    content_by_lua_block { local b = \" } \" }\n    root /srv;\n}\n"
	roots, err := Parse(src)
	require.NoError(t, err)
	require.Len(t, roots, 1)

	names := make([]string, 0, len(roots[0].Children))
	for _, st := range roots[0].Children {
		names = append(names, st.Name)
	}
	assert.Equal(t, []string{"access_by_lua_block", "listen", "content_by_lua_block", "root"}, names)
}

func TestParseErrors(t *testing.T) {
	for _, src := range []string{"server {", "server }", "listen 80", "a \"unterminated;", "}", "server { content_by_lua_block { local x = 1 }"} {
		_, err := Parse(src)
		assert.ErrorIs(t, err, ErrSyntax, src)
	}
}

func TestServerBlocksInsideHTTP(t *testing.T) {
	roots, err := Parse("http {\n server { listen 80; }\n server { listen 81; }\n}\n")
	require.NoError(t, err)
	assert.Len(t, ServerBlocks(roots), 2)
}

func TestRemoveSpansKeepsSurroundingText(t *testing.T) {
	src := "a;\n    b;\nc; d;\n"
	assert.Equal(t, "a;\nc; d;\n", RemoveSpans(src, []Span{{Start: 7, End: 9}}))
	assert.Equal(t, "a;\n    b;\nc;\n", RemoveSpans(src, []Span{{Start: 13, End: 15}}))
}

func TestRemoveSpansRemovesAllAdjacentDirectivesOnSameLine(t *testing.T) {
	src := "server {\n    a; b;\n}\n"
	roots, err := Parse(src)
	require.NoError(t, err)
	children := roots[0].Children
	require.Len(t, children, 2)

	got := RemoveSpans(src, []Span{
		{Start: children[0].Start, End: children[0].End},
		{Start: children[1].Start, End: children[1].End},
	})
	assert.Equal(t, "server {\n}\n", got)
}

func TestRemoveSpansNestedSpansRemoveOuter(t *testing.T) {
	src := "server {\n    a; b; c;\n}\n"
	got := RemoveSpans(src, []Span{
		{Start: 13, End: 18}, // "a; b;"
		{Start: 16, End: 18}, // "b;" nested inside
	})
	assert.Equal(t, "server {\n    c;\n}\n", got)
}

func TestInsertLinesCommentInSingleLineBlockPreservesValidSyntax(t *testing.T) {
	src := "server {\n    location ^~ /.well-known/acme-challenge/ { root /var/www/html; }\n}\n"
	roots, err := Parse(src)
	require.NoError(t, err)
	loc := roots[0].Children[0]

	out := InsertLines(src, loc, false, nil, []string{"# keep reachable", "allow all;"})
	parsed, err := Parse(out)
	require.NoError(t, err, "output must remain valid Nginx syntax:\n%s", out)
	require.Len(t, parsed[0].Children[0].Children, 2)
	assert.Equal(t, "allow", parsed[0].Children[0].Children[0].Name)
	assert.Equal(t, "root", parsed[0].Children[0].Children[1].Name)
}

func TestInsertBeforeCommentOnSameLinePreservesValidSyntax(t *testing.T) {
	src := "server { listen 80; deny all; }\n"
	roots, err := Parse(src)
	require.NoError(t, err)
	target := roots[0].Children[1]

	out := InsertBefore(src, target, []string{"# office", "allow 10.0.0.0/8;"})
	parsed, err := Parse(out)
	require.NoError(t, err, "output must remain valid Nginx syntax:\n%s", out)
	require.Len(t, parsed[0].Children, 3)
	assert.Equal(t, "listen", parsed[0].Children[0].Name)
	assert.Equal(t, "allow", parsed[0].Children[1].Name)
	assert.Equal(t, "deny", parsed[0].Children[2].Name)
}

func TestInsertAndRemovePreserveCRLF(t *testing.T) {
	src := "server {\r\n    listen 80;\r\n    server_name example.com;\r\n}\r\n"
	roots, err := Parse(src)
	require.NoError(t, err)
	server := ServerBlocks(roots)[0]
	anchor := server.Children[1]

	inserted := InsertLines(src, server, false, anchor, []string{"include blocklists/1.conf;"})
	expected := "server {\r\n    listen 80;\r\n    server_name example.com;\r\n    include blocklists/1.conf;\r\n}\r\n"
	assert.Equal(t, expected, inserted)

	roots2, err := Parse(inserted)
	require.NoError(t, err)
	inc := ServerBlocks(roots2)[0].Children[2]
	restored := RemoveSpans(inserted, []Span{{Start: inc.Start, End: inc.End}})
	assert.Equal(t, src, restored)
}

func TestInsertBefore(t *testing.T) {
	cases := map[string]struct{ src, want string }{
		"own line": {
			src:  "server {\n    listen 80;\n    deny all;\n}\n",
			want: "server {\n    listen 80;\n    x 1;\n    deny all;\n}\n",
		},
		"above attached comments": {
			src:  "server {\n    # office\n    deny all;\n}\n",
			want: "server {\n    x 1;\n    # office\n    deny all;\n}\n",
		},
		"crlf": {
			src:  "server {\r\n\tdeny all;\r\n}\r\n",
			want: "server {\r\n\tx 1;\r\n\tdeny all;\r\n}\r\n",
		},
		"same line": {
			src:  "server { listen 80; deny all; }",
			want: "server { listen 80; x 1; deny all; }",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			roots, err := Parse(tc.src)
			require.NoError(t, err)
			server := roots[0]
			target := server.Children[len(server.Children)-1]
			assert.Equal(t, tc.want, InsertBefore(tc.src, target, []string{"x 1;"}))
		})
	}
}
