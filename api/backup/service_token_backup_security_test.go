package backup

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/backup"
	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/internal/nodeauth"
	internaluser "github.com/0xJacky/Nginx-UI/internal/user"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	cosysettings "github.com/uozi-tech/cosy/settings"
	"gorm.io/gorm"
)

const tokenBackupAppINI = `[app]
PageSize = 20
JwtSecret = backup-export-synthetic-jwt-secret

[crypto]
Secret = backup-export-synthetic-crypto-secret

[node]
Name = exporter
Secret = backup-export-synthetic-node-secret

[cluster]
Node = http://192.0.2.1:9000?name=one&node_secret=synthetic-child-secret-one
Node = http://192.0.2.2:9000?name=two&node_secret=synthetic-child-secret-two

[oidc]
ClientSecret = synthetic-oidc-secret

[database]
Name = backup-export
`

var installationSecrets = []string{
	"backup-export-synthetic-jwt-secret", "backup-export-synthetic-crypto-secret",
	"backup-export-synthetic-node-secret", "synthetic-child-secret-one", "synthetic-child-secret-two",
}

func TestServiceTokenBackupLeavesOutInstallationCredentials(t *testing.T) {
	fixture := setupBackupExport(t, false)
	require.NoError(t, os.WriteFile(cosysettings.ConfPath, []byte(tokenBackupAppINI), 0o600))

	asToken := backupExportRequest(fixture.router, http.MethodGet, "/api/backup", fixture.writeToken, "", nil)
	require.Equal(t, http.StatusOK, asToken.Code, asToken.Body.String())
	require.Equal(t, "?1", asToken.Header().Get("Backup-Credentials-Withheld"))
	config := string(backupZIPEntry(t, nginxUIArchive(t, asToken), "app.ini"))
	for _, secret := range installationSecrets {
		require.NotContains(t, config, secret)
	}
	// What belongs to other services stays in the backup.
	require.Contains(t, config, "synthetic-oidc-secret")
	require.Regexp(t, `Name\s+= exporter`, config)

	var manifest backup.Manifest
	require.NoError(t, json.Unmarshal(backupZIPEntry(t, asToken.Body.Bytes(), backup.ManifestFile), &manifest))
	require.Equal(t, []string{"app.JwtSecret", "cluster.Node", "crypto.Secret", "node.Secret"}, manifest.WithheldSettings)

	asAdmin := backupExportRequest(fixture.router, http.MethodGet, "/api/backup", fixture.jwt, "", nil)
	require.Equal(t, http.StatusOK, asAdmin.Code, asAdmin.Body.String())
	require.Empty(t, asAdmin.Header().Get("Backup-Credentials-Withheld"))
	require.Equal(t, tokenBackupAppINI, string(backupZIPEntry(t, nginxUIArchive(t, asAdmin), "app.ini")),
		"the backup of an administrator stays complete")
	require.NotContains(t, string(backupZIPEntry(t, asAdmin.Body.Bytes(), backup.ManifestFile)), "withheld_settings")
}

// taskCaller sends auto backup requests as one kind of caller.
type taskCaller struct {
	router *gin.Engine
	query  string
}

func newTaskCallers(t *testing.T) (admin, token, relayedToken, controller taskCaller) {
	t.Helper()
	_, session := newPluginStorageRouter(t)
	as := func(prepare func(c *gin.Context)) *gin.Engine {
		router := gin.New()
		router.Use(prepare)
		InitAutoBackupRouter(router.Group("/"))
		return router
	}
	var user model.User
	require.NoError(t, model.UseDB().First(&user).Error)
	admin = taskCaller{router: as(func(c *gin.Context) {
		c.Set("user", &user)
		c.Request.Header.Set("X-Secure-Session-ID", session)
	})}
	token = taskCaller{router: as(func(c *gin.Context) {
		c.Set(internalmcp.ServiceTokenPrincipalKey, &internalmcp.ServiceTokenPrincipal{Scopes: []string{model.APITokenScopeWrite}})
	})}
	node := as(func(c *gin.Context) {
		c.Set("user", internaluser.GetInitUser(c))
		c.Set(nodeauth.GinPrincipalKey, &nodeauth.Principal{CredentialID: "controller"})
	})
	return admin, token, taskCaller{router: node, query: "?__nginx_ui_proxy_service_token=true"}, taskCaller{router: node}
}

func (caller taskCaller) save(t *testing.T, path, body string) *model.AutoBackup {
	t.Helper()
	recorder := caller.post(path, body)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	var answer model.AutoBackup
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &answer))
	stored, err := query.AutoBackup.FirstByID(answer.ID)
	require.NoError(t, err)
	require.Equal(t, stored.OmitCredentials, answer.OmitCredentials)
	return stored
}

func (caller taskCaller) post(path, body string) *httptest.ResponseRecorder {
	return pluginStorageRequest(caller.router, http.MethodPost, path+caller.query, body, "")
}

func taskPath(task *model.AutoBackup) string {
	return "/auto_backup/" + strconv.FormatUint(task.ID, 10)
}

func TestBackupTasksOfServiceTokensOmitCredentials(t *testing.T) {
	admin, token, relayedToken, controller := newTaskCallers(t)
	const create = `{"name":"daily","backup_type":"nginx_and_nginx_ui","storage_type":"s3","storage_path":"/a","cron_expression":"0 0 * * *",
		"enabled":false,"s3_endpoint":"https://s3.example.com","s3_bucket":"backups","s3_access_key_id":"id","s3_secret_access_key":"key"`

	for _, caller := range []taskCaller{token, relayedToken} {
		task := caller.save(t, "/auto_backup", create+`}`)
		require.True(t, task.OmitCredentials)
		task = caller.save(t, "/auto_backup", create+`,"omit_credentials":false}`)
		require.True(t, task.OmitCredentials)
		require.NotEqual(t, http.StatusOK, caller.post(taskPath(task), `{"omit_credentials":false}`).Code)
		task = caller.save(t, taskPath(task), `{"omit_credentials":false,"retention_count":2}`)
		require.True(t, task.OmitCredentials, "a token cannot turn it off")
		task = admin.save(t, taskPath(task), `{"name":"nightly"}`)
		require.True(t, task.OmitCredentials, "an unrelated change keeps it")
		task = admin.save(t, taskPath(task), `{"omit_credentials":false}`)
		require.False(t, task.OmitCredentials, "an administrator decides")
	}

	granted := t.TempDir()
	previous := settings.BackupSettings.GrantedAccessPath
	settings.BackupSettings.GrantedAccessPath = []string{granted}
	t.Cleanup(func() { settings.BackupSettings.GrantedAccessPath = previous })
	registerAPIStorage()
	for name, change := range map[string]string{
		"backup type":    `{"backup_type":"custom_dir","backup_path":"` + granted + `"}`,
		"backup path":    `{"backup_path":"` + granted + `"}`,
		"storage type":   `{"storage_type":"` + apiStorageType + `","storage_config":{"bucket":"b"}}`,
		"storage path":   `{"storage_path":"/b"}`,
		"endpoint":       `{"s3_endpoint":"https://other.example.com"}`,
		"empty endpoint": `{"s3_endpoint":""}`,
		"bucket":         `{"s3_bucket":"other"}`,
		"region":         `{"s3_region":"other"}`,
		"key":            `{"s3_access_key_id":"other"}`,
		"key secret":     `{"s3_secret_access_key":"other"}`,
	} {
		t.Run(name, func(t *testing.T) {
			for _, caller := range []taskCaller{token, relayedToken} {
				task := admin.save(t, "/auto_backup", create+`}`)
				require.False(t, task.OmitCredentials)
				require.True(t, caller.save(t, taskPath(task), change).OmitCredentials)
			}
		})
	}

	// Anything else a token changes leaves the task of an administrator alone,
	// also when it sends back the record it read.
	for _, caller := range []taskCaller{token, relayedToken} {
		task := admin.save(t, "/auto_backup", create+`}`)
		task = caller.save(t, taskPath(task), `{"cron_expression":"0 1 * * *","retention_count":3}`)
		require.False(t, task.OmitCredentials)
		require.Equal(t, 3, task.RetentionCount)
		task = caller.save(t, taskPath(task), create+`}`)
		require.False(t, task.OmitCredentials)
		require.NotEqual(t, http.StatusOK, caller.post(taskPath(task), `{}`).Code)
	}

	// A change of the schedule does not undo what was stored since it read the
	// task.
	task := admin.save(t, "/auto_backup", create+`}`)
	const callback = "test:concurrent_change"
	require.NoError(t, model.UseDB().Callback().Update().Before("gorm:update").Register(callback, func(tx *gorm.DB) {
		require.NoError(t, tx.Session(&gorm.Session{NewDB: true}).
			Exec("UPDATE auto_backups SET omit_credentials = 1 WHERE id = ?", task.ID).Error)
	}))
	stored := token.save(t, taskPath(task), `{"cron_expression":"0 2 * * *"}`)
	require.NoError(t, model.UseDB().Callback().Update().Remove(callback))
	require.True(t, stored.OmitCredentials)

	// A node confirms to the controller that it honors this.
	for caller, confirmed := range map[taskCaller]string{relayedToken: "?1", controller: ""} {
		recorder := pluginStorageRequest(caller.router, http.MethodGet, "/auto_backup/storage_backends"+caller.query, "", "")
		require.Equal(t, http.StatusOK, recorder.Code)
		require.Equal(t, confirmed, recorder.Header().Get("Backup-Credentials-Withheld"))
	}

	// A controller acting for an administrator is one.
	task = controller.save(t, "/auto_backup", create+`}`)
	require.False(t, task.OmitCredentials)
	task = controller.save(t, taskPath(task), `{"s3_bucket":"other"}`)
	require.False(t, task.OmitCredentials)
}

func TestScheduledBackupHonorsOmitCredentials(t *testing.T) {
	fixture := setupBackupExport(t, false)
	require.NoError(t, fixture.database.AutoMigrate(&model.AutoBackup{}, &model.Notification{}, &model.ExternalNotify{}))
	require.NoError(t, os.WriteFile(cosysettings.ConfPath, []byte(tokenBackupAppINI), 0o600))
	storage := t.TempDir()
	granted := settings.BackupSettings.GrantedAccessPath
	settings.BackupSettings.GrantedAccessPath = []string{storage}
	t.Cleanup(func() { settings.BackupSettings.GrantedAccessPath = granted })

	for _, omit := range []bool{false, true} {
		task := &model.AutoBackup{Name: "scheduled-" + strconv.FormatBool(omit), BackupType: model.BackupTypeNginxAndNginxUI,
			StorageType: model.StorageTypeLocal, StoragePath: storage, CronExpression: "0 0 * * *", OmitCredentials: omit}
		require.NoError(t, fixture.database.Create(task).Error)
		require.NoError(t, backup.ExecuteAutoBackup(task))

		keys, err := filepath.Glob(filepath.Join(storage, task.Name+"_*.zip.key"))
		require.NoError(t, err)
		require.Len(t, keys, 1)
		key, err := os.ReadFile(keys[0])
		require.NoError(t, err)
		archive, err := os.ReadFile(strings.TrimSuffix(keys[0], ".key"))
		require.NoError(t, err)
		response := httptest.NewRecorder()
		response.Header().Set("X-Backup-Security", string(key))
		_, _ = response.Write(archive)
		config := string(backupZIPEntry(t, nginxUIArchive(t, response), "app.ini"))
		for _, secret := range installationSecrets {
			require.Equal(t, !omit, strings.Contains(config, secret))
		}
	}
}
