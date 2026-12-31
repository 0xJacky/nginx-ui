package nginx_log

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"

	"github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/internal/nginx_log"
	"github.com/0xJacky/Nginx-UI/internal/nginx_log/utils"
	"github.com/uozi-tech/cosy"
	cosysettings "github.com/uozi-tech/cosy/settings"
)

// secretLogHeadBytes bounds how much of a file is read to tell a key file
// from a log. Key files are far smaller, and a log is never read in full.
const secretLogHeadBytes = 1 << 20

// secretLogTailBytes is how much of what it read last a feed keeps, to notice
// that the file was overwritten in place.
const secretLogTailBytes = 4 << 10

// refuseSecretLogFile refuses a file the log allowlist covers but that holds
// a secret: a private key, a password file or a file a secret directive
// names. The allowlist includes the nginx prefix, which is the configuration
// directory on common builds, and a feed can send a file from its first byte
// again once the file is replaced, as a renewed private key is. names are
// other names the file goes by.
//
// A missing file is refused as well. It could otherwise appear between this
// check and the moment the feed opens it.
func refuseSecretLogFile(path string, names ...string) error {
	file, err := nginx.Open(path)
	if os.IsNotExist(err) {
		return cosy.WrapErrorWithParams(nginx_log.ErrLogFileNotExists, path)
	}
	if err != nil {
		return err
	}
	head, err := io.ReadAll(io.LimitReader(file, secretLogHeadBytes))
	_ = file.Close()
	if err != nil {
		return err
	}

	resolved, err := nginx.EvalSymlinks(path)
	if err != nil {
		return err
	}

	return refuseSecretLog(head, nil, append(names, path, resolved)...)
}

// refuseSecretLog refuses a file that starts with head and goes by names when
// it holds a secret, see refuseSecretLogFile. opened describes the file when
// it is a local one that is open already.
func refuseSecretLog(head []byte, opened os.FileInfo, names ...string) error {
	references := config.SecretFileReferences()
	// The content is judged by HasPrivateKeyLine only, so it is not passed on.
	if config.HasPrivateKeyLine(head) || slices.ContainsFunc(slices.Compact(names), func(name string) bool {
		return config.IsSecretFile(name, nil, references) ||
			opened != nil && references.NamesOpenFile(name, opened)
	}) {
		return config.ErrSecretFileHiddenFromReadOnly
	}
	return nil
}

// ownLogName matches the files Nginx UI writes its own log to, and the backups
// rotation makes of them.
var ownLogName = regexp.MustCompile(`^(info|error)(-\d{4}-\d{2}-\d{2}T.+)?\.log(\.gz)?$`)

// isOwnLog reports whether opened belongs to the log of Nginx UI itself, which
// repeats every line a plugin writes: one of its log files, or the file its
// output was redirected to. An administrator may have placed either in a
// directory of the log allowlist.
func isOwnLog(opened os.FileInfo) bool {
	for _, output := range []*os.File{os.Stdout, os.Stderr} {
		if info, err := output.Stat(); err == nil && os.SameFile(info, opened) {
			return true
		}
	}
	dir := cosysettings.LogSettings.Dir
	if !cosysettings.LogSettings.EnableFileLog || dir == "" {
		return false
	}
	entries, _ := os.ReadDir(dir)
	return slices.ContainsFunc(entries, func(entry os.DirEntry) bool {
		if !ownLogName.MatchString(entry.Name()) {
			return false
		}
		own, err := os.Stat(filepath.Join(dir, entry.Name()))
		return err == nil && os.SameFile(own, opened)
	})
}

// followedHead judges what a feed reads from the head of a file, the part
// refuseSecretLog looks at, for a caller that may not read secrets. While the
// file is followed it can grow into its head or be overwritten in place, and
// nothing is opened, so nothing else checks it again. What is written wholly
// in front of the read position is never sent, so it is not judged either.
type followedHead struct {
	// tail is what was read last, at most secretLogTailBytes of it, which the
	// file holds in front of the read position unless it was overwritten.
	tail []byte
}

// restart forgets what was read, as the file is read from its first byte
// again.
func (head *followedHead) restart() {
	head.tail = nil
}

// checkRead is called once data was read at from, before any of it is sent.
// The head in front of from is not read again, and an overwrite that reaches
// from has replaced what the file holds right in front of it. So the file has
// to hold there what was read last, or the whole head is judged again. That
// goes on a little past the head, for an overwrite that starts in it.
func (head *followedHead) checkRead(file io.ReaderAt, from int64, data []byte) error {
	if from >= secretLogHeadBytes+secretLogTailBytes {
		return nil
	}
	if from > 0 && !head.holdsTail(file, from) {
		// The head, and on up to from, where the tail is taken from.
		content, err := io.ReadAll(io.NewSectionReader(file, 0, max(from, secretLogHeadBytes)))
		if err != nil {
			return err
		}
		if config.HasPrivateKeyLine(content[:min(len(content), secretLogHeadBytes)]) {
			return config.ErrSecretFileHiddenFromReadOnly
		}
		head.tail = nil
		if end := min(from, int64(len(content))); end > 0 {
			head.tail = bytes.Clone(content[max(0, end-secretLogTailBytes):end])
		}
	}
	head.tail = append(head.tail, data[max(0, len(data)-secretLogTailBytes):]...)
	if extra := len(head.tail) - secretLogTailBytes; extra > 0 {
		head.tail = append(head.tail[:0], head.tail[extra:]...)
	}
	return nil
}

// holdsTail reports whether the file holds in front of from what was read
// last, as far as it is known.
func (head *followedHead) holdsTail(file io.ReaderAt, from int64) bool {
	if int64(len(head.tail)) < min(from, secretLogTailBytes) {
		return false
	}
	current := make([]byte, len(head.tail))
	n, _ := file.ReadAt(current, from-int64(len(current)))
	return n == len(current) && bytes.Equal(current, head.tail)
}

// checkLine refuses a line that starts at start, in the head, with a private
// key label, as refuseSecretLog refuses a head with such a line.
func (head *followedHead) checkLine(start int64, line []byte) error {
	if start < secretLogHeadBytes && config.HasPrivateKeyLine(line) {
		return config.ErrSecretFileHiddenFromReadOnly
	}
	return nil
}

// checkRemoteLogPath makes the checks for a remote log that is selected or
// about to be opened again, and returns the name it has once every symlink is
// followed, and what it is. The verdict on the allow list is not taken from
// the cache getLogPath uses, as the path may lead elsewhere by now. A log that
// is missing is reported as os.ErrNotExist.
func checkRemoteLogPath(logPath string, withholdSecrets bool) (string, os.FileInfo, error) {
	resolved, err := nginx.EvalSymlinks(logPath)
	if err != nil {
		return "", nil, err
	}
	if !utils.IsUnderLogDir(resolved) {
		return "", nil, nginx_log.ErrLogPathIsNotUnderTheLogDirWhiteList
	}
	info, err := nginx.Stat(resolved)
	if err != nil {
		return "", nil, err
	}
	if !info.Mode().IsRegular() {
		return "", nil, cosy.WrapErrorWithParams(nginx_log.ErrLogFileNotRegular, logPath)
	}
	if withholdSecrets {
		if err = refuseSecretLogFile(resolved, logPath); err != nil {
			return "", nil, err
		}
	}
	return resolved, info, nil
}

// openLocalLog opens the log at logPath for a feed, at the first selection and
// again whenever the path leads to another file. The checks are made on the
// opened file, so one that takes the place of a checked log is not followed.
// A log that is missing is reported as os.ErrNotExist.
func openLocalLog(logPath string, withholdSecrets bool) (*os.File, os.FileInfo, error) {
	file, resolved, err := nginx_log.OpenLogFile(logPath)
	if err != nil {
		return nil, nil, err
	}
	info, err := file.Stat()
	if err == nil && withholdSecrets {
		var head []byte
		if head, err = io.ReadAll(io.NewSectionReader(file, 0, secretLogHeadBytes)); err == nil {
			err = refuseSecretLog(head, info, logPath, resolved)
		}
		if err == nil && isOwnLog(info) {
			err = config.ErrSecretFileHiddenFromReadOnly
		}
	}
	if err != nil {
		_ = file.Close()
		return nil, nil, err
	}
	return file, info, nil
}
