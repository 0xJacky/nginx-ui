package site

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// useServerNamesConfDir points nginx at an empty configuration directory for
// one test and returns it.
func useServerNamesConfDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	previous := *settings.NginxSettings
	settings.NginxSettings.ConfigDir = dir
	settings.NginxSettings.ConfigPath = filepath.Join(dir, "nginx.conf")
	t.Cleanup(func() { *settings.NginxSettings = previous })
	return dir
}

func writeServerNamesFile(t *testing.T, path, content string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
}

// siteServerNames writes content as the site "example" and returns its names.
func siteServerNames(t *testing.T, dir, content string) []string {
	t.Helper()
	path := filepath.Join(dir, "sites-available", "example")
	writeServerNamesFile(t, path, content)
	return ServerNames(path, []byte(content))
}

func TestServerNamesOfEveryServerBlock(t *testing.T) {
	dir := useServerNamesConfDir(t)

	names := siteServerNames(t, dir, `
# server_name commented.test;
server {
    listen 80;
    server_name example.test www.example.test;
    return 301 https://$host$request_uri;
}
server {
    listen 443 ssl;
    server_name example.test
                api.example.test; # same name as the first block
    server_name second.example.test;
    location / {
        proxy_set_header Host $server_name;
    }
}
`)
	assert.Equal(t, []string{"example.test", "www.example.test", "api.example.test", "second.example.test"}, names)
}

func TestServerNamesAreKeptAsWritten(t *testing.T) {
	dir := useServerNamesConfDir(t)

	names := siteServerNames(t, dir, `
server {
    server_name *.example.test .example.org www.example.* _ "" Example.TEST;
    server_name ~^(?<sub>.+)\.example\.net$ "~^www\d{1,3}\.example\.com$";
}
`)
	assert.Equal(t, []string{
		"*.example.test", ".example.org", "www.example.*", "_", "", "Example.TEST",
		`~^(?<sub>.+)\.example\.net$`, `~^www\d{1,3}\.example\.com$`,
	}, names)
}

func TestServerNamesOnlyCountTheDirectiveOfAServerBlock(t *testing.T) {
	dir := useServerNamesConfDir(t)

	names := siteServerNames(t, dir, `
map $host $name {
    server_name mapped.test;
}
upstream backend {
    server backend.test:8080;
}
server_name outside.test;
server {
    content_by_lua_block {
        ngx.say("server { server_name lua.test; }")
    }
    location / {
        set $server_name_copy location.test;
    }
    server_name example.test;
}
`)
	assert.Equal(t, []string{"example.test"}, names)
}

func TestServerNamesFollowIncludes(t *testing.T) {
	dir := useServerNamesConfDir(t)
	writeServerNamesFile(t, filepath.Join(dir, "snippets", "names.conf"), "server_name included.test;\ninclude snippets/more/*.conf;\n")
	writeServerNamesFile(t, filepath.Join(dir, "snippets", "more", "b.conf"), "server_name b.test;\n")
	writeServerNamesFile(t, filepath.Join(dir, "snippets", "more", "a.conf"), "server_name a.test included.test;\n")
	writeServerNamesFile(t, filepath.Join(dir, "snippets", "more", "ignored.txt"), "server_name ignored.test;\n")
	writeServerNamesFile(t, filepath.Join(dir, "servers", "extra.conf"), "server {\n    server_name extra.test;\n}\n")
	absolute := filepath.Join(dir, "snippets", "absolute.conf")
	writeServerNamesFile(t, absolute, "server_name absolute.test;\n")

	names := siteServerNames(t, dir, fmt.Sprintf(`
server {
    server_name first.test;
    include snippets/names.conf;
    include %s;
    server_name last.test;
}
include servers/*.conf;
`, absolute))
	assert.Equal(t, []string{"first.test", "included.test", "a.test", "b.test", "absolute.test", "last.test", "extra.test"}, names)
}

func TestServerNamesSkipIncludesThatCannotBeFollowed(t *testing.T) {
	dir := useServerNamesConfDir(t)
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "snippets", "directory.conf"), 0o755))

	names := siteServerNames(t, dir, `
server {
    include snippets/missing.conf;
    include missing.d/*.conf;
    include snippets/directory.conf;
    include snippets/$host.conf;
    server_name example.test;
}
`)
	assert.Equal(t, []string{"example.test"}, names)
}

func TestServerNamesStopAtIncludeLoops(t *testing.T) {
	dir := useServerNamesConfDir(t)
	writeServerNamesFile(t, filepath.Join(dir, "snippets", "a.conf"), "server_name a.test;\ninclude snippets/b.conf;\n")
	writeServerNamesFile(t, filepath.Join(dir, "snippets", "b.conf"), "server_name b.test;\ninclude snippets/a.conf;\ninclude sites-available/example;\n")
	writeServerNamesFile(t, filepath.Join(dir, "snippets", "self.conf"), "include snippets/self.conf;\nserver_name self.test;\n")

	names := siteServerNames(t, dir, `
server {
    include snippets/a.conf;
    include snippets/self.conf;
    server_name example.test;
}
`)
	assert.Equal(t, []string{"a.test", "b.test", "self.test", "example.test"}, names)
}

func TestServerNamesStopAtTheIncludeDepthLimit(t *testing.T) {
	dir := useServerNamesConfDir(t)
	// A chain far deeper than any include limit, one name per level.
	const levels = 64
	for i := range levels {
		writeServerNamesFile(t, filepath.Join(dir, "chain", fmt.Sprintf("%d.conf", i)),
			fmt.Sprintf("server_name level%d.test;\ninclude chain/%d.conf;\n", i, i+1))
	}

	names := siteServerNames(t, dir, "server {\n    include chain/0.conf;\n    server_name example.test;\n}\n")
	require.NotEmpty(t, names)
	assert.Equal(t, "level0.test", names[0])
	assert.Equal(t, "example.test", names[len(names)-1])
	assert.Less(t, len(names), levels, "the chain must not be followed to its end")
}

func TestServerNamesNeverReadOutsideTheConfDir(t *testing.T) {
	dir := useServerNamesConfDir(t)
	outside := t.TempDir()
	writeServerNamesFile(t, filepath.Join(outside, "outside.conf"), "server_name outside.test;\n")
	writeServerNamesFile(t, filepath.Join(outside, "dir", "linked.conf"), "server_name linked-dir.test;\n")
	writeServerNamesFile(t, filepath.Join(dir, "snippets", "inside.conf"), "server_name inside.test;\n")

	includes := []string{
		filepath.Join(outside, "outside.conf"),
		filepath.Join(outside, "*.conf"),
		"../" + filepath.Base(outside) + "/outside.conf",
		"snippets/inside.conf",
	}
	if runtime.GOOS != "windows" {
		// Links inside the directory that lead out of it.
		require.NoError(t, os.Symlink(filepath.Join(outside, "outside.conf"), filepath.Join(dir, "snippets", "link.conf")))
		require.NoError(t, os.Symlink(filepath.Join(outside, "dir"), filepath.Join(dir, "linked")))
		includes = append(includes,
			"snippets/link.conf",
			"linked/linked.conf",
			"linked/*.conf",
			// ".." after a linked directory is followed from where the link
			// points, which is outside.
			"linked/../outside.conf",
		)
	}

	var content strings.Builder
	content.WriteString("server {\n")
	for _, include := range includes {
		fmt.Fprintf(&content, "    include %s;\n", include)
	}
	content.WriteString("}\n")

	assert.Equal(t, []string{"inside.test"}, siteServerNames(t, dir, content.String()))
}

func TestServerNamesAreBounded(t *testing.T) {
	dir := useServerNamesConfDir(t)

	var content strings.Builder
	content.WriteString("server {\n")
	for i := range MaxServerNames + 10 {
		fmt.Fprintf(&content, "    server_name n%d.test n%d.test;\n", i, i)
	}
	content.WriteString("}\n")

	names := siteServerNames(t, dir, content.String())
	require.Len(t, names, MaxServerNames)
	assert.Equal(t, "n0.test", names[0])
	assert.Equal(t, fmt.Sprintf("n%d.test", MaxServerNames-1), names[MaxServerNames-1])
}

func TestServerNamesOfAConfigurationWithoutNames(t *testing.T) {
	dir := useServerNamesConfDir(t)

	for _, content := range []string{"", "server {}", "server { listen 80; ", "}}} server_name", "\x00\xff{{{"} {
		names := siteServerNames(t, dir, content)
		assert.NotNil(t, names, "%q", content)
		assert.Empty(t, names, "%q", content)
	}
}

func TestServerNamesOfASiteFileOutsideTheConfDir(t *testing.T) {
	dir := useServerNamesConfDir(t)
	content := "server {\n    server_name example.test;\n}\n"

	outside := filepath.Join(t.TempDir(), "example")
	writeServerNamesFile(t, outside, content)
	assert.Empty(t, ServerNames(outside, []byte(content)))

	if runtime.GOOS != "windows" {
		// A sites-available that links out of the directory.
		require.NoError(t, os.Symlink(filepath.Dir(outside), filepath.Join(dir, "sites-available")))
		linked := filepath.Join(dir, "sites-available", "example")
		assert.Empty(t, ServerNames(linked, []byte(content)))
	}
}

func TestServerNamesWhenTheConfDirIsTheRoot(t *testing.T) {
	useServerNamesConfDir(t)
	settings.NginxSettings.ConfigDir = string(filepath.Separator)
	if runtime.GOOS == "windows" {
		t.Skip("the root of a drive is not a configuration directory on Windows")
	}

	// A directory that resolves to the root holds no file, as in
	// host.nginx.config.get, so nothing anywhere is read.
	path := filepath.Join(t.TempDir(), "example")
	content := "server {\n    server_name example.test;\n}\n"
	writeServerNamesFile(t, path, content)
	assert.Empty(t, ServerNames(path, []byte(content)))
}

// TestServerNamesFollowOnlyIncludesThatCanHoldServerNames asserts that the
// includes of a location, or of any other block that cannot hold a server
// block or the server_name of one, are not read.
func TestServerNamesFollowOnlyIncludesThatCanHoldServerNames(t *testing.T) {
	dir := useServerNamesConfDir(t)
	writeServerNamesFile(t, filepath.Join(dir, "snippets", "server.conf"), "server {\n    server_name nested.test;\n}\n")
	writeServerNamesFile(t, filepath.Join(dir, "snippets", "names.conf"), "server_name included.test;\n")
	// Read, this snippet would add a name no other file has.
	writeServerNamesFile(t, filepath.Join(dir, "snippets", "unread.conf"), "server {\n    server_name unread.test;\n}\n")

	names := siteServerNames(t, dir, `
include snippets/server.conf;
http {
    include snippets/server.conf;
}
server {
    include snippets/names.conf;
    location / {
        include snippets/unread.conf;
    }
    if ($host) {
        include snippets/unread.conf;
    }
    server_name example.test;
}
map $host $name {
    include snippets/unread.conf;
}
`)
	assert.Equal(t, []string{"nested.test", "included.test", "example.test"}, names)
}

func TestReadServerNames(t *testing.T) {
	dir := useServerNamesConfDir(t)
	content := "server {\n    server_name example.test;\n}\n"
	path := filepath.Join(dir, "sites-available", "example")
	writeServerNamesFile(t, path, content)

	assert.Equal(t, []string{"example.test"}, ReadServerNames(path, 1<<20))
	// Larger than the limit, missing, or a directory: no names.
	assert.Empty(t, ReadServerNames(path, int64(len(content)-1)))
	assert.NotNil(t, ReadServerNames(filepath.Join(dir, "sites-available", "missing"), 1<<20))
	assert.Empty(t, ReadServerNames(filepath.Join(dir, "sites-available", "missing"), 1<<20))
	assert.Empty(t, ReadServerNames(filepath.Join(dir, "sites-available"), 1<<20))
}

// TestReadServerNamesChecksTheSiteFileBeforeReadingIt asserts that a site
// file outside the configuration directory is never read: its names are
// not returned even though, read, it would hold some.
func TestReadServerNamesChecksTheSiteFileBeforeReadingIt(t *testing.T) {
	dir := useServerNamesConfDir(t)
	content := "server {\n    server_name example.test;\n}\n"
	outside := filepath.Join(t.TempDir(), "example")
	writeServerNamesFile(t, outside, content)
	assert.Empty(t, ReadServerNames(outside, 1<<20))

	if runtime.GOOS != "windows" {
		require.NoError(t, os.MkdirAll(filepath.Join(dir, "sites-available"), 0o755))
		linked := filepath.Join(dir, "sites-available", "example")
		require.NoError(t, os.Symlink(outside, linked))
		assert.Empty(t, ReadServerNames(linked, 1<<20))

		// A link that stays inside is read by the file it leads to.
		inside := filepath.Join(dir, "sites-available", "inside")
		writeServerNamesFile(t, inside, content)
		require.NoError(t, os.Symlink(inside, filepath.Join(dir, "sites-available", "alias")))
		assert.Equal(t, []string{"example.test"}, ReadServerNames(filepath.Join(dir, "sites-available", "alias"), 1<<20))
	}
}
