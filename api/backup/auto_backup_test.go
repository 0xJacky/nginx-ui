package backup

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/cron"
	"github.com/0xJacky/Nginx-UI/internal/testdb"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestRunAutoBackupExecutesDisabledConfiguration(t *testing.T) {
	gin.SetMode(gin.TestMode)

	db, err := gorm.Open(sqlite.Open(testdb.DSN(t)), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.AutoBackup{}, &model.Notification{}, &model.ExternalNotify{}))

	model.Use(db)
	query.Use(db)
	query.SetDefault(db)

	rootDir := t.TempDir()
	sourceDir := filepath.Join(rootDir, "source")
	storageDir := filepath.Join(rootDir, "storage")
	require.NoError(t, os.MkdirAll(sourceDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(sourceDir, "nginx.conf"), []byte("events {}"), 0o600))

	originalGrantedAccessPaths := settings.BackupSettings.GrantedAccessPath
	settings.BackupSettings.GrantedAccessPath = []string{rootDir}
	t.Cleanup(func() {
		settings.BackupSettings.GrantedAccessPath = originalGrantedAccessPaths
	})

	autoBackup := &model.AutoBackup{
		Name:           "daily backup",
		BackupType:     model.BackupTypeCustomDir,
		StorageType:    model.StorageTypeLocal,
		BackupPath:     sourceDir,
		StoragePath:    storageDir,
		CronExpression: "0 0 * * *",
		Enabled:        true,
	}
	require.NoError(t, db.Create(autoBackup).Error)
	require.NoError(t, db.Model(autoBackup).Update("enabled", false).Error)

	router := gin.New()
	router.POST("/auto_backup/:id/run", RunAutoBackup)

	req := httptest.NewRequest(http.MethodPost, "/auto_backup/"+strconv.FormatUint(autoBackup.ID, 10)+"/run", nil)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, req)

	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())

	var updated model.AutoBackup
	require.NoError(t, db.First(&updated, autoBackup.ID).Error)
	require.False(t, updated.Enabled)
	require.Equal(t, model.BackupStatusSuccess, updated.LastBackupStatus)
	require.NotNil(t, updated.LastBackupTime)
	require.Empty(t, updated.LastBackupError)

	backupFiles, err := filepath.Glob(filepath.Join(storageDir, "custom_dir_daily_backup_*.zip"))
	require.NoError(t, err)
	require.Len(t, backupFiles, 1)
}

func TestRunAutoBackupAppliesRetentionCount(t *testing.T) {
	tests := []struct {
		name           string
		retentionCount int
		expectedOld    []string
	}{
		{
			name:           "keeps all backups by default",
			retentionCount: 0,
			expectedOld:    []string{"custom_dir_daily_backup_100.zip", "custom_dir_daily_backup_200.zip", "custom_dir_daily_backup_300.zip"},
		},
		{
			name:           "deletes the oldest backups",
			retentionCount: 2,
			expectedOld:    []string{"custom_dir_daily_backup_300.zip"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gin.SetMode(gin.TestMode)

			db, err := gorm.Open(sqlite.Open(testdb.DSN(t)), &gorm.Config{})
			require.NoError(t, err)
			require.NoError(t, db.AutoMigrate(&model.AutoBackup{}, &model.Notification{}, &model.ExternalNotify{}))

			model.Use(db)
			query.Use(db)
			query.SetDefault(db)

			rootDir := t.TempDir()
			sourceDir := filepath.Join(rootDir, "source")
			storageDir := filepath.Join(rootDir, "storage")
			require.NoError(t, os.MkdirAll(sourceDir, 0o755))
			require.NoError(t, os.MkdirAll(storageDir, 0o755))
			require.NoError(t, os.WriteFile(filepath.Join(sourceDir, "nginx.conf"), []byte("events {}"), 0o600))
			for _, name := range []string{"custom_dir_daily_backup_100.zip", "custom_dir_daily_backup_200.zip", "custom_dir_daily_backup_300.zip", "unrelated.txt"} {
				require.NoError(t, os.WriteFile(filepath.Join(storageDir, name), []byte("old"), 0o600))
			}

			originalGrantedAccessPaths := settings.BackupSettings.GrantedAccessPath
			settings.BackupSettings.GrantedAccessPath = []string{rootDir}
			t.Cleanup(func() {
				settings.BackupSettings.GrantedAccessPath = originalGrantedAccessPaths
			})

			autoBackup := &model.AutoBackup{
				Name:           "daily backup",
				BackupType:     model.BackupTypeCustomDir,
				StorageType:    model.StorageTypeLocal,
				BackupPath:     sourceDir,
				StoragePath:    storageDir,
				CronExpression: "0 0 * * *",
				Enabled:        true,
				RetentionCount: tt.retentionCount,
			}
			require.NoError(t, db.Create(autoBackup).Error)

			router := gin.New()
			router.POST("/auto_backup/:id/run", RunAutoBackup)

			req := httptest.NewRequest(http.MethodPost, "/auto_backup/"+strconv.FormatUint(autoBackup.ID, 10)+"/run", nil)
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, req)
			require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())

			var updated model.AutoBackup
			require.NoError(t, db.First(&updated, autoBackup.ID).Error)
			require.Equal(t, model.BackupStatusSuccess, updated.LastBackupStatus)
			require.Equal(t, tt.retentionCount, updated.RetentionCount)

			backupFiles, err := filepath.Glob(filepath.Join(storageDir, "custom_dir_daily_backup_*.zip"))
			require.NoError(t, err)
			names := make([]string, 0, len(backupFiles))
			for _, file := range backupFiles {
				names = append(names, filepath.Base(file))
			}
			// The backup that was just created is always kept, next to the retained old ones.
			require.Len(t, names, len(tt.expectedOld)+1, names)
			require.Subset(t, names, tt.expectedOld)
			require.FileExists(t, filepath.Join(storageDir, "unrelated.txt"))
		})
	}
}

func TestModifyAutoBackupKeepsStoredNameButChecksNewOnes(t *testing.T) {
	router, session := newPluginStorageRouter(t)

	// A task saved before names were checked, as v2.4.2 allowed.
	legacy := &model.AutoBackup{
		Name:           "daily:backup",
		BackupType:     model.BackupTypeNginxAndNginxUI,
		StorageType:    model.StorageTypeLocal,
		CronExpression: "0 0 * * *",
	}
	require.NoError(t, model.UseDB().Create(legacy).Error)
	path := "/auto_backup/" + strconv.FormatUint(legacy.ID, 10)

	// The edit form posts the stored name back unchanged.
	recorder := pluginStorageRequest(router, http.MethodPost, path,
		`{"name":"daily:backup","retention_count":5,"enabled":false}`, session)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	var stored model.AutoBackup
	require.NoError(t, model.UseDB().First(&stored, legacy.ID).Error)
	require.Equal(t, "daily:backup", stored.Name)
	require.Equal(t, 5, stored.RetentionCount)

	// Renaming to another unsafe name is still refused.
	recorder = pluginStorageRequest(router, http.MethodPost, path, `{"name":"a:b"}`, session)
	requireInvalidFilename(t, recorder)
	require.NoError(t, model.UseDB().First(&stored, legacy.ID).Error)
	require.Equal(t, "daily:backup", stored.Name)

	// So is creating a task with an unsafe name.
	createBody, err := json.Marshal(map[string]any{
		"name":            "a:b",
		"backup_type":     "nginx_and_nginx_ui",
		"storage_type":    "local",
		"storage_path":    t.TempDir(),
		"cron_expression": "0 0 * * *",
		"enabled":         false,
	})
	require.NoError(t, err)
	recorder = pluginStorageRequest(router, http.MethodPost, "/auto_backup", string(createBody), session)
	requireInvalidFilename(t, recorder)

	// A safe name still works.
	recorder = pluginStorageRequest(router, http.MethodPost, path, `{"name":"daily backup"}`, session)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	require.NoError(t, model.UseDB().First(&stored, legacy.ID).Error)
	require.Equal(t, "daily backup", stored.Name)
}

// requireInvalidFilename checks that a request was refused by the auto backup
// name check (code 4917), not by another validation rule.
func requireInvalidFilename(t *testing.T, recorder *httptest.ResponseRecorder) {
	t.Helper()
	require.NotEqual(t, http.StatusOK, recorder.Code, recorder.Body.String())
	var resp struct {
		Code int `json:"code"`
	}
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &resp), recorder.Body.String())
	require.Equal(t, 4917, resp.Code, recorder.Body.String())
}

func TestAutoBackupStorageDirectoryIsCheckedByRealLocation(t *testing.T) {
	router, session := newPluginStorageRouter(t)
	root := t.TempDir()
	granted := filepath.Join(root, "granted")
	allowed := filepath.Join(granted, "backups")
	outside := filepath.Join(root, "outside")
	require.NoError(t, os.MkdirAll(allowed, 0o755))
	require.NoError(t, os.MkdirAll(outside, 0o755))
	link := filepath.Join(granted, "link")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("symbolic links unavailable: %v", err)
	}
	originalGrantedAccessPaths := settings.BackupSettings.GrantedAccessPath
	settings.BackupSettings.GrantedAccessPath = []string{granted}
	t.Cleanup(func() { settings.BackupSettings.GrantedAccessPath = originalGrantedAccessPaths })

	request := func(path string, fields map[string]any) *httptest.ResponseRecorder {
		body, err := json.Marshal(fields)
		require.NoError(t, err)
		return pluginStorageRequest(router, http.MethodPost, path, string(body), session)
	}
	create := func(storagePath string) *httptest.ResponseRecorder {
		return request("/auto_backup", map[string]any{
			"name": "daily", "backup_type": model.BackupTypeNginxAndNginxUI, "storage_type": model.StorageTypeLocal,
			"storage_path": storagePath, "cron_expression": "0 0 * * *", "enabled": false,
		})
	}

	require.Contains(t, create(link).Body.String(), `"code":4911`)
	recorder := create(allowed)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	var task model.AutoBackup
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &task))
	t.Cleanup(func() { _ = cron.RemoveAutoBackupJob(task.ID) })

	path := autoBackupPath(task.ID)
	require.Contains(t, request(path, map[string]any{"storage_path": link}).Body.String(), `"code":4911`)
	recorder = request(path, map[string]any{"storage_path": filepath.Join(allowed, "new")})
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	require.DirExists(t, filepath.Join(allowed, "new"))

	// A stored task is checked again when it runs.
	require.NoError(t, model.UseDB().Model(&task).Update("storage_path", link).Error)
	require.Contains(t, request(path+"/run", nil).Body.String(), `"code":4911`)
	entries, err := os.ReadDir(outside)
	require.NoError(t, err)
	require.Empty(t, entries)
}
