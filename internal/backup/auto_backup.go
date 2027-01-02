package backup

import (
	"context"
	"errors"
	"fmt"
	"os"
	pathpkg "path"
	"path/filepath"
	"strings"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/event"
	"github.com/0xJacky/Nginx-UI/internal/helper"
	"github.com/0xJacky/Nginx-UI/internal/notification"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/uozi-tech/cosy"
	"github.com/uozi-tech/cosy/logger"
)

// ExecutionResult contains the result of a backup execution
type ExecutionResult struct {
	FilePath string // Path to the created backup file
	KeyPath  string // Path to the encryption key file (if applicable)
}

// ExecuteAutoBackup executes an automatic backup task based on the configuration.
// This function handles all types of backup operations and manages the backup status
// throughout the execution process.
//
// Parameters:
//   - autoBackup: The auto backup configuration to execute
//
// Returns:
//   - error: CosyError if backup execution fails, nil if successful
func ExecuteAutoBackup(autoBackup *model.AutoBackup) (err error) {
	logger.Infof("Starting auto backup task: %s (ID: %d, Type: %s, Storage: %s)",
		autoBackup.GetName(), autoBackup.ID, autoBackup.BackupType, autoBackup.StorageType)
	defer func() { event.PublishBackupCompleted(autoBackup.GetName(), err == nil) }()

	// Validate storage configuration before starting backup
	storagePath, err := validateStorageConfiguration(autoBackup)
	if err != nil {
		logger.Errorf("Storage configuration validation failed for task %s: %v", autoBackup.Name, err)
		_ = updateBackupStatus(autoBackup.ID, model.BackupStatusFailed, err.Error())
		// Send validation failure notification
		notification.Error("Auto Backup Configuration Error",
			"Storage configuration validation failed for backup task %{backup_name}, error: %{error}",
			map[string]any{
				"backup_id":   autoBackup.ID,
				"backup_name": autoBackup.Name,
				"error":       err.Error(),
			},
		)
		return err
	}

	// Every later step works on the storage path that was checked. Messages to
	// users keep the one they configured.
	configuredPath := autoBackup.StoragePath
	run := *autoBackup
	run.StoragePath = storagePath
	autoBackup = &run

	// Update backup status to pending
	if err := updateBackupStatus(autoBackup.ID, model.BackupStatusPending, ""); err != nil {
		logger.Errorf("Failed to update backup status to pending: %v", err)
		return cosy.WrapErrorWithParams(ErrAutoBackupWriteFile, err.Error())
	}

	// Execute backup based on type
	result, backupErr := executeBackupByType(autoBackup)

	// Update backup status based on execution result
	now := time.Now()
	if backupErr != nil {
		logger.Errorf("Auto backup task %s failed: %v", autoBackup.Name, backupErr)
		backupErr = showConfiguredPathInError(backupErr, autoBackup, configuredPath)
		if updateErr := updateBackupStatusWithTime(autoBackup.ID, model.BackupStatusFailed, backupErr.Error(), &now); updateErr != nil {
			logger.Errorf("Failed to update backup status to failed: %v", updateErr)
		}
		// Send failure notification
		notification.Error("Auto Backup Failed",
			"Backup task %{backup_name} failed to execute, error: %{error}",
			map[string]any{
				"backup_id":   autoBackup.ID,
				"backup_name": autoBackup.Name,
				"error":       backupErr.Error(),
			},
		)
		return backupErr
	}

	// Handle storage upload based on storage type
	if uploadErr := handleBackupStorage(autoBackup, result); uploadErr != nil {
		logger.Errorf("Auto backup storage upload failed for task %s: %v", autoBackup.Name, uploadErr)
		if updateErr := updateBackupStatusWithTime(autoBackup.ID, model.BackupStatusFailed, uploadErr.Error(), &now); updateErr != nil {
			logger.Errorf("Failed to update backup status to failed: %v", updateErr)
		}
		// Send storage failure notification
		notification.Error("Auto Backup Storage Failed",
			"Backup task %{backup_name} failed during storage upload, error: %{error}",
			map[string]any{
				"backup_id":   autoBackup.ID,
				"backup_name": autoBackup.Name,
				"error":       uploadErr.Error(),
				"timestamp":   now,
			},
		)
		return uploadErr
	}

	// Apply the retention policy; deleting old backups never fails the new backup
	applyRetentionPolicy(autoBackup, result)

	logger.Infof("Auto backup task %s completed successfully, file: %s", autoBackup.Name, result.FilePath)
	if updateErr := updateBackupStatusWithTime(autoBackup.ID, model.BackupStatusSuccess, "", &now); updateErr != nil {
		logger.Errorf("Failed to update backup status to success: %v", updateErr)
	}

	// Send success notification
	notification.Success("Auto Backup Completed",
		"Backup task %{backup_name} completed successfully, file: %{file_path}",
		map[string]any{
			"backup_id":   autoBackup.ID,
			"backup_name": autoBackup.Name,
			"file_path":   showConfiguredPath(result.FilePath, autoBackup, configuredPath),
		},
	)

	return nil
}

// showConfiguredPath names the backup files of run in text by the configured
// storage path instead of the location it leads to. Other storage than local
// has no such location, so both are the same.
func showConfiguredPath(text string, run *model.AutoBackup, configured string) string {
	if run.StoragePath == configured {
		return text
	}
	prefix := autoBackupFilePrefix(run)
	return strings.ReplaceAll(text, filepath.Join(run.StoragePath, prefix), filepath.Join(configured, prefix))
}

// showConfiguredPathInError applies showConfiguredPath to the parameters of err.
func showConfiguredPathInError(err error, run *model.AutoBackup, configured string) error {
	cosyErr, ok := errors.AsType[*cosy.Error](err)
	if !ok {
		return err
	}
	shown := *cosyErr
	shown.Params = make([]string, len(cosyErr.Params))
	for i, param := range cosyErr.Params {
		shown.Params[i] = showConfiguredPath(param, run, configured)
	}
	return &shown
}

// executeBackupByType executes the backup operation based on the backup type.
// This function centralizes the backup type routing logic.
//
// Parameters:
//   - autoBackup: The auto backup configuration
//
// Returns:
//   - BackupExecutionResult: Result containing file paths
//   - error: CosyError if backup fails
func executeBackupByType(autoBackup *model.AutoBackup) (*ExecutionResult, error) {
	switch autoBackup.BackupType {
	case model.BackupTypeNginxAndNginxUI:
		return createEncryptedBackup(autoBackup)
	case model.BackupTypeCustomDir:
		return createCustomDirectoryBackup(autoBackup)
	default:
		return nil, cosy.WrapErrorWithParams(ErrAutoBackupUnsupportedType, string(autoBackup.BackupType))
	}
}

// createEncryptedBackup creates an encrypted backup for Nginx/Nginx UI configurations.
// This function handles all configuration backup types that require encryption.
//
// Parameters:
//   - autoBackup: The auto backup configuration
//   - backupPrefix: Prefix for the backup filename
//
// Returns:
//   - BackupExecutionResult: Result containing file paths
//   - error: CosyError if backup creation fails
func createEncryptedBackup(autoBackup *model.AutoBackup) (*ExecutionResult, error) {
	// Generate unique filename with timestamp
	filename := fmt.Sprintf("%s%d.zip", autoBackupFilePrefix(autoBackup), time.Now().Unix())

	// Determine output path based on storage type
	outputPath, err := buildAutoBackupOutputPath(autoBackup, filename)
	if err != nil {
		return nil, err
	}

	// Create backup using the main backup function
	backupResult, err := createBackup(autoBackup.OmitCredentials)
	if err != nil {
		return nil, cosy.WrapErrorWithParams(ErrBackupNginx, err.Error())
	}

	// Write encrypted backup content to file
	if err := writeBackupFile(outputPath, backupResult.BackupContent); err != nil {
		return nil, err
	}

	// Create and write encryption key file
	keyPath := outputPath + ".key"
	if err := writeKeyFile(keyPath, backupResult.AESKey, backupResult.AESIv); err != nil {
		return nil, err
	}

	return &ExecutionResult{
		FilePath: outputPath,
		KeyPath:  keyPath,
	}, nil
}

// createCustomDirectoryBackup creates an unencrypted backup of a custom directory.
// This function handles custom directory backups which are stored as plain ZIP files.
//
// Parameters:
//   - autoBackup: The auto backup configuration
//
// Returns:
//   - BackupExecutionResult: Result containing file paths
//   - error: CosyError if backup creation fails
func createCustomDirectoryBackup(autoBackup *model.AutoBackup) (*ExecutionResult, error) {
	// Validate that backup path is specified for custom directory backup
	if autoBackup.BackupPath == "" {
		return nil, ErrAutoBackupPathRequired
	}

	// Validate backup source path
	source, err := resolveBackupPath(autoBackup.BackupPath)
	if err != nil {
		return nil, err
	}

	// Generate unique filename with timestamp
	filename := fmt.Sprintf("%s%d.zip", autoBackupFilePrefix(autoBackup), time.Now().Unix())

	// Determine output path based on storage type
	outputPath, err := buildAutoBackupOutputPath(autoBackup, filename)
	if err != nil {
		return nil, err
	}

	// Create unencrypted ZIP archive of the custom directory
	var omitted *credentialFiles
	if autoBackup.OmitCredentials {
		omitted = newCredentialFiles()
	}
	if err := createZipArchiveWithout(omitted, outputPath, source); err != nil {
		return nil, cosy.WrapErrorWithParams(ErrCreateZipArchive, err.Error())
	}

	return &ExecutionResult{
		FilePath: outputPath,
		KeyPath:  "", // No key file for unencrypted backups
	}, nil
}

// writeBackupFile writes backup content to the specified file path with proper permissions.
// This function ensures backup files are created with secure permissions.
//
// Parameters:
//   - filePath: Destination file path
//   - content: Backup content to write
//
// Returns:
//   - error: CosyError if file writing fails
func writeBackupFile(filePath string, content []byte) error {
	if err := os.WriteFile(filePath, content, 0o600); err != nil {
		return cosy.WrapErrorWithParams(ErrAutoBackupWriteFile, err.Error())
	}
	helper.RestrictFileAccess(filePath)
	return nil
}

// writeKeyFile writes encryption key information to a key file.
// This function creates a key file containing AES key and IV for encrypted backups.
//
// Parameters:
//   - keyPath: Path for the key file
//   - aesKey: Base64 encoded AES key
//   - aesIv: Base64 encoded AES initialization vector
//
// Returns:
//   - error: CosyError if key file writing fails
func writeKeyFile(keyPath, aesKey, aesIv string) error {
	keyContent := fmt.Sprintf("%s:%s", aesKey, aesIv)
	if err := os.WriteFile(keyPath, []byte(keyContent), 0o600); err != nil {
		return cosy.WrapErrorWithParams(ErrAutoBackupWriteKeyFile, err.Error())
	}
	helper.RestrictFileAccess(keyPath)
	return nil
}

// RestrictLocalBackupFiles removes group and other access from existing local
// backup archives and key files written by configured auto-backup tasks.
// Failures are logged and never stop startup. It does not check the granted
// access paths, so that files of earlier settings become private as well.
func RestrictLocalBackupFiles() {
	if query.AutoBackup == nil {
		return
	}
	tasks, err := query.AutoBackup.Where(query.AutoBackup.StorageType.Eq(string(model.StorageTypeLocal))).Find()
	if err != nil {
		logger.Warnf("Failed to list local auto-backup tasks when tightening file permissions: %v", err)
		return
	}
	for _, task := range tasks {
		dir := strings.TrimSpace(task.StoragePath)
		if dir == "" {
			continue
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			if !os.IsNotExist(err) {
				logger.Warnf("Failed to read backup storage directory %s: %v", dir, err)
			}
			continue
		}
		pattern := autoBackupFilePattern(task)
		for _, entry := range entries {
			if entry.IsDir() || !pattern.MatchString(entry.Name()) {
				continue
			}
			helper.RestrictFileAccess(filepath.Join(dir, entry.Name()))
		}
	}
}

func buildAutoBackupOutputPath(autoBackup *model.AutoBackup, filename string) (string, error) {
	baseDir := autoBackup.StoragePath
	// Remote storage uploads from a temporary copy that is removed afterwards.
	if autoBackup.StorageType == model.StorageTypeS3 || autoBackup.IsPluginStorage() {
		baseDir = os.TempDir()
	}

	return resolveAutoBackupOutputPath(baseDir, filename)
}

func resolveAutoBackupOutputPath(baseDir, filename string) (string, error) {
	if strings.TrimSpace(baseDir) == "" {
		return "", cosy.WrapErrorWithParams(ErrInvalidPath, "storage path cannot be empty")
	}

	if err := validateAutoBackupFilename(filename); err != nil {
		return "", err
	}

	cleanBaseDir := filepath.Clean(baseDir)
	outputPath := filepath.Join(cleanBaseDir, filename)

	baseDirAbs, err := filepath.Abs(cleanBaseDir)
	if err != nil {
		return "", cosy.WrapErrorWithParams(ErrInvalidPath, fmt.Sprintf("cannot resolve storage path %s: %v", baseDir, err))
	}

	outputPathAbs, err := filepath.Abs(outputPath)
	if err != nil {
		return "", cosy.WrapErrorWithParams(ErrInvalidPath, fmt.Sprintf("cannot resolve backup path %s: %v", outputPath, err))
	}

	if !isPathInsideBaseDir(baseDirAbs, outputPathAbs) {
		return "", cosy.WrapErrorWithParams(ErrAutoBackupInvalidFilename,
			fmt.Sprintf("backup path %s is outside storage path %s", outputPathAbs, baseDirAbs))
	}

	return outputPath, nil
}

func validateAutoBackupName(name string) error {
	filenamePart := strings.ReplaceAll(strings.TrimSpace(name), " ", "_")
	if filenamePart == "" {
		return cosy.WrapErrorWithParams(ErrAutoBackupInvalidFilename, "name cannot be empty")
	}

	return validateAutoBackupFilename(filenamePart)
}

func validateAutoBackupFilename(filename string) error {
	if strings.TrimSpace(filename) == "" {
		return cosy.WrapErrorWithParams(ErrAutoBackupInvalidFilename, "filename cannot be empty")
	}
	if filename == "." {
		return cosy.WrapErrorWithParams(ErrAutoBackupInvalidFilename, "filename cannot be current directory")
	}
	if filename != strings.TrimSpace(filename) {
		return cosy.WrapErrorWithParams(ErrAutoBackupInvalidFilename, "filename contains leading or trailing whitespace")
	}
	if strings.Contains(filename, "\x00") {
		return cosy.WrapErrorWithParams(ErrAutoBackupInvalidFilename, "filename contains null byte")
	}
	if filepath.IsAbs(filename) || pathpkg.IsAbs(filename) {
		return cosy.WrapErrorWithParams(ErrAutoBackupInvalidFilename, "filename must be relative")
	}
	if hasWindowsDrivePrefix(filename) {
		return cosy.WrapErrorWithParams(ErrAutoBackupInvalidFilename, "filename contains Windows drive prefix")
	}
	if strings.HasPrefix(filename, `\\`) {
		return cosy.WrapErrorWithParams(ErrAutoBackupInvalidFilename, "filename contains Windows UNC prefix")
	}
	if strings.ContainsAny(filename, `<>:"|?*`) {
		return cosy.WrapErrorWithParams(ErrAutoBackupInvalidFilename, "filename contains Windows reserved characters")
	}
	if isWindowsReservedFilename(filename) {
		return cosy.WrapErrorWithParams(ErrAutoBackupInvalidFilename, "filename uses a Windows reserved name")
	}
	if strings.ContainsAny(filename, `/\`) {
		return cosy.WrapErrorWithParams(ErrAutoBackupInvalidFilename, "filename must not contain path separators")
	}
	if strings.Contains(filename, "..") {
		return cosy.WrapErrorWithParams(ErrAutoBackupInvalidFilename, "filename must not contain directory traversal")
	}
	if filepath.Clean(filename) != filename || pathpkg.Clean(filename) != filename {
		return cosy.WrapErrorWithParams(ErrAutoBackupInvalidFilename, "filename changes after cleaning")
	}
	if filepath.Base(filename) != filename || pathpkg.Base(filename) != filename {
		return cosy.WrapErrorWithParams(ErrAutoBackupInvalidFilename, "filename must be a base name")
	}

	return nil
}

func hasWindowsDrivePrefix(value string) bool {
	if len(value) < 2 || value[1] != ':' {
		return false
	}

	first := value[0]
	return (first >= 'a' && first <= 'z') || (first >= 'A' && first <= 'Z')
}

func isWindowsReservedFilename(filename string) bool {
	baseName := filename
	if dotIndex := strings.IndexByte(baseName, '.'); dotIndex >= 0 {
		baseName = baseName[:dotIndex]
	}

	switch strings.ToUpper(baseName) {
	case "CON", "PRN", "AUX", "NUL",
		"COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
		"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		return true
	default:
		return false
	}
}

func isPathInsideBaseDir(baseDir, targetPath string) bool {
	relPath, err := filepath.Rel(baseDir, targetPath)
	if err != nil {
		return false
	}

	return relPath != "." &&
		!filepath.IsAbs(relPath) &&
		relPath != ".." &&
		!strings.HasPrefix(relPath, ".."+string(os.PathSeparator))
}

// updateBackupStatus updates the backup status in the database.
// This function provides a centralized way to update backup execution status.
//
// Parameters:
//   - id: Auto backup configuration ID
//   - status: New backup status
//   - errorMsg: Error message (empty for successful backups)
//
// Returns:
//   - error: Database error if update fails
func updateBackupStatus(id uint64, status model.BackupStatus, errorMsg string) error {
	_, err := query.AutoBackup.Where(query.AutoBackup.ID.Eq(id)).Updates(map[string]any{
		"last_backup_status": status,
		"last_backup_error":  errorMsg,
	})
	return err
}

// updateBackupStatusWithTime updates the backup status and timestamp in the database.
// This function updates both status and execution time for completed backup operations.
//
// Parameters:
//   - id: Auto backup configuration ID
//   - status: New backup status
//   - errorMsg: Error message (empty for successful backups)
//   - backupTime: Timestamp of the backup execution
//
// Returns:
//   - error: Database error if update fails
func updateBackupStatusWithTime(id uint64, status model.BackupStatus, errorMsg string, backupTime *time.Time) error {
	_, err := query.AutoBackup.Where(query.AutoBackup.ID.Eq(id)).Updates(map[string]any{
		"last_backup_status": status,
		"last_backup_error":  errorMsg,
		"last_backup_time":   backupTime,
	})
	return err
}

// GetEnabledAutoBackups retrieves all enabled auto backup configurations from the database.
// This function is used by the cron scheduler to get active backup tasks.
//
// Returns:
//   - []*model.AutoBackup: List of enabled auto backup configurations
//   - error: Database error if query fails
func GetEnabledAutoBackups() ([]*model.AutoBackup, error) {
	return query.AutoBackup.Where(query.AutoBackup.Enabled.Is(true)).Find()
}

// GetAutoBackupByID retrieves a specific auto backup configuration by its ID.
// This function provides access to individual backup configurations.
//
// Parameters:
//   - id: Auto backup configuration ID
//
// Returns:
//   - *model.AutoBackup: The auto backup configuration
//   - error: Database error if query fails or record not found
func GetAutoBackupByID(id uint64) (*model.AutoBackup, error) {
	return query.AutoBackup.Where(query.AutoBackup.ID.Eq(id)).First()
}

// validateStorageConfiguration validates the storage configuration based on storage type.
// This function centralizes storage validation logic for both local and S3 storage.
//
// Parameters:
//   - autoBackup: The auto backup configuration to validate
//
// Returns:
//   - string: The storage path to use, which is the real location of the
//     directory for local storage and the configured path otherwise
//   - error: CosyError if validation fails, nil if configuration is valid
func validateStorageConfiguration(autoBackup *model.AutoBackup) (string, error) {
	switch autoBackup.StorageType {
	case model.StorageTypeLocal:
		// For local storage, validate the storage path
		return resolveStoragePath(autoBackup.StoragePath)
	case model.StorageTypeS3:
		// For S3 storage, test the connection
		s3Client, err := NewS3Client(autoBackup)
		if err != nil {
			return "", err
		}
		return autoBackup.StoragePath, s3Client.TestS3Connection(context.Background())
	default:
		if autoBackup.IsPluginStorage() {
			ctx, cancel := context.WithTimeout(context.Background(), pluginStorageCheckTimeout)
			defer cancel()
			return autoBackup.StoragePath, validateSourceStorage(ctx, autoBackup)
		}
		return "", cosy.WrapErrorWithParams(ErrAutoBackupUnsupportedType, string(autoBackup.StorageType))
	}
}

// pluginStorageCheckTimeout bounds the configuration check before a run.
const pluginStorageCheckTimeout = time.Minute

// handleBackupStorage handles the storage of backup files based on storage type.
// This function routes backup storage to the appropriate handler (local or S3).
//
// Parameters:
//   - autoBackup: The auto backup configuration
//   - result: The backup execution result containing file paths
//
// Returns:
//   - error: CosyError if storage operation fails
func handleBackupStorage(autoBackup *model.AutoBackup, result *ExecutionResult) error {
	switch autoBackup.StorageType {
	case model.StorageTypeLocal:
		// For local storage, files are already written to the correct location
		logger.Infof("Backup files stored locally: %s", result.FilePath)
		return nil
	case model.StorageTypeS3:
		// For S3 storage, upload files to S3 and optionally clean up local files
		return handleS3Storage(autoBackup, result)
	default:
		if autoBackup.IsPluginStorage() {
			// The plugin adapter bounds every call with its own timeout.
			return handleSourceStorage(context.Background(), autoBackup, result)
		}
		return cosy.WrapErrorWithParams(ErrAutoBackupUnsupportedType, string(autoBackup.StorageType))
	}
}

// handleS3Storage handles S3 storage operations for backup files.
// This function uploads backup files to S3 and manages local file cleanup.
//
// Parameters:
//   - autoBackup: The auto backup configuration
//   - result: The backup execution result containing file paths
//
// Returns:
//   - error: CosyError if S3 operations fail
func handleS3Storage(autoBackup *model.AutoBackup, result *ExecutionResult) error {
	// Create S3 client
	s3Client, err := NewS3Client(autoBackup)
	if err != nil {
		return err
	}

	// Upload backup files to S3
	ctx := context.Background()
	if err := s3Client.UploadBackupFiles(ctx, result, autoBackup); err != nil {
		return err
	}

	// Clean up local files after successful S3 upload
	if err := cleanupLocalBackupFiles(result); err != nil {
		logger.Warnf("Failed to cleanup local backup files: %v", err)
		// Don't return error for cleanup failure as the backup was successful
	}

	logger.Infof("Backup files successfully uploaded to S3 and local files cleaned up")
	return nil
}

// cleanupLocalBackupFiles removes local backup files after successful S3 upload.
// This function helps manage disk space by removing temporary local files.
//
// Parameters:
//   - result: The backup execution result containing file paths to clean up
//
// Returns:
//   - error: Standard error if cleanup fails
func cleanupLocalBackupFiles(result *ExecutionResult) error {
	// Remove backup file
	if err := os.Remove(result.FilePath); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("failed to remove backup file %s: %v", result.FilePath, err)
	}

	// Remove key file if it exists
	if result.KeyPath != "" {
		if err := os.Remove(result.KeyPath); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("failed to remove key file %s: %v", result.KeyPath, err)
		}
	}

	return nil
}

// ValidateAutoBackupConfig performs comprehensive validation of auto backup configuration.
// It is used on creation. Modification goes through ValidateAutoBackupUpdate,
// which runs the same checks but lets a task keep its stored name.
//
// Parameters:
//   - config: Auto backup configuration to validate
//
// Returns:
//   - error: CosyError if validation fails, nil if configuration is valid
func ValidateAutoBackupConfig(config *model.AutoBackup) error {
	return validateAutoBackupConfig(config, true)
}

// ValidateAutoBackupUpdate validates a modified auto backup configuration.
// A task created before names were checked can keep its stored name, so the
// name is only validated when it differs from the stored one.
//
// config only has the fields of the request. When it changes either the storage
// type or the storage path, the stored value of the other one is used.
func ValidateAutoBackupUpdate(config, stored *model.AutoBackup) error {
	if err := validateAutoBackupConfig(config, config.Name != stored.Name); err != nil {
		return err
	}

	switch {
	case config.StorageType == "" && config.StoragePath != "":
		return validateLocalStorage(stored.StorageType, config.StoragePath)
	case config.StorageType != "" && config.StoragePath == "":
		return validateLocalStorage(config.StorageType, stored.StoragePath)
	default:
		return nil
	}
}

// validateLocalStorage checks the storage path of a task that has one and
// stores its backups locally.
func validateLocalStorage(storageType model.StorageType, storagePath string) error {
	if storageType != model.StorageTypeLocal || storagePath == "" {
		return nil
	}
	return ValidateStoragePath(storagePath)
}

func validateAutoBackupConfig(config *model.AutoBackup, checkName bool) error {
	if checkName && config.Name != "" {
		if err := validateAutoBackupName(config.Name); err != nil {
			return err
		}
	}

	// Validate backup path for custom directory backup type
	if config.BackupType == model.BackupTypeCustomDir {
		if config.BackupPath == "" {
			return ErrAutoBackupPathRequired
		}

		// Use centralized path validation from backup package
		if err := ValidateBackupPath(config.BackupPath); err != nil {
			return err
		}
	}

	// Validate storage path using centralized validation
	if err := validateLocalStorage(config.StorageType, config.StoragePath); err != nil {
		return err
	}

	// Validate S3 configuration if storage type is S3
	if config.StorageType == model.StorageTypeS3 {
		if err := ValidateS3Config(config); err != nil {
			return err
		}
	}

	// A plugin backend is checked by ValidatePluginStorage, which needs the
	// whole stored configuration and may call the plugin.
	if config.StorageType != "" && !IsValidStorageType(config.StorageType) {
		return cosy.WrapErrorWithParams(ErrAutoBackupUnsupportedType, string(config.StorageType))
	}
	if config.RetentionCount < 0 {
		return cosy.WrapErrorWithParams(ErrInvalidPath, "retention count cannot be negative")
	}

	return nil
}

// ValidateS3Config validates S3 storage configuration completeness.
// This function ensures all required S3 fields are provided when S3 storage is selected.
//
// Parameters:
//   - config: Auto backup configuration with S3 settings
//
// Returns:
//   - error: CosyError if S3 configuration is incomplete, nil if valid
func ValidateS3Config(config *model.AutoBackup) error {
	var missingFields []string

	// Check required S3 fields
	if config.S3Bucket == "" {
		missingFields = append(missingFields, "bucket")
	}
	if config.S3AccessKeyID == "" {
		missingFields = append(missingFields, "access_key_id")
	}
	if config.S3SecretAccessKey == "" {
		missingFields = append(missingFields, "secret_access_key")
	}

	// Return error if any required fields are missing
	if len(missingFields) > 0 {
		return cosy.WrapErrorWithParams(ErrAutoBackupS3ConfigIncomplete, strings.Join(missingFields, ", "))
	}

	return nil
}
