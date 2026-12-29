package config

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/query"
	"gorm.io/gen/field"
)

// directoryRange returns the bounds of the paths below dir: from <= path < to.
// A LIKE pattern would also match the siblings that share the prefix, such as
// app.conf for app, and takes "_" in a name as a wildcard. "0" is the character
// that follows "/".
func directoryRange(dir string) (from, to string) {
	dir = strings.TrimSuffix(dir, "/")
	return dir + "/", dir + "0"
}

// CleanupDatabaseRecords removes related database records after deletion
func CleanupDatabaseRecords(fullPath string, isDir bool) error {
	g := query.LLMSession
	q := query.Config
	b := query.ConfigBackup

	sessions, configs, backups := g.Path.Eq(fullPath), q.Filepath.Eq(fullPath), b.FilePath.Eq(fullPath)
	if isDir {
		from, to := directoryRange(fullPath)
		sessions = field.And(g.Path.Gte(from), g.Path.Lt(to))
		configs = field.And(q.Filepath.Gte(from), q.Filepath.Lt(to))
		backups = field.And(b.FilePath.Gte(from), b.FilePath.Lt(to))
	}

	if _, err := g.Where(sessions).Delete(); err != nil {
		return err
	}
	if _, err := q.Where(configs).Delete(); err != nil {
		return err
	}
	_, err := b.Where(backups).Delete()
	return err
}

// IsProtectedPath checks if the path is protected and should not be deleted
func IsProtectedPath(fullPath, name string) bool {
	// Get nginx main config file path
	nginxConfPath := nginx.GetConfEntryPath()
	if fullPath == nginxConfPath {
		return true
	}

	// Protected directory names
	protectedDirs := []string{
		"sites-enabled",
		"sites-available",
		"streams-enabled",
		"streams-available",
		"conf.d",
	}

	for _, protected := range protectedDirs {
		if name == protected || strings.HasSuffix(fullPath, "/"+protected) {
			return true
		}
	}

	return false
}

// ValidateDeletePath validates that the path is safe to delete
func ValidateDeletePath(fullPath string) error {
	nginxConfPath := nginx.GetConfPath()
	if !IsUnderNginxConfDir(fullPath, nginxConfPath) {
		return ErrDeletePathNotUnderNginxConfDir
	}
	if filepath.Clean(fullPath) == filepath.Clean(nginxConfPath) {
		return ErrCannotDeleteNginxConfDir
	}
	return nil
}

// IsUnderNginxConfDir checks if the given path is under nginx config directory
func IsUnderNginxConfDir(path, nginxConfPath string) bool {
	return nginx.IsUnderDirectory(path, nginxConfPath)
}

// CheckFileExists checks if file or directory exists and returns file info
func CheckFileExists(fullPath string) (os.FileInfo, error) {
	stat, err := nginx.Stat(fullPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, ErrFileNotFound
		}
		return nil, err
	}
	return stat, nil
}
