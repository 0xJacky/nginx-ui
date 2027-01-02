package backup

import (
	"os"
	"path/filepath"

	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/uozi-tech/cosy"
	"github.com/uozi-tech/cosy/logger"
	cosysettings "github.com/uozi-tech/cosy/settings"
)

// backupNginxUIFiles backs up the nginx-ui configuration and database files.
// It returns the names of the settings it left out of the configuration.
func backupNginxUIFiles(destDir string, withoutCredentials bool) (withheldSettings []string, err error) {
	// Get config file path
	configPath := cosysettings.ConfPath
	if configPath == "" {
		return nil, ErrConfigPathEmpty
	}

	// Always save the config file as app.ini, regardless of its original name
	destConfigPath := filepath.Join(destDir, "app.ini")
	if withoutCredentials {
		var content []byte
		content, withheldSettings, err = settings.WithoutInstallationCredentials(configPath)
		if err == nil {
			err = os.WriteFile(destConfigPath, content, 0o600)
		}
	} else {
		err = copyPrivateFile(configPath, destConfigPath)
	}
	if err != nil {
		return nil, cosy.WrapErrorWithParams(ErrCopyConfigFile, err.Error())
	}

	// Snapshot through SQLite rather than copying the live file: committed WAL
	// pages belong in the backup, while reusable login sessions do not.
	dbPath := applicationDatabasePath()
	if _, err := os.Stat(dbPath); err == nil {
		destDBPath := filepath.Join(destDir, filepath.Base(dbPath))
		if err := snapshotBackupDatabase(dbPath, destDBPath); err != nil {
			return nil, cosy.WrapErrorWithParams(ErrCopyDBFile, err.Error())
		}
	} else if os.IsNotExist(err) {
		logger.Warn("Database file not found: %s", dbPath)
	} else {
		return nil, cosy.WrapErrorWithParams(ErrCopyDBFile, err.Error())
	}

	return withheldSettings, nil
}

// backupNginxFiles backs up the nginx configuration directory. It returns the
// paths of the files it left out.
func backupNginxFiles(destDir string, withoutCredentials bool) (withheldFiles []string, err error) {
	// Get nginx config directory
	nginxConfigDir := nginx.GetConfPath()
	if nginxConfigDir == "" {
		return nil, ErrNginxConfigDirEmpty
	}
	var credentials *credentialFiles
	if withoutCredentials {
		credentials = newNginxCredentialFiles()
	}

	// Copy nginx config directory
	withheldFiles, err = copyBackupDirectory(credentials, nginxConfigDir, destDir)
	if err != nil {
		return nil, cosy.WrapErrorWithParams(ErrCopyNginxConfigDir, err.Error())
	}

	return withheldFiles, nil
}
