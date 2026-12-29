package nginx

import (
	"errors"
	"fmt"
	iofs "io/fs"
	"net"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/helper"
	"github.com/pkg/sftp"
)

var (
	// targetGeneration changes whenever nginx-ui changes a file on the
	// target filesystem or switches to another target.
	targetGeneration atomic.Uint64
	// targetFailures counts the operations on a remote target that ended
	// without an answer from it.
	targetFailures atomic.Uint64
)

// TargetGeneration changes whenever nginx-ui writes, removes, renames or
// creates a file on the nginx target filesystem, or the target itself
// changes. What is derived from the target's files stays valid while it is
// the same.
func TargetGeneration() uint64 { return targetGeneration.Load() }

// TargetFailures counts the operations on a remote nginx target filesystem
// that failed without an answer about the path, for instance because the SSH
// connection could not be opened or was lost. A missing file, a denied
// permission or any other status the target reports is an answer and is not
// counted. Comparing the count before and after a series of operations tells
// whether each of them reached the target.
func TargetFailures() uint64 { return targetFailures.Load() }

func noteTargetChange() { targetGeneration.Add(1) }

// noteTargetResult counts err when it is not an answer from the target.
func noteTargetResult(err error) error {
	if isTargetFailure(err) {
		targetFailures.Add(1)
	}
	return err
}

func isTargetFailure(err error) bool {
	if err == nil {
		return false
	}
	// The client wraps the cause of a lost connection, and a network error
	// may wrap an errno; neither is an answer then.
	if errors.Is(err, sftp.ErrSSHFxConnectionLost) || errors.Is(err, sftp.ErrSSHFxNoConnection) {
		return true
	}
	if _, ok := errors.AsType[*net.OpError](err); ok {
		return true
	}
	var errno syscall.Errno
	if status, ok := errors.AsType[*sftp.StatusError](err); ok {
		// The client reports a missing or a lost connection with these
		// codes; every other status is the server's answer about the path.
		switch status.FxCode() {
		case sftp.ErrSSHFxNoConnection, sftp.ErrSSHFxConnectionLost:
			return true
		}
		return false
	}
	switch {
	case errors.As(err, &errno),
		errors.Is(err, iofs.ErrNotExist), errors.Is(err, iofs.ErrPermission), errors.Is(err, iofs.ErrExist),
		errors.Is(err, ErrNotRegularFile), errors.Is(err, ErrFileTooLarge),
		errors.Is(err, path.ErrBadPattern), errors.Is(err, filepath.ErrBadPattern):
		return false
	}
	return true
}

// observedTargetFilesystem counts the failures of a remote target.
type observedTargetFilesystem struct{ fs targetFilesystem }

func (o observedTargetFilesystem) ReadFile(path string) ([]byte, error) {
	data, err := o.fs.ReadFile(path)
	return data, noteTargetResult(err)
}
func (o observedTargetFilesystem) ReadRegularFile(path string, limit int64) ([]byte, error) {
	data, err := o.fs.ReadRegularFile(path, limit)
	return data, noteTargetResult(err)
}
func (o observedTargetFilesystem) WriteFile(path string, data []byte, mode os.FileMode) error {
	return noteTargetResult(o.fs.WriteFile(path, data, mode))
}
func (o observedTargetFilesystem) ReadDir(path string) ([]os.DirEntry, error) {
	entries, err := o.fs.ReadDir(path)
	return entries, noteTargetResult(err)
}
func (o observedTargetFilesystem) Stat(path string) (os.FileInfo, error) {
	info, err := o.fs.Stat(path)
	return info, noteTargetResult(err)
}
func (o observedTargetFilesystem) Lstat(path string) (os.FileInfo, error) {
	info, err := o.fs.Lstat(path)
	return info, noteTargetResult(err)
}
func (o observedTargetFilesystem) Readlink(path string) (string, error) {
	target, err := o.fs.Readlink(path)
	return target, noteTargetResult(err)
}
func (o observedTargetFilesystem) Symlink(oldname, newname string) error {
	return noteTargetResult(o.fs.Symlink(oldname, newname))
}
func (o observedTargetFilesystem) Remove(path string) error {
	return noteTargetResult(o.fs.Remove(path))
}
func (o observedTargetFilesystem) RemoveAll(path string) error {
	return noteTargetResult(o.fs.RemoveAll(path))
}
func (o observedTargetFilesystem) Rename(oldpath, newpath string) error {
	return noteTargetResult(o.fs.Rename(oldpath, newpath))
}
func (o observedTargetFilesystem) Mkdir(path string, mode os.FileMode) error {
	return noteTargetResult(o.fs.Mkdir(path, mode))
}
func (o observedTargetFilesystem) MkdirAll(path string, mode os.FileMode) error {
	return noteTargetResult(o.fs.MkdirAll(path, mode))
}
func (o observedTargetFilesystem) Open(path string) (targetFile, error) {
	file, err := o.fs.Open(path)
	return file, noteTargetResult(err)
}
func (o observedTargetFilesystem) OpenFile(path string, flag int, mode os.FileMode) (targetFile, error) {
	file, err := o.fs.OpenFile(path, flag, mode)
	return file, noteTargetResult(err)
}
func (o observedTargetFilesystem) Chown(path string, uid, gid int) error {
	return noteTargetResult(o.fs.Chown(path, uid, gid))
}
func (o observedTargetFilesystem) Chmod(path string, mode os.FileMode) error {
	return noteTargetResult(o.fs.Chmod(path, mode))
}
func (o observedTargetFilesystem) Chtimes(path string, atime, mtime time.Time) error {
	return noteTargetResult(o.fs.Chtimes(path, atime, mtime))
}
func (o observedTargetFilesystem) Glob(pattern string) ([]string, error) {
	matches, err := o.fs.Glob(pattern)
	return matches, noteTargetResult(err)
}
func (o observedTargetFilesystem) EvalSymlinks(path string) (string, error) {
	resolved, err := o.fs.EvalSymlinks(path)
	return resolved, noteTargetResult(err)
}

// IsUnderDirectory reports whether path lies in directory once the symlinks
// on the nginx target filesystem are followed. A local, container or mounted
// target is the file system nginx-ui runs on and is checked there by
// helper.IsUnderDirectory. A target reached over SFTP is resolved on the SSH
// host, where the reads and writes that follow take place, so a symlink that
// exists only there is judged by the file it opens there. A target that
// cannot be determined holds nothing that is in the directory.
func IsUnderDirectory(path, directory string) bool {
	fs, err := targetFS()
	if err != nil {
		return false
	}
	if _, local := fs.(localTargetFilesystem); local {
		return helper.IsUnderDirectory(path, directory)
	}

	resolvedPath, err := resolveTargetPath(fs, path)
	if err != nil {
		return false
	}
	resolvedDirectory, err := resolveTargetPath(fs, directory)
	if err != nil {
		return false
	}
	if resolvedPath == resolvedDirectory {
		return true
	}
	return strings.HasPrefix(resolvedPath, strings.TrimSuffix(resolvedDirectory, "/")+"/")
}

// resolveTargetPath follows the symlinks of the longest part of path that
// exists on fs and appends the rest as written.
func resolveTargetPath(fs targetFilesystem, path string) (string, error) {
	if !filepath.IsAbs(path) {
		return "", fmt.Errorf("target path %q is not absolute", path)
	}
	current := filepath.Clean(path)
	var tail []string
	for {
		_, err := fs.Lstat(current)
		if err == nil {
			resolved, err := fs.EvalSymlinks(current)
			if err != nil {
				return "", err
			}
			for _, t := range slices.Backward(tail) {
				resolved = filepath.Join(resolved, t)
			}
			return filepath.Clean(resolved), nil
		}
		if !helper.IsNonexistentPathError(err) {
			return "", err
		}
		parent := filepath.Dir(current)
		if parent == current {
			return current, nil
		}
		tail = append(tail, filepath.Base(current))
		current = parent
	}
}
