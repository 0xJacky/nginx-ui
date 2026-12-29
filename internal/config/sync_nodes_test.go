package config

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/nodeauth"
	"github.com/0xJacky/Nginx-UI/internal/testdb"
	"github.com/0xJacky/Nginx-UI/internal/testpoll"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// syncNode stands in for a node that receives syncs and records their paths.
type syncNode struct {
	*model.Node
	mu   sync.Mutex
	seen []string
}

func (n *syncNode) requests() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return append([]string(nil), n.seen...)
}

// setupSyncNodesTest returns the path of a configuration file to sync.
func setupSyncNodesTest(t *testing.T) string {
	t.Helper()
	originalDB, originalQueryDB := model.UseDB(), query.Q.UnderlyingDB()
	originalConfigDir := settings.NginxSettings.ConfigDir
	originalSecret, originalInstanceID := settings.CryptoSettings.Secret, settings.NodeSettings.InstanceID
	database, err := gorm.Open(sqlite.Open(testdb.DSN(t)), &gorm.Config{})
	require.NoError(t, err)
	// The connections of an in-memory database lock whole tables against each
	// other, and the syncs write their notifications while the test reads.
	pool, err := database.DB()
	require.NoError(t, err)
	pool.SetMaxOpenConns(1)
	require.NoError(t, database.AutoMigrate(&model.Config{}, &model.Node{}, &model.Notification{}, &model.ExternalNotify{}))
	// A sync goes on after it stored its notification: it looks up the external
	// notifiers in the database of the test, which the cleanup below replaces.
	var delivered atomic.Int64
	require.NoError(t, database.Callback().Query().After("gorm:query").Register("test:delivered", func(tx *gorm.DB) {
		if tx.Statement.Table == "external_notifies" {
			delivered.Add(1)
		}
	}))
	model.Use(database)
	query.SetDefault(database)
	t.Cleanup(func() {
		require.Eventually(t, func() bool {
			var stored int64
			return database.Model(&model.Notification{}).Count(&stored).Error == nil && delivered.Load() >= stored
		}, 5*time.Second, 5*time.Millisecond, "a sync is still running")
		model.Use(originalDB)
		if originalQueryDB != nil {
			query.SetDefault(originalQueryDB)
		}
		settings.NginxSettings.ConfigDir = originalConfigDir
		settings.CryptoSettings.Secret, settings.NodeSettings.InstanceID = originalSecret, originalInstanceID
	})
	settings.CryptoSettings.Secret = "config-sync-nodes-test-root"
	settings.NodeSettings.InstanceID = "44444444-4444-4444-8444-444444444444"

	settings.NginxSettings.ConfigDir = t.TempDir()
	path := filepath.Join(settings.NginxSettings.ConfigDir, "conf.d", "example.conf")
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte("# example\n"), 0o644))
	return path
}

func newSyncNode(t *testing.T, name string, enabled bool, answer http.HandlerFunc) *syncNode {
	t.Helper()
	node := &syncNode{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		node.mu.Lock()
		node.seen = append(node.seen, r.URL.Path)
		node.mu.Unlock()
		answer(w, r)
	}))
	t.Cleanup(server.Close)

	node.Node = &model.Node{Name: name, URL: server.URL, AuthMethod: model.NodeAuthMethodLegacy, Enabled: enabled}
	require.NoError(t, model.UseDB().Create(node.Node).Error)
	secret, err := nodeauth.EncryptPrivateCredential(nodeauth.LegacyCredentialPurpose(node.ID), []byte("node-secret"))
	require.NoError(t, err)
	require.NoError(t, model.UseDB().Model(node.Node).Update("encrypted_legacy_secret", secret).Error)
	return node
}

func accept(w http.ResponseWriter, _ *http.Request) {
	_, _ = w.Write([]byte(`{"message":"ok"}`))
}

func notifications(t *testing.T, kind model.NotificationType) (found []model.Notification) {
	t.Helper()
	require.NoError(t, model.UseDB().Where("type = ?", kind).Order("title").Find(&found).Error)
	return found
}

// runEverySync runs each sync of a configuration file once.
func runEverySync(t *testing.T, cfg *model.Config, nodeIDs []uint64) {
	t.Helper()
	require.NoError(t, SyncToRemoteServer(context.Background(), cfg, ""))
	require.NoError(t, SyncRenameOnRemoteServer(context.Background(), cfg.Filepath, cfg.Filepath+".new", nodeIDs))
	require.NoError(t, SyncDeleteOnRemoteServer(context.Background(), cfg.Filepath, nodeIDs))
}

func TestSyncReportsARedirectOfTheNode(t *testing.T) {
	path := setupSyncNodesTest(t)
	node := newSyncNode(t, "moved", true, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/login", http.StatusTemporaryRedirect)
	})

	runEverySync(t, &model.Config{Name: "example.conf", Filepath: path, SyncNodeIds: []uint64{node.ID}}, []uint64{node.ID})

	require.Eventually(t, func() bool {
		return len(notifications(t, model.NotificationError)) == 3
	}, 5*time.Second, 10*time.Millisecond)
	var titles []string
	for _, found := range notifications(t, model.NotificationError) {
		titles = append(titles, found.Title)
		require.Contains(t, found.Content, node.URL)
		require.Contains(t, found.Content, "check the URL of the node")
	}
	require.Equal(t, []string{"Delete Remote Config Error", "Rename Remote Config Error", "Sync Config Error"}, titles)
	require.NotContains(t, node.requests(), "/login")
}

// An answer of the node other than 200 raises one notification, not two.
func TestSyncReportsARefusalOfTheNodeOnce(t *testing.T) {
	path := setupSyncNodesTest(t)
	node := newSyncNode(t, "refusing", true, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotAcceptable)
	})

	runEverySync(t, &model.Config{Name: "example.conf", Filepath: path, SyncNodeIds: []uint64{node.ID}}, []uint64{node.ID})

	require.Eventually(t, func() bool {
		return len(notifications(t, model.NotificationError)) == 3
	}, 5*time.Second, 10*time.Millisecond)
	testpoll.Never(t, func() bool {
		return len(notifications(t, model.NotificationError)) > 3
	}, 200*time.Millisecond, 20*time.Millisecond)
}

func TestSyncSkipsDisabledNodes(t *testing.T) {
	path := setupSyncNodesTest(t)
	enabled := newSyncNode(t, "enabled", true, accept)
	disabled := newSyncNode(t, "disabled", false, accept)
	inherited := newSyncNode(t, "inherited", false, accept)
	require.NoError(t, SaveDirectorySyncTargets(filepath.Dir(path), []uint64{inherited.ID}, true))
	nodeIDs := []uint64{enabled.ID, disabled.ID}
	cfg := &model.Config{Name: "example.conf", Filepath: path, SyncNodeIds: nodeIDs}
	require.NoError(t, model.UseDB().Create(cfg).Error)

	runEverySync(t, cfg, []uint64{enabled.ID, disabled.ID, inherited.ID})

	require.Eventually(t, func() bool {
		return len(notifications(t, model.NotificationSuccess)) == 3
	}, 5*time.Second, 10*time.Millisecond)
	require.ElementsMatch(t, []string{"/api/configs", "/api/config_rename", "/api/config_delete"}, enabled.requests())
	require.Empty(t, disabled.requests())
	require.Empty(t, inherited.requests())
	require.Empty(t, notifications(t, model.NotificationError))

	// The disabled nodes stay sync targets, so a later save reaches them.
	var stored model.Config
	require.NoError(t, model.UseDB().First(&stored, cfg.ID).Error)
	require.Equal(t, nodeIDs, stored.SyncNodeIds)
	targets, _ := EffectiveSyncTargets(&stored)
	require.Equal(t, []uint64{enabled.ID, disabled.ID, inherited.ID}, targets)

	require.NoError(t, model.UseDB().Model(&model.Node{}).Where("id IN ?", []uint64{disabled.ID, inherited.ID}).
		Update("enabled", true).Error)
	require.NoError(t, SyncToRemoteServer(context.Background(), &stored, ""))
	require.Eventually(t, func() bool {
		return len(disabled.requests()) == 1 && len(inherited.requests()) == 1 &&
			len(notifications(t, model.NotificationSuccess)) == 6
	}, 5*time.Second, 10*time.Millisecond)
}
