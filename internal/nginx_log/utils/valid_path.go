package utils

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/cache"
	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/settings"
)

// IsValidLogPath checks if a log path is valid:
// 1. It must be a regular file or a symlink to a regular file
// 2. It must not point to a console or special device
// 3. It must be under the whitelist directories
func IsValidLogPath(logPath string) bool {

	// First check if the path is in the whitelist
	if !isLogPathUnderWhiteList(logPath) {
		return false
	}

	// Check if the path exists
	fileInfo, err := nginx.Lstat(logPath)
	if err != nil {
		// If the file doesn't exist, it might be created later
		// We'll assume it's valid for now
		return true
	}

	// If it's a symlink, follow it safely
	if fileInfo.Mode()&os.ModeSymlink != 0 {
		// Use EvalSymlinks to safely resolve the entire symlink chain
		// This function detects circular symlinks and returns an error
		resolvedPath, err := nginx.EvalSymlinks(logPath)
		if err != nil {
			return false
		}

		if !isLogPathUnderWhiteList(resolvedPath) {
			return false
		}

		// Check the resolved target file
		targetInfo, err := nginx.Stat(resolvedPath)
		if err != nil {
			return false
		}

		// Only accept regular files as targets
		result := targetInfo.Mode().IsRegular()
		return result
	}

	// For non-symlinks, just check if it's a regular file
	result := fileInfo.Mode().IsRegular()
	return result
}

// LogDirWhiteList returns the directories a log may be read from: the ones the
// settings name, those of the default logs and the nginx prefix.
func LogDirWhiteList() []string {
	dirs := append([]string{}, settings.NginxSettings.LogDirWhiteList...)
	for _, logPath := range []string{nginx.GetAccessLogPath(), nginx.GetErrorLogPath()} {
		if logPath != "" {
			dirs = append(dirs, filepath.Dir(logPath))
		}
	}
	if prefix := nginx.GetPrefix(); prefix != "" {
		dirs = append(dirs, prefix)
	}
	return dirs
}

// IsUnderLogDir reports whether path lies in one of LogDirWhiteList right now.
// IsValidLogPath remembers that verdict instead.
func IsUnderLogDir(path string) bool {
	return slices.ContainsFunc(LogDirWhiteList(), func(dir string) bool {
		return nginx.IsUnderDirectory(path, dir)
	})
}

// isLogPathUnderWhiteList checks if a log path is under one of the paths in LogDirWhiteList
func isLogPathUnderWhiteList(path string) bool {
	// The verdict depends on the symlinks of the target filesystem, so it is
	// kept only while the target and nginx-ui's writes to it stay the same.
	cacheKey := fmt.Sprintf("isLogPathUnderWhiteList:%d:%s", nginx.TargetGeneration(), path)
	res, ok := cache.Get(cacheKey)

	// If cached, return the result directly
	if ok {
		return res.(bool)
	}

	// Cache verdicts with a TTL so changes to the whitelist settings or the
	// default log paths take effect without a restart, and probe entries for
	// arbitrary request-supplied paths do not accumulate forever.
	const verdictTTL = 10 * time.Minute

	// Check if path is under any whitelist directory
	failuresBefore := nginx.TargetFailures()
	if IsUnderLogDir(path) {
		cache.Set(cacheKey, true, verdictTTL)
		return true
	}

	// Cache the negative result as well to avoid repeated checks, unless a
	// remote target left a check unanswered: the path is then refused only
	// until the target can be asked again.
	if nginx.TargetFailures() == failuresBefore {
		cache.Set(cacheKey, false, verdictTTL)
	}
	return false
}
