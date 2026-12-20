package nginx_log

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/internal/nginx_log/sink"
	"github.com/0xJacky/Nginx-UI/internal/nginx_log/utils"
	"github.com/uozi-tech/cosy"
)

// openLogAttempts bounds how often OpenLogFile starts over because the log, or
// a link on the way to it, was replaced while it was being opened.
const openLogAttempts = 3

// errLogFileReplaced reports that the path led to another file once the log
// was open. Like a missing log, it may be there at the next attempt.
var errLogFileReplaced = fmt.Errorf("log file was replaced while it was opened: %w", os.ErrNotExist)

// OpenLogFile opens the local log at logPath and returns it with the name it
// has once every symlink is followed. The rule is the one of
// utils.IsValidLogPath, a regular file in an allowed directory, but that
// function remembers its verdict on a path, which may lead elsewhere by now.
// A log that is missing, or replaced at every attempt, is reported as
// os.ErrNotExist.
//
// The path can also change while the log is opened, so what counts is the
// opened file: it is only returned when it is the file an allowed directory
// holds under the resolved name.
func OpenLogFile(logPath string) (file *os.File, resolved string, err error) {
	for range openLogAttempts {
		file, resolved, err = openLogFile(logPath)
		// The path and the allowed directories are resolved one after the
		// other, so a link switched in between looks like a refusal.
		if !errors.Is(err, errLogFileReplaced) && !errors.Is(err, ErrLogPathIsNotUnderTheLogDirWhiteList) {
			break
		}
	}
	return file, resolved, err
}

func openLogFile(logPath string) (*os.File, string, error) {
	resolved, err := resolveLocalPath(logPath)
	if err != nil {
		return nil, "", err
	}
	entries := allowedEntries(resolved)
	if len(entries) == 0 {
		return nil, "", ErrLogPathIsNotUnderTheLogDirWhiteList
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return nil, "", err
	}
	if !info.Mode().IsRegular() {
		return nil, "", cosy.WrapErrorWithParams(ErrLogFileNotRegular, logPath)
	}

	file, err := sink.OpenLog(resolved)
	if err != nil {
		return nil, "", err
	}
	if err = checkOpenLogFile(file, entries); err != nil {
		_ = file.Close()
		return nil, "", err
	}
	return file, resolved, nil
}

// resolveLocalPath returns the absolute name of an existing file without any
// symlink. path is not cleaned before, as ".." behind a symlink leads to the
// parent of its target.
func resolveLocalPath(path string) (string, error) {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil || filepath.IsAbs(resolved) {
		return resolved, err
	}
	if resolved, err = filepath.Abs(resolved); err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(resolved)
}

// logEntry is a file by its name below an allowed directory. The name is "."
// when the allow list names the file itself.
type logEntry struct{ dir, name string }

// allowedEntries returns every way an allowed directory covers path, a name
// without symlinks.
func allowedEntries(path string) (entries []logEntry) {
	for _, dir := range utils.LogDirWhiteList() {
		// The same rule as everywhere else, by which "/" covers nothing.
		if !nginx.IsUnderDirectory(path, dir) {
			continue
		}
		// Abs gives an empty entry the meaning IsValidLogPath sees in it.
		dir, err := filepath.Abs(dir)
		if err != nil {
			continue
		}
		if dir, err = filepath.EvalSymlinks(dir); err != nil {
			continue
		}
		if name, err := filepath.Rel(dir, path); err == nil && filepath.IsLocal(name) {
			entries = append(entries, logEntry{dir, name})
		}
	}
	return entries
}

// lstat looks up the entry without leaving its directory, also when one on the
// way is replaced by a symlink meanwhile.
func (entry logEntry) lstat() (os.FileInfo, error) {
	if filepath.Base(entry.name) == entry.name {
		return os.Lstat(filepath.Join(entry.dir, entry.name))
	}
	return lstatBelow(entry.dir, entry.name)
}

// checkOpenLogFile reports whether file is the one that an entry names.
func checkOpenLogFile(file *os.File, entries []logEntry) error {
	opened, err := file.Stat()
	if err != nil {
		return err
	}
	for _, entry := range entries {
		info, lstatErr := entry.lstat()
		if lstatErr == nil && opened.Mode().IsRegular() && os.SameFile(opened, info) {
			return nil
		}
		if lstatErr == nil || os.IsNotExist(lstatErr) {
			lstatErr = errLogFileReplaced
		}
		err = lstatErr
	}
	return err
}
