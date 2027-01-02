package site

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	internalconfig "github.com/0xJacky/Nginx-UI/internal/config"
	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/internal/ngxconf/ast"
	"github.com/0xJacky/Nginx-UI/internal/nodeauth"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/require"
	"github.com/uozi-tech/cosy"
	cosysettings "github.com/uozi-tech/cosy/settings"
)

// restrictedMaintenanceSite holds restricted statements an administrator
// saved through the two-factor step-up, at the http level, in the server, in
// a location and in an included file.
const restrictedMaintenanceSite = `js_import main from conf.d/main.js;
js_set $site_value main.value;
perl_set $site_perl 'sub { my $r = shift; return "a;b{c}"; }';
lua_package_path "/srv/lua/?.lua;;";
init_by_lua_block {
	local greeting = "a; b { }"
  if greeting then
		ngx.log(ngx.ERR, greeting) end
}
server {
    listen 80;
    server_name example.com;
    include snippets/tls-keylog.conf;
    ssl_key_log /srv/keys/direct.log;
    access_log /srv/logs/example.log;
    location /njs {
        js_content main.handler;
    }
}
`

func requireNoMaintenanceConfig(t *testing.T, name string) {
	t.Helper()
	path, err := ResolveEnabledMaintenancePath(name)
	require.NoError(t, err)
	_, statErr := os.Lstat(path)
	require.True(t, os.IsNotExist(statErr), "maintenance config must not be written, stat error: %v", statErr)
}

func requireCosyError(t *testing.T, err error, want error) {
	t.Helper()
	require.Error(t, err)
	_, isRestricted := errors.AsType[*internalconfig.RestrictedDirectiveError](err)
	require.False(t, isRestricted, "a generated file has no step-up, got %T", err)
	got, ok := errors.AsType[*cosy.Error](err)
	require.True(t, ok, "expected a cosy error, got %v", err)
	wantErr, ok := errors.AsType[*cosy.Error](want)
	require.True(t, ok)
	require.Equal(t, wantErr.Scope, got.Scope, "error %v", err)
	require.Equal(t, wantErr.Code, got.Code, "error %v", err)
}

// An ordinary site switches into maintenance mode in both branches.
func TestEnableMaintenanceSwitchesOrdinarySite(t *testing.T) {
	for _, branch := range maintenanceBranches {
		t.Run(branch.name, func(t *testing.T) {
			_, _, enabledPath := setupMaintenanceSite(t, "example.com",
				"upstream backend { server 127.0.0.1:8080; }\nserver {\n    listen 80;\n    server_name example.com;\n    location / { proxy_pass http://backend; }\n}\n")
			settings.NginxSettings.MaintenanceBypassIP = branch.bypassIP

			require.NoError(t, EnableMaintenance(context.Background(), "example.com"))

			content := readMaintenanceConfig(t, "example.com")
			require.Contains(t, content, "upstream backend")
			require.Contains(t, content, "rewrite ^ /pages/maintenance break;")
			require.Contains(t, content, "proxy_pass http://127.0.0.1:9180;")
			_, statErr := os.Lstat(enabledPath)
			require.True(t, os.IsNotExist(statErr), "the site must be swapped for its maintenance config")
		})
	}
}

// Restricted statements the site itself holds are carried into the
// maintenance configuration without the step-up: they were confirmed when the
// site was saved.
func TestEnableMaintenanceKeepsRestrictedStatementsOfTheSite(t *testing.T) {
	for _, branch := range maintenanceBranches {
		t.Run(branch.name, func(t *testing.T) {
			setupMaintenanceSite(t, "example.com", restrictedMaintenanceSite)
			settings.NginxSettings.MaintenanceBypassIP = branch.bypassIP

			require.NoError(t, EnableMaintenance(context.Background(), "example.com"))

			content := readMaintenanceConfig(t, "example.com")
			for _, statement := range []string{
				"js_import main from conf.d/main.js;",
				"perl_set $site_perl",
				"init_by_lua_block",
				"ssl_key_log /srv/keys/direct.log;",
			} {
				require.Contains(t, content, statement)
			}
			if branch.bypassIP == "" {
				// The plain branch expands the TLS include.
				require.Contains(t, content, "ssl_key_log /srv/keys/included.log;")
			} else {
				require.Contains(t, content, "access_log /srv/logs/example.log;")
				require.Contains(t, content, "js_content main.handler;")
			}
		})
	}
}

// useMaintenanceConfigBuilder makes EnableMaintenance write what build
// returns for the configuration it would have generated.
func useMaintenanceConfigBuilder(t *testing.T, build func(generated string) string) {
	t.Helper()
	original := buildMaintenanceConfig
	buildMaintenanceConfig = func(conf *ast.Config, baseDir, siteName string, payload MaintenancePayload) string {
		return build(original(conf, baseDir, siteName, payload))
	}
	t.Cleanup(func() { buildMaintenanceConfig = original })
}

// A restricted statement in the generated configuration that the site does
// not hold is refused, and the site keeps serving its own configuration.
func TestEnableMaintenanceRefusesRestrictedStatementTheSiteDoesNotHold(t *testing.T) {
	cases := []struct {
		name   string
		inject func(generated string) string
		want   error
	}{
		{
			name: "write path",
			inject: func(generated string) string {
				return generated + "server {\n    listen 8081;\n    access_log /etc/nginx-ui-generated.log;\n}\n"
			},
			want: internalconfig.ErrConfigWritePathNotAllowed,
		},
		{
			name: "other script",
			inject: func(generated string) string {
				return "js_import other from conf.d/other.js;\n" + generated
			},
			want: internalconfig.ErrConfigDirectiveNotAllowed,
		},
		{
			name: "other Lua code",
			inject: func(generated string) string {
				return strings.Replace(generated, "ngx.log(ngx.ERR, greeting)", "os.execute(greeting)", 1)
			},
			want: internalconfig.ErrConfigDirectiveNotAllowed,
		},
		{
			name: "same directive elsewhere",
			inject: func(generated string) string {
				return strings.Replace(generated, "location ^~ /.well-known/acme-challenge {",
					"location ^~ /.well-known/acme-challenge {\n        access_log /srv/logs/other.log;", 1)
			},
			want: internalconfig.ErrConfigWritePathNotAllowed,
		},
	}

	for _, branch := range maintenanceBranches {
		for _, tc := range cases {
			t.Run(branch.name+"/"+tc.name, func(t *testing.T) {
				_, availablePath, enabledPath := setupMaintenanceSite(t, "example.com", restrictedMaintenanceSite)
				settings.NginxSettings.MaintenanceBypassIP = branch.bypassIP
				useMaintenanceConfigBuilder(t, func(generated string) string {
					injected := tc.inject(generated)
					require.NotEqual(t, generated, injected, "the case must change the generated config")
					return injected
				})

				err := EnableMaintenance(context.Background(), "example.com")

				requireCosyError(t, err, tc.want)
				requireNoMaintenanceConfig(t, "example.com")
				target, linkErr := os.Readlink(enabledPath)
				require.NoError(t, linkErr, "the site must stay enabled")
				require.Equal(t, availablePath, target)
			})
		}
	}
}

// maintenanceSyncNode starts a node that answers every request and counts
// the maintenance requests for name.
func maintenanceSyncNode(t *testing.T, name string, deployMode string) (*atomic.Int32, *model.Namespace) {
	t.Helper()
	database := model.UseDB()
	require.NoError(t, database.AutoMigrate(&model.Namespace{}, &model.Node{}, &model.Notification{}, &model.ExternalNotify{}))

	originalCryptoSecret := settings.CryptoSettings.Secret
	originalInstanceID := settings.NodeSettings.InstanceID
	t.Cleanup(func() {
		settings.CryptoSettings.Secret = originalCryptoSecret
		settings.NodeSettings.InstanceID = originalInstanceID
	})
	settings.CryptoSettings.Secret = "site-maintenance-sync-test-root"
	settings.NodeSettings.InstanceID = "33333333-3333-4333-8333-333333333333"
	// Registered after the settings above, so the replication finishes
	// before they are restored.
	t.Cleanup(WaitForSync)

	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/api/sites/"+name+"/maintenance" {
			requests.Add(1)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"message":"ok"}`))
	}))
	t.Cleanup(server.Close)

	node := &model.Node{
		Name:             "node-1",
		URL:              server.URL,
		AuthMethod:       model.NodeAuthMethodLegacy,
		CredentialStatus: model.NodeCredentialStatusActive,
		Enabled:          true,
	}
	require.NoError(t, database.Create(node).Error)
	secret, err := nodeauth.EncryptPrivateCredential(nodeauth.LegacyCredentialPurpose(node.ID), []byte("node-secret"))
	require.NoError(t, err)
	require.NoError(t, database.Model(node).Update("encrypted_legacy_secret", secret).Error)

	namespace := &model.Namespace{
		Name:        "maintenance-sync",
		SyncNodeIds: []uint64{node.ID},
		DeployMode:  deployMode,
	}
	require.NoError(t, database.Create(namespace).Error)
	return &requests, namespace
}

// A site of a remote namespace only asks its nodes to switch; nothing is
// generated or validated locally, whatever the site holds.
func TestEnableMaintenanceForRemoteDeployOnlyDispatches(t *testing.T) {
	_, availablePath, enabledPath := setupMaintenanceSite(t, "example.com", restrictedMaintenanceSite)
	require.NoError(t, os.Remove(enabledPath))
	requests, namespace := maintenanceSyncNode(t, "example.com", model.DeployModeRemote)
	require.NoError(t, model.UseDB().Create(&model.Site{Path: availablePath, NamespaceID: namespace.ID, RemoteEnabled: true}).Error)

	require.NoError(t, EnableMaintenance(context.Background(), "example.com"))
	WaitForSync()

	require.EqualValues(t, 1, requests.Load())
	requireNoMaintenanceConfig(t, "example.com")
}

// A local site with sync nodes switches locally and then on its nodes; a
// refused switch is not sent to them.
func TestEnableMaintenanceSyncsOnlyAfterTheLocalSwitch(t *testing.T) {
	t.Run("switched", func(t *testing.T) {
		_, availablePath, _ := setupMaintenanceSite(t, "example.com", restrictedMaintenanceSite)
		requests, namespace := maintenanceSyncNode(t, "example.com", model.DeployModeLocal)
		require.NoError(t, model.UseDB().Create(&model.Site{Path: availablePath, NamespaceID: namespace.ID}).Error)

		require.NoError(t, EnableMaintenance(context.Background(), "example.com"))
		WaitForSync()

		require.EqualValues(t, 1, requests.Load())
		require.Contains(t, readMaintenanceConfig(t, "example.com"), "js_import main from conf.d/main.js;")
	})

	t.Run("refused", func(t *testing.T) {
		_, availablePath, _ := setupMaintenanceSite(t, "example.com", restrictedMaintenanceSite)
		requests, namespace := maintenanceSyncNode(t, "example.com", model.DeployModeLocal)
		require.NoError(t, model.UseDB().Create(&model.Site{Path: availablePath, NamespaceID: namespace.ID}).Error)
		useMaintenanceConfigBuilder(t, func(generated string) string {
			return "js_import other from conf.d/other.js;\n" + generated
		})

		requireCosyError(t, EnableMaintenance(context.Background(), "example.com"), internalconfig.ErrConfigDirectiveNotAllowed)
		WaitForSync()

		require.EqualValues(t, 0, requests.Load())
		requireNoMaintenanceConfig(t, "example.com")
	})
}

// A site nginx-ui could not save itself, because a comment is in another
// encoding or holds a control character, still switches into maintenance
// mode, with and without restricted statements.
func TestEnableMaintenanceKeepsSiteWithForeignBytes(t *testing.T) {
	sites := map[string]string{
		"latin-1 comment":              "# caf\xe9\nserver {\n    listen 80;\n    server_name example.com;\n    # r\xe9sum\xe9\n    location / { return 200; }\n}\n",
		"latin-1 comment and njs":      "# caf\xe9\njs_import main from conf.d/main.js;\nserver {\n    listen 80;\n    server_name example.com;\n    location / { js_content main.handler; }\n}\n",
		"control character in comment": "# bell \x07\nserver {\n    listen 80;\n    server_name example.com;\n    # tab\x0b\n    location / { return 200; }\n}\n",
	}
	for _, branch := range maintenanceBranches {
		for name, content := range sites {
			t.Run(branch.name+"/"+name, func(t *testing.T) {
				setupMaintenanceSite(t, "example.com", content)
				settings.NginxSettings.MaintenanceBypassIP = branch.bypassIP

				require.NoError(t, EnableMaintenance(context.Background(), "example.com"))
				require.Contains(t, readMaintenanceConfig(t, "example.com"), "rewrite ^ /pages/maintenance break;")
			})
		}
	}
}

// Control characters in the maintenance details become spaces, so the
// generated configuration passes the content check.
func TestEnableMaintenanceSanitizesControlCharactersInDetails(t *testing.T) {
	for _, branch := range maintenanceBranches {
		t.Run(branch.name, func(t *testing.T) {
			setupMaintenanceSite(t, "example.com", "server {\n    listen 80;\n    server_name example.com;\n}\n")
			settings.NginxSettings.MaintenanceBypassIP = branch.bypassIP

			require.NoError(t, EnableMaintenanceWithPayload(context.Background(), "example.com", &MaintenancePayload{
				Contact:             "ops\x07@example.com",
				AdditionInformation: "line one\r\nline\ttwo\x00",
			}))

			content := readMaintenanceConfig(t, "example.com")
			require.Contains(t, content, `proxy_set_header X-Maintenance-Contact "ops @example.com";`)
			require.Contains(t, content, `proxy_set_header X-Maintenance-Additional-Information "line one  line two";`)
		})
	}
}

// An empty Lua block of the site is carried over in both branches.
func TestEnableMaintenanceKeepsEmptyLuaBlock(t *testing.T) {
	for _, branch := range maintenanceBranches {
		t.Run(branch.name, func(t *testing.T) {
			setupMaintenanceSite(t, "example.com", "init_by_lua_block {}\nserver {\n    listen 80;\n    server_name example.com;\n}\n")
			settings.NginxSettings.MaintenanceBypassIP = branch.bypassIP

			require.NoError(t, EnableMaintenance(context.Background(), "example.com"))
			require.Contains(t, readMaintenanceConfig(t, "example.com"), "init_by_lua_block")
		})
	}
}

func TestMaintenanceRefusesDataDirServeForServiceToken(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "nginx-ui-data")
	require.NoError(t, os.MkdirAll(dataDir, 0o755))
	prevConfPath := cosysettings.ConfPath
	t.Cleanup(func() {
		cosysettings.ConfPath = prevConfPath
	})
	cosysettings.ConfPath = filepath.Join(dataDir, "app.ini")

	dataSiteContent := "server {\n    listen 80;\n    server_name data.example.com;\n    root " + dataDir + ";\n}\n"

	t.Run("enable maintenance refuses site serving data dir for service token", func(t *testing.T) {
		setupMaintenanceSite(t, "data.example.com", dataSiteContent)
		err := EnableMaintenanceWithPayload(context.Background(), "data.example.com", nil, RefuseDataDirServe(true))
		requireCosyError(t, err, internalconfig.ErrConfigDataDirServeNotAllowed)
		requireNoMaintenanceConfig(t, "data.example.com")
	})

	t.Run("disable maintenance refuses restoring site serving data dir for service token", func(t *testing.T) {
		_, _, enabledPath := setupMaintenanceSite(t, "data.example.com", dataSiteContent)
		// Administrator puts the site into maintenance mode first.
		require.NoError(t, EnableMaintenanceWithPayload(context.Background(), "data.example.com", nil))
		_, statErr := os.Lstat(enabledPath)
		require.True(t, os.IsNotExist(statErr))

		// Service token must not be able to activate the site by disabling maintenance.
		err := DisableMaintenance(context.Background(), "data.example.com", RefuseDataDirServe(true))
		requireCosyError(t, err, internalconfig.ErrConfigDataDirServeNotAllowed)
		_, statErr = os.Lstat(enabledPath)
		require.True(t, os.IsNotExist(statErr), "original site must stay disabled")
	})

	t.Run("ordinary site maintenance enable and disable stay allowed for service token", func(t *testing.T) {
		webRoot := filepath.Join(t.TempDir(), "www")
		require.NoError(t, os.MkdirAll(webRoot, 0o755))
		ordinary := "server {\n    listen 80;\n    server_name ok.example.com;\n    root " + webRoot + "/$host;\n}\n"
		_, _, enabledPath := setupMaintenanceSite(t, "ok.example.com", ordinary)

		require.NoError(t, EnableMaintenanceWithPayload(context.Background(), "ok.example.com", nil, RefuseDataDirServe(true)))
		require.NoError(t, DisableMaintenance(context.Background(), "ok.example.com", RefuseDataDirServe(true)))
		_, statErr := os.Lstat(enabledPath)
		require.NoError(t, statErr)
	})

	t.Run("maintenance sync propagates service token context", func(t *testing.T) {
		webRoot := filepath.Join(t.TempDir(), "www")
		require.NoError(t, os.MkdirAll(webRoot, 0o755))
		ordinary := "server {\n    listen 80;\n    server_name sync.example.com;\n    root " + webRoot + ";\n}\n"
		_, availablePath, _ := setupMaintenanceSite(t, "sync.example.com", ordinary)

		var seenQueries []string
		remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodGet && r.URL.Path == nodeauth.ConfigCapabilityPath {
				if r.URL.Query().Has(nodeauth.ProxyServiceTokenQuery) {
					w.Header().Set(nodeauth.ConfigDataDirProtectedHeader, "?1")
				}
				w.WriteHeader(http.StatusOK)
				return
			}
			seenQueries = append(seenQueries, r.URL.Path+"?"+r.URL.RawQuery)
			w.WriteHeader(http.StatusOK)
		}))
		t.Cleanup(remote.Close)

		db := model.UseDB()
		require.NoError(t, db.AutoMigrate(&model.Node{}, &model.NodeCredential{}, &model.Namespace{}, &model.Notification{}, &model.ExternalNotify{}))
		prevCrypto := settings.CryptoSettings.Secret
		prevInstanceID := settings.NodeSettings.InstanceID
		settings.CryptoSettings.Secret = "maintenance-sync-test-secret"
		settings.NodeSettings.InstanceID = "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
		t.Cleanup(func() {
			settings.CryptoSettings.Secret = prevCrypto
			settings.NodeSettings.InstanceID = prevInstanceID
		})
		t.Cleanup(WaitForSync)

		node := &model.Node{Name: "child", URL: remote.URL, AuthMethod: model.NodeAuthMethodLegacy, CredentialStatus: model.NodeCredentialStatusActive, Enabled: true}
		require.NoError(t, db.Create(node).Error)
		encrypted, encErr := nodeauth.EncryptPrivateCredential(nodeauth.LegacyCredentialPurpose(node.ID), []byte("synthetic-secret"))
		require.NoError(t, encErr)
		require.NoError(t, db.Model(node).Update("encrypted_legacy_secret", encrypted).Error)

		ns := &model.Namespace{Name: "sync-ns", SyncNodeIds: []uint64{node.ID}, DeployMode: model.DeployModeLocal}
		require.NoError(t, db.Create(ns).Error)
		require.NoError(t, db.Create(&model.Site{Path: availablePath, NamespaceID: ns.ID}).Error)

		reqCtx1, cancel1 := context.WithCancel(internalmcp.WithServiceToken(context.Background()))
		require.NoError(t, EnableMaintenanceWithPayload(reqCtx1, "sync.example.com", nil, RefuseDataDirServe(true)))
		cancel1()
		WaitForSync()

		reqCtx2, cancel2 := context.WithCancel(internalmcp.WithServiceToken(context.Background()))
		require.NoError(t, DisableMaintenance(reqCtx2, "sync.example.com", RefuseDataDirServe(true)))
		cancel2()
		WaitForSync()

		reqCtx3, cancel3 := context.WithCancel(internalmcp.WithServiceToken(context.Background()))
		require.NoError(t, Save(reqCtx3, "sync.example.com", ordinary, true, ns.ID, []uint64{node.ID}, model.PostSyncActionReloadNginx, RefuseDataDirServe(true)))
		cancel3()
		WaitForSync()

		require.Len(t, seenQueries, 4)
		for _, q := range seenQueries {
			require.Contains(t, q, "__nginx_ui_proxy_service_token=1")
		}
	})
}
