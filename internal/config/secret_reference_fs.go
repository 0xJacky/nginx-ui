package config

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/nginx"
)

// secretScanFS is the file system the secret reference scan reads. It is the
// local one when Nginx runs on the file system nginx-ui runs on, including a
// mounted host directory, and the nginx target filesystem when nginx-ui
// reaches the host over SFTP: the files a read returns come from there, so the
// directives that make them secret are read there too.
type secretScanFS struct {
	// target is set when the scan reads the nginx target filesystem.
	target bool
	// generation is nginx.TargetGeneration when a target scan began.
	generation uint64
}

func (fsys secretScanFS) stat(path string) (os.FileInfo, error) {
	if fsys.target {
		return nginx.Stat(path)
	}
	return os.Stat(path)
}

func (fsys secretScanFS) lstat(path string) (os.FileInfo, error) {
	if fsys.target {
		return nginx.Lstat(path)
	}
	return os.Lstat(path)
}

func (fsys secretScanFS) readFile(path string) ([]byte, error) {
	if fsys.target {
		return nginx.ReadFile(path)
	}
	return os.ReadFile(path)
}

func (fsys secretScanFS) readDir(path string) ([]os.DirEntry, error) {
	if fsys.target {
		return nginx.ReadDir(path)
	}
	return os.ReadDir(path)
}

func (fsys secretScanFS) evalSymlinks(path string) (string, error) {
	if fsys.target {
		return nginx.EvalSymlinks(path)
	}
	return filepath.EvalSymlinks(path)
}

// walkFiles calls visit for every file below root, in lexical order and
// without following directory symlinks, as filepath.WalkDir does. It stops
// when visit returns false.
func (fsys secretScanFS) walkFiles(root string, visit func(path string) bool) {
	if !fsys.target {
		_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() {
				return nil
			}
			if !visit(path) {
				return filepath.SkipAll
			}
			return nil
		})
		return
	}

	var walk func(dir string) bool
	walk = func(dir string) bool {
		entries, err := fsys.readDir(dir)
		if err != nil {
			return true
		}
		slices.SortFunc(entries, func(a, b os.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
		for _, entry := range entries {
			path := filepath.Join(dir, entry.Name())
			if entry.IsDir() {
				if !walk(path) {
					return false
				}
				continue
			}
			if !visit(path) {
				return false
			}
		}
		return true
	}
	walk(root)
}

// failures returns the count failedSince compares against.
func (fsys secretScanFS) failures() uint64 {
	if !fsys.target {
		return 0
	}
	return nginx.TargetFailures()
}

// failedSince reports whether an operation on the target failed to reach it
// after failures returned count.
func (fsys secretScanFS) failedSince(count uint64) bool {
	return fsys.target && nginx.TargetFailures() != count
}

// cacheKey tells the results of one file system from those of another.
func (fsys secretScanFS) cacheKey() string {
	if !fsys.target {
		return ""
	}
	return "target:" + strconv.FormatUint(fsys.generation, 10)
}

const (
	// targetSecretReferencesMaxAge is how long the references found on a
	// remote target are used before it is scanned again. A change nginx-ui
	// makes on the target ends their use at once; this bounds how long a
	// change made on the host by other means goes unnoticed.
	targetSecretReferencesMaxAge = 15 * time.Second

	// maxCachedTargetConfigSummaries bounds the file summaries kept for a
	// remote target.
	maxCachedTargetConfigSummaries = 4096
)

// targetSecretReferences keeps the references last found on a remote target,
// so that a read does not scan the target over SFTP every time.
var targetSecretReferences struct {
	sync.Mutex
	references *SecretReferences
	key        string
	generation uint64
	scanned    time.Time
}

// targetConfigSummaries keeps the summary of every file read from a remote
// target until its size or modification time changes or nginx-ui changes the
// target, so a scan reads only the files that changed.
var targetConfigSummaries = struct {
	sync.Mutex
	generation uint64
	entries    map[string]cachedConfigSummary
}{entries: map[string]cachedConfigSummary{}}

// targetSecretFileReferences returns the references on the remote target,
// scanning it again when the kept ones are too old, when nginx-ui changed the
// target since, or when the configuration paths changed. A scan that could not
// read everything it needed is never kept.
func targetSecretFileReferences() *SecretReferences {
	confRoot := nginx.GetConfPath()
	key := confRoot + "\x00" + mainConfigPath(confRoot) + "\x00" + includeBasePath()

	targetSecretReferences.Lock()
	defer targetSecretReferences.Unlock()

	now := secretWalkClock()
	generation := nginx.TargetGeneration()
	if kept := targetSecretReferences.references; kept != nil &&
		targetSecretReferences.key == key && targetSecretReferences.generation == generation {
		if age := now.Sub(targetSecretReferences.scanned); age >= 0 && age < targetSecretReferencesMaxAge {
			return kept
		}
	}

	references := scanSecretFileReferences(secretScanFS{target: true, generation: generation})
	targetSecretReferences.references = nil
	if !references.incomplete && nginx.TargetGeneration() == generation {
		targetSecretReferences.references = references
		targetSecretReferences.key = key
		targetSecretReferences.generation = generation
		targetSecretReferences.scanned = now
	}
	return references
}

func targetConfigSummaryFor(generation uint64, path string, info os.FileInfo) (configSummary, bool) {
	targetConfigSummaries.Lock()
	defer targetConfigSummaries.Unlock()

	if targetConfigSummaries.generation != generation {
		return configSummary{}, false
	}
	cached, ok := targetConfigSummaries.entries[path]
	if !ok || cached.size != info.Size() || !cached.modTime.Equal(info.ModTime()) {
		return configSummary{}, false
	}
	return cached.summary, true
}

// cacheTargetConfigSummary keeps the summary of a file whose modification
// time lies far enough in the past that a later change moves it, as the
// pattern search cache requires of the directories it keeps.
func cacheTargetConfigSummary(generation uint64, path string, info os.FileInfo, summary configSummary) {
	if !info.ModTime().Before(secretWalkClock().Add(-secretWalkTimeMargin)) {
		return
	}

	targetConfigSummaries.Lock()
	defer targetConfigSummaries.Unlock()

	if targetConfigSummaries.generation != generation {
		clear(targetConfigSummaries.entries)
		targetConfigSummaries.generation = generation
	}
	if _, ok := targetConfigSummaries.entries[path]; !ok && len(targetConfigSummaries.entries) >= maxCachedTargetConfigSummaries {
		clear(targetConfigSummaries.entries)
	}
	targetConfigSummaries.entries[path] = cachedConfigSummary{size: info.Size(), modTime: info.ModTime(), summary: summary}
}
