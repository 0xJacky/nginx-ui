//go:build !linux

package nginx_log

import "os"

// lstatBelow looks up name below dir and follows no symlink out of it.
func lstatBelow(dir, name string) (os.FileInfo, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return root.Lstat(name)
}
