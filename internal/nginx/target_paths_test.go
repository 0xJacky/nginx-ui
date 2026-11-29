package nginx

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

func targetPathsTestBase(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the target report runs on a POSIX shell")
	}
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return base
}

// The report resolves the longest existing ancestor on the target and keeps
// the rest as written, so a merged-/usr alias such as /lib -> usr/lib names
// the real modules directory.
func TestResolveTargetPathsFollowsAliases(t *testing.T) {
	base := targetPathsTestBase(t)
	modules := filepath.Join(base, "usr", "lib", "nginx", "modules")
	if err := os.MkdirAll(modules, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("usr/lib", filepath.Join(base, "lib")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(modules, "a.so"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	want := map[string]string{
		filepath.Join(base, "lib", "nginx", "modules"):            modules,
		filepath.Join(base, "lib", "nginx", "modules", "a.so"):    filepath.Join(modules, "a.so"),
		filepath.Join(base, "lib", "nginx", "modules", "zz.so"):   filepath.Join(modules, "zz.so"),
		filepath.Join(base, "lib", "nginx", "modules", "$host"):   filepath.Join(modules, "$host"),
		filepath.Join(base, "lib", "missing", "deeper", "x.conf"): filepath.Join(base, "usr", "lib", "missing", "deeper", "x.conf"),
		"/": "/",
	}
	paths := make([]string, 0, len(want))
	for path := range want {
		paths = append(paths, path)
	}
	resolved, err := ResolveTargetPathsVia(localScript, paths)
	if err != nil {
		t.Fatal(err)
	}
	for path, real := range want {
		got, ok := resolved[path]
		if !ok || got.Path != real || got.LeafHidden {
			t.Errorf("%s resolves to %+v (present %v), want %s", path, got, ok, real)
		}
	}
}

// A dangling symlink is followed where the target's readlink can, since
// creating a file through it creates its target. It never resolves to the
// symlink's own path.
func TestResolveTargetPathsNeverStopsAtADanglingSymlink(t *testing.T) {
	base := targetPathsTestBase(t)
	target := filepath.Join(base, "real")
	if err := os.Mkdir(target, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "dangling")
	if err := os.Symlink(filepath.Join(target, "new.log"), link); err != nil {
		t.Fatal(err)
	}

	resolved, err := ResolveTargetPathsVia(localScript, []string{link})
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := resolved[link]; ok && got.Path != filepath.Join(target, "new.log") {
		t.Fatalf("dangling symlink resolves to %q", got.Path)
	}
}

// Paths reach the target as arguments, never as script text, so shell
// syntax in them is just bytes of a file name.
func TestResolveTargetPathsTreatsShellSyntaxAsData(t *testing.T) {
	base := targetPathsTestBase(t)
	// The report runs in the test's working directory, where a command
	// smuggled into a path would leave the marker.
	const marker = "pwned-by-target-path"
	t.Cleanup(func() { _ = os.Remove(marker) })
	names := []string{
		`a'b"c`,
		"$(touch " + marker + ")",
		"`touch " + marker + "`",
		"x;touch " + marker + ";y",
		"x|touch " + marker,
		`x\ny`,
		"sp ace\tand tab",
		"-n",
		`back\slash*?[`,
	}
	var paths []string
	for _, name := range names {
		dir := filepath.Join(base, name)
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, dir, filepath.Join(dir, "missing.log"))
	}

	resolved, err := ResolveTargetPathsVia(localScript, paths)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(marker); err == nil {
		t.Fatal("a path was run as a command")
	}
	for _, path := range paths {
		got, ok := resolved[path]
		// A tab cannot be told apart from the report's field separator,
		// so such a path stays unresolved rather than misread.
		if strings.Contains(path, "\t") {
			if ok {
				t.Errorf("%q resolved despite its tab", path)
			}
			continue
		}
		if !ok || got.Path != path {
			t.Errorf("%q resolves to %+v (present %v)", path, got, ok)
		}
	}
}

// A path that could be misread on either side is never sent.
func TestResolveTargetPathsRefusesAmbiguousPaths(t *testing.T) {
	var sent [][]string
	run := func(_ context.Context, script string) (string, error) {
		sent = append(sent, targetScriptArguments(t, script))
		return "", nil
	}
	refused := []string{
		"relative/path",
		"",
		"/etc/nginx/../nginx",
		"/etc/nginx/./x",
		"/etc/nginx/",
		"/etc//nginx",
		"/etc/nginx/x\n.conf",
		"/etc/nginx/x\r.conf",
		"/etc/nginx/x\x00.conf",
	}
	resolved, err := ResolveTargetPathsVia(run, refused)
	if err != nil {
		t.Fatal(err)
	}
	if len(resolved) != 0 {
		t.Fatalf("refused paths resolved: %v", resolved)
	}
	for _, args := range sent {
		if len(args) != 0 {
			t.Fatalf("refused paths sent to the target: %q", args)
		}
	}
}

// Below a directory the report cannot search, a missing last component may
// exist after all: it is kept as written and flagged. Anything deeper is
// not resolved.
func TestResolveTargetPathsFlagsHiddenLeaves(t *testing.T) {
	base := targetPathsTestBase(t)
	if os.Getuid() == 0 {
		t.Skip("root searches every directory")
	}
	locked := filepath.Join(base, "locked")
	if err := os.Mkdir(locked, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(locked, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o700) })

	leaf := filepath.Join(locked, "access.log")
	deep := filepath.Join(locked, "sub", "access.log")
	resolved, err := ResolveTargetPathsVia(localScript, []string{leaf, deep})
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := resolved[leaf]; !ok || got.Path != leaf || !got.LeafHidden {
		t.Fatalf("hidden leaf = %+v (present %v)", got, ok)
	}
	if got, ok := resolved[deep]; ok {
		t.Fatalf("a path below an unsearchable directory resolved to %+v", got)
	}
}

func TestResolveTargetPathsFailsWithTheReport(t *testing.T) {
	failure := errors.New("container is gone")
	run := func(context.Context, string) (string, error) { return "", failure }
	if _, err := ResolveTargetPathsVia(run, []string{"/etc/nginx"}); !errors.Is(err, failure) {
		t.Fatalf("err = %v, want the runner's error", err)
	}
}

// Large batches are split so no report exceeds the argument limit.
func TestResolveTargetPathsSplitsLargeBatches(t *testing.T) {
	runs := 0
	run := func(_ context.Context, script string) (string, error) {
		runs++
		out := ""
		for i, path := range targetScriptArguments(t, script) {
			out += "R\t" + strconv.Itoa(i+1) + "\t0\t" + path + "\t.\n"
		}
		return out, nil
	}
	var paths []string
	for i := range maxTargetPathsPerRun + 10 {
		paths = append(paths, "/var/log/nginx/"+strconv.Itoa(i)+".log")
	}
	resolved, err := ResolveTargetPathsVia(run, paths)
	if err != nil {
		t.Fatal(err)
	}
	if runs != 2 || len(resolved) != len(paths) {
		t.Fatalf("runs = %d, resolved = %d, want 2 and %d", runs, len(resolved), len(paths))
	}
	if resolved[paths[len(paths)-1]].Path != paths[len(paths)-1] {
		t.Fatal("second batch mapped onto the wrong paths")
	}
}

// Stray or forged output only ever makes a path unresolvable.
func TestParseTargetPathsRejectsMalformedLines(t *testing.T) {
	out := "Welcome to the host\n" +
		"R\t1\t0\t/usr/lib/nginx/modules\t.\n" +
		"R\t2\t0\t/usr/lib/nginx/modules\n" +
		"R\t3\t0\trelative\t.\n" +
		"R\t4\t0\t/usr/lib/../etc\t.\n" +
		"R\t5\t2\t/etc/nginx\t.\n" +
		"R\t6\t0\t/var/log/nginx\t.\n" +
		"R\t6\t0\t/etc/nginx\t.\n" +
		"R\t6\t0\t/var/log/nginx\t.\n" +
		"R\t0\t0\t/etc/nginx\t.\n" +
		"R\t99\t0\t/etc/nginx\t.\n" +
		"R\t7\t0\t/a\tb\t.\n" +
		"R\t8\t1\t/var/log/nginx/access.log\t.\r\n"

	got := parseTargetPaths(out, 8)
	want := map[int]ResolvedTargetPath{
		0: {Path: "/usr/lib/nginx/modules"},
		7: {Path: "/var/log/nginx/access.log", LeafHidden: true},
	}
	if len(got) != len(want) {
		t.Fatalf("parsed %v, want %v", got, want)
	}
	for index, result := range want {
		if got[index] != result {
			t.Fatalf("index %d = %+v, want %+v", index, got[index], result)
		}
	}
}

// Long paths are split by size as well, so the script docker exec passes as
// one argument stays below the kernel's limit for a single argument.
func TestResolveTargetPathsSplitsLongPaths(t *testing.T) {
	long := "/" + strings.Repeat("d", 4000)
	var paths []string
	for i := range 40 {
		paths = append(paths, long+"/"+strconv.Itoa(i))
	}
	var scripts []string
	run := func(_ context.Context, script string) (string, error) {
		scripts = append(scripts, script)
		return "", nil
	}
	if _, err := ResolveTargetPathsVia(run, paths); err != nil {
		t.Fatal(err)
	}
	if len(scripts) < 2 {
		t.Fatalf("%d paths of 4 KB went in %d report(s)", len(paths), len(scripts))
	}
	sent := 0
	for _, script := range scripts {
		if len(script) > maxTargetPathBytesPerRun+len(targetPathsScript)+256 {
			t.Fatalf("report of %d bytes", len(script))
		}
		sent += len(targetScriptArguments(t, script))
	}
	if sent != len(paths) {
		t.Fatalf("sent %d paths, want %d", sent, len(paths))
	}
}
