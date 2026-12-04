package nginx

import (
	iofs "io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var rootedTargetFailure struct {
	sync.Mutex
	fail func(op, path string) error
}

// UseRootedTargetFilesystemForTesting makes the nginx target filesystem a
// stand-in for an SFTP target: every target path names a file below root,
// symlinks are followed within that tree the way an SFTP server follows them
// on the SSH host, and file information carries no local identity, as SFTP
// attributes do not. Tests call it to exercise code paths that differ for a
// target that is not the local file system. restore puts the previous target
// back. Target paths are cleaned before they are mapped below root, so ".."
// is folded by name rather than followed through a symlink, and a relative
// symlink that climbs above root leads onto the local disk.
func UseRootedTargetFilesystemForTesting(root string) (restore func()) {
	previous := resolveTargetFilesystem
	resolveTargetFilesystem = func() (targetFilesystem, error) {
		return rootedTargetFilesystem{root: root}, nil
	}
	noteTargetChange()
	return func() {
		resolveTargetFilesystem = previous
		noteTargetChange()
	}
}

// FailTargetFilesystemForTesting makes the operations of the filesystem
// installed by UseRootedTargetFilesystemForTesting fail with the error fail
// returns for them, as an SFTP target does when its connection is lost. op is
// the name of the targetFilesystem method and path its first path argument;
// a nil error lets the operation run. restore lets them all run again.
func FailTargetFilesystemForTesting(fail func(op, path string) error) (restore func()) {
	rootedTargetFailure.Lock()
	previous := rootedTargetFailure.fail
	rootedTargetFailure.fail = fail
	rootedTargetFailure.Unlock()
	return func() {
		rootedTargetFailure.Lock()
		rootedTargetFailure.fail = previous
		rootedTargetFailure.Unlock()
	}
}

type rootedTargetFilesystem struct{ root string }

// rootedFileInfo hides the local identity of a file, like the attributes an
// SFTP server returns.
type rootedFileInfo struct{ os.FileInfo }

func (rootedFileInfo) Sys() any { return nil }

func (fs rootedTargetFilesystem) failure(op, path string) error {
	rootedTargetFailure.Lock()
	fail := rootedTargetFailure.fail
	rootedTargetFailure.Unlock()
	if fail == nil {
		return nil
	}
	return fail(op, path)
}

func (fs rootedTargetFilesystem) local(path string) string {
	return filepath.Join(fs.root, filepath.Clean("/"+path))
}

// target maps a local path below root back to the target path it stands for.
func (fs rootedTargetFilesystem) target(path string) string {
	for _, root := range []string{fs.root, fs.realRoot()} {
		if path == root {
			return "/"
		}
		if rest, ok := strings.CutPrefix(path, strings.TrimSuffix(root, "/")+"/"); ok {
			return "/" + rest
		}
	}
	return path
}

func (fs rootedTargetFilesystem) realRoot() string {
	resolved, err := filepath.EvalSymlinks(fs.root)
	if err != nil {
		return fs.root
	}
	return resolved
}

func wrapInfo(info os.FileInfo, err error) (os.FileInfo, error) {
	if err != nil {
		return nil, err
	}
	return rootedFileInfo{info}, nil
}

func (fs rootedTargetFilesystem) ReadFile(path string) ([]byte, error) {
	if err := fs.failure("ReadFile", path); err != nil {
		return nil, err
	}
	return os.ReadFile(fs.local(path))
}
func (fs rootedTargetFilesystem) ReadRegularFile(path string, limit int64) ([]byte, error) {
	if err := fs.failure("ReadRegularFile", path); err != nil {
		return nil, err
	}
	return readRegularFile(fs.local(path), limit, os.Stat, func(path string) (statFile, error) {
		return os.Open(path)
	})
}
func (fs rootedTargetFilesystem) WriteFile(path string, data []byte, mode os.FileMode) error {
	if err := fs.failure("WriteFile", path); err != nil {
		return err
	}
	return os.WriteFile(fs.local(path), data, mode)
}
func (fs rootedTargetFilesystem) ReadDir(path string) ([]os.DirEntry, error) {
	if err := fs.failure("ReadDir", path); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(fs.local(path))
	if err != nil {
		return nil, err
	}
	wrapped := make([]os.DirEntry, 0, len(entries))
	for _, entry := range entries {
		info, err := entry.Info()
		if err != nil {
			continue
		}
		wrapped = append(wrapped, iofs.FileInfoToDirEntry(rootedFileInfo{info}))
	}
	return wrapped, nil
}
func (fs rootedTargetFilesystem) Stat(path string) (os.FileInfo, error) {
	if err := fs.failure("Stat", path); err != nil {
		return nil, err
	}
	return wrapInfo(os.Stat(fs.local(path)))
}
func (fs rootedTargetFilesystem) Lstat(path string) (os.FileInfo, error) {
	if err := fs.failure("Lstat", path); err != nil {
		return nil, err
	}
	return wrapInfo(os.Lstat(fs.local(path)))
}
func (fs rootedTargetFilesystem) Readlink(path string) (string, error) {
	if err := fs.failure("Readlink", path); err != nil {
		return "", err
	}
	target, err := os.Readlink(fs.local(path))
	if err != nil {
		return "", err
	}
	if filepath.IsAbs(target) {
		return fs.target(target), nil
	}
	return target, nil
}
func (fs rootedTargetFilesystem) Symlink(oldname, newname string) error {
	if err := fs.failure("Symlink", newname); err != nil {
		return err
	}
	if filepath.IsAbs(oldname) {
		oldname = fs.local(oldname)
	}
	return os.Symlink(oldname, fs.local(newname))
}
func (fs rootedTargetFilesystem) Remove(path string) error {
	if err := fs.failure("Remove", path); err != nil {
		return err
	}
	return os.Remove(fs.local(path))
}
func (fs rootedTargetFilesystem) RemoveAll(path string) error {
	if err := fs.failure("RemoveAll", path); err != nil {
		return err
	}
	return os.RemoveAll(fs.local(path))
}
func (fs rootedTargetFilesystem) Rename(oldpath, newpath string) error {
	if err := fs.failure("Rename", oldpath); err != nil {
		return err
	}
	return os.Rename(fs.local(oldpath), fs.local(newpath))
}
func (fs rootedTargetFilesystem) Mkdir(path string, mode os.FileMode) error {
	if err := fs.failure("Mkdir", path); err != nil {
		return err
	}
	return os.Mkdir(fs.local(path), mode)
}
func (fs rootedTargetFilesystem) MkdirAll(path string, mode os.FileMode) error {
	if err := fs.failure("MkdirAll", path); err != nil {
		return err
	}
	return os.MkdirAll(fs.local(path), mode)
}
func (fs rootedTargetFilesystem) Open(path string) (targetFile, error) {
	if err := fs.failure("Open", path); err != nil {
		return nil, err
	}
	return os.Open(fs.local(path))
}
func (fs rootedTargetFilesystem) OpenFile(path string, flag int, mode os.FileMode) (targetFile, error) {
	if err := fs.failure("OpenFile", path); err != nil {
		return nil, err
	}
	return os.OpenFile(fs.local(path), flag, mode)
}
func (fs rootedTargetFilesystem) Chown(path string, uid, gid int) error {
	if err := fs.failure("Chown", path); err != nil {
		return err
	}
	return os.Chown(fs.local(path), uid, gid)
}
func (fs rootedTargetFilesystem) Chmod(path string, mode os.FileMode) error {
	if err := fs.failure("Chmod", path); err != nil {
		return err
	}
	return os.Chmod(fs.local(path), mode)
}
func (fs rootedTargetFilesystem) Chtimes(path string, atime, mtime time.Time) error {
	if err := fs.failure("Chtimes", path); err != nil {
		return err
	}
	return os.Chtimes(fs.local(path), atime, mtime)
}
func (fs rootedTargetFilesystem) Glob(pattern string) ([]string, error) {
	if err := fs.failure("Glob", pattern); err != nil {
		return nil, err
	}
	matches, err := filepath.Glob(fs.local(pattern))
	if err != nil {
		return nil, err
	}
	for i, match := range matches {
		matches[i] = fs.target(match)
	}
	return matches, nil
}
func (fs rootedTargetFilesystem) EvalSymlinks(path string) (string, error) {
	if err := fs.failure("EvalSymlinks", path); err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(fs.local(path))
	if err != nil {
		return "", err
	}
	return fs.target(resolved), nil
}
