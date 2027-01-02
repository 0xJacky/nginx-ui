package clustersync

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/internal/nodeauth"
	"github.com/0xJacky/Nginx-UI/internal/testdb"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func waitForTask(t *testing.T, id string) *Task {
	t.Helper()

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		task, err := GetTask(id)
		if err != nil {
			t.Fatalf("get task: %v", err)
		}
		if task.Status == TaskFinished {
			return task
		}
		time.Sleep(10 * time.Millisecond)
	}

	t.Fatalf("task %s did not finish in time", id)
	return nil
}

func TestStartTaskReturnsBeforeTheSyncFinishes(t *testing.T) {
	release := make(chan struct{})
	items := []item{
		{kind: KindSite, name: "slow.example", push: func(context.Context, nodeRef) error {
			<-release
			return nil
		}},
		{kind: KindSite, name: "broken.example", push: func(context.Context, nodeRef) error {
			return errors.New("nginx test failed")
		}},
	}

	task := startTask(context.Background(), t.Name(), "production", []nodeRef{{id: 1, name: "n1"}}, items)
	if task.Status != TaskRunning || task.Total != 2 || task.Summary != nil {
		t.Fatalf("expected a running task with two pushes, got %+v", task)
	}

	close(release)
	finished := waitForTask(t, task.ID)
	if finished.Done != 2 || finished.FinishedAt == nil {
		t.Fatalf("unexpected finished task %+v", finished)
	}
	if finished.Summary == nil || finished.Summary.Succeeded != 1 || finished.Summary.Failed != 1 {
		t.Fatalf("unexpected summary %+v", finished.Summary)
	}
}

func TestStartTaskJoinsTheRunningTaskForTheSameWork(t *testing.T) {
	release := make(chan struct{})
	calls := 0
	items := []item{{kind: KindSite, name: "a.example", push: func(context.Context, nodeRef) error {
		calls++
		<-release
		return nil
	}}}
	nodes := []nodeRef{{id: 1, name: "n1"}}

	first := startTask(context.Background(), t.Name(), "production", nodes, items)
	second := startTask(context.Background(), t.Name(), "production", nodes, items)
	if first.ID != second.ID {
		t.Fatalf("a second click must join the running task, got %s and %s", first.ID, second.ID)
	}

	close(release)
	waitForTask(t, first.ID)
	if calls != 1 {
		t.Fatalf("the work ran %d times", calls)
	}

	// Once finished, the same work starts a fresh run.
	third := startTask(context.Background(), t.Name(), "production", nodes, items)
	if third.ID == first.ID {
		t.Fatal("a finished task must not be reused")
	}
	waitForTask(t, third.ID)
}

func TestGetTaskReportsUnknownTasks(t *testing.T) {
	if _, err := GetTask("missing"); !errors.Is(err, ErrTaskNotFound) {
		t.Fatalf("expected ErrTaskNotFound, got %v", err)
	}
}

func TestStartTaskPreservesServiceTokenContextAfterRequestCancel(t *testing.T) {
	reqCtx, cancel := context.WithCancel(mcp.WithServiceToken(context.Background()))
	var sawServiceToken bool
	items := []item{{kind: KindSite, name: "token.example", push: func(ctx context.Context, _ nodeRef) error {
		sawServiceToken = mcp.IsServiceTokenContext(ctx)
		return nil
	}}}

	task := startTask(reqCtx, t.Name(), "production", []nodeRef{{id: 1, name: "n1"}}, items)
	cancel()
	waitForTask(t, task.ID)
	if !sawServiceToken {
		t.Fatal("expected background sync task to preserve service-token context")
	}
}

func TestNodeRefPostChecksDataDirProtectionForServiceToken(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(testdb.DSN(t)), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.Node{}, &model.NodeCredential{}))
	originalDB := model.UseDB()
	model.Use(db)
	t.Cleanup(func() { model.Use(originalDB) })

	prevCrypto := settings.CryptoSettings.Secret
	prevInstanceID := settings.NodeSettings.InstanceID
	settings.CryptoSettings.Secret = "clustersync-capability-test-secret"
	settings.NodeSettings.InstanceID = "dddddddd-dddd-4ddd-8ddd-dddddddddddd"
	t.Cleanup(func() {
		settings.CryptoSettings.Secret = prevCrypto
		settings.NodeSettings.InstanceID = prevInstanceID
	})

	var upgradedQuery string
	upgradedServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == nodeauth.ConfigCapabilityPath {
			if r.URL.Query().Has(nodeauth.ProxyServiceTokenQuery) {
				w.Header().Set(nodeauth.ConfigDataDirProtectedHeader, "?1")
			}
			w.WriteHeader(http.StatusOK)
			return
		}
		upgradedQuery = r.URL.RawQuery
		w.WriteHeader(http.StatusOK)
	}))
	defer upgradedServer.Close()

	var oldPostCalled bool
	oldServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			oldPostCalled = true
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer oldServer.Close()

	seedNode := func(name, url string) *model.Node {
		node := &model.Node{Name: name, URL: url, AuthMethod: model.NodeAuthMethodLegacy, CredentialStatus: model.NodeCredentialStatusActive, Enabled: true}
		require.NoError(t, db.Create(node).Error)
		encrypted, encErr := nodeauth.EncryptPrivateCredential(nodeauth.LegacyCredentialPurpose(node.ID), []byte("synthetic-secret"))
		require.NoError(t, encErr)
		require.NoError(t, db.Model(node).Update("encrypted_legacy_secret", encrypted).Error)
		node.EncryptedLegacySecret = encrypted
		return node
	}

	upgradedRef := newNodeRef(seedNode("upgraded", upgradedServer.URL))
	oldRef := newNodeRef(seedNode("older", oldServer.URL))

	tokenCtx := mcp.WithServiceToken(context.Background())

	require.NoError(t, upgradedRef.post(tokenCtx, "/api/config_sync_batch", map[string]any{"files": []any{}}))
	assert.Contains(t, upgradedQuery, nodeauth.ProxyServiceTokenQuery+"=1")

	err = oldRef.post(tokenCtx, "/api/config_sync_batch", map[string]any{"files": []any{}})
	assert.ErrorIs(t, err, nodeauth.ErrNodeCannotProtectConfigDataDir)
	assert.False(t, oldPostCalled, "older child must not receive service-token batch sync")

	// Administrator context can still sync to an older node.
	require.NoError(t, oldRef.post(context.Background(), "/api/config_sync_batch", map[string]any{"files": []any{}}))
	assert.True(t, oldPostCalled)
}

func TestPruneDropsExpiredFinishedTasksOnly(t *testing.T) {
	registry := &taskRegistry{tasks: map[string]*Task{}}
	now := time.Now()
	expired := now.Add(-taskRetention - time.Minute)
	recent := now.Add(-time.Minute)
	registry.tasks["expired"] = &Task{ID: "expired", Status: TaskFinished, FinishedAt: &expired}
	registry.tasks["recent"] = &Task{ID: "recent", Status: TaskFinished, FinishedAt: &recent}
	registry.tasks["running"] = &Task{ID: "running", Status: TaskRunning}

	registry.pruneLocked(now)

	if _, ok := registry.tasks["expired"]; ok {
		t.Fatal("an expired task must be dropped")
	}
	if len(registry.tasks) != 2 {
		t.Fatalf("unexpected remaining tasks %+v", registry.tasks)
	}
}
