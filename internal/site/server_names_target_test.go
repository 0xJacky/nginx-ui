//go:build !windows

package site

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// serverNamesTargetBase is where the target of these tests keeps its files.
// It stands for a path on an SFTP host and must not exist on this machine.
const serverNamesTargetBase = "/nginx-ui-server-names-target"

// serverNamesTarget is an SFTP-like target whose file system operations are
// recorded, and can be held, by path.
type serverNamesTarget struct {
	root    string
	confDir string
	outside string

	mu  sync.Mutex
	ops []string
}

// useServerNamesTarget makes the nginx target a tree below a temporary
// directory, with the configuration directory in it and a directory next to
// it, outside. Every operation on a path outside waits until the test ends,
// as one on a stuck mount or an SFTP server that stopped answering would.
func useServerNamesTarget(t *testing.T) *serverNamesTarget {
	t.Helper()
	if _, err := os.Lstat(serverNamesTargetBase); err == nil {
		t.Skip("the local disk holds the target test path")
	}
	target := &serverNamesTarget{
		root:    t.TempDir(),
		confDir: serverNamesTargetBase + "/etc/nginx",
		outside: serverNamesTargetBase + "/srv",
	}
	previous := *settings.NginxSettings
	settings.NginxSettings.ConfigDir = target.confDir
	settings.NginxSettings.ConfigPath = target.confDir + "/nginx.conf"
	t.Cleanup(func() { *settings.NginxSettings = previous })
	t.Cleanup(nginx.UseRootedTargetFilesystemForTesting(target.root))

	stuck := make(chan struct{})
	t.Cleanup(nginx.FailTargetFilesystemForTesting(func(op, path string) error {
		target.mu.Lock()
		target.ops = append(target.ops, op+" "+path)
		target.mu.Unlock()
		if op != "EvalSymlinks" && op != "Lstat" && op != "Readlink" && target.isOutside(path) {
			<-stuck
		}
		return nil
	}))
	// Registered last, so it runs first and frees what is held before the
	// target is put back.
	t.Cleanup(func() { close(stuck) })
	return target
}

func (target *serverNamesTarget) isOutside(path string) bool {
	return strings.HasPrefix(filepath.Clean(path), target.outside)
}

func (target *serverNamesTarget) write(t *testing.T, path, content string) {
	t.Helper()
	writeServerNamesFile(t, filepath.Join(target.root, path), content)
}

// symlink makes a relative link at path to dest, both target paths, so it
// is followed within the target tree.
func (target *serverNamesTarget) symlink(t *testing.T, dest, path string) {
	t.Helper()
	relative, err := filepath.Rel(filepath.Dir(path), dest)
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Join(target.root, filepath.Dir(path)), 0o755))
	require.NoError(t, os.Symlink(relative, filepath.Join(target.root, path)))
}

// recorded returns the operations made so far, as "op path".
func (target *serverNamesTarget) recorded() []string {
	target.mu.Lock()
	defer target.mu.Unlock()
	return append([]string(nil), target.ops...)
}

// within runs f and fails the test when it does not return in a few seconds.
func within[T any](t *testing.T, f func() T) T {
	t.Helper()
	done := make(chan T, 1)
	go func() { done <- f() }()
	select {
	case result := <-done:
		return result
	case <-time.After(5 * time.Second):
		t.Fatal("reading the server names waited on a path outside the configuration directory")
		var zero T
		return zero
	}
}

// TestServerNamesNeverListOutsideTheConfDir asserts that a glob in an
// include never lists a directory outside the configuration directory, so a
// directory there that does not answer cannot hold up the listing.
func TestServerNamesNeverListOutsideTheConfDir(t *testing.T) {
	target := useServerNamesTarget(t)
	target.write(t, target.outside+"/names/x.conf", "server_name outside.test;\n")
	target.write(t, target.outside+"/x.conf", "server_name outside.test;\n")
	target.write(t, target.confDir+"/names/x.conf", "server_name inside.test;\n")
	target.symlink(t, target.outside, target.confDir+"/linked")
	site := target.confDir + "/sites-available/example"
	content := `server {
    include ` + target.outside + `/*/x.conf;
    include ` + target.outside + `/*.conf;
    include ../../srv/*/x.conf;
    include linked/*/x.conf;
    include names/*.conf;
    server_name example.test;
}
`
	target.write(t, site, content)

	names := within(t, func() []string { return ServerNames(site, []byte(content)) })
	assert.Equal(t, []string{"inside.test", "example.test"}, names)
	for _, op := range target.recorded() {
		if name, path, _ := strings.Cut(op, " "); name == "ReadDir" || name == "ReadRegularFile" {
			assert.False(t, target.isOutside(path), "%s outside the configuration directory", op)
		}
	}
}

// TestReadServerNamesChecksBeforeReading asserts that a site file, and every
// file it includes, is checked to lie inside the configuration directory
// before it is read, and read by the path that was checked: a file outside
// is never opened, and a link inside is read by the file it leads to.
func TestReadServerNamesChecksBeforeReading(t *testing.T) {
	target := useServerNamesTarget(t)
	target.write(t, target.outside+"/example", "server {\n    server_name outside.test;\n}\n")
	target.write(t, target.confDir+"/snippets/real.conf", "server_name included.test;\n")
	target.symlink(t, target.confDir+"/snippets/real.conf", target.confDir+"/snippets/alias.conf")
	target.write(t, target.confDir+"/sites-available/inside", "server {\n    include snippets/alias.conf;\n    server_name inside.test;\n}\n")
	target.symlink(t, target.outside+"/example", target.confDir+"/sites-available/outside")

	outside := within(t, func() []string { return ReadServerNames(target.confDir+"/sites-available/outside", 1<<20) })
	assert.Empty(t, outside)
	inside := within(t, func() []string { return ReadServerNames(target.confDir+"/sites-available/inside", 1<<20) })
	assert.Equal(t, []string{"included.test", "inside.test"}, inside)

	var reads []string
	for _, op := range target.recorded() {
		if path, ok := strings.CutPrefix(op, "ReadRegularFile "); ok {
			reads = append(reads, path)
		}
	}
	assert.Equal(t, []string{target.confDir + "/sites-available/inside", target.confDir + "/snippets/real.conf"}, reads)
}
