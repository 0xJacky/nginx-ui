package nginx_log

import (
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

// lstatBelow looks up name below dir and follows no symlink on the way. Unlike
// os.Root it works in directories that may be searched but not listed, as
// /var/log/nginx is on some distributions.
func lstatBelow(dir, name string) (os.FileInfo, error) {
	current, err := os.OpenFile(dir, unix.O_PATH|unix.O_DIRECTORY, 0)
	if err != nil {
		return nil, err
	}
	parts := strings.Split(name, string(filepath.Separator))
	for i, part := range parts {
		flags := unix.O_PATH | unix.O_NOFOLLOW | unix.O_CLOEXEC
		if i < len(parts)-1 {
			flags |= unix.O_DIRECTORY
		}
		fd, err := unix.Openat(int(current.Fd()), part, flags, 0)
		for err == unix.EINTR {
			fd, err = unix.Openat(int(current.Fd()), part, flags, 0)
		}
		_ = current.Close()
		if err == unix.ENOTDIR {
			// name had no symlinks when it was resolved.
			return nil, errLogFileReplaced
		}
		if err != nil {
			return nil, &os.PathError{Op: "openat", Path: filepath.Join(dir, name), Err: err}
		}
		current = os.NewFile(uintptr(fd), part)
	}
	defer current.Close()
	return current.Stat()
}
