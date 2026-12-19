package nginx_log

import (
	"io"
	"os"

	"github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/internal/nginx_log"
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

	// The content is judged by HasPrivateKeyLine only, so it is not passed on.
	if config.HasPrivateKeyLine(head) ||
		config.IsSecretFileContent(resolved, nil) ||
		config.IsSecretFile(path, nil, config.SecretFileReferences()) {
		return config.ErrSecretFileHiddenFromReadOnly
	}
	return nil
}
