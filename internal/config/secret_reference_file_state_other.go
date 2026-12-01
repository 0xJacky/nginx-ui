//go:build !(linux || android || openbsd || dragonfly || solaris || illumos || darwin || freebsd || netbsd)

package config

import "os"

// fileIdentity is not available here: the cache then relies on the mode,
// size and modification time of a file, and on secretWalkMaxAge.
func fileIdentity(os.FileInfo) (dev, ino uint64, changeTime int64, ok bool) {
	return 0, 0, 0, false
}
