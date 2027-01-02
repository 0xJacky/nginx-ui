package config

import (
	"bytes"
	"encoding/base64"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/0xJacky/Nginx-UI/settings"
	cosysettings "github.com/uozi-tech/cosy/settings"
)

const (
	minMasterCredentialMatchLength = 16
	maxBackupKeyContentSize        = 256
	dataFileSnapshotTTL            = 2 * time.Second
)

type dataFileSnapshotFingerprint struct {
	confPath       string
	dbName         string
	inspectDB      string
	hostKeyPath    string
	defaultHostKey string
}

type dataFileSnapshot struct {
	fingerprint dataFileSnapshotFingerprint
	expiresAt   time.Time
	targetPaths []string
	targetInfos []os.FileInfo
	backupDirs  []string
}

var (
	dataFileSnapshotMu     sync.RWMutex
	cachedDataFileSnapshot *dataFileSnapshot
)

func currentDataFileFingerprint() dataFileSnapshotFingerprint {
	return dataFileSnapshotFingerprint{
		confPath:       cosysettings.ConfPath,
		dbName:         settings.DatabaseSettings.GetName(),
		inspectDB:      settings.InspectSettings.GetDatabasePath(),
		hostKeyPath:    settings.NginxSettings.GetHostPrivateKeyPath(),
		defaultHostKey: settings.DefaultHostPrivateKeyPath,
	}
}

func getDataFileSnapshot() *dataFileSnapshot {
	fp := currentDataFileFingerprint()
	now := time.Now()

	dataFileSnapshotMu.RLock()
	snap := cachedDataFileSnapshot
	dataFileSnapshotMu.RUnlock()
	if snap != nil && snap.fingerprint == fp && now.Before(snap.expiresAt) {
		return snap
	}

	dataFileSnapshotMu.Lock()
	defer dataFileSnapshotMu.Unlock()
	snap = cachedDataFileSnapshot
	if snap != nil && snap.fingerprint == fp && now.Before(snap.expiresAt) {
		return snap
	}
	snap = buildDataFileSnapshot(fp, now.Add(dataFileSnapshotTTL))
	cachedDataFileSnapshot = snap
	return snap
}

func buildDataFileSnapshot(fp dataFileSnapshotFingerprint, expiresAt time.Time) *dataFileSnapshot {
	snap := &dataFileSnapshot{
		fingerprint: fp,
		expiresAt:   expiresAt,
	}
	addTargetPath := func(p string) {
		if p == "" {
			return
		}
		if !slices.Contains(snap.targetPaths, p) {
			snap.targetPaths = append(snap.targetPaths, p)
		}
	}
	for _, target := range installationDataFilePaths() {
		addTargetPath(target)
		if resolved, err := filepath.EvalSymlinks(target); err == nil {
			addTargetPath(filepath.Clean(resolved))
		} else if resolvedDir, err := filepath.EvalSymlinks(filepath.Dir(target)); err == nil {
			addTargetPath(filepath.Join(filepath.Clean(resolvedDir), filepath.Base(target)))
		}
		if info, err := os.Stat(target); err == nil {
			snap.targetInfos = append(snap.targetInfos, info)
		}
	}
	addBackupDir := func(dir string) {
		if dir == "" {
			return
		}
		clean := filepath.Clean(dir)
		if !slices.Contains(snap.backupDirs, clean) {
			snap.backupDirs = append(snap.backupDirs, clean)
		}
	}
	for _, dir := range localAutoBackupStorageDirs() {
		addBackupDir(dir)
		if resolved, err := filepath.EvalSymlinks(dir); err == nil {
			addBackupDir(resolved)
		}
	}
	return snap
}

func (s *dataFileSnapshot) matchesPath(cleanPath, resolvedPath string) bool {
	for _, target := range s.targetPaths {
		if strings.EqualFold(cleanPath, target) ||
			(resolvedPath != "" && strings.EqualFold(resolvedPath, target)) {
			return true
		}
	}
	if len(s.targetInfos) > 0 {
		if info, err := os.Stat(cleanPath); err == nil {
			for _, targetInfo := range s.targetInfos {
				if os.SameFile(info, targetInfo) {
					return true
				}
			}
		}
	}
	if len(s.backupDirs) > 0 {
		hasBackupSuffix := func(p string) bool {
			lower := strings.ToLower(p)
			return strings.HasSuffix(lower, ".zip") || strings.HasSuffix(lower, ".zip.key")
		}
		if hasBackupSuffix(cleanPath) || (resolvedPath != "" && hasBackupSuffix(resolvedPath)) {
			for _, dir := range s.backupDirs {
				if isPathWithin(cleanPath, dir) ||
					(resolvedPath != "" && isPathWithin(resolvedPath, dir)) {
					return true
				}
			}
		}
	}
	return false
}

var (
	sqliteHeaderPrefix   = []byte("SQLite format 3\x00")
	sqliteWALMagicLE     = []byte{0x37, 0x7f, 0x06, 0x82}
	sqliteWALMagicBE     = []byte{0x37, 0x7f, 0x06, 0x83}
	iniSecretSettingLine = regexp.MustCompile(`(?im)^[ \t]*(?:JwtSecret|NodeSecret|Secret)[ \t]*=[ \t]*\S`)
	iniSectionLine       = regexp.MustCompile(`(?im)^[ \t]*\[(?:app|cluster|crypto|node|server)\][ \t\r]*$`)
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
		cleanPath := filepath.Clean(path)
		resolvedPath, _ := filepath.EvalSymlinks(cleanPath)
		if resolvedPath != "" && resolvedPath != cleanPath {
			if isInstallationDataFileName(resolvedPath) {
				return true
			}
		}
		if getDataFileSnapshot().matchesPath(cleanPath, resolvedPath) {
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
