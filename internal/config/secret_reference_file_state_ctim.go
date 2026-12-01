//go:build linux || android || openbsd || dragonfly || solaris || illumos

package config

import (
	"os"
	"syscall"
)

// fileIdentity returns the device, inode and status change time of a file.
func fileIdentity(info os.FileInfo) (dev, ino uint64, changeTime int64, ok bool) {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, 0, 0, false
	}
	sec, nsec := stat.Ctim.Unix()
	return uint64(stat.Dev), uint64(stat.Ino), sec*1e9 + nsec, true
}
