package config

import (
	"sync/atomic"

	"github.com/0xJacky/Nginx-UI/internal/nginx_log/utils"
)

// LogFileMatcher tells whether the file at a path is a log.
type LogFileMatcher func(path string) bool

var newLogFileMatcher atomic.Pointer[func() LogFileMatcher]

// SetLogFileMatcher installs the rule for logs. create runs once for each
// request and returns the matcher for its files. The package that knows the
// logs sets it when it is loaded; without it a log is known by its name.
func SetLogFileMatcher(create func() LogFileMatcher) {
	newLogFileMatcher.Store(&create)
}

// logFileMatcher returns the matcher for one request. A read-only caller does
// not get a log below the configuration directory: its lines can hold
// credentials, which the log feed redacts and the configuration reads do not.
func logFileMatcher() LogFileMatcher {
	if create := newLogFileMatcher.Load(); create != nil {
		return (*create)()
	}
	return utils.HasLogFileName
}

// IsWithheldFile reports whether a configuration read withholds a file from a
// read-only caller: a secret file, see IsSecretFile, or a log.
func IsWithheldFile(path string, content []byte) bool {
	return logFileMatcher()(path) || IsSecretFile(path, content, SecretFileReferences())
}
