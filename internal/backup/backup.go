package backup

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/version"
	"github.com/uozi-tech/cosy"
	"github.com/uozi-tech/cosy/logger"
)

// Constants for backup directory and file naming conventions
const (
	NginxUIDir     = "nginx-ui"     // Directory name for Nginx UI files in backup
	NginxDir       = "nginx"        // Directory name for Nginx config files in backup
	NginxUIZipName = "nginx-ui.zip" // Filename for Nginx UI archive within backup
	NginxZipName   = "nginx.zip"    // Filename for Nginx config archive within backup
)

// Result contains the complete results of a backup operation.
// This structure encapsulates all data needed to restore or verify a backup.
type Result struct {
	BackupContent []byte `json:"-"`       // Encrypted backup content as byte array (excluded from JSON)
	BackupName    string `json:"name"`    // Generated backup filename with timestamp
	AESKey        string `json:"aes_key"` // Base64 encoded AES encryption key
	AESIv         string `json:"aes_iv"`  // Base64 encoded AES initialization vector
}

// Backup creates a comprehensive backup of nginx-ui configuration, database files,
// and nginx configuration directory. The backup is compressed and encrypted for security.
//
// The backup process includes:
//  1. Creating temporary directories for staging files
//  2. Copying Nginx UI configuration and database files
//  3. Copying Nginx configuration directory
//  4. Creating individual ZIP archives for each component
//  5. Calculating cryptographic hashes for integrity verification
//  6. Encrypting all components with AES encryption
//  7. Creating final encrypted archive in memory
//
// Returns:
//   - BackupResult: Complete backup data including encrypted content and keys
//   - error: CosyError if any step of the backup process fails
func Backup() (Result, error) {
	return createBackup(false)
}

// BackupWithoutCredentials creates the same backup without the credentials of
// this installation in app.ini, and without the files in the Nginx
// configuration directory that hold them. The manifest names what was left out,
// and a restore keeps the current values and files. The credentials stored in the database stay encrypted with
// the secret that is left out.
func BackupWithoutCredentials() (Result, error) {
	return createBackup(true)
}

func createBackup(withoutCredentials bool) (Result, error) {
	// Generate timestamp for unique backup identification
	timestamp := time.Now().Format("20060102-150405")
	backupName := fmt.Sprintf("backup-%s.zip", timestamp)

	// Generate cryptographic keys for AES encryption
	key, err := GenerateAESKey()
	if err != nil {
		return Result{}, cosy.WrapErrorWithParams(ErrGenerateAESKey, err.Error())
	}

	iv, err := GenerateIV()
	if err != nil {
		return Result{}, cosy.WrapErrorWithParams(ErrGenerateIV, err.Error())
	}

	// Create temporary directory for staging backup files
	tempDir, err := os.MkdirTemp("", "nginx-ui-backup-*")
	if err != nil {
		return Result{}, cosy.WrapErrorWithParams(ErrCreateTempDir, err.Error())
	}
	defer os.RemoveAll(tempDir) // Ensure cleanup of temporary files

	// Create subdirectories for organizing backup components
	nginxUITempDir := filepath.Join(tempDir, NginxUIDir)
	nginxTempDir := filepath.Join(tempDir, NginxDir)
	if err := os.MkdirAll(nginxUITempDir, 0755); err != nil {
		return Result{}, cosy.WrapErrorWithParams(ErrCreateTempSubDir, err.Error())
	}
	if err := os.MkdirAll(nginxTempDir, 0755); err != nil {
		return Result{}, cosy.WrapErrorWithParams(ErrCreateTempSubDir, err.Error())
	}

	// Stage Nginx UI configuration and database files
	withheldSettings, err := backupNginxUIFiles(nginxUITempDir, withoutCredentials)
	if err != nil {
		return Result{}, cosy.WrapErrorWithParams(ErrBackupNginxUI, err.Error())
	}

	// Stage Nginx configuration files
	withheldFiles, err := backupNginxFiles(nginxTempDir, withoutCredentials)
	if err != nil {
		return Result{}, cosy.WrapErrorWithParams(ErrBackupNginx, err.Error())
	}

	// Create individual ZIP archives for each component
	nginxUIZipPath := filepath.Join(tempDir, NginxUIZipName)
	nginxZipPath := filepath.Join(tempDir, NginxZipName)

	// Compress Nginx UI files into archive
	if err := createZipArchive(nginxUIZipPath, nginxUITempDir); err != nil {
		return Result{}, cosy.WrapErrorWithParams(ErrCreateZipArchive, err.Error())
	}

	// Compress Nginx configuration files into archive
	if err := createZipArchive(nginxZipPath, nginxTempDir); err != nil {
		return Result{}, cosy.WrapErrorWithParams(ErrCreateZipArchive, err.Error())
	}

	// Encrypt all backup components for security
	if err := encryptFile(nginxUIZipPath, key, iv); err != nil {
		return Result{}, cosy.WrapErrorWithParams(ErrEncryptNginxUIDir, err.Error())
	}

	if err := encryptFile(nginxZipPath, key, iv); err != nil {
		return Result{}, cosy.WrapErrorWithParams(ErrEncryptNginxDir, err.Error())
	}

	nginxUIHash, err := calculateFileHash(nginxUIZipPath)
	if err != nil {
		return Result{}, cosy.WrapErrorWithParams(ErrCalculateHash, err.Error())
	}

	nginxHash, err := calculateFileHash(nginxZipPath)
	if err != nil {
		return Result{}, cosy.WrapErrorWithParams(ErrCalculateHash, err.Error())
	}

	nginxUIStat, err := os.Stat(nginxUIZipPath)
	if err != nil {
		return Result{}, cosy.WrapErrorWithParams(ErrReadFile, err.Error())
	}

	nginxStat, err := os.Stat(nginxZipPath)
	if err != nil {
		return Result{}, cosy.WrapErrorWithParams(ErrReadFile, err.Error())
	}

	versionInfo := version.GetVersionInfo()
	manifest := newManifest(timestamp, versionInfo.Version, []ManifestEntry{
		{
			Name:   NginxUIZipName,
			SHA256: nginxUIHash,
			Size:   nginxUIStat.Size(),
		},
		{
			Name:   NginxZipName,
			SHA256: nginxHash,
			Size:   nginxStat.Size(),
		},
	})

	if len(withheldSettings) > 0 {
		manifest.Schema = manifestSchemaWithheldSettings
		manifest.WithheldSettings = withheldSettings
		manifest.WithheldFiles = withheldFiles
	}

	if err := writeManifestFiles(tempDir, manifest, key); err != nil {
		return Result{}, err
	}

	// Clean up unencrypted directories to prevent duplication in final archive
	if err := os.RemoveAll(nginxUITempDir); err != nil {
		return Result{}, cosy.WrapErrorWithParams(ErrCleanupTempDir, err.Error())
	}
	if err := os.RemoveAll(nginxTempDir); err != nil {
		return Result{}, cosy.WrapErrorWithParams(ErrCleanupTempDir, err.Error())
	}

	// Create final encrypted backup archive in memory
	var buffer bytes.Buffer
	if err := createZipArchiveToBuffer(&buffer, tempDir); err != nil {
		return Result{}, cosy.WrapErrorWithParams(ErrCreateZipArchive, err.Error())
	}

	// Encode encryption keys as base64 for safe transmission/storage
	keyBase64 := base64.StdEncoding.EncodeToString(key)
	ivBase64 := base64.StdEncoding.EncodeToString(iv)

	// Assemble final backup result
	result := Result{
		BackupContent: buffer.Bytes(),
		BackupName:    backupName,
		AESKey:        keyBase64,
		AESIv:         ivBase64,
	}

	logger.Infof("Backup created successfully: %s (size: %d bytes)", backupName, len(buffer.Bytes()))
	return result, nil
}
