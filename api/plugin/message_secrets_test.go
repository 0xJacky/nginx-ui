package plugin_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	backupapi "github.com/0xJacky/Nginx-UI/api/backup"
	blocklistapi "github.com/0xJacky/Nginx-UI/api/blocklist"
	deployapi "github.com/0xJacky/Nginx-UI/api/cert_deploy"
	discoveryapi "github.com/0xJacky/Nginx-UI/api/upstream_discovery"
	"github.com/0xJacky/Nginx-UI/internal/backup"
	"github.com/0xJacky/Nginx-UI/internal/cache"
	"github.com/0xJacky/Nginx-UI/internal/cert/deploy"
	"github.com/0xJacky/Nginx-UI/internal/config"
	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/internal/plugin"
	"github.com/0xJacky/Nginx-UI/internal/plugin/capability"
	"github.com/0xJacky/Nginx-UI/internal/plugin/jsonrpc"
	"github.com/0xJacky/Nginx-UI/internal/plugin/protocol"
	"github.com/0xJacky/Nginx-UI/internal/security/blocklist"
	"github.com/0xJacky/Nginx-UI/internal/upstream/discovery"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/uozi-tech/cosy"
	"github.com/uozi-tech/cosy/logger"
	cosymodel "github.com/uozi-tech/cosy/model"
	"gorm.io/driver/sqlite"
)

const (
	leakPluginID = "io.github.example.leaky"
	leakKind     = "plugin:leaky-test"
	leakSecret   = "s3cr3t+t0ken/part"
)

// leakHost runs a plugin that repeats its credential in every error, and the
// private key of a certificate as well.
type leakHost struct{}

var leakSchema = &protocol.ConfigurationSchema{Fields: []protocol.ConfigurationField{
	{Key: "region", DisplayName: "Region"}, {Key: "token", DisplayName: "Token", Secret: true},
}}

func (leakHost) OwnerOf(_, code string) (string, bool) { return leakPluginID, code == "leaky-test" }
func (h leakHost) Acquire(context.Context, string) (jsonrpc.Caller, func(), error) {
	return h, func() {}, nil
}
func (leakHost) DataDir(string) string { return os.TempDir() }
func (leakHost) StorageBackends() []plugin.StorageBackendEntry {
	return []plugin.StorageBackendEntry{{PluginID: leakPluginID, Backend: protocol.StorageBackend{Code: "leaky-test", Configuration: leakSchema}}}
}
func (leakHost) DeployTargets() []plugin.DeployTargetEntry {
	return []plugin.DeployTargetEntry{{PluginID: leakPluginID, Target: protocol.DeployTarget{Code: "leaky-test", Configuration: leakSchema}}}
}
func (leakHost) BlocklistSources() []plugin.BlocklistSourceEntry {
	return []plugin.BlocklistSourceEntry{{PluginID: leakPluginID, Source: protocol.BlocklistSource{Code: "leaky-test", Configuration: leakSchema}}}
}
func (leakHost) DiscoveryProviders() []plugin.DiscoveryProviderEntry {
	return []plugin.DiscoveryProviderEntry{{PluginID: leakPluginID, Provider: protocol.DiscoveryProvider{Code: "leaky-test", Configuration: leakSchema}}}
}
func (leakHost) Notify(context.Context, string, any) error { return nil }

func (leakHost) Call(_ context.Context, method string, params, _ any) error {
	switch method {
	case protocol.MethodStorageValidate:
		return nil
	case protocol.MethodDeployPush:
		push := params.(protocol.DeployPushParams)
		return &protocol.Error{Code: protocol.CodeInternalError,
			Message: "401 for " + push.Config["token"] + ", sent " + push.Certificate.PrivateKeyPEM + strings.Split(push.Certificate.PrivateKeyPEM, "\n")[1]}
	}
	return &protocol.Error{Code: protocol.CodeInternalError, Message: "401 for " + leakSecret}
}

type textLog struct {
	mu   sync.Mutex
	text strings.Builder
}

func (l *textLog) Send(_ time.Time, fields [][2]string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	_, _ = fmt.Fprintln(&l.text, fields)
}

func (l *textLog) Close(context.Context) error { return nil }

func (l *textLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.text.String()
}

var registerLeakHost = sync.OnceFunc(func() {
	capability.RegisterStorage(leakHost{})
	capability.RegisterDeploy(leakHost{})
	capability.RegisterBlocklist(leakHost{})
	capability.RegisterDiscovery(leakHost{})
})

// writeLeakCertificate returns a certificate and the first line of its key.
func writeLeakCertificate(t *testing.T) (record *model.Cert, keyLine string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "example.com"}, NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	require.NoError(t, err)
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	require.NoError(t, err)
	record = &model.Cert{
		Name: "example.com", SSLCertificatePath: filepath.Join(t.TempDir(), "a.cer"), SSLCertificateKeyPath: filepath.Join(t.TempDir(), "a.key"),
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})
	require.NoError(t, os.WriteFile(record.SSLCertificatePath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600))
	require.NoError(t, os.WriteFile(record.SSLCertificateKeyPath, keyPEM, 0o600))
	require.NoError(t, query.Cert.Create(record))
	return record, strings.Split(string(keyPEM), "\n")[1]
}

// The outcome of a run is stored. A caller that may not read the configuration
// can read it, and so can everybody who gets the notification or the log.
func TestStoredPluginMessagesHoldNoSecrets(t *testing.T) {
	gin.SetMode(gin.TestMode)
	registerLeakHost()
	cache.InitInMemoryCache()
	t.Cleanup(cache.Shutdown)
	cosymodel.ClearCollection()
	cosy.RegisterModels(model.User{}, model.Cert{}, model.CertDeployTarget{}, model.CertDeployment{}, model.BlocklistSource{},
		model.UpstreamDiscovery{}, model.AutoBackup{}, model.Notification{}, model.ExternalNotify{}, model.Namespace{}, model.Site{})
	db := cosy.InitDB(sqlite.Open(filepath.Join(t.TempDir(), "messages.db")))
	model.Use(db)
	query.SetDefault(db)
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
		model.Use(nil)
	})
	log := &textLog{}
	t.Cleanup(logger.RegisterDestination(logger.KindRuntime, log))
	t.Setenv("TMPDIR", t.TempDir())

	confDir := t.TempDir()
	original := *settings.NginxSettings
	settings.NginxSettings.ConfigDir = confDir
	require.NoError(t, os.WriteFile(filepath.Join(confDir, "nginx.conf"), []byte("events {}\n"), 0o600))
	writer := config.GeneratedWriter{Test: func() error { return nil }, Reload: func() error { return nil }}
	blocklists, discoveries := blocklist.Default(), discovery.Default()
	directory := func() string { return confDir }
	blocklist.SetDefault(blocklist.NewRunner(t.Context(), blocklist.WithWriter(writer), blocklist.WithConfDir(directory)))
	discovery.SetDefault(discovery.NewRunner(t.Context(), discovery.WithWriter(writer), discovery.WithConfDir(directory)))
	t.Cleanup(func() {
		*settings.NginxSettings = original
		blocklist.SetDefault(blocklists)
		discovery.SetDefault(discoveries)
	})

	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set(internalmcp.ServiceTokenPrincipalKey, &internalmcp.ServiceTokenPrincipal{PublicID: "t", Scopes: []string{"api:read"}})
	})
	group := router.Group("/")
	deployapi.InitRouter(group)
	blocklistapi.InitRouter(group)
	discoveryapi.InitRouter(group)
	backupapi.InitAutoBackupRouter(group)

	values := map[string]string{"region": "eu", "token": leakSecret}
	certificate, keyLine := writeLeakCertificate(t)
	// requireClean checks that a text has the reason, but no secret.
	requireClean := func(t *testing.T, text string) {
		t.Helper()
		require.Contains(t, text, "401 for ")
		require.NotContains(t, text, leakSecret)
		require.NotContains(t, text, keyLine)
	}
	read := func(t *testing.T, path string) {
		t.Helper()
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		requireClean(t, response.Body.String())
	}
	notified := func(t *testing.T, title string) {
		t.Helper()
		record, err := query.Notification.Where(query.Notification.Title.Eq(title)).First()
		require.NoError(t, err)
		details, err := json.Marshal(record.Details)
		require.NoError(t, err)
		requireClean(t, string(details))
	}

	t.Run("deploy", func(t *testing.T) {
		target := &model.CertDeployTarget{Name: "cdn", Kind: leakKind, Config: values, CertID: certificate.ID, Enabled: true}
		require.NoError(t, query.CertDeployTarget.Create(target))
		runner := deploy.NewRunner(t.Context(), deploy.WithRetrySchedule([]time.Duration{time.Millisecond}))
		runner.TriggerCertificate(certificate.ID)
		runner.Wait()
		read(t, "/cert_deploy_targets/"+strconv.FormatUint(target.ID, 10)+"/deployments")
		notified(t, "Deploy Certificate Error")
		require.Eventually(t, func() bool { return strings.Contains(log.String(), "Deploying certificate") }, 10*time.Second, 5*time.Millisecond)
		requireClean(t, log.String())
	})
	t.Run("blocklist", func(t *testing.T) {
		source := &model.BlocklistSource{Name: "feed", Kind: leakKind, Config: values, Enabled: true}
		require.NoError(t, query.BlocklistSource.Create(source))
		_, err := blocklist.Default().Refresh(t.Context(), source.ID)
		require.NoError(t, err)
		read(t, "/blocklist_sources")
	})
	t.Run("discovery", func(t *testing.T) {
		binding := &model.UpstreamDiscovery{UpstreamName: "api", Kind: leakKind, Config: values, Service: "api", Enabled: true}
		require.NoError(t, query.UpstreamDiscovery.Create(binding))
		_, err := discovery.Default().Refresh(t.Context(), binding.ID)
		require.NoError(t, err)
		read(t, "/upstream_discoveries")
	})
	t.Run("storage", func(t *testing.T) {
		source := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(source, "a.txt"), []byte("a"), 0o600))
		granted := settings.BackupSettings.GrantedAccessPath
		settings.BackupSettings.GrantedAccessPath = []string{source}
		t.Cleanup(func() { settings.BackupSettings.GrantedAccessPath = granted })
		task := &model.AutoBackup{
			Name: "daily", BackupType: model.BackupTypeCustomDir, BackupPath: source, StorageType: leakKind, StoragePath: "ui", StorageConfig: values,
		}
		require.NoError(t, query.AutoBackup.Create(task))
		require.Error(t, backup.ExecuteAutoBackup(task))
		read(t, "/auto_backup")
		notified(t, "Auto Backup Storage Failed")
		require.Eventually(t, func() bool { return strings.Contains(log.String(), "storage upload failed") }, 10*time.Second, 5*time.Millisecond)
		requireClean(t, log.String())
	})
}
