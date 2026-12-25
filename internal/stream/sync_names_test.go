package stream

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/helper"
	"github.com/0xJacky/Nginx-UI/internal/nodeauth"
	"github.com/0xJacky/Nginx-UI/model"
	appsettings "github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// syncNode stands in for a node that receives syncs. It routes and reads the
// name like the stream endpoints since v2.1 do.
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

func newSyncNode(t *testing.T, nodeName string, enabled bool) *syncNode {
	t.Helper()
	gin.SetMode(gin.TestMode)
	node := &syncNode{}
	record := func(action string) gin.HandlerFunc {
		return func(c *gin.Context) {
			node.mu.Lock()
			defer node.mu.Unlock()
			node.seen = append(node.seen, action+" "+helper.UnescapeURL(c.Param("name")))
			c.JSON(http.StatusOK, gin.H{"message": "ok"})
		}
	}
	engine := gin.New()
	engine.POST("/api/streams/:name", record("save"))
	engine.DELETE("/api/streams/:name", record("delete"))
	for _, action := range []string{"rename", "enable", "disable"} {
		engine.POST("/api/streams/:name/"+action, record(action))
	}
	server := httptest.NewServer(engine)
	t.Cleanup(server.Close)

	database := model.UseDB()
	node.Node = &model.Node{Name: nodeName, URL: server.URL, AuthMethod: model.NodeAuthMethodLegacy, Enabled: enabled}
	require.NoError(t, database.Create(node.Node).Error)
	secret, err := nodeauth.EncryptPrivateCredential(nodeauth.LegacyCredentialPurpose(node.ID), []byte("node-secret"))
	require.NoError(t, err)
	require.NoError(t, database.Model(node.Node).Update("encrypted_legacy_secret", secret).Error)
	return node
}

func setupSyncNamesTest(t *testing.T) string {
	t.Helper()
	confDir, _ := setupStreamMutationTest(t)
	require.NoError(t, model.UseDB().AutoMigrate(
		&model.Namespace{}, &model.Node{}, &model.Notification{}, &model.ExternalNotify{},
	))
	// The connections of an in-memory database lock whole tables against each
	// other, and the syncs write their notifications while the test reads.
	pool, err := model.UseDB().DB()
	require.NoError(t, err)
	pool.SetMaxOpenConns(1)
	originalSecret, originalInstanceID := appsettings.CryptoSettings.Secret, appsettings.NodeSettings.InstanceID
	t.Cleanup(func() {
		appsettings.CryptoSettings.Secret, appsettings.NodeSettings.InstanceID = originalSecret, originalInstanceID
	})
	appsettings.CryptoSettings.Secret = "stream-sync-names-test-root"
	appsettings.NodeSettings.InstanceID = "33333333-3333-4333-8333-333333333333"
	return confDir
}

func createSyncedStream(t *testing.T, confDir, name string, nodeIDs, namespaceNodeIDs []uint64) {
	t.Helper()
	path := filepath.Join(confDir, "streams-available", name)
	require.NoError(t, os.WriteFile(path, []byte("server { listen 12345; }\n"), 0o644))
	stream := &model.Stream{Path: path, SyncNodeIDs: nodeIDs}
	if len(namespaceNodeIDs) > 0 {
		namespace := &model.Namespace{Name: "synced", SyncNodeIds: namespaceNodeIDs}
		require.NoError(t, model.UseDB().Create(namespace).Error)
		stream.NamespaceID = namespace.ID
	}
	require.NoError(t, model.UseDB().Create(stream).Error)
}

func countNotifications(t *testing.T, kind model.NotificationType) int64 {
	t.Helper()
	var count int64
	require.NoError(t, model.UseDB().Model(&model.Notification{}).Where("type = ?", kind).Count(&count).Error)
	return count
}

// runEverySync runs each sync of a stream once. The rename moves the stream from
// name to newName, whose record the caller created.
func runEverySync(name, newName string) {
	ctx := context.Background()
	syncSave(ctx, name, "server { listen 12345; }\n")
	syncEnable(ctx, name)
	syncDisable(ctx, name)
	syncRename(ctx, name, newName)
	dispatchSyncDelete(ctx, name)
}

func TestSyncKeepsTheNameOfTheStream(t *testing.T) {
	for i, name := range []string{
		"example.com", "victim.conf?y", "a#b.conf", "50% off.conf", "100%.conf", "?x=%zz#.conf",
		"with space.conf", "a+b.conf", "例え.conf", "ünï.conf", "a,b;c=d&e.conf", "copy (1).conf", "[v6]'s!.conf", "{name}.conf",
	} {
		// The test name ends up in the name of the database.
		t.Run(strconv.Itoa(i), func(t *testing.T) {
			t.Logf("name: %q", name)
			confDir := setupSyncNamesTest(t)
			node := newSyncNode(t, "node", true)
			createSyncedStream(t, confDir, name, []uint64{node.ID}, nil)
			createSyncedStream(t, confDir, "renamed.conf", []uint64{node.ID}, nil)

			runEverySync(name, "renamed.conf")

			require.Eventually(t, func() bool {
				return countNotifications(t, model.NotificationSuccess) == 5
			}, 5*time.Second, 10*time.Millisecond, "requests: %q", node.requests())
			require.Equal(t, []string{
				"save " + name, "enable " + name, "disable " + name,
				"rename " + name, "delete " + name,
			}, node.requests())
		})
	}
}

// The nodes decode a name until nothing is left to decode, so they would apply
// a sync of such a name to another stream.
func TestSyncRefusesNamesTheNodesReadDifferently(t *testing.T) {
	for i, name := range []string{"a%20b.conf", "victim%2econf", "100%25.conf"} {
		// The test name ends up in the name of the database.
		t.Run(strconv.Itoa(i), func(t *testing.T) {
			t.Logf("name: %q", name)
			confDir := setupSyncNamesTest(t)
			node := newSyncNode(t, "node", true)
			createSyncedStream(t, confDir, name, []uint64{node.ID}, nil)
			createSyncedStream(t, confDir, "renamed.conf", []uint64{node.ID}, nil)

			runEverySync(name, "renamed.conf")

			require.Eventually(t, func() bool {
				return countNotifications(t, model.NotificationError) == 5
			}, 5*time.Second, 10*time.Millisecond, "requests: %q", node.requests())
			require.Empty(t, node.requests())
			require.Zero(t, countNotifications(t, model.NotificationSuccess))
		})
	}
}

func TestSyncSkipsDisabledNodes(t *testing.T) {
	const name = "example.com"
	confDir := setupSyncNamesTest(t)
	enabled := newSyncNode(t, "enabled", true)
	picked := newSyncNode(t, "picked", false)
	inherited := newSyncNode(t, "inherited", false)
	createSyncedStream(t, confDir, name, []uint64{enabled.ID, picked.ID}, []uint64{inherited.ID})
	createSyncedStream(t, confDir, "renamed.conf", []uint64{enabled.ID, picked.ID}, nil)

	nodes := GetSyncNodes(name)
	require.Len(t, nodes, 1)
	require.Equal(t, enabled.ID, nodes[0].ID)

	runEverySync(name, "renamed.conf")

	require.Eventually(t, func() bool {
		return countNotifications(t, model.NotificationSuccess) == 5
	}, 5*time.Second, 10*time.Millisecond)
	require.Len(t, enabled.requests(), 5)
	require.Empty(t, picked.requests())
	require.Empty(t, inherited.requests())
	require.Zero(t, countNotifications(t, model.NotificationError))
}

func TestSyncRefusesARenameToANameTheNodesReadDifferently(t *testing.T) {
	const newName = "a%20b.conf"
	confDir := setupSyncNamesTest(t)
	node := newSyncNode(t, "node", true)
	createSyncedStream(t, confDir, newName, []uint64{node.ID}, nil)

	syncRename(context.Background(), "example.com", newName)

	require.Eventually(t, func() bool {
		return countNotifications(t, model.NotificationError) == 1
	}, 5*time.Second, 10*time.Millisecond)
	require.Empty(t, node.requests())
}
