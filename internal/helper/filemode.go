package helper

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/uozi-tech/cosy/logger"
)

var sqliteSidecarSuffixes = []string{"-wal", "-shm", "-journal"}

// RestrictFileAccess removes group and other permission bits from an existing
// regular file, following a symlink to its target. Files that cannot be
// changed (for example, owned by another user or on a read-only mount) are
// left as they are with a warning so startup is never blocked. Windows does
// not have POSIX owner/group/other bits.
func RestrictFileAccess(path string) {
	if runtime.GOOS == "windows" || strings.TrimSpace(path) == "" {
		return
	}

	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return
	}

	perm := info.Mode().Perm()
	if perm&0o077 == 0 {
		return
	}

	if err := os.Chmod(path, perm&^0o077); err != nil {
		logger.Warnf("Failed to restrict the permissions of %s to the owner: %v", path, err)
	}
}

// RestrictSQLiteDatabaseAccess removes group and other permission bits from a
// SQLite database file and its WAL, SHM and journal side files. When dbPath is
// a symlink, both the link target and side files alongside either name are
// checked.
func RestrictSQLiteDatabaseAccess(dbPath string) {
	if runtime.GOOS == "windows" || !isLocalSQLitePath(dbPath) {
		return
	}

	bases := []string{filepath.Clean(dbPath)}
	if resolved, err := filepath.EvalSymlinks(dbPath); err == nil {
		resolved = filepath.Clean(resolved)
		if resolved != bases[0] {
			bases = append(bases, resolved)
		}
	}

	for _, base := range bases {
		RestrictFileAccess(base)
		for _, suffix := range sqliteSidecarSuffixes {
			RestrictFileAccess(base + suffix)
		}
	}
}

// EnsurePrivateSQLiteFile creates an empty owner-only database file when dbPath
// does not exist yet, and tightens permissions on an existing database and its
// side files. Creating the main file with mode 0600 before SQLite opens it
// causes SQLite to create its WAL, SHM and journal side files with the same
// owner-only mode. Failures are logged and do not abort startup.
func EnsurePrivateSQLiteFile(dbPath string) {
	if runtime.GOOS == "windows" || !isLocalSQLitePath(dbPath) {
		return
	}

	if _, err := os.Lstat(dbPath); os.IsNotExist(err) {
		if mkErr := os.MkdirAll(filepath.Dir(dbPath), 0o755); mkErr != nil {
			logger.Warnf("Failed to create directory for %s: %v", dbPath, mkErr)
		} else {
			file, createErr := os.OpenFile(dbPath, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
			if createErr == nil {
				_ = file.Close()
			} else if !os.IsExist(createErr) {
				logger.Warnf("Failed to create %s with owner-only permissions: %v", dbPath, createErr)
			}
		}
	}

	RestrictSQLiteDatabaseAccess(dbPath)
}

func isLocalSQLitePath(path string) bool {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" || trimmed == ":memory:" {
		return false
	}
	return !strings.HasPrefix(trimmed, "file:")
}
