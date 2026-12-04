package nginx

import (
	"context"
	"errors"
	"io"
	iofs "io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/helper"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/pkg/sftp"
)

var ErrInvalidTargetFilesystem = errors.New("nginx target filesystem requires an explicit valid access mode")

type targetFile interface {
	io.Reader
	io.ReaderAt
	io.Seeker
	io.Writer
	io.Closer
}

type targetFilesystem interface {
	ReadFile(string) ([]byte, error)
	ReadRegularFile(string, int64) ([]byte, error)
	WriteFile(string, []byte, os.FileMode) error
	ReadDir(string) ([]os.DirEntry, error)
	Stat(string) (os.FileInfo, error)
	Lstat(string) (os.FileInfo, error)
	Readlink(string) (string, error)
	Symlink(string, string) error
	Remove(string) error
	RemoveAll(string) error
	Rename(string, string) error
	Mkdir(string, os.FileMode) error
	MkdirAll(string, os.FileMode) error
	Open(string) (targetFile, error)
	OpenFile(string, int, os.FileMode) (targetFile, error)
	Chown(string, int, int) error
	Chmod(string, os.FileMode) error
	Chtimes(string, time.Time, time.Time) error
	Glob(string) ([]string, error)
	EvalSymlinks(string) (string, error)
}

type localTargetFilesystem struct{}

func (localTargetFilesystem) ReadFile(path string) ([]byte, error) { return os.ReadFile(path) }
func (localTargetFilesystem) WriteFile(path string, data []byte, mode os.FileMode) error {
	return os.WriteFile(path, data, mode)
}
func (localTargetFilesystem) ReadDir(path string) ([]os.DirEntry, error) { return os.ReadDir(path) }
func (localTargetFilesystem) Stat(path string) (os.FileInfo, error)      { return os.Stat(path) }
func (localTargetFilesystem) Lstat(path string) (os.FileInfo, error)     { return os.Lstat(path) }
func (localTargetFilesystem) Readlink(path string) (string, error)       { return os.Readlink(path) }
func (localTargetFilesystem) Symlink(oldname, newname string) error {
	return os.Symlink(oldname, newname)
}
func (localTargetFilesystem) Remove(path string) error    { return os.Remove(path) }
func (localTargetFilesystem) RemoveAll(path string) error { return os.RemoveAll(path) }
func (localTargetFilesystem) Rename(oldpath, newpath string) error {
	return os.Rename(oldpath, newpath)
}
func (localTargetFilesystem) Mkdir(path string, mode os.FileMode) error {
	return os.Mkdir(path, mode)
}
func (localTargetFilesystem) MkdirAll(path string, mode os.FileMode) error {
	return os.MkdirAll(path, mode)
}
func (localTargetFilesystem) Open(path string) (targetFile, error) { return os.Open(path) }
func (localTargetFilesystem) OpenFile(path string, flag int, mode os.FileMode) (targetFile, error) {
	return os.OpenFile(path, flag, mode)
}
func (localTargetFilesystem) Chown(path string, uid, gid int) error {
	return os.Chown(path, uid, gid)
}
func (localTargetFilesystem) Chmod(path string, mode os.FileMode) error {
	return os.Chmod(path, mode)
}
func (localTargetFilesystem) Chtimes(path string, atime, mtime time.Time) error {
	return os.Chtimes(path, atime, mtime)
}
func (localTargetFilesystem) Glob(pattern string) ([]string, error) {
	return filepath.Glob(pattern)
}
func (localTargetFilesystem) EvalSymlinks(path string) (string, error) {
	return filepath.EvalSymlinks(path)
}

type sftpTargetFilesystem struct{}

func (sftpTargetFilesystem) client() (*sftp.Client, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return sharedSSHClient().SFTP(ctx)
}

func (fs sftpTargetFilesystem) ReadFile(path string) ([]byte, error) {
	client, err := fs.client()
	if err != nil {
		return nil, err
	}
	file, err := client.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return io.ReadAll(file)
}

// WriteFile mirrors os.WriteFile: mode is applied only to a file this call
// creates, an existing file keeps its permissions and is truncated.
func (fs sftpTargetFilesystem) WriteFile(path string, data []byte, mode os.FileMode) error {
	client, err := fs.client()
	if err != nil {
		return err
	}
	file, isNew, err := openForWrite(func(flags int) (targetFile, error) {
		return client.OpenFile(path, flags)
	})
	if err != nil {
		return err
	}
	_, err = file.Write(data)
	closeErr := file.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if isNew {
		return client.Chmod(path, mode)
	}
	return nil
}

// openForWrite opens a file for a full rewrite and reports whether this call
// created it, without a separate Stat round trip. It first tries an exclusive
// create, which succeeds only for a new file; when that fails it reopens the
// existing file for truncation. SFTP servers answer O_EXCL on an existing file
// with the generic SSH_FX_FAILURE status rather than os.ErrExist, so any
// create failure is retried as a truncate. When the truncate open then reports
// the file missing, the create failure was the real error and is returned.
func openForWrite(open func(flags int) (targetFile, error)) (file targetFile, isNew bool, err error) {
	file, createErr := open(os.O_WRONLY | os.O_CREATE | os.O_EXCL)
	if createErr == nil {
		return file, true, nil
	}
	file, err = open(os.O_WRONLY | os.O_TRUNC)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, false, createErr
		}
		return nil, false, err
	}
	return file, false, nil
}
func (fs sftpTargetFilesystem) ReadDir(path string) ([]os.DirEntry, error) {
	client, err := fs.client()
	if err != nil {
		return nil, err
	}
	infos, err := client.ReadDir(path)
	if err != nil {
		return nil, err
	}
	entries := make([]os.DirEntry, 0, len(infos))
	for _, info := range infos {
		entries = append(entries, iofs.FileInfoToDirEntry(info))
	}
	return entries, nil
}
func (fs sftpTargetFilesystem) Stat(path string) (os.FileInfo, error) {
	client, err := fs.client()
	if err != nil {
		return nil, err
	}
	return client.Stat(path)
}
func (fs sftpTargetFilesystem) Lstat(path string) (os.FileInfo, error) {
	client, err := fs.client()
	if err != nil {
		return nil, err
	}
	return client.Lstat(path)
}
func (fs sftpTargetFilesystem) Readlink(path string) (string, error) {
	client, err := fs.client()
	if err != nil {
		return "", err
	}
	return client.ReadLink(path)
}
func (fs sftpTargetFilesystem) Symlink(oldname, newname string) error {
	client, err := fs.client()
	if err != nil {
		return err
	}
	return client.Symlink(oldname, newname)
}
func (fs sftpTargetFilesystem) Remove(path string) error {
	client, err := fs.client()
	if err != nil {
		return err
	}
	return client.Remove(path)
}
func (fs sftpTargetFilesystem) RemoveAll(path string) error {
	client, err := fs.client()
	if err != nil {
		return err
	}
	return client.RemoveAll(path)
}
func (fs sftpTargetFilesystem) Rename(oldpath, newpath string) error {
	client, err := fs.client()
	if err != nil {
		return err
	}
	return client.Rename(oldpath, newpath)
}
func (fs sftpTargetFilesystem) Mkdir(path string, _ os.FileMode) error {
	client, err := fs.client()
	if err != nil {
		return err
	}
	return client.Mkdir(path)
}
func (fs sftpTargetFilesystem) MkdirAll(path string, _ os.FileMode) error {
	client, err := fs.client()
	if err != nil {
		return err
	}
	return client.MkdirAll(path)
}
func (fs sftpTargetFilesystem) Open(path string) (targetFile, error) {
	client, err := fs.client()
	if err != nil {
		return nil, err
	}
	return client.Open(path)
}
func (fs sftpTargetFilesystem) OpenFile(path string, flag int, _ os.FileMode) (targetFile, error) {
	client, err := fs.client()
	if err != nil {
		return nil, err
	}
	return client.OpenFile(path, flag)
}
func (fs sftpTargetFilesystem) Chown(path string, uid, gid int) error {
	client, err := fs.client()
	if err != nil {
		return err
	}
	return client.Chown(path, uid, gid)
}
func (fs sftpTargetFilesystem) Chmod(path string, mode os.FileMode) error {
	client, err := fs.client()
	if err != nil {
		return err
	}
	return client.Chmod(path, mode)
}
func (fs sftpTargetFilesystem) Chtimes(path string, atime, mtime time.Time) error {
	client, err := fs.client()
	if err != nil {
		return err
	}
	return client.Chtimes(path, atime, mtime)
}
func (fs sftpTargetFilesystem) Glob(pattern string) ([]string, error) {
	client, err := fs.client()
	if err != nil {
		return nil, err
	}
	return client.Glob(pattern)
}
func (fs sftpTargetFilesystem) EvalSymlinks(path string) (string, error) {
	client, err := fs.client()
	if err != nil {
		return "", err
	}
	return client.RealPath(path)
}

var resolveTargetFilesystem = func() (targetFilesystem, error) {
	switch settings.NginxSettings.ControlMode() {
	case settings.ControlModeLocal, settings.ControlModeExternalContainer:
		return localTargetFilesystem{}, nil
	case settings.ControlModeHostViaSSH:
		switch settings.NginxSettings.HostAccessMode {
		case settings.HostAccessModeSFTP:
			return sftpTargetFilesystem{}, nil
		case settings.HostAccessModeMounted:
			return localTargetFilesystem{}, nil
		default:
			return nil, ErrInvalidTargetFilesystem
		}
	default:
		return nil, ErrInvalidTargetFilesystem
	}
}

// targetFS returns the nginx target filesystem. A target other than the
// local one is observed, so the operations it fails to answer are counted;
// see TargetFailures.
func targetFS() (targetFilesystem, error) {
	fs, err := resolveTargetFilesystem()
	if err != nil {
		return nil, err
	}
	if _, local := fs.(localTargetFilesystem); local {
		return fs, nil
	}
	return observedTargetFilesystem{fs}, nil
}

// UsesLocalFilesystem reports whether the nginx target filesystem is the one
// nginx-ui itself runs on: a local, container or mounted host directory
// target, as opposed to one reached over SFTP.
func UsesLocalFilesystem() (bool, error) {
	fs, err := resolveTargetFilesystem()
	if err != nil {
		return false, err
	}
	_, local := fs.(localTargetFilesystem)
	return local, nil
}

func UsesSFTPTarget() (bool, error) {
	switch settings.NginxSettings.ControlMode() {
	case settings.ControlModeLocal, settings.ControlModeExternalContainer:
		return false, nil
	case settings.ControlModeHostViaSSH:
		switch settings.NginxSettings.HostAccessMode {
		case settings.HostAccessModeSFTP:
			return true, nil
		case settings.HostAccessModeMounted:
			return false, nil
		default:
			return false, ErrInvalidTargetFilesystem
		}
	default:
		return false, ErrInvalidTargetFilesystem
	}
}

func ReadFile(path string) ([]byte, error) {
	fs, err := targetFS()
	if err != nil {
		return nil, err
	}
	return fs.ReadFile(path)
}

func WriteFile(path string, data []byte, mode os.FileMode) error {
	fs, err := targetFS()
	if err != nil {
		return err
	}
	defer noteTargetChange()
	return fs.WriteFile(path, data, mode)
}

func ReadDir(path string) ([]os.DirEntry, error) {
	fs, err := targetFS()
	if err != nil {
		return nil, err
	}
	return fs.ReadDir(path)
}

func Stat(path string) (os.FileInfo, error) {
	fs, err := targetFS()
	if err != nil {
		return nil, err
	}
	return fs.Stat(path)
}

// Exists reports whether path exists on the target, following symlinks. A name
// the local file system rejects, such as "*.example.com.conf" on Windows, is
// reported as missing rather than as an error (issue #2067).
func Exists(path string) (bool, error) {
	_, err := Stat(path)
	if err == nil {
		return true, nil
	}
	if helper.IsNonexistentPathError(err) {
		return false, nil
	}
	return false, err
}

// EntryExists reports whether any directory entry lives at path, including a
// dangling symlink. Exists follows symlinks and misses those, SymlinkExists
// misses regular files.
func EntryExists(path string) (bool, error) {
	_, err := Lstat(path)
	if err == nil {
		return true, nil
	}
	if helper.IsNonexistentPathError(err) {
		return false, nil
	}
	return false, err
}

func SymlinkExists(path string) (bool, error) {
	info, err := Lstat(path)
	if err == nil {
		return info.Mode()&os.ModeSymlink != 0, nil
	}
	if helper.IsNonexistentPathError(err) {
		return false, nil
	}
	return false, err
}

func Lstat(path string) (os.FileInfo, error) {
	fs, err := targetFS()
	if err != nil {
		return nil, err
	}
	return fs.Lstat(path)
}

func Readlink(path string) (string, error) {
	fs, err := targetFS()
	if err != nil {
		return "", err
	}
	return fs.Readlink(path)
}

func Symlink(oldname, newname string) error {
	fs, err := targetFS()
	if err != nil {
		return err
	}
	defer noteTargetChange()
	return fs.Symlink(oldname, newname)
}

func Remove(path string) error {
	fs, err := targetFS()
	if err != nil {
		return err
	}
	defer noteTargetChange()
	return fs.Remove(path)
}

func RemoveAll(path string) error {
	fs, err := targetFS()
	if err != nil {
		return err
	}
	defer noteTargetChange()
	return fs.RemoveAll(path)
}

func Rename(oldpath, newpath string) error {
	fs, err := targetFS()
	if err != nil {
		return err
	}
	defer noteTargetChange()
	return fs.Rename(oldpath, newpath)
}

func Mkdir(path string, mode os.FileMode) error {
	fs, err := targetFS()
	if err != nil {
		return err
	}
	defer noteTargetChange()
	return fs.Mkdir(path, mode)
}

func MkdirAll(path string, mode os.FileMode) error {
	fs, err := targetFS()
	if err != nil {
		return err
	}
	defer noteTargetChange()
	return fs.MkdirAll(path, mode)
}

func Open(path string) (targetFile, error) {
	fs, err := targetFS()
	if err != nil {
		return nil, err
	}
	return fs.Open(path)
}

func OpenFile(path string, flag int, mode os.FileMode) (targetFile, error) {
	fs, err := targetFS()
	if err != nil {
		return nil, err
	}
	if flag&(os.O_WRONLY|os.O_RDWR|os.O_CREATE|os.O_TRUNC|os.O_APPEND) != 0 {
		defer noteTargetChange()
	}
	return fs.OpenFile(path, flag, mode)
}

func Chown(path string, uid, gid int) error {
	fs, err := targetFS()
	if err != nil {
		return err
	}
	defer noteTargetChange()
	return fs.Chown(path, uid, gid)
}

func Chmod(path string, mode os.FileMode) error {
	fs, err := targetFS()
	if err != nil {
		return err
	}
	defer noteTargetChange()
	return fs.Chmod(path, mode)
}

func Chtimes(path string, atime, mtime time.Time) error {
	fs, err := targetFS()
	if err != nil {
		return err
	}
	defer noteTargetChange()
	return fs.Chtimes(path, atime, mtime)
}

func Glob(pattern string) ([]string, error) {
	fs, err := targetFS()
	if err != nil {
		return nil, err
	}
	return fs.Glob(pattern)
}

func EvalSymlinks(path string) (string, error) {
	fs, err := targetFS()
	if err != nil {
		return "", err
	}
	return fs.EvalSymlinks(path)
}
