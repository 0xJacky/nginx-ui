package nginx_log

import (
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

// sessionLogPath resolves the log a feed follows. With withholdSecrets the
// caller may not read secret files, so a path that names one is refused.
func sessionLogPath(control *controlStruct, withholdSecrets bool) (string, error) {
	logPath, err := getLogPath(control)
	if err != nil || !withholdSecrets {
		return logPath, err
	}
	if err = refuseSecretLogFile(logPath); err != nil {
		return "", err
	}
	return logPath, nil
}

// refuseSecretLogFile refuses a file the log allowlist covers but that holds
// a secret: a private key, a password file or a file a secret directive
// names. The allowlist includes the nginx prefix, which is the configuration
// directory on common builds, and a feed can send a file from its first byte
// again once the file is replaced, as a renewed private key is.
//
// A missing file is refused as well. It could otherwise appear between this
// check and the moment the feed opens it.
func refuseSecretLogFile(path string) error {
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

	return refuseSecretLog(head, nil, path, resolved)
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

// recheckLogPath makes the checks of sessionLogPath again for a log that is
// about to be reopened, and returns the name it has once every symlink is
// followed. The verdict on the allow list is not taken from the cache, as the
// path may lead elsewhere by now.
func recheckLogPath(logPath string, withholdSecrets bool) (string, error) {
	resolved, err := nginx.EvalSymlinks(logPath)
	if err != nil {
		return "", err
	}
	if !utils.IsUnderLogDir(resolved) {
		return "", nginx_log.ErrLogPathIsNotUnderTheLogDirWhiteList
	}
	info, err := nginx.Stat(resolved)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", cosy.WrapErrorWithParams(nginx_log.ErrLogFileNotRegular, logPath)
	}
	if withholdSecrets {
		err = refuseSecretLogFile(resolved)
	}
	return resolved, err
}

// openLocalLog opens the log at logPath for a feed, at the first selection and
// again whenever the path leads to another file. The checks of sessionLogPath
// are made on the opened file, so one that takes the place of a checked log is
// not followed. A log that is missing is reported as os.ErrNotExist.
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
