package config

import (
	"crypto/sha256"
	"errors"
	"io/fs"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// The search for the files a variable path names runs on every read of a
// configuration file and of its history, and a large tree takes long to
// search. Its result is kept and used again while every directory the search
// read still looks the same: the same file, with the same mode, size,
// modification time and status change time. A directory's modification and
// change times move whenever an entry is added to it, removed from it or
// renamed in it, and the change time also moves when the modification time
// is set back or the directory's owner, mode or ACL changes; user space
// cannot set it. A symlink the search followed must still open the same
// file. A file that a pattern newly matches, under any directory the search
// read, therefore makes the kept result unusable.
//
// A result is only kept when every one of those times lies further in the
// past than the clock granularity of common file systems, so a change made
// after the search cannot leave the time it found unchanged. Where a file
// system does not keep these times current, as some network and FUSE file
// systems do not, secretWalkMaxAge bounds how long a result is used.

const (
	// maxCachedSecretPatternWalks bounds the search results kept.
	maxCachedSecretPatternWalks = 256

	// maxCachedSecretPatternWalkBytes bounds the memory the kept results
	// hold together, as counted by secretPatternWalkResult.size. A full
	// search holds at most 2*maxSecretPatternWalkEntries paths.
	maxCachedSecretPatternWalkBytes = 32 << 20

	// secretWalkTimeMargin is how far in the past every time a result
	// depends on must lie for the result to be kept. It exceeds the
	// two-second granularity of FAT, the coarsest in common use.
	secretWalkTimeMargin = 3 * time.Second

	// secretWalkMaxAge is how long a kept result is used at most.
	secretWalkMaxAge = 30 * time.Second

	// secretWalkItemOverhead approximates the memory a kept path costs
	// beyond its bytes.
	secretWalkItemOverhead = 96
)

// secretWalkFileState is what a lookup found: whether the path opened a file
// and which, with its mode, size and times. dev, ino and changeTime are zero
// where the platform does not report them.
type secretWalkFileState struct {
	exists           bool
	mode             fs.FileMode
	size             int64
	modTime          int64
	changeTime       int64
	dev, ino         uint64
	identityReported bool
}

func secretWalkFileStateOf(info os.FileInfo) secretWalkFileState {
	if info == nil {
		return secretWalkFileState{}
	}
	state := secretWalkFileState{exists: true, mode: info.Mode(), size: info.Size(), modTime: info.ModTime().UnixNano()}
	state.dev, state.ino, state.changeTime, state.identityReported = fileIdentity(info)
	return state
}

// sameFile reports whether two states describe the same file of the same
// type, as far as the platform tells.
func (state secretWalkFileState) sameFile(other secretWalkFileState) bool {
	if state.exists != other.exists {
		return false
	}
	return !state.exists || state.mode.Type() == other.mode.Type() && state.dev == other.dev && state.ino == other.ino
}

// latest returns the later of the modification and change times.
func (state secretWalkFileState) latest() int64 {
	return max(state.modTime, state.changeTime)
}

// secretWalkDependency is a path the search looked up and what it found.
// For a directory the search read, the whole state must stay the same. For a
// symlink to a file, only the file it opens must, since the search does not
// look inside it.
type secretWalkDependency struct {
	path         string
	state        secretWalkFileState
	identityOnly bool
}

func (dependency secretWalkDependency) current(fsys secretScanFS) bool {
	info, err := fsys.stat(dependency.path)
	if err != nil {
		info = nil
	}
	state := secretWalkFileStateOf(info)
	if dependency.identityOnly {
		return dependency.state.sameFile(state)
	}
	return dependency.state == state
}

// secretPatternWalkResult is what one search found: the files that match,
// how many entries it visited, whether it stopped at its bound, and the
// lookups the result depends on. A kept result is never modified.
type secretPatternWalkResult struct {
	matches      []string
	entries      int
	exhausted    bool
	dependencies []secretWalkDependency
	searched     time.Time
	// fsys is the file system searched.
	fsys secretScanFS
	// transient is set when a lookup failed for a reason that may pass
	// without any directory changing, such as running out of file
	// descriptors. Such a result is not kept.
	transient bool
}

// noteError records a failed lookup. A missing file, a denied permission, a
// symlink loop and a file where a directory was expected all last until a
// directory the result depends on changes; any other error may not.
func (result *secretPatternWalkResult) noteError(err error) {
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, fs.ErrPermission) ||
		errors.Is(err, syscall.ELOOP) || errors.Is(err, syscall.ENOTDIR) {
		return
	}
	result.transient = true
}

// size approximates the memory the result holds.
func (result *secretPatternWalkResult) size() int {
	size := 0
	for _, match := range result.matches {
		size += len(match) + secretWalkItemOverhead
	}
	for _, dependency := range result.dependencies {
		size += len(dependency.path) + secretWalkItemOverhead
	}
	return size
}

// current reports whether the result is young enough and every lookup it
// depends on still finds the same thing.
func (result *secretPatternWalkResult) current(now time.Time) bool {
	maxAge := secretWalkMaxAge
	if result.fsys.target {
		// A remote target reports no status change time or file identity,
		// so the result is used no longer than the references themselves.
		maxAge = targetSecretReferencesMaxAge
	}
	if age := now.Sub(result.searched); age < 0 || age >= maxAge {
		return false
	}
	for _, dependency := range result.dependencies {
		if !dependency.current(result.fsys) {
			return false
		}
	}
	return true
}

// settledBefore reports whether every time the result depends on lies before
// limit.
func (result *secretPatternWalkResult) settledBefore(limit time.Time) bool {
	for _, dependency := range result.dependencies {
		if dependency.state.exists && !dependency.identityOnly && dependency.state.latest() >= limit.UnixNano() {
			return false
		}
	}
	return true
}

// secretWalkClock tells the time searches are made and kept results used.
var secretWalkClock = time.Now

var secretPatternWalkCache = struct {
	sync.Mutex
	results map[string]*secretPatternWalkResult
	sizes   map[string]int
	size    int
}{results: map[string]*secretPatternWalkResult{}, sizes: map[string]int{}}

// secretPatternWalkKey identifies a search by the directory searched, the
// name it is matched under and the patterns it matches. It is a digest, so a
// kept result costs the same whatever the patterns.
func secretPatternWalkKey(walk secretPatternWalk, patterns []secretPathPattern) string {
	encoded := make([]string, 0, len(patterns))
	for _, pattern := range patterns {
		var fragments []byte
		for _, fragment := range pattern {
			fragments = strconv.AppendQuote(fragments, fragment)
		}
		encoded = append(encoded, string(fragments))
	}
	slices.Sort(encoded)
	encoded = slices.Compact(encoded)
	digest := sha256.Sum256([]byte(strconv.Quote(walk.fsys.cacheKey()) + strconv.Quote(walk.root) + strconv.Quote(walk.matchRoot) + strings.Join(encoded, ",")))
	return string(digest[:])
}

// cachedSecretPatternWalk returns the result of searching walk for files that
// match patterns, reusing a kept result while it is current. hit reports
// whether it did.
func cachedSecretPatternWalk(walk secretPatternWalk, patterns []secretPathPattern) (result *secretPatternWalkResult, hit bool) {
	key := secretPatternWalkKey(walk, patterns)

	secretPatternWalkCache.Lock()
	kept := secretPatternWalkCache.results[key]
	secretPatternWalkCache.Unlock()
	if kept != nil && kept.current(secretWalkClock()) {
		return kept, true
	}

	result = walkSecretPatternFiles(walk, patterns)

	secretPatternWalkCache.Lock()
	defer secretPatternWalkCache.Unlock()
	forgetSecretPatternWalk(key)
	size := result.size()
	if result.transient || !result.settledBefore(result.searched.Add(-secretWalkTimeMargin)) ||
		size > maxCachedSecretPatternWalkBytes {
		return result, false
	}
	if len(secretPatternWalkCache.results) >= maxCachedSecretPatternWalks ||
		secretPatternWalkCache.size+size > maxCachedSecretPatternWalkBytes {
		clear(secretPatternWalkCache.results)
		clear(secretPatternWalkCache.sizes)
		secretPatternWalkCache.size = 0
	}
	secretPatternWalkCache.results[key] = result
	secretPatternWalkCache.sizes[key] = size
	secretPatternWalkCache.size += size
	return result, false
}

// forgetSecretPatternWalk drops a kept result. The cache must be locked.
func forgetSecretPatternWalk(key string) {
	if _, ok := secretPatternWalkCache.results[key]; !ok {
		return
	}
	secretPatternWalkCache.size -= secretPatternWalkCache.sizes[key]
	delete(secretPatternWalkCache.results, key)
	delete(secretPatternWalkCache.sizes, key)
}
