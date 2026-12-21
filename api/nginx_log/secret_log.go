package nginx_log

import (
	"bytes"
	"io"
	"os"
	"slices"

	"github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/internal/nginx_log"
	"github.com/0xJacky/Nginx-UI/internal/nginx_log/utils"
	"github.com/uozi-tech/cosy"
)

// secretLogHeadBytes bounds how much of a file is read to tell a key file
// from a log. Key files are far smaller, and a log is never read in full.
const secretLogHeadBytes = 1 << 20

// secretLogPrefixBytes is how much of the start of a followed file a feed
// keeps, to notice that the file was overwritten in place.
const secretLogPrefixBytes = 4 << 10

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

// followedHead judges what a feed reads from the head of a file, the part
// refuseSecretLog looks at, for a caller that may not read secrets. While the
// file is followed it can grow into its head or be overwritten in place, and
// nothing is opened, so nothing else checks it again.
type followedHead struct {
	// prefix is the start of the file as it was when the head was last read
	// in full, at most secretLogPrefixBytes of it.
	prefix []byte
}

// restart forgets the start of the file, which is read from its first byte
// again.
func (head *followedHead) restart() {
	head.prefix = nil
}

// checkRead is called once data was read at from, before any of it is sent.
// What the head holds in front of from is not read again, so the file has to
// start as it did when the head was judged. Otherwise the whole head is judged
// again: the file was overwritten in place.
func (head *followedHead) checkRead(file io.ReaderAt, from int64) error {
	if from == 0 || from >= secretLogHeadBytes {
		return nil
	}
	if int64(len(head.prefix)) >= min(from, secretLogPrefixBytes) {
		current := make([]byte, len(head.prefix))
		if n, _ := file.ReadAt(current, 0); n == len(current) && bytes.Equal(current, head.prefix) {
			return nil
		}
	}
	content, err := io.ReadAll(io.NewSectionReader(file, 0, secretLogHeadBytes))
	if err != nil {
		return err
	}
	if config.HasPrivateKeyLine(content) {
		return config.ErrSecretFileHiddenFromReadOnly
	}
	head.prefix = bytes.Clone(content[:min(len(content), secretLogPrefixBytes)])
	return nil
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
	}
	if err != nil {
		_ = file.Close()
		return nil, nil, err
	}
	return file, info, nil
}
