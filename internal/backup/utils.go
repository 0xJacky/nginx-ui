package backup

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/uozi-tech/cosy"
	"github.com/uozi-tech/cosy/logger"
)

// ValidatePathAccess validates if a given path is within the granted access paths.
// This function ensures that all backup read/write operations are restricted to
// authorized directories only, preventing unauthorized file system access.
//
// Parameters:
//   - path: The file system path to validate
//
// Returns:
//   - error: CosyError if path is not allowed, nil if path is valid
func ValidatePathAccess(path string) error {
	if path == "" {
		return cosy.WrapErrorWithParams(ErrInvalidPath, "path cannot be empty")
	}

	// Clean the path to resolve any relative components like ".." or "."
	cleanPath := filepath.Clean(path)

	// Check if the path is within any of the granted access paths
	for _, allowedPath := range settings.BackupSettings.GrantedAccessPath {
		if allowedPath == "" {
			continue
		}

		// Clean the allowed path as well for consistent comparison
		cleanAllowedPath := filepath.Clean(allowedPath)

		// Special case: if allowed path is root directory, allow all paths
		if cleanAllowedPath == string(filepath.Separator) {
			return nil
		}

		// Check if the path is within the allowed path
		if strings.HasPrefix(cleanPath, cleanAllowedPath) {
			// Ensure it's actually a subdirectory or the same directory
			// This prevents "/tmp" from matching "/tmpfoo"
			if cleanPath == cleanAllowedPath || strings.HasPrefix(cleanPath, cleanAllowedPath+string(filepath.Separator)) {
				return nil
			}
		}
	}

	return cosy.WrapErrorWithParams(ErrPathNotInGrantedAccess, cleanPath)
}

// ValidateBackupPath validates the backup source path for custom directory backups.
// This function checks if the source directory exists and is accessible, and
// that the directory it leads to is within the granted access paths.
//
// Parameters:
//   - path: The backup source path to validate
//
// Returns:
//   - error: CosyError if validation fails, nil if path is valid
func ValidateBackupPath(path string) error {
	_, err := resolveBackupPath(path)
	return err
}

// resolveBackupPath validates path like ValidateBackupPath and returns the real
// location of the directory, which is the one to archive.
func resolveBackupPath(path string) (string, error) {
	// First check if path is in granted access paths
	if err := ValidatePathAccess(path); err != nil {
		return "", err
	}
	path = filepath.Clean(path)

	// Check if the path exists and is a directory
	info, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "", cosy.WrapErrorWithParams(ErrBackupPathNotExist, path)
		}
		return "", cosy.WrapErrorWithParams(ErrBackupPathAccess, path, err.Error())
	}

	if !info.IsDir() {
		return "", cosy.WrapErrorWithParams(ErrBackupPathNotDirectory, path)
	}

	location, err := realLocation(path)
	if err != nil {
		logger.Errorf("Failed to resolve backup path %s: %v", path, err)
		return "", cosy.WrapErrorWithParams(ErrBackupPathAccess, path, errorCause(err))
	}
	if err := validateLocationAccess(path, location); err != nil {
		return "", err
	}
	return location, nil
}

// errorCause describes err without the path it is about, which may be a
// directory that the links of a configured path lead to.
func errorCause(err error) string {
	if pathErr, ok := errors.AsType[*fs.PathError](err); ok {
		err = pathErr.Err
	}
	return err.Error()
}

// validateLocationAccess checks that location, where path really leads, is
// within the granted access paths. Only the log names the location.
func validateLocationAccess(path, location string) error {
	if isGrantedLocation(location) {
		return nil
	}
	logger.Errorf("Backup path %s leads to %s, which is not in the granted access paths", path, location)
	return cosy.WrapErrorWithParams(ErrPathNotInGrantedAccess, path)
}

// isGrantedLocation reports whether location, a result of realLocation or
// plannedLocation, is within a granted access path. A granted path may be a
// link as well, and may not exist yet.
func isGrantedLocation(location string) bool {
	return slices.ContainsFunc(settings.BackupSettings.GrantedAccessPath, func(allowedPath string) bool {
		if allowedPath == "" {
			return false
		}
		if filepath.Clean(allowedPath) == string(filepath.Separator) {
			return true
		}
		allowed, err := plannedLocation(allowedPath)
		if err != nil {
			return false
		}
		return isPathWithin(location, allowed) || isBelowSameDirectory(location, allowed)
	})
}

// isBelowSameDirectory reports whether location is dir or is below it when one
// directory can have several names without a link: a Windows volume may have a
// drive letter and a mount folder, and macOS usually ignores letter case.
func isBelowSameDirectory(location, dir string) bool {
	if runtime.GOOS != "windows" && runtime.GOOS != "darwin" {
		return false
	}
	info, err := os.Stat(dir)
	if err != nil {
		return false
	}
	for {
		if current, err := os.Stat(location); err == nil && os.SameFile(current, info) {
			return true
		}
		parent := filepath.Dir(location)
		if parent == location {
			return false
		}
		location = parent
	}
}

// maxPathLinks bounds the links realLocation follows, like EvalSymlinks does.
const maxPathLinks = 255

// realLocation returns the absolute path of an existing file or directory
// without links in any of its elements. Unlike filepath.EvalSymlinks, it also
// follows the junctions and mount folders of Windows.
func realLocation(path string) (string, error) {
	return resolveLocation(path, false)
}

// plannedLocation is realLocation for a path whose last elements may not exist
// yet. It returns where they would be created.
func plannedLocation(path string) (string, error) {
	return resolveLocation(path, true)
}

func resolveLocation(path string, allowMissing bool) (string, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	location, pending := splitPathRoot(absolute)
	// missing holds the elements below location that do not exist.
	var missing []string
	links := 0
	for len(pending) > 0 {
		element := pending[0]
		pending = pending[1:]
		// location has no links, so its parent is the lexical one. Join would
		// be wrong for a ".." that follows a link.
		if element == ".." {
			if len(missing) > 0 {
				missing = missing[:len(missing)-1]
			} else {
				location = filepath.Dir(location)
			}
			continue
		}
		if len(missing) > 0 {
			missing = append(missing, element)
			continue
		}
		next := filepath.Join(location, element)
		info, err := os.Lstat(next)
		if allowMissing && os.IsNotExist(err) {
			missing = append(missing, element)
			continue
		}
		if err != nil {
			return "", err
		}
		// Junctions and mount folders are irregular. Other special directories
		// of Windows, such as those of cloud storage, are still directories.
		if info.IsDir() || info.Mode()&(os.ModeSymlink|os.ModeIrregular) == 0 {
			location = next
			continue
		}

		if links++; links > maxPathLinks {
			return "", errors.New("too many links")
		}
		target, err := os.Readlink(next)
		if err != nil {
			return "", err
		}
		// A target without a root continues from the directory of the link.
		root, elements := splitPathRoot(target)
		switch {
		case filepath.VolumeName(root) != "":
			location = root
		case root != "":
			location = filepath.VolumeName(location) + root
		}
		pending = slices.Concat(elements, pending)
	}

	// On Windows this gives the names their stored form, without 8.3 names.
	if normalized, err := filepath.EvalSymlinks(location); err == nil {
		location = normalized
	}
	return filepath.Join(append([]string{location}, missing...)...), nil
}

// splitPathRoot splits path into its root, which is empty for a relative path,
// and the elements below it.
func splitPathRoot(path string) (root string, elements []string) {
	root = filepath.VolumeName(path)
	rest := path[len(root):]
	if root != "" || (rest != "" && os.IsPathSeparator(rest[0])) {
		root += string(filepath.Separator)
	}
	for element := range strings.FieldsFuncSeq(rest, func(r rune) bool {
		return r < utf8.RuneSelf && os.IsPathSeparator(uint8(r))
	}) {
		if element != "." {
			elements = append(elements, element)
		}
	}
	return root, elements
}

// walkDirectory is filepath.Walk for a directory that may be a link itself,
// such as the "current" link of a deployment tool. Walk does not enter a root
// that is a link unless it ends in a separator. Links inside the tree are
// still reported as links.
func walkDirectory(dir string, fn filepath.WalkFunc) error {
	if dir != "" && !os.IsPathSeparator(dir[len(dir)-1]) {
		dir += string(filepath.Separator)
	}
	return filepath.Walk(dir, fn)
}

// ValidateStoragePath validates the storage destination path for backup files.
// This function ensures the storage directory exists or can be created, and
// that the directory it leads to is within the granted access paths.
//
// Parameters:
//   - path: The storage destination path to validate
//
// Returns:
//   - error: CosyError if validation fails, nil if path is valid
func ValidateStoragePath(path string) error {
	_, err := resolveStoragePath(path)
	return err
}

// resolveStoragePath validates path like ValidateStoragePath, creates the
// directory if needed and returns its real location, which is the one to store
// backups in.
func resolveStoragePath(path string) (string, error) {
	// First check if path is in granted access paths
	if err := ValidatePathAccess(path); err != nil {
		return "", err
	}
	path = filepath.Clean(path)

	location, err := plannedLocation(path)
	if err != nil {
		logger.Errorf("Failed to resolve storage path %s: %v", path, err)
		return "", cosy.WrapErrorWithParams(ErrStoragePathAccess, path, errorCause(err))
	}
	if err := validateLocationAccess(path, location); err != nil {
		return "", err
	}

	// This does nothing for an existing directory.
	if err := os.MkdirAll(location, 0755); err != nil {
		logger.Errorf("Failed to create storage directory %s: %v", location, err)
		return "", cosy.WrapErrorWithParams(ErrCreateStorageDir, path, errorCause(err))
	}
	return location, nil
}

// copyFile copies a file from source to destination with proper error handling.
// This function handles file copying operations used in backup processes.
//
// Parameters:
//   - src: Source file path
//   - dst: Destination file path
//
// Returns:
//   - error: Standard error if copy operation fails
func copyFile(src, dst string) error {
	// Open source file for reading
	source, err := os.Open(src)
	if err != nil {
		return err
	}
	defer source.Close()

	mode := os.FileMode(0o644)
	if info, statErr := source.Stat(); statErr == nil && info.Mode().Perm() != 0 {
		mode = info.Mode().Perm()
	}

	destination, err := os.OpenFile(dst, os.O_RDWR|os.O_CREATE|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	defer destination.Close()

	// Copy file content from source to destination
	_, err = io.Copy(destination, source)
	return err
}

// copyPrivateFile copies src to dst with owner-only permissions (0600) for
// backup staging.
func copyPrivateFile(src, dst string) error {
	source, err := os.Open(src)
	if err != nil {
		return err
	}
	defer source.Close()

	destination, err := os.OpenFile(dst, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	defer destination.Close()
	if runtime.GOOS != "windows" {
		_ = destination.Chmod(0o600)
	}

	_, err = io.Copy(destination, source)
	return err
}

// copyDirectory recursively copies a directory from source to destination.
// This function preserves file permissions and handles symbolic links properly.
//
// Parameters:
//   - src: Source directory path
//   - dst: Destination directory path
//
// Returns:
//   - error: CosyError if copy operation fails
func copyDirectory(src, dst string) error {
	// Verify source is a directory
	srcInfo, err := os.Stat(src)
	if err != nil {
		return err
	}
	if !srcInfo.IsDir() {
		return cosy.WrapErrorWithParams(ErrCopyNginxConfigDir, "%s is not a directory", src)
	}

	// Create destination directory with same permissions as source
	if err := os.MkdirAll(dst, 0755); err != nil {
		return err
	}

	// Walk through source directory and copy all contents
	return walkDirectory(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}

		// Calculate relative path from source root
		relPath, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if relPath == "." {
			return nil
		}

		// Construct target path
		targetPath := filepath.Join(dst, relPath)

		// Handle symbolic links by recreating them
		if info.Mode()&os.ModeSymlink != 0 {
			linkTarget, err := os.Readlink(path)
			if err != nil {
				return err
			}
			return os.Symlink(linkTarget, targetPath)
		}

		// Create directories with original permissions
		if info.IsDir() {
			return os.MkdirAll(targetPath, 0755)
		}

		// Copy regular files
		return copyFile(path, targetPath)
	})
}

// copyBackupDirectory stages an exported tree without copying live application
// sessions or SQLite sidecars. Restore and rollback use copyDirectory unchanged.
//
// With credentials, it leaves out the files that hold them and returns their
// slash-separated paths below src.
func copyBackupDirectory(credentials *credentialFiles, src, dst string) (withheld []string, err error) {
	srcInfo, err := os.Stat(src)
	if err != nil {
		return nil, err
	}
	if !srcInfo.IsDir() {
		return nil, cosy.WrapErrorWithParams(ErrCopyNginxConfigDir, "%s is not a directory", src)
	}
	if err := os.MkdirAll(dst, 0755); err != nil {
		return nil, err
	}
	snapshot := &backupDatabaseSnapshot{}
	defer snapshot.cleanup()
	err = walkDirectory(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if snapshot.containsDirectory(info) {
			return filepath.SkipDir
		}
		relPath, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if relPath == "." {
			return nil
		}
		sourcePath, skip, err := snapshot.source(path, info)
		if err != nil {
			return err
		}
		if skip {
			return nil
		}
		if credentials != nil && sourcePath == path {
			found, err := credentials.contains(path, info)
			if err != nil {
				return err
			}
			if found {
				logger.Infof("Left %s out of the backup: it holds credentials of this installation", path)
				withheld = append(withheld, filepath.ToSlash(relPath))
				return nil
			}
		}
		targetPath := filepath.Join(dst, relPath)
		if info.Mode()&os.ModeSymlink != 0 {
			linkTarget, err := os.Readlink(path)
			if err != nil {
				return err
			}
			return os.Symlink(linkTarget, targetPath)
		}
		if info.IsDir() {
			return os.MkdirAll(targetPath, 0755)
		}
		if sourcePath != path {
			return copyPrivateFile(sourcePath, targetPath)
		}
		return copyFile(sourcePath, targetPath)
	})
	return withheld, err
}
