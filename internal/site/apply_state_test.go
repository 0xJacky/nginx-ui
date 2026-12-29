package site

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/internal/nodeauth"
	"github.com/0xJacky/Nginx-UI/model"
	appsettings "github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/require"
)

func TestSyncSavePreparesInspectionBeforeSaving(t *testing.T) {
	for _, status := range []int{http.StatusOK, http.StatusConflict} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			confDir, _ := setupSiteMutationTest(t)
			database := model.UseDB()
			require.NoError(t, database.AutoMigrate(
				&model.Namespace{}, &model.Node{}, &model.Notification{}, &model.ExternalNotify{}))
			originalSecret, originalInstanceID := appsettings.CryptoSettings.Secret, appsettings.NodeSettings.InstanceID
			t.Cleanup(func() {
				appsettings.CryptoSettings.Secret = originalSecret
				appsettings.NodeSettings.InstanceID = originalInstanceID
			})
			appsettings.CryptoSettings.Secret = "site-inspect-sync-test-root"
			appsettings.NodeSettings.InstanceID = "11111111-1111-4111-8111-111111111111"
			var mu sync.Mutex
			var paths []string
			var prepared struct {
				Address string `json:"address"`
				Block   string `json:"block"`
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				paths = append(paths, r.URL.Path)
				if r.URL.Path == "/api/node/inspect/prepare" {
					if err := json.NewDecoder(r.Body).Decode(&prepared); err != nil {
						http.Error(w, err.Error(), http.StatusBadRequest)
						return
					}
					w.WriteHeader(status)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"apply_state":"applied"}`))
			}))
			t.Cleanup(server.Close)
			node := &model.Node{Name: "edge", URL: server.URL, Enabled: true, AuthMethod: model.NodeAuthMethodLegacy}
			require.NoError(t, database.Create(node).Error)
			secret, err := nodeauth.EncryptPrivateCredential(nodeauth.LegacyCredentialPurpose(node.ID), []byte("node-secret"))
			require.NoError(t, err)
			require.NoError(t, database.Model(node).Update("encrypted_legacy_secret", secret).Error)
			path := filepath.Join(confDir, "sites-available", "example")
			require.NoError(t, os.WriteFile(path, []byte("server {}\n"), 0o644))
			require.NoError(t, database.Create(&model.Site{Path: path, SyncNodeIDs: []uint64{node.ID}}).Error)
			content := "server { access_log syslog:server=127.0.0.1:51400,tag=nginx_ui_inspect nginx_ui_inspect; }\n"
			syncSave(context.Background(), "example", content)
			mu.Lock()
			defer mu.Unlock()
			require.Equal(t, "127.0.0.1:51400", prepared.Address)
			require.Equal(t, "http", prepared.Block)
			if status == http.StatusOK {
				require.Equal(t, []string{"/api/node/inspect/prepare", "/api/sites/example"}, paths)
			} else {
				require.Equal(t, []string{"/api/node/inspect/prepare"}, paths)
			}
		})
	}
}

// The sender tells a change that is live on a node from one that only waits
// for a reload there (issue #2182).
func TestSyncSaveReportsTheApplyStateOfTheNode(t *testing.T) {
	const name = "staged"
	cases := []struct {
		name, response string
		wantType       model.NotificationType
		wantTitle      string
		wantContent    string
	}{
		{
			name: "applied", response: `{"apply_state":"applied"}`,
			wantType: model.NotificationSuccess, wantTitle: "Save Remote Site Success",
			wantContent: "Site %{name} is saved to %{node} and applied",
		},
		{
			name: "reload pending", response: `{"apply_state":"reload_pending"}`,
			wantType: model.NotificationInfo, wantTitle: "Remote Site Reload Pending",
			wantContent: "Site %{name} is saved to %{node} but not live yet, reload Nginx on the node to apply it",
		},
		{
			name: "not enabled on the node", response: `{"apply_state":"not_enabled"}`,
			wantType: model.NotificationSuccess, wantTitle: "Save Remote Site Success",
			wantContent: "Save site %{name} to %{node} successfully",
		},
		{
			name: "older node that does not say", response: `{"status":"enabled"}`,
			wantType: model.NotificationSuccess, wantTitle: "Save Remote Site Success",
			wantContent: "Save site %{name} to %{node} successfully",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			confDir, _ := setupSiteMutationTest(t)
			database := model.UseDB()
			require.NoError(t, database.AutoMigrate(
				&model.Namespace{}, &model.Node{}, &model.Notification{}, &model.ExternalNotify{}))

			originalSecret, originalInstanceID := appsettings.CryptoSettings.Secret, appsettings.NodeSettings.InstanceID
			t.Cleanup(func() {
				appsettings.CryptoSettings.Secret = originalSecret
				appsettings.NodeSettings.InstanceID = originalInstanceID
			})
			appsettings.CryptoSettings.Secret = "site-apply-state-test-root"
			appsettings.NodeSettings.InstanceID = "11111111-1111-4111-8111-111111111111"

			server := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, _ *http.Request) {
				response.Header().Set("Content-Type", "application/json")
				_, _ = response.Write([]byte(tc.response))
			}))
			t.Cleanup(server.Close)
			node := &model.Node{
				Name: "edge-1", URL: server.URL, Enabled: true,
				AuthMethod: model.NodeAuthMethodLegacy, CredentialStatus: model.NodeCredentialStatusActive,
			}
			require.NoError(t, database.Create(node).Error)
			secret, err := nodeauth.EncryptPrivateCredential(
				nodeauth.LegacyCredentialPurpose(node.ID), []byte("node-secret"))
			require.NoError(t, err)
			require.NoError(t, database.Model(node).Update("encrypted_legacy_secret", secret).Error)

			// A site without a namespace, synced to a directly selected node.
			path := filepath.Join(confDir, "sites-available", name)
			require.NoError(t, os.WriteFile(path, []byte("server {}\n"), 0o644))
			require.NoError(t, database.Create(&model.Site{Path: path, SyncNodeIDs: []uint64{node.ID}}).Error)

			syncSave(context.Background(), name, "server {}\n")

			var notifications []model.Notification
			require.NoError(t, database.Find(&notifications).Error)
			require.Len(t, notifications, 1)
			require.Equal(t, tc.wantType, notifications[0].Type)
			require.Equal(t, tc.wantTitle, notifications[0].Title)
			require.Equal(t, tc.wantContent, notifications[0].Content)
		})
	}
}

func TestSaveReportsTheApplyState(t *testing.T) {
	cases := []struct {
		name       string
		isEnabled  bool
		postAction string
		want       config.ApplyState
	}{
		{name: "reloaded", isEnabled: true, postAction: model.PostSyncActionReloadNginx, want: config.ApplyStateApplied},
		{name: "no action", isEnabled: true, want: config.ApplyStateReloadPending},
		{name: "action none", isEnabled: true, postAction: model.PostSyncActionNone, want: config.ApplyStateReloadPending},
		{name: "not enabled", postAction: model.PostSyncActionReloadNginx, want: config.ApplyStateNotEnabled},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			confDir, _ := setupSiteMutationTest(t)
			t.Cleanup(WaitForSync)
			path := filepath.Join(confDir, "sites-available", "staged")
			require.NoError(t, os.WriteFile(path, []byte("server {}\n"), 0o644))
			if tc.isEnabled {
				require.NoError(t, os.Symlink(path, filepath.Join(confDir, "sites-enabled", "staged")))
			}

			var state config.ApplyState
			require.NoError(t, Save(context.Background(), "staged", "server {\n    listen 81;\n}\n", true, 0, nil, tc.postAction,
				ReportApplyState(&state)))
			require.Equal(t, tc.want, state)
		})
	}
}
