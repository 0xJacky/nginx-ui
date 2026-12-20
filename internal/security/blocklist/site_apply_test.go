package blocklist

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/internal/nginx/textedit"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// useConfDir makes the default runner, whose directory SourceIDFromInclude
// matches absolute includes against, use confDir.
func useConfDir(t *testing.T, confDir string) {
	t.Helper()
	previous := Default()
	SetDefault(NewRunner(context.Background(), WithConfDir(func() string { return confDir })))
	t.Cleanup(func() { SetDefault(previous) })
}

func TestSourceIDFromInclude(t *testing.T) {
	useConfDir(t, "/etc/nginx")

	cases := []struct {
		param string
		id    uint64
		ok    bool
	}{
		{"blocklists/1.conf", 1, true},
		{"./blocklists/5.conf", 5, true},
		{"/etc/nginx/blocklists/42.conf", 42, true},
		{"/etc/nginx/./blocklists/43.conf", 43, true},
		{"  blocklists/99.conf  ", 99, true},
		{"blocklists/0.conf", 0, false},
		{"blocklists/abc.conf", 0, false},
		{"snippets/blocklists.conf", 0, false},
		{"blocklists/1.conf.bak", 0, false},
		// A blocklists directory that is not the one the files are written
		// to belongs to something else.
		{"/opt/other/blocklists/3.conf", 0, false},
		{"/etc/nginx/other/blocklists/3.conf", 0, false},
		{"/etc/blocklists/3.conf", 0, false},
		{"other/blocklists/3.conf", 0, false},
		{"../blocklists/3.conf", 0, false},
		{"/etc/nginx/blocklists/sub/3.conf", 0, false},
	}

	for _, tc := range cases {
		id, ok := SourceIDFromInclude(tc.param)
		assert.Equal(t, tc.ok, ok, tc.param)
		assert.Equal(t, tc.id, id, tc.param)
	}
}

func TestSourceIDFromIncludeWindowsPaths(t *testing.T) {
	useConfDir(t, `C:\nginx\conf`)

	cases := []struct {
		param string
		id    uint64
		ok    bool
	}{
		{`C:\nginx\conf\blocklists\7.conf`, 7, true},
		{`c:\NGINX\conf\blocklists\8.conf`, 8, true},
		{`C:/nginx/conf/blocklists/9.conf`, 9, true},
		{`blocklists\10.conf`, 10, true},
		{`D:\other\blocklists\7.conf`, 0, false},
		{`C:\nginx\blocklists\7.conf`, 0, false},
	}

	for _, tc := range cases {
		id, ok := SourceIDFromInclude(tc.param)
		assert.Equal(t, tc.ok, ok, tc.param)
		assert.Equal(t, tc.id, id, tc.param)
	}
}

// TestForeignBlocklistDirectoryIsLeftAlone checks that an include of another
// tool's blocklists/<n>.conf is neither reported as a use of source n nor
// removed when source n is taken off the site.
func TestForeignBlocklistDirectoryIsLeftAlone(t *testing.T) {
	useConfDir(t, "/etc/nginx")

	src := "server {\n    listen 80;\n    include /opt/other/blocklists/3.conf;\n    include /etc/nginx/blocklists/4.conf;\n}\n"

	ids, err := ReferencesInContent(src)
	require.NoError(t, err)
	assert.Equal(t, []uint64{4}, ids)

	out, changed, err := ApplyToContent(src, 3, false)
	require.NoError(t, err)
	assert.False(t, changed)
	assert.Equal(t, src, out)

	out, changed, err = ApplyToContent(src, 3, true)
	require.NoError(t, err)
	require.True(t, changed)
	assert.Equal(t, "server {\n    listen 80;\n    include blocklists/3.conf;\n    include /opt/other/blocklists/3.conf;\n    include /etc/nginx/blocklists/4.conf;\n}\n", out)

	out, changed, err = ApplyToContent(src, 4, false)
	require.NoError(t, err)
	require.True(t, changed)
	assert.Equal(t, "server {\n    listen 80;\n    include /opt/other/blocklists/3.conf;\n}\n", out)
}

func TestApplyToContentAddAndRemove(t *testing.T) {
	initial := `# top comment
server {
    listen 80;
    server_name example.com;

    location / {
        proxy_pass http://127.0.0.1:8080;
    }
}

server {
    listen 443 ssl;
    server_name example.com;
    # keep this comment
    access_by_lua_block {
        local x = "};"
    }

    location /api {
        proxy_pass http://127.0.0.1:9090;
    }
}
`

	// Add source 5 to all server blocks.
	added, changed, err := ApplyToContent(initial, 5, true)
	require.NoError(t, err)
	require.True(t, changed)
	assert.Contains(t, added, "    server_name example.com;\n    include blocklists/5.conf;\n")
	assert.Contains(t, added, "# keep this comment")
	assert.Contains(t, added, `local x = "};"`)

	ids, err := ReferencesInContent(added)
	require.NoError(t, err)
	assert.Equal(t, []uint64{5}, ids)

	// Re-applying is idempotent.
	again, changed, err := ApplyToContent(added, 5, true)
	require.NoError(t, err)
	assert.False(t, changed)
	assert.Equal(t, added, again)

	// Stack another blocklist source (id 9) alongside source 5.
	stacked, changed, err := ApplyToContent(added, 9, true)
	require.NoError(t, err)
	require.True(t, changed)
	ids, err = ReferencesInContent(stacked)
	require.NoError(t, err)
	assert.ElementsMatch(t, []uint64{5, 9}, ids)

	// Removing source 5 keeps source 9 and leaves no stray blank lines.
	removed5, changed, err := ApplyToContent(stacked, 5, false)
	require.NoError(t, err)
	require.True(t, changed)
	ids, err = ReferencesInContent(removed5)
	require.NoError(t, err)
	assert.Equal(t, []uint64{9}, ids)

	// Removing source 9 restores the exact original content.
	restored, changed, err := ApplyToContent(removed5, 9, false)
	require.NoError(t, err)
	require.True(t, changed)
	assert.Equal(t, initial, restored)
}

func TestApplyToContentEdgeCases(t *testing.T) {
	t.Run("no server_name anchors after listen", func(t *testing.T) {
		src := "server {\n\tlisten 80;\n\tlisten [::]:80;\n\troot /var/www;\n}\n"
		out, changed, err := ApplyToContent(src, 3, true)
		require.NoError(t, err)
		require.True(t, changed)
		assert.Equal(t, "server {\n\tlisten 80;\n\tlisten [::]:80;\n\tinclude blocklists/3.conf;\n\troot /var/www;\n}\n", out)
	})

	t.Run("single line server block", func(t *testing.T) {
		src := "server { listen 80; }"
		out, changed, err := ApplyToContent(src, 2, true)
		require.NoError(t, err)
		require.True(t, changed)
		assert.Equal(t, "server { listen 80; include blocklists/2.conf; }", out)

		back, changed, err := ApplyToContent(out, 2, false)
		require.NoError(t, err)
		require.True(t, changed)
		assert.Equal(t, "server { listen 80; }", back)
	})

	t.Run("remove also cleans location-level include", func(t *testing.T) {
		useConfDir(t, "/etc/nginx")
		src := "server {\n    server_name a.test;\n    location /admin {\n        include /etc/nginx/blocklists/8.conf;\n    }\n}\n"
		out, changed, err := ApplyToContent(src, 8, false)
		require.NoError(t, err)
		require.True(t, changed)
		assert.Equal(t, "server {\n    server_name a.test;\n    location /admin {\n    }\n}\n", out)
	})

	t.Run("no server block returns ErrNoServerBlock", func(t *testing.T) {
		_, _, err := ApplyToContent("upstream app { server 127.0.0.1:8080; }\n", 1, true)
		assert.ErrorIs(t, err, ErrNoServerBlock)
	})

	t.Run("syntax error returns ErrConfigSyntax", func(t *testing.T) {
		_, _, err := ApplyToContent("server { listen 80;", 1, true)
		assert.ErrorIs(t, err, ErrConfigSyntax)
	})

	t.Run("lua comments and long strings in lua block", func(t *testing.T) {
		src := "server {\n    listen 80;\n    server_name lua.example.com;\n    access_by_lua_block {\n        -- don't break on single quote or {\n        local s = [[it's a { long } string]]\n    }\n}\n"
		out, changed, err := ApplyToContent(src, 4, true)
		require.NoError(t, err)
		require.True(t, changed)
		assert.Contains(t, out, "    server_name lua.example.com;\n    include blocklists/4.conf;\n")

		ids, err := ReferencesInContent(out)
		require.NoError(t, err)
		assert.Equal(t, []uint64{4}, ids)
	})

	t.Run("CRLF line endings are preserved", func(t *testing.T) {
		src := "server {\r\n    listen 80;\r\n    server_name crlf.example.com;\r\n}\r\n"
		out, changed, err := ApplyToContent(src, 6, true)
		require.NoError(t, err)
		require.True(t, changed)
		assert.Equal(t, "server {\r\n    listen 80;\r\n    server_name crlf.example.com;\r\n    include blocklists/6.conf;\r\n}\r\n", out)

		back, changed, err := ApplyToContent(out, 6, false)
		require.NoError(t, err)
		require.True(t, changed)
		assert.Equal(t, src, back)
	})
}

func TestScanSiteReferencesAndEnsureFile(t *testing.T) {
	confDir := t.TempDir()
	sitesDir := filepath.Join(confDir, "sites-available")
	require.NoError(t, os.MkdirAll(sitesDir, 0o755))

	require.NoError(t, os.WriteFile(filepath.Join(sitesDir, "b.conf"), []byte("server {\n    include blocklists/1.conf;\n}\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(sitesDir, "a.conf"), []byte("server {\n    include blocklists/1.conf;\n    include blocklists/2.conf;\n}\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(sitesDir, "broken.conf"), []byte("server { unclosed"), 0o644))

	refs := ScanSiteReferences(confDir)
	assert.Equal(t, []string{"a.conf", "b.conf"}, refs[1])
	assert.Equal(t, []string{"a.conf"}, refs[2])

	runner := NewRunner(context.Background(),
		WithConfDir(func() string { return confDir }),
		WithWriter(config.GeneratedWriter{
			Test:   func() error { return nil },
			Reload: func() error { return nil },
		}),
	)

	// EnsureFile creates a placeholder file when missing.
	require.NoError(t, runner.EnsureFile(7))
	content, err := os.ReadFile(runner.Path(7))
	require.NoError(t, err)
	assert.Contains(t, string(content), config.GeneratedHeader)

	// EnsureFile does not overwrite an existing populated file.
	populated := []byte(config.GeneratedHeader + "\ndeny 198.51.100.1;\n")
	require.NoError(t, os.WriteFile(runner.Path(7), populated, 0o644))
	require.NoError(t, runner.EnsureFile(7))
	after, err := os.ReadFile(runner.Path(7))
	require.NoError(t, err)
	assert.Equal(t, string(populated), string(after))
}

// TestApplyToContentGoesBeforeAccessRules checks that the blocklist include
// is put in front of an access list include or manual allow/deny rules. Nginx
// stops at the first matching rule, so behind an "allow" rule or an access
// list's closing "allow all" or "deny all" the blocklist would never apply.
func TestApplyToContentGoesBeforeAccessRules(t *testing.T) {
	cases := map[string]struct{ src, want string }{
		"access list": {
			src:  "server {\n    listen 80;\n    server_name a.test;\n    include nginx-ui/access/office.conf;\n}\n",
			want: "server {\n    listen 80;\n    server_name a.test;\n    include blocklists/5.conf;\n    include nginx-ui/access/office.conf;\n}\n",
		},
		"absolute access list path": {
			src:  "server {\n    server_name a.test;\n    include /etc/nginx/nginx-ui/access/office.conf;\n}\n",
			want: "server {\n    server_name a.test;\n    include blocklists/5.conf;\n    include /etc/nginx/nginx-ui/access/office.conf;\n}\n",
		},
		"manual rules before server_name": {
			src:  "server {\n    listen 80;\n    allow 10.0.0.0/8;\n    deny all;\n    server_name a.test;\n}\n",
			want: "server {\n    listen 80;\n    include blocklists/5.conf;\n    allow 10.0.0.0/8;\n    deny all;\n    server_name a.test;\n}\n",
		},
		"rule with a comment above": {
			src:  "server {\n    server_name a.test;\n    # office only\n    allow 10.0.0.0/8;\n}\n",
			want: "server {\n    server_name a.test;\n    include blocklists/5.conf;\n    # office only\n    allow 10.0.0.0/8;\n}\n",
		},
		"crlf": {
			src:  "server {\r\n    server_name a.test;\r\n    include nginx-ui/access/office.conf;\r\n}\r\n",
			want: "server {\r\n    server_name a.test;\r\n    include blocklists/5.conf;\r\n    include nginx-ui/access/office.conf;\r\n}\r\n",
		},
		"tabs": {
			src:  "server {\n\tserver_name a.test;\n\tallow 10.0.0.0/8;\n}\n",
			want: "server {\n\tserver_name a.test;\n\tinclude blocklists/5.conf;\n\tallow 10.0.0.0/8;\n}\n",
		},
		"same line": {
			src:  "server { listen 80; deny 1.2.3.4; }\n",
			want: "server { listen 80; include blocklists/5.conf; deny 1.2.3.4; }\n",
		},
		"after another blocklist": {
			src:  "server {\n    server_name a.test;\n    include blocklists/3.conf;\n    include nginx-ui/access/office.conf;\n}\n",
			want: "server {\n    server_name a.test;\n    include blocklists/3.conf;\n    include blocklists/5.conf;\n    include nginx-ui/access/office.conf;\n}\n",
		},
		"location rules are not server rules": {
			src:  "server {\n    server_name a.test;\n    location / {\n        allow all;\n    }\n}\n",
			want: "server {\n    server_name a.test;\n    include blocklists/5.conf;\n    location / {\n        allow all;\n    }\n}\n",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			updated, changed, err := ApplyToContent(tc.src, 5, true)
			require.NoError(t, err)
			assert.True(t, changed)
			assert.Equal(t, tc.want, updated)

			again, changed, err := ApplyToContent(updated, 5, true)
			require.NoError(t, err)
			assert.False(t, changed, "applying twice changes nothing")
			assert.Equal(t, updated, again)

			restored, _, err := ApplyToContent(updated, 5, false)
			require.NoError(t, err)
			assert.Equal(t, tc.src, restored)
		})
	}
}

// TestApplyToContentMovesMisplacedInclude checks that an include of the
// source that already exists behind an access rule is moved in front of it,
// while one that is already ahead of the rules is left alone.
func TestApplyToContentMovesMisplacedInclude(t *testing.T) {
	cases := map[string]struct{ src, want string }{
		"behind an access list": {
			src:  "server {\n    server_name a.test;\n    include nginx-ui/access/office.conf;\n    include blocklists/5.conf;\n}\n",
			want: "server {\n    server_name a.test;\n    include blocklists/5.conf;\n    include nginx-ui/access/office.conf;\n}\n",
		},
		"behind allow rules with crlf": {
			src:  "server {\r\n    server_name a.test;\r\n    allow 10.0.0.0/8;\r\n    include blocklists/5.conf;\r\n    deny all;\r\n}\r\n",
			want: "server {\r\n    server_name a.test;\r\n    include blocklists/5.conf;\r\n    allow 10.0.0.0/8;\r\n    deny all;\r\n}\r\n",
		},
		"duplicate behind the rules": {
			src:  "server {\n    include blocklists/5.conf;\n    allow 10.0.0.0/8;\n    include blocklists/5.conf;\n}\n",
			want: "server {\n    include blocklists/5.conf;\n    allow 10.0.0.0/8;\n}\n",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			updated, changed, err := ApplyToContent(tc.src, 5, true)
			require.NoError(t, err)
			assert.True(t, changed)
			assert.Equal(t, tc.want, updated)
		})
	}

	inPlace := "server {\n    server_name a.test;\n    include blocklists/5.conf;\n    include nginx-ui/access/office.conf;\n    include blocklists/7.conf;\n}\n"
	updated, changed, err := ApplyToContent(inPlace, 5, true)
	require.NoError(t, err)
	assert.False(t, changed)
	assert.Equal(t, inPlace, updated, "other sources are not moved")
}

func TestApplyToContentNextToMultiLineDirective(t *testing.T) {
	cases := map[string]string{
		"quoted value":         "server {\n    server_name a.test; add_header X \"a;\n        b\";\n    server_tokens off;\n}\n",
		"wrapped arguments":    "server {\n    server_name a.test; ssl_protocols TLSv1.2\n        TLSv1.3;\n}\n",
		"location":             "server {\n    listen 80; location / {\n        return 200;\n    }\n}\n",
		"lua block":            "server {\n    listen 80; access_by_lua_block {\n        local s = \"}\"\n    }\n}\n",
		"closes with the line": "server {\n    listen 80; location / {\n        return 200;\n    } }\n",
		"no anchor":            "server { add_header X \"a;\n    b\";\n}\n",
		"no space":             "server {listen 80;}",
	}
	for name, lf := range cases {
		for ending, src := range map[string]string{"lf": lf, "crlf": strings.ReplaceAll(lf, "\n", "\r\n")} {
			t.Run(name+" "+ending, func(t *testing.T) {
				out, changed, err := ApplyToContent(src, 4, true)
				require.NoError(t, err)
				require.True(t, changed)
				roots, err := textedit.Parse(out)
				require.NoError(t, err, "broken config:\n%s", out)
				require.Len(t, roots, 1)
				assert.True(t, hasDirectBlocklistInclude(roots[0].Children, 4), out)

				again, changed, err := ApplyToContent(out, 4, true)
				require.NoError(t, err)
				assert.False(t, changed)
				assert.Equal(t, out, again)

				back, changed, err := ApplyToContent(out, 4, false)
				require.NoError(t, err)
				require.True(t, changed)
				assert.Equal(t, src, back)
			})
		}
	}
}
