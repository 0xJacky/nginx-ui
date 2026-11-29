package blocklist

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSourceIDFromInclude(t *testing.T) {
	cases := []struct {
		param string
		id    uint64
		ok    bool
	}{
		{"blocklists/1.conf", 1, true},
		{"/etc/nginx/blocklists/42.conf", 42, true},
		{`C:\nginx\conf\blocklists\7.conf`, 7, true},
		{"  blocklists/99.conf  ", 99, true},
		{"blocklists/0.conf", 0, false},
		{"blocklists/abc.conf", 0, false},
		{"snippets/blocklists.conf", 0, false},
		{"blocklists/1.conf.bak", 0, false},
	}

	for _, tc := range cases {
		id, ok := SourceIDFromInclude(tc.param)
		assert.Equal(t, tc.ok, ok, tc.param)
		assert.Equal(t, tc.id, id, tc.param)
	}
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
