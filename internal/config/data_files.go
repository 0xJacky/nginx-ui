package config

import (
	"bytes"
	"encoding/base64"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/0xJacky/Nginx-UI/settings"
	cosysettings "github.com/uozi-tech/cosy/settings"
)

const (
	minMasterCredentialMatchLength = 16
	maxBackupKeyContentSize        = 256
)

var (
	sqliteHeaderPrefix   = []byte("SQLite format 3\x00")
	sqliteWALMagicLE     = []byte{0x37, 0x7f, 0x06, 0x82}
	sqliteWALMagicBE     = []byte{0x37, 0x7f, 0x06, 0x83}
	iniSecretSettingLine = regexp.MustCompile(`(?im)^[ \t]*(?:JwtSecret|NodeSecret|Secret)[ \t]*=[ \t]*\S`)
	iniSectionLine       = regexp.MustCompile(`(?im)^[ \t]*\[(?:app|cluster|crypto|node|server)\][ \t]*$`)
)

// IsInstallationDataFile reports whether path or content belongs to Nginx UI's
// own data files (app.ini and copies of it, the application and inspection
// databases with their side files, backups and backup key files, the install
// secret, or the managed SSH host key). Service tokens may not read these
// files through the configuration API or MCP.
func IsInstallationDataFile(path string, content []byte) bool {
	if isInstallationDataFileName(path) {
		return true
	}
	if path != "" {
		if resolved, err := filepath.EvalSymlinks(path); err == nil && resolved != path {
			if isInstallationDataFileName(resolved) {
				return true
			}
		}
		if matchesInstallationDataFileIdentity(path) {
			return true
		}
	}
	return isInstallationDataContent(content)
}

func isInstallationDataFileName(path string) bool {
	if path == "" {
		return false
	}
	base := strings.ToLower(filepath.Base(filepath.Clean(path)))
	if base == "app.ini" || strings.HasPrefix(base, "app.ini.") {
		return true
	}
	if base == ".install_secret" {
		return true
	}
	if strings.HasSuffix(base, ".zip.key") {
		return true
	}
	if strings.HasSuffix(base, ".zip") &&
		(strings.HasPrefix(base, "nginx-ui-backup-") || strings.HasPrefix(base, "custom_dir_")) {
		return true
	}
	return false
}

func installationDataFilePaths() []string {
	var paths []string
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" {
			return
		}
		if !filepath.IsAbs(p) {
			if abs, err := filepath.Abs(p); err == nil {
				p = abs
			}
		}
		paths = append(paths, filepath.Clean(p))
	}
	addSQLite := func(dbPath string) {
		if strings.TrimSpace(dbPath) == "" || dbPath == ":memory:" || strings.HasPrefix(dbPath, "file:") {
			return
		}
		clean := filepath.Clean(dbPath)
		add(clean)
		for _, suffix := range []string{"-wal", "-shm", "-journal"} {
			add(clean + suffix)
		}
	}

	if cosysettings.ConfPath != "" {
		add(cosysettings.ConfPath)
		dataDir := filepath.Dir(cosysettings.ConfPath)
		addSQLite(filepath.Join(dataDir, settings.DatabaseSettings.GetName()+".db"))
		add(filepath.Join(dataDir, ".install_secret"))
		add(filepath.Join(dataDir, "known_hosts"))
	}
	addSQLite(settings.InspectSettings.GetDatabasePath())
	add(settings.DefaultHostPrivateKeyPath)
	if hostKey := settings.NginxSettings.GetHostPrivateKeyPath(); hostKey != settings.DefaultHostPrivateKeyPath {
		add(hostKey)
	}
	return paths
}

func matchesInstallationDataFileIdentity(path string) bool {
	cleanPath := filepath.Clean(path)
	resolvedPath, _ := filepath.EvalSymlinks(cleanPath)
	info, statErr := os.Stat(cleanPath)

	for _, target := range installationDataFilePaths() {
		if strings.EqualFold(cleanPath, target) {
			return true
		}
		if resolvedPath != "" && strings.EqualFold(resolvedPath, target) {
			return true
		}
		if resolvedTarget, err := filepath.EvalSymlinks(target); err == nil {
			if strings.EqualFold(cleanPath, resolvedTarget) ||
				(resolvedPath != "" && strings.EqualFold(resolvedPath, resolvedTarget)) {
				return true
			}
		}
		if statErr == nil {
			if targetInfo, err := os.Stat(target); err == nil && os.SameFile(info, targetInfo) {
				return true
			}
		}
	}
	if isLocalAutoBackupArchive(cleanPath, resolvedPath) {
		return true
	}
	return false
}

func isLocalAutoBackupArchive(cleanPath, resolvedPath string) bool {
	lower := strings.ToLower(cleanPath)
	if !strings.HasSuffix(lower, ".zip") && !strings.HasSuffix(lower, ".zip.key") {
		return false
	}
	for _, dir := range localAutoBackupStorageDirs() {
		cleanDir := filepath.Clean(dir)
		if isPathWithin(cleanPath, cleanDir) {
			return true
		}
		if resolvedPath != "" && isPathWithin(resolvedPath, cleanDir) {
			return true
		}
		if resolvedDir, err := filepath.EvalSymlinks(cleanDir); err == nil {
			if isPathWithin(cleanPath, resolvedDir) ||
				(resolvedPath != "" && isPathWithin(resolvedPath, resolvedDir)) {
				return true
			}
		}
	}
	return false
}

func isInstallationDataContent(content []byte) bool {
	if len(content) == 0 {
		return false
	}
	if bytes.HasPrefix(content, sqliteHeaderPrefix) ||
		bytes.HasPrefix(content, sqliteWALMagicLE) ||
		bytes.HasPrefix(content, sqliteWALMagicBE) {
		return true
	}
	if len(content) <= maxBackupKeyContentSize && isBackupKeyContent(content) {
		return true
	}

	master, node := settings.InstallationCredentialValues()
	for _, value := range master {
		if len(value) >= minMasterCredentialMatchLength && bytes.Contains(content, []byte(value)) {
			return true
		}
	}

	if iniSectionLine.Match(content) {
		for _, value := range slices.Concat(master, node) {
			if len(value) > 0 && bytes.Contains(content, []byte(value)) {
				return true
			}
		}
		if iniSecretSettingLine.Match(content) {
			return true
		}
	}
	return false
}

func isBackupKeyContent(content []byte) bool {
	encodedKey, encodedIV, found := strings.Cut(strings.TrimSpace(string(content)), ":")
	if !found {
		return false
	}
	key, keyErr := base64.StdEncoding.DecodeString(encodedKey)
	iv, ivErr := base64.StdEncoding.DecodeString(encodedIV)
	return keyErr == nil && ivErr == nil && len(key) == 32 && len(iv) == 16
}
