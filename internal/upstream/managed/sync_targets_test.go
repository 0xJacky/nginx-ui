package managed

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/internal/nodeauth"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// syncNode is a remote node that records the config writes it receives.
type syncNode struct {
	id     uint64
	writes chan config.SyncConfigPayload
}

func newSyncNode(t *testing.T, name string) *syncNode {
	t.Helper()

	db := model.UseDB()
	require.NoError(t, db.AutoMigrate(&model.Notification{}, &model.ExternalNotify{}))
	// Nodes are written to concurrently, and a shared in-memory database refuses
	// a second writer instead of waiting for the first.
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	originalSecret, originalInstanceID := settings.CryptoSettings.Secret, settings.NodeSettings.InstanceID
	t.Cleanup(func() {
		settings.CryptoSettings.Secret = originalSecret
		settings.NodeSettings.InstanceID = originalInstanceID
	})
	settings.CryptoSettings.Secret = "upstream-sync-test-root"
	settings.NodeSettings.InstanceID = "11111111-1111-4111-8111-111111111111"

	node := &syncNode{writes: make(chan config.SyncConfigPayload, 8)}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload config.SyncConfigPayload
		if r.URL.Path == "/api/configs" {
			_ = json.NewDecoder(r.Body).Decode(&payload)
		}
		_, _ = w.Write([]byte(`{}`))
		node.writes <- payload
	}))
	t.Cleanup(server.Close)

	record := &model.Node{
		Name: name, URL: server.URL, Enabled: true,
		AuthMethod: model.NodeAuthMethodLegacy, CredentialStatus: model.NodeCredentialStatusActive,
	}
	require.NoError(t, db.Create(record).Error)
	secret, err := nodeauth.EncryptPrivateCredential(nodeauth.LegacyCredentialPurpose(record.ID), []byte("node-secret"))
	require.NoError(t, err)
	require.NoError(t, db.Model(record).Update("encrypted_legacy_secret", secret).Error)
	node.id = record.ID
	return node
}

func (n *syncNode) receive(t *testing.T) config.SyncConfigPayload {
	t.Helper()
	select {
	case payload := <-n.writes:
		return payload
	case <-time.After(5 * time.Second):
		t.Fatal("the node received no config")
		return config.SyncConfigPayload{}
	}
}

// waitForNotifications blocks until the background syncs have reported count
// results, so none of them outlives the test database.
func waitForNotifications(t *testing.T, count int64) {
	t.Helper()
	require.Eventually(t, func() bool {
		got, err := query.Notification.Count()
		return err == nil && got == count
	}, 5*time.Second, 10*time.Millisecond)
}

func deployDirectory(t *testing.T, dir string, nodeIDs ...uint64) {
	t.Helper()
	require.NoError(t, config.SaveDirectorySyncTargets(dir, nodeIDs, true))
}

func TestCreateWithTargetsReplicatesTheGroupAndItsLaterChanges(t *testing.T) {
	setupStoreTest(t)
	node := newSyncNode(t, "edge-1")

	detail, err := SaveWithTargets(pool("backend_pool", "127.0.0.1:8081", "127.0.0.1:8082"), true, "admin",
		&SyncTargets{NodeIDs: []uint64{node.id}, Overwrite: true})
	require.NoError(t, err)
	assert.Equal(t, []uint64{node.id}, detail.NodeIDs)
	assert.True(t, detail.Overwrite)
	assert.Empty(t, detail.InheritedNodeIDs)

	payload := node.receive(t)
	assert.Equal(t, "upstream-backend_pool.conf", payload.Name)
	assert.Equal(t, "/conf.d", payload.BaseDir)
	assert.True(t, payload.Overwrite)
	assert.Contains(t, payload.Content, "server 127.0.0.1:8081;")

	// Switching a server down saves without naming targets; it must follow to
	// the chosen node and keep it chosen.
	updated := pool("backend_pool", "127.0.0.1:8081", "127.0.0.1:8082")
	updated.Servers[1].Down = true
	detail, err = Save(updated, false, "admin")
	require.NoError(t, err)
	assert.Equal(t, []uint64{node.id}, detail.NodeIDs)
	assert.Contains(t, node.receive(t).Content, "server 127.0.0.1:8082 down;")
	waitForNotifications(t, 2)
}

func TestSaveWithTargetsStoresThemOnTheConfigRecord(t *testing.T) {
	setupStoreTest(t)

	detail, err := SaveWithTargets(pool("backend_pool", "127.0.0.1:8081"), true, "",
		&SyncTargets{NodeIDs: []uint64{7, 8, 7}, Overwrite: true})
	require.NoError(t, err)

	q := query.Config
	record, err := q.Where(q.Filepath.Eq(detail.Path)).First()
	require.NoError(t, err)
	assert.Equal(t, []uint64{7, 8}, record.SyncNodeIds)
	assert.True(t, record.SyncOverwrite)

	// Targets set by the config editor show up here as well.
	_, err = q.Where(q.ID.Eq(record.ID)).Select(q.SyncNodeIds, q.SyncOverwrite).
		Updates(&model.Config{SyncNodeIds: []uint64{9}})
	require.NoError(t, err)
	detail, err = Get("backend_pool")
	require.NoError(t, err)
	assert.Equal(t, []uint64{9}, detail.NodeIDs)
	assert.False(t, detail.Overwrite)

	// An empty selection clears them.
	detail, err = SaveWithTargets(pool("backend_pool", "127.0.0.1:8081"), false, "", &SyncTargets{NodeIDs: []uint64{}})
	require.NoError(t, err)
	assert.Empty(t, detail.NodeIDs)
}

func TestInheritedTargetsAreReportedApartAndSurviveASave(t *testing.T) {
	confDir := setupStoreTest(t)
	inherited := newSyncNode(t, "edge-1")
	own := newSyncNode(t, "edge-2")
	assert.Empty(t, InheritedSyncNodeIDs())
	deployDirectory(t, filepath.Join(confDir, "conf.d"), inherited.id)
	assert.Equal(t, []uint64{inherited.id}, InheritedSyncNodeIDs())

	detail, err := SaveWithTargets(pool("backend_pool", "127.0.0.1:8081"), true, "",
		&SyncTargets{NodeIDs: []uint64{own.id}, Overwrite: true})
	require.NoError(t, err)
	assert.Equal(t, []uint64{own.id}, detail.NodeIDs)
	assert.Equal(t, []uint64{inherited.id}, detail.InheritedNodeIDs)
	own.receive(t)
	inherited.receive(t)

	// Clearing the group's own targets leaves the directory deploy in place.
	detail, err = SaveWithTargets(pool("backend_pool", "127.0.0.1:8081"), false, "", &SyncTargets{})
	require.NoError(t, err)
	assert.Empty(t, detail.NodeIDs)
	assert.Equal(t, []uint64{inherited.id}, detail.InheritedNodeIDs)
	assert.True(t, inherited.receive(t).Overwrite)
	waitForNotifications(t, 3)
	assert.Empty(t, own.writes)
}

func TestRejectedSaveKeepsTheStoredTargets(t *testing.T) {
	setupStoreTest(t)
	_, err := SaveWithTargets(pool("backend_pool", "127.0.0.1:8081"), true, "", &SyncTargets{NodeIDs: []uint64{7}})
	require.NoError(t, err)

	settings.NginxSettings.TestConfigCmd = failingTestConfigCmd
	_, err = SaveWithTargets(pool("backend_pool", "127.0.0.1:9000"), false, "", &SyncTargets{NodeIDs: []uint64{8}})
	require.Error(t, err)

	detail, err := Get("backend_pool")
	require.NoError(t, err)
	assert.Equal(t, []uint64{7}, detail.NodeIDs)
}
