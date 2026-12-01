package config

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// settleSearches runs the searches of the test an hour after now, so that
// every file the test has written is old enough for their results to be kept.
// The returned function moves that clock further ahead.
func settleSearches(t testing.TB) (advance func(time.Duration)) {
	t.Helper()
	offset := time.Hour
	secretWalkClock = func() time.Time { return time.Now().Add(offset) }
	t.Cleanup(func() { secretWalkClock = time.Now })
	return func(d time.Duration) { offset += d }
}

// resolvedTempDir returns a temporary directory by the name its symlinks
// resolve to, as Nginx would print it.
func resolvedTempDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	return dir
}

func mkdirAll(t *testing.T, path string) string {
	t.Helper()
	require.NoError(t, os.MkdirAll(path, 0o755))
	return path
}

func writeFile(t *testing.T, path, content string) string {
	t.Helper()
	mkdirAll(t, filepath.Dir(path))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	return path
}

func patternWalkFixture(t *testing.T, value string) (secretPatternWalk, []secretPathPattern, string) {
	t.Helper()
	root := resolvedTempDir(t)
	writeFile(t, filepath.Join(root, "auth", "corp", "users"), "admin:hash")
	writeFile(t, filepath.Join(root, "auth", "corp", "notes.txt"), "public")
	writeFile(t, filepath.Join(root, "auth", "a", "b", "users"), "admin:hash")
	patterns, anchor, ok := secretPathPatterns(root, value)
	require.True(t, ok)
	return secretPatternWalk{root: anchor, matchRoot: anchor}, patterns, root
}

// A search over a tree that has not changed since it was settled is answered
// from the kept result, with the same files.
func TestSecretPatternWalkCacheReusesAnUnchangedSearch(t *testing.T) {
	walk, patterns, root := patternWalkFixture(t, "auth/$realm/users")
	settleSearches(t)

	first, hit := cachedSecretPatternWalk(walk, patterns)
	require.False(t, hit)
	require.ElementsMatch(t, []string{
		filepath.Join(root, "auth", "corp", "users"),
		filepath.Join(root, "auth", "a", "b", "users"),
	}, first.matches)

	second, hit := cachedSecretPatternWalk(walk, patterns)
	require.True(t, hit)
	require.Equal(t, first.matches, second.matches)
	require.Equal(t, first.entries, second.entries)

	// Other patterns over the same directory are another search.
	other, _, ok := secretPathPatterns(root, "auth/$realm/notes.txt")
	require.True(t, ok)
	_, hit = cachedSecretPatternWalk(walk, other)
	require.False(t, hit)
}

// The scan gives the same answers when its searches come from kept results.
func TestSecretFileReferencesAnswerTheSameFromKeptSearches(t *testing.T) {
	root, write := variableSecretFixture(t, "auth_basic_user_file auth/$realm/users;")
	secret := write("auth/corp/users", "admin:hash")
	alias := filepath.Join(root, "html", "users.txt")
	require.NoError(t, os.MkdirAll(filepath.Dir(alias), 0o755))
	require.NoError(t, os.Link(secret, alias))
	public := write("auth/corp/notes.txt", "public")
	settleSearches(t)

	for range 3 {
		references := SecretFileReferences()
		require.True(t, IsSecretFile(secret, nil, references))
		require.True(t, IsSecretFile(alias, nil, references))
		require.False(t, IsSecretFile(public, nil, references))
	}
	patterns, anchor, ok := secretPathPatterns(root, "auth/$realm/users")
	require.True(t, ok)
	_, hit := cachedSecretPatternWalk(secretPatternWalk{root: anchor, matchRoot: anchor}, patterns)
	require.True(t, hit)
}

// A result whose directories changed too recently to tell a later change
// apart by modification time is not kept.
func TestSecretPatternWalkCacheSkipsRecentlyChangedTrees(t *testing.T) {
	walk, patterns, _ := patternWalkFixture(t, "auth/$realm/users")

	_, hit := cachedSecretPatternWalk(walk, patterns)
	require.False(t, hit)
	_, hit = cachedSecretPatternWalk(walk, patterns)
	require.False(t, hit)
}

// A file that a variable path newly names is a secret as soon as it exists,
// however the search reaches it: in a directory the search read before, in a
// new directory, or behind a symlink that pointed nowhere before.
func TestSecretFileReferencesSeeFilesAddedAfterAKeptSearch(t *testing.T) {
	for _, tt := range []struct {
		name string
		add  func(t *testing.T, sites, outside, target string)
	}{
		{
			name: "hard link in a directory searched before",
			add: func(t *testing.T, sites, _, target string) {
				require.NoError(t, os.Link(target, filepath.Join(sites, "a.example", "users")))
			},
		},
		{
			name: "hard link in a new directory",
			add: func(t *testing.T, sites, _, target string) {
				require.NoError(t, os.Link(target, filepath.Join(mkdirAll(t, filepath.Join(sites, "new.example")), "users")))
			},
		},
		{
			name: "symlink to the file's directory",
			add: func(t *testing.T, sites, _, target string) {
				require.NoError(t, os.Symlink(filepath.Dir(target), filepath.Join(sites, "linked.example")))
			},
		},
		{
			name: "directory a dangling symlink now points to",
			add: func(t *testing.T, _, outside, target string) {
				require.NoError(t, os.Link(target, filepath.Join(mkdirAll(t, filepath.Join(outside, "later")), "users")))
			},
		},
		{
			name: "file in a deeper directory searched before",
			add: func(t *testing.T, sites, _, target string) {
				require.NoError(t, os.Link(target, filepath.Join(sites, "a.example", "deep", "users")))
			},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			outside := resolvedTempDir(t)
			sites := mkdirAll(t, filepath.Join(outside, "sites"))
			mkdirAll(t, filepath.Join(sites, "a.example", "deep"))
			require.NoError(t, os.Symlink(filepath.Join(outside, "later"), filepath.Join(sites, "b.example")))

			_, write := variableSecretFixture(t, "auth_basic_user_file "+sites+"/$host/users;")
			target := write("shared/users", "admin:hash")
			public := write("shared/notes.txt", "public")
			settleSearches(t)

			for range 2 {
				references := SecretFileReferences()
				require.False(t, IsSecretFile(target, nil, references), "nothing names the file yet")
			}

			tt.add(t, sites, outside, target)
			references := SecretFileReferences()
			require.True(t, IsSecretFile(target, nil, references), "the variable path now opens the file")
			require.False(t, IsSecretFile(public, nil, references))
		})
	}
}

// A change that leaves a directory's modification time as it was, because
// the time was set back or only the permissions changed, still makes the
// kept result unusable: the status change time moves.
func TestSecretFileReferencesSeeChangesThatKeepTheModificationTime(t *testing.T) {
	info, err := os.Stat(t.TempDir())
	require.NoError(t, err)
	if _, _, _, ok := fileIdentity(info); !ok {
		t.Skip("the platform reports no status change time")
	}

	for _, tt := range []struct {
		name    string
		prepare func(t *testing.T, dir string)
		add     func(t *testing.T, dir, target string)
	}{
		{
			name: "modification time set back",
			add: func(t *testing.T, dir, target string) {
				before, err := os.Stat(dir)
				require.NoError(t, err)
				require.NoError(t, os.Link(target, filepath.Join(dir, "users")))
				require.NoError(t, os.Chtimes(dir, before.ModTime(), before.ModTime()))
			},
		},
		{
			name: "directory that becomes readable",
			prepare: func(t *testing.T, dir string) {
				require.NoError(t, os.Chmod(dir, 0))
				t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
				if _, err := os.ReadDir(dir); err == nil {
					t.Skip("the test runs with permission to read any directory")
				}
			},
			add: func(t *testing.T, dir, _ string) {
				require.NoError(t, os.Chmod(dir, 0o755))
			},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			outside := resolvedTempDir(t)
			sites := mkdirAll(t, filepath.Join(outside, "sites"))
			dir := mkdirAll(t, filepath.Join(sites, "a.example"))
			_, write := variableSecretFixture(t, "auth_basic_user_file "+sites+"/$host/users;")
			target := write("shared/users", "admin:hash")
			if tt.name == "directory that becomes readable" {
				require.NoError(t, os.Link(target, filepath.Join(dir, "users")))
			}
			if tt.prepare != nil {
				tt.prepare(t, dir)
			}
			settleSearches(t)

			for range 2 {
				require.False(t, IsSecretFile(target, nil, SecretFileReferences()), "nothing names the file yet")
			}
			tt.add(t, dir, target)
			require.True(t, IsSecretFile(target, nil, SecretFileReferences()), "the variable path now opens the file")
		})
	}
}

// A kept result is used for secretWalkMaxAge at most, which bounds how long
// a file system that does not keep directory times current can go unnoticed.
func TestSecretPatternWalkCacheExpires(t *testing.T) {
	walk, patterns, _ := patternWalkFixture(t, "auth/$realm/users")
	advance := settleSearches(t)

	_, hit := cachedSecretPatternWalk(walk, patterns)
	require.False(t, hit)
	_, hit = cachedSecretPatternWalk(walk, patterns)
	require.True(t, hit)

	advance(secretWalkMaxAge)
	_, hit = cachedSecretPatternWalk(walk, patterns)
	require.False(t, hit)
}

// A kept result that stopped at its bound still fails closed, and so does a
// set of kept results that together exceed the scan's bound.
func TestSecretFileReferencesKeptSearchesStillFailClosed(t *testing.T) {
	newScan := func(root string, walkBudget int) *secretReferenceScan {
		return &secretReferenceScan{
			confRoot:   root,
			bases:      []string{root},
			references: &SecretReferences{files: map[string]os.FileInfo{}, patternFiles: map[string]os.FileInfo{}, loaded: map[string]os.FileInfo{}},
			resolved:   map[string]string{},
			patterns:   map[string]struct{}{},
			walks:      map[secretPatternWalk][]secretPathPattern{},
			walkBudget: walkBudget,
		}
	}

	t.Run("search past its bound", func(t *testing.T) {
		walk, patterns, root := patternWalkFixture(t, "auth/$realm/users")
		settleSearches(t)
		info, err := os.Stat(walk.root)
		require.NoError(t, err)
		exhausted := &secretPatternWalkResult{
			entries:      maxSecretPatternWalkEntries,
			exhausted:    true,
			dependencies: []secretWalkDependency{{path: walk.root, state: secretWalkFileStateOf(info)}},
			searched:     secretWalkClock(),
		}
		key := secretPatternWalkKey(walk, patterns)
		secretPatternWalkCache.Lock()
		forgetSecretPatternWalk(key)
		secretPatternWalkCache.results[key] = exhausted
		secretPatternWalkCache.sizes[key] = exhausted.size()
		secretPatternWalkCache.size += exhausted.size()
		secretPatternWalkCache.Unlock()
		t.Cleanup(func() {
			secretPatternWalkCache.Lock()
			if secretPatternWalkCache.results[key] == exhausted {
				forgetSecretPatternWalk(key)
			}
			secretPatternWalkCache.Unlock()
		})

		for range 2 {
			scan := newScan(root, maxSecretPatternWalkEntries)
			scan.variableReference(root, "auth/$realm/users")
			scan.matchVariableReferences()
			require.True(t, scan.references.anyFile)
		}
	})

	t.Run("searches past the scan's bound together", func(t *testing.T) {
		walk, patterns, root := patternWalkFixture(t, "auth/$realm/users")
		settleSearches(t)
		for range 2 {
			scan := newScan(root, 2)
			scan.variableReference(root, "auth/$realm/users")
			scan.matchVariableReferences()
			require.True(t, scan.references.anyFile)
		}
		_, hit := cachedSecretPatternWalk(walk, patterns)
		require.True(t, hit)
	})
}

// The kept results are bounded in number and in what they hold together.
func TestSecretPatternWalkCacheIsBounded(t *testing.T) {
	walk, patterns, root := patternWalkFixture(t, "auth/$realm/users")
	settleSearches(t)
	for i := range maxCachedSecretPatternWalks + 8 {
		other := append(slices.Clone(patterns), secretPathPattern{filepath.Join(root, "x", string(rune('a'+i%26))+string(rune('a'+i/26)))})
		cachedSecretPatternWalk(walk, other)

		secretPatternWalkCache.Lock()
		require.LessOrEqual(t, len(secretPatternWalkCache.results), maxCachedSecretPatternWalks)
		require.LessOrEqual(t, secretPatternWalkCache.size, maxCachedSecretPatternWalkBytes)
		secretPatternWalkCache.Unlock()
	}
}

// BenchmarkSecretPatternWalkCache compares a search over a settled tree with
// the same search answered from its kept result.
func BenchmarkSecretPatternWalkCache(b *testing.B) {
	root, err := filepath.EvalSymlinks(b.TempDir())
	require.NoError(b, err)
	for i := range 200 {
		dir := filepath.Join(root, "sites", "site"+string(rune('a'+i%26))+string(rune('a'+i/26)))
		require.NoError(b, os.MkdirAll(dir, 0o755))
		for j := range 20 {
			require.NoError(b, os.WriteFile(filepath.Join(dir, "page"+string(rune('a'+j))+".html"), nil, 0o600))
		}
	}
	settleSearches(b)
	patterns, anchor, ok := secretPathPatterns(root, "sites/$host/users")
	require.True(b, ok)
	walk := secretPatternWalk{root: anchor, matchRoot: anchor}

	b.Run("search", func(b *testing.B) {
		for b.Loop() {
			walkSecretPatternFiles(walk.root, walk.matchRoot, patterns)
		}
	})
	b.Run("kept", func(b *testing.B) {
		cachedSecretPatternWalk(walk, patterns)
		for b.Loop() {
			if _, hit := cachedSecretPatternWalk(walk, patterns); !hit {
				b.Fatal("the search was not kept")
			}
		}
	})
}

// A lookup that failed for a reason that may pass on its own keeps the result
// from being kept; one that lasts until a directory changes does not.
func TestSecretPatternWalkResultKeepsOnlyLastingErrors(t *testing.T) {
	for _, err := range []error{fs.ErrNotExist, fs.ErrPermission, syscall.ELOOP, syscall.ENOTDIR} {
		result := &secretPatternWalkResult{}
		result.noteError(&fs.PathError{Op: "open", Path: "/x", Err: err})
		require.False(t, result.transient, err)
	}
	for _, err := range []error{syscall.EMFILE, syscall.EIO, syscall.EINTR} {
		result := &secretPatternWalkResult{}
		result.noteError(&fs.PathError{Op: "open", Path: "/x", Err: err})
		require.True(t, result.transient, err)
	}
}
