package config

import (
	"errors"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// allowedDevicePaths are the only paths below /dev a write, include or
// load_module statement may name without the step-up, and the only ones a
// resolution stops at instead of following. In the process that opens them
// they reach that process's own standard streams or the null device, never a
// file the configuration chooses, which is what lets the official nginx
// image log to /dev/stdout and /dev/stderr, directly or through its
// /var/log/nginx symlinks.
var allowedDevicePaths = []string{"/dev/stdout", "/dev/stderr", "/dev/null"}

// processRelativeRoots are the pseudo filesystems whose entries mean
// something different in every process. /proc/self, /proc/thread-self and
// /proc/<pid> lead to a process's own working directory, root and open
// files, and /dev/fd and /dev/stdin lead into /proc/self/fd. nginx-ui, the
// shell of a `docker exec` or SSH session and an SFTP server all resolve such
// a link in their own process, while root nginx opens the path in its master
// with another working directory and root, so whatever the resolution says
// is not where nginx writes, reads or loads from.
var processRelativeRoots = []string{"/proc", "/sys"}

// writtenProcessRelativeRoots are the directories a path may not be written
// in, before any resolution: processRelativeRoots and /dev, apart from
// allowedDevicePaths.
var writtenProcessRelativeRoots = append(slices.Clone(processRelativeRoots), "/dev")

// errProcessRelativePath fails a resolution that reaches a path in
// processRelativeRoots, where the result would hold for the resolving
// process only, or that ends in /dev other than allowedDevicePaths.
var errProcessRelativePath = errors.New("path leads through a process-relative pseudo filesystem")

// slashPath is p cleaned in the slash form of the target, which is a Linux
// container or a POSIX SSH host, "" when the target does not read it as
// absolute.
func slashPath(p string) string {
	if !isTargetAbs(p) {
		return ""
	}
	return path.Clean(filepath.ToSlash(p))
}

// isAllowedDevicePath reports p, cleaned, being exactly one of
// allowedDevicePaths.
func isAllowedDevicePath(p string) bool {
	return slices.Contains(allowedDevicePaths, slashPath(p))
}

// inSlashRoots reports whether p, cleaned, is one of roots or lies below
// one. Case is ignored, which only makes the check stricter.
func inSlashRoots(p string, roots []string) bool {
	clean := strings.ToLower(slashPath(p))
	if clean == "" {
		return false
	}
	for _, root := range roots {
		if clean == root || strings.HasPrefix(clean, root+"/") {
			return true
		}
	}
	return false
}

// isWrittenProcessRelativePath reports a path as written in a configuration,
// or handed to nginx-ui to write, that lies in /proc, /sys or /dev once ".."
// is cleaned away, other than allowedDevicePaths. Such a path is judged
// before it is resolved, since no resolution outside the nginx master can
// say where it leads there.
func isWrittenProcessRelativePath(p string) bool {
	return !isAllowedDevicePath(p) && inSlashRoots(p, writtenProcessRelativeRoots)
}

// isResolvedProcessRelativePath reports a resolution that ended in /proc or
// /sys, as a symlink such as /dev/fd -> /proc/self/fd or a log symlinked to
// /proc/1/fd/1 does, or in /dev other than allowedDevicePaths, as a log or an
// include symlinked to /dev/zero or a disk does. A resolution ends where
// nginx would open the file, so the /dev rule of a written path holds for it
// as well.
func isResolvedProcessRelativePath(p string) bool {
	return isWrittenProcessRelativePath(p)
}

// entersProcessRelativeRoot reports a component a resolution walks through
// that lies in /proc or /sys. /dev itself is walked through, since
// allowedDevicePaths lie below it; where a resolution ends there is judged
// by isResolvedProcessRelativePath.
func entersProcessRelativeRoot(p string) bool {
	return inSlashRoots(p, processRelativeRoots)
}
