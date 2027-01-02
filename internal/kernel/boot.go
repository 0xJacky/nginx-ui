package kernel

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"mime"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"runtime"
	"runtime/debug"

	"github.com/0xJacky/Nginx-UI/internal/access_list/replicate"
	"github.com/0xJacky/Nginx-UI/internal/analytic"
	"github.com/0xJacky/Nginx-UI/internal/backup"
	"github.com/0xJacky/Nginx-UI/internal/cache"
	"github.com/0xJacky/Nginx-UI/internal/cert"
	certdeploy "github.com/0xJacky/Nginx-UI/internal/cert/deploy"
	"github.com/0xJacky/Nginx-UI/internal/cluster"
	"github.com/0xJacky/Nginx-UI/internal/clustersync"
	"github.com/0xJacky/Nginx-UI/internal/cron"
	"github.com/0xJacky/Nginx-UI/internal/demo"
	"github.com/0xJacky/Nginx-UI/internal/docker"
	"github.com/0xJacky/Nginx-UI/internal/event"
	"github.com/0xJacky/Nginx-UI/internal/helper"
	"github.com/0xJacky/Nginx-UI/internal/ingress"
	"github.com/0xJacky/Nginx-UI/internal/inspect"
	"github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/internal/nginx_log"
	"github.com/0xJacky/Nginx-UI/internal/nodeauth"
	"github.com/0xJacky/Nginx-UI/internal/notification"
	"github.com/0xJacky/Nginx-UI/internal/passkey"
	"github.com/0xJacky/Nginx-UI/internal/plugin"
	"github.com/0xJacky/Nginx-UI/internal/plugin/capability"
	"github.com/0xJacky/Nginx-UI/internal/plugin/storedmessages"
	"github.com/0xJacky/Nginx-UI/internal/security/blocklist"
	"github.com/0xJacky/Nginx-UI/internal/self_check"
	"github.com/0xJacky/Nginx-UI/internal/sitecheck"
	"github.com/0xJacky/Nginx-UI/internal/system"
	"github.com/0xJacky/Nginx-UI/internal/upstream/discovery"
	"github.com/0xJacky/Nginx-UI/internal/user"
	"github.com/0xJacky/Nginx-UI/internal/validation"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/google/uuid"
	"github.com/uozi-tech/cosy"
	sqlite "github.com/uozi-tech/cosy-driver-sqlite"
	"github.com/uozi-tech/cosy/kernel"
	"github.com/uozi-tech/cosy/logger"
	cModel "github.com/uozi-tech/cosy/model"
	cSettings "github.com/uozi-tech/cosy/settings"
)

var Context context.Context

func Boot(ctx context.Context) {
	defer recovery()

	Context = ctx

	if cSettings.SLSSettings.Enable() {
		logger.InitAuditSLSProducer(ctx)
	}

	async := []func(){
		// First: a demo node swaps in fabricated providers, and several
		// consumers below build themselves behind a sync.Once. Installing after
		// them would silently have no effect.
		InitDemoOverrides,
		InitJsExtensionType,
		InitInstallSecret,
		InitNodeSecret,
		InitNodeInstanceID,
		InitCryptoSecret,
		analytic.Initialize,
		validation.Init,
		self_check.Init,
		func() {
			InitDatabase(ctx)
			cache.Init(ctx)
		},
		CheckAndCleanupOTA,
		WarnOfficialDockerEnvMissing,
	}

	syncs := []func(ctx context.Context){
		analytic.RecordServerAnalytic,
		event.InitEventSystem,
		event.InitWebSocketHub,
	}

	for _, v := range async {
		v()
	}

	for _, v := range syncs {
		name := runtime.FuncForPC(reflect.ValueOf(v).Pointer()).Name()
		go kernel.Run(ctx, name, v)
	}
}

func InitAfterDatabase(ctx context.Context) {
	syncs := []func(ctx context.Context){
		// First: the others may send notifications.
		notification.Init,
		// Before plugin.Init, which reads the last error of every plugin.
		storedmessages.CleanMessages,
		RestrictDataFilesAccess,
		InitUser,
		// Before registerPredefinedUser gives the first account a password,
		// which is how a new installation is told from an existing one, and
		// before plugin.Init, which sends the first marketplace requests.
		classifyMarketplaceConsent,
		registerPredefinedUser,
		cluster.RegisterPredefinedNodes,
		// Before sitecheck.Init, so the site prober sees the seeded rows.
		demo.Seed,
		sitecheck.Init,
		// Before cert.InitRegister, so plugin provided DNS-01 providers are
		// already registered when the certificate registry builds itself.
		plugin.Init,
		initPluginCapabilities,
	}

	for _, v := range syncs {
		v(ctx)
	}

	asyncs := []func(ctx context.Context){
		// The CA can keep a registration waiting for minutes, and issuance
		// uses the current accounts until the new ones are stored.
		RegisterAcmeUser,
		cert.InitRegister,
		cron.InitCronJobs,
		analytic.RetrieveNodesStatus,
		passkey.Init,
		mcp.Init,
		nginx_log.InitializeServices,
		user.InitTokenCache,
		ingress.Start,
		inspect.Start,
		replicate.Init,
		clustersync.InitPasswordFileRetry,
		storedmessages.CleanHistory,
	}

	for _, v := range asyncs {
		name := runtime.FuncForPC(reflect.ValueOf(v).Pointer()).Name()
		go kernel.Run(ctx, name, v)
	}
}

func recovery() {
	if err := recover(); err != nil {
		buf := make([]byte, 1024)
		runtime.Stack(buf, false)
		logger.Errorf("%s\n%s", err, buf)
	}
}

// RecoverWithLocalPanicLog writes a recovered panic to the local logger when
// the SLS producer is unavailable, then re-panics so Cosy can handle it.
func RecoverWithLocalPanicLog() {
	if err := recover(); err != nil {
		if !logger.HasSLSSupport() {
			logger.Errorf("Application initialization panic before SLS was ready: %v\n%s", err, debug.Stack())
		}
		panic(err)
	}
}

func InitDatabase(ctx context.Context) {
	cModel.ResolvedModels()
	// Skip install
	if settings.NodeSettings.SkipInstallation {
		skipInstall()
	}

	dbPath := filepath.Join(filepath.Dir(cSettings.ConfPath), settings.DatabaseSettings.GetName()+".db")
	helper.EnsurePrivateSQLiteFile(dbPath)
	db := cosy.InitDB(sqlite.Open(path.Dir(cSettings.ConfPath), settings.DatabaseSettings))
	helper.RestrictSQLiteDatabaseAccess(dbPath)
	model.Use(db)
	query.Init(db)
	if err := nodeauth.MigrateLegacyNodeCredentials(db); err != nil {
		logger.Fatal("Migrate legacy node credentials: ", err)
	}

	InitAfterDatabase(ctx)
}

// RestrictDataFilesAccess removes group and other access from the data files
// Nginx UI stores on disk: the inspection database and its side files, the
// install secret, the managed SSH private key and known_hosts, and local
// backup archives and key files written by auto-backup tasks.
func RestrictDataFilesAccess(_ context.Context) {
	if cSettings.ConfPath != "" {
		dataDir := filepath.Dir(cSettings.ConfPath)
		helper.RestrictFileAccess(filepath.Join(dataDir, system.InstallSecretFileName))
		helper.RestrictFileAccess(filepath.Join(dataDir, "known_hosts"))
	}
	helper.RestrictSQLiteDatabaseAccess(settings.InspectSettings.GetDatabasePath())
	helper.RestrictFileAccess(settings.DefaultHostPrivateKeyPath)
	if hostKey := settings.NginxSettings.GetHostPrivateKeyPath(); hostKey != settings.DefaultHostPrivateKeyPath {
		helper.RestrictFileAccess(hostKey)
	}
	backup.RestrictLocalBackupFiles()
}

func InitNodeSecret() {
	if settings.NodeSettings.Secret == "" {
		logger.Info("Secret is empty, generating...")
		uuidStr := uuid.New().String()
		err := settings.Update(func() {
			settings.NodeSettings.Secret = uuidStr
		})
		if err != nil {
			stopIfUnstorable("node secret", err)
			logger.Error("Error save settings", err)
		}
		logger.Info("Generated legacy node API secret")
	}
}

// stopIfUnstorable stops the boot when a generated value cannot be saved
// because app.ini itself stores a value it cannot write back. The value would
// be generated anew on every start, silently invalidating what was made with
// the previous one: sessions, service tokens, encrypted node credentials,
// backup manifests and the instance identity. An environment override that
// cannot be stored does not get here; app.ini keeps its stored value for it
// and the generated value is saved.
func stopIfUnstorable(what string, err error) {
	if settings.IsUnstorableValue(err) {
		logger.Fatalf("Cannot save the generated %s: %s", what, settings.UnstorableStoredValueMessage(err))
	}
}

// InitDemoOverrides swaps real providers for fabricated ones when this node is
// a public demo. It does nothing at all on a normal installation.
func InitDemoOverrides() {
	demo.Install()
}

func InitNodeInstanceID() {
	if settings.NodeSettings.InstanceID != "" {
		return
	}
	if err := settings.Update(func() {
		settings.NodeSettings.InstanceID = uuid.NewString()
	}); err != nil {
		stopIfUnstorable("node instance ID", err)
		logger.Fatal("Generate node instance ID: ", err)
	}
}

func InitInstallSecret() {
	if err := system.EnsureInstallSecret(); err != nil {
		logger.Error("Error preparing install secret", err)
	}
}

func InitCryptoSecret() {
	if settings.CryptoSettings.Secret == "" {
		logger.Info("Secret is empty, generating...")

		key := make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			logger.Error("Generate Secret failed: ", err)
			return
		}

		secret := hex.EncodeToString(key)

		err := settings.Update(func() {
			settings.CryptoSettings.Secret = secret
		})
		if err != nil {
			stopIfUnstorable("crypto secret", err)
			logger.Error("Error save settings", err)
		}
		logger.Info("Secret Generated")
	}
}

func InitJsExtensionType() {
	// Hack: fix wrong Content Type of .js file on some OS platforms
	// See https://github.com/golang/go/issues/32350
	_ = mime.AddExtensionType(".js", "text/javascript; charset=utf-8")
}

// WarnOfficialDockerEnvMissing tells the operator that the container lost the
// environment of the official image. Nginx UI still detects the image, but the
// same platform setting may drop other variables the image relies on.
func WarnOfficialDockerEnvMissing() {
	if helper.OfficialDockerEnvMissing() {
		logger.Warn("NGINX_UI_OFFICIAL_DOCKER is not set although this is the official Nginx UI image; " +
			"the container platform (for example an ECS/Fargate task definition) may be overriding the image environment")
	}
}

// CheckAndCleanupOTA Check and cleanup OTA update temporary containers
func CheckAndCleanupOTA() {
	if !helper.InNginxUIOfficialDocker() {
		// If running on Windows, clean up .nginx-ui.old.* files
		if runtime.GOOS == "windows" {
			execPath, err := os.Executable()
			if err != nil {
				logger.Error("Failed to get executable path:", err)
				return
			}

			execDir := filepath.Dir(execPath)
			logger.Info("Cleaning up .nginx-ui.old.* files on Windows in:", execDir)

			pattern := filepath.Join(execDir, ".nginx-ui.old.*")
			files, err := filepath.Glob(pattern)
			if err != nil {
				logger.Error("Failed to list .nginx-ui.old.* files:", err)
			} else {
				for _, file := range files {
					_ = os.Remove(file)
				}
			}
		}
		return
	}
	// Execute the third step cleanup operation at startup
	err := docker.UpgradeStepThree()
	if err != nil {
		logger.Error("Failed to cleanup OTA containers:", err)
	}
}

// initPluginCapabilities connects the plugin manager to the core registries
// that accept plugin provided implementations and to the access log feed,
// starts pushing issued certificates to their deploy targets and starts
// refreshing the generated blocklists and upstreams.
func initPluginCapabilities(ctx context.Context) {
	manager := plugin.GetManager()
	capability.RegisterDNS01(manager)
	capability.RegisterDNSRecords(manager)
	capability.RegisterNotify(manager)
	capability.RegisterProbe(manager)
	capability.RegisterMCP(manager)
	capability.RegisterStorage(manager)
	capability.RegisterDeploy(manager)
	capability.RegisterBlocklist(manager)
	capability.RegisterDiscovery(manager)
	capability.RegisterContent(manager)
	capability.RegisterLogSink(manager)
	capability.RegisterLogFiles(manager)
	certdeploy.Start(ctx)
	blocklist.Start(ctx)
	discovery.Start(ctx)
}
