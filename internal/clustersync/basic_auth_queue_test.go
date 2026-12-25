package clustersync

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/basic_auth"
	"github.com/0xJacky/Nginx-UI/internal/event"
	"github.com/0xJacky/Nginx-UI/internal/nodeauth"
	"github.com/0xJacky/Nginx-UI/internal/notification"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

const staffFile = "nginx-ui/auth/staff.htpasswd"

// passwordNodeServer is a node that keeps the files it receives.
type passwordNodeServer struct {
	mu     sync.Mutex
	isDown bool
	files  map[string]string
	// batches holds the paths of every accepted batch.
	batches [][]string
	active  int
	overlap bool
	// onBatch runs while a batch is processed.
	onBatch func()
}

func (s *passwordNodeServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.active++
	s.overlap = s.overlap || s.active > 1
	isDown, onBatch := s.isDown, s.onBatch
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.active--
		s.mu.Unlock()
	}()
	w.Header().Set("Content-Type", "application/json")
	if isDown {
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	switch r.URL.Path {
	case "/api/config_sync_batch":
		var payload configBatchPayload
		_ = json.NewDecoder(r.Body).Decode(&payload)
		if onBatch != nil {
			onBatch()
		}
		s.mu.Lock()
		var paths []string
		for _, file := range payload.Files {
			s.files[file.RelativePath()] = file.Content
			paths = append(paths, file.RelativePath())
		}
		s.batches = append(s.batches, paths)
		s.mu.Unlock()
		_, _ = fmt.Fprintf(w, `{"written":%d,"failures":[]}`, len(payload.Files))
	case "/api/config_delete":
		var payload struct {
			BasePath string `json:"base_path"`
			Name     string `json:"name"`
		}
		_ = json.NewDecoder(r.Body).Decode(&payload)
		path := payload.BasePath + "/" + payload.Name
		s.mu.Lock()
		_, exists := s.files[path]
		delete(s.files, path)
		s.mu.Unlock()
		if !exists {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"scope":"config","code":50011,"message":"file or directory not found: {0}"}`))
			return
		}
		_, _ = w.Write([]byte(`{"message":"deleted successfully"}`))
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (s *passwordNodeServer) setDown(isDown bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.isDown = isDown
}

func (s *passwordNodeServer) file(path string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	content, ok := s.files[path]
	return content, ok
}

func (s *passwordNodeServer) batchCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.batches)
}

func usePasswordNode(t *testing.T) (*passwordNodeServer, *model.Node, *model.BasicAuthFile) {
	t.Helper()
	return usePasswordNodeWithDatabase(t, "")
}

// usePasswordNodeWithDatabase is usePasswordNode with parameters for the DSN.
func usePasswordNodeWithDatabase(t *testing.T, parameters string) (*passwordNodeServer, *model.Node, *model.BasicAuthFile) {
	t.Helper()
	withConfDir(t, map[string]string{"nginx.conf": "events {}\n"})
	// Pushes and retries use the database while a test changes it, so it is a
	// file like in production: see testdb.DSN.
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "password-queue.db")+parameters), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(&model.Node{}, &model.Notification{}, &model.BasicAuthFile{}, &model.ExternalNotify{}))
	originalQueryDB, originalModelDB := query.Q.UnderlyingDB(), model.UseDB()
	model.Use(db)
	query.SetDefault(db)

	previousQueue, previousDelays := passwordPushes, passwordRetryDelays
	passwordPushes = &passwordQueue{nodes: map[uint64]*passwordNode{}}
	passwordRetryDelays = []time.Duration{time.Hour}

	server := &passwordNodeServer{files: map[string]string{}}
	listener := httptest.NewServer(server)
	node := &model.Node{Name: "edge-1", URL: listener.URL, Enabled: true}
	require.NoError(t, db.Create(node).Error)
	previousSecret, previousInstance := settings.CryptoSettings.Secret, settings.NodeSettings.InstanceID
	settings.CryptoSettings.Secret = "password-queue-test"
	settings.NodeSettings.InstanceID = "dddddddd-dddd-4ddd-8ddd-dddddddddddd"
	credential, err := nodeauth.EncryptPrivateCredential(nodeauth.LegacyCredentialPurpose(node.ID), []byte("secret"))
	require.NoError(t, err)
	require.NoError(t, db.Model(node).Update("encrypted_legacy_secret", credential).Error)
	t.Cleanup(func() {
		passwordPushes.reset()
		// A retry that already runs still uses the settings and the database.
		release, err := passwordPushes.lock(context.Background(), node.ID)
		assert.NoError(t, err)
		release()
		listener.Close()
		settings.CryptoSettings.Secret, settings.NodeSettings.InstanceID = previousSecret, previousInstance
		passwordPushes, passwordRetryDelays = previousQueue, previousDelays
		model.Use(originalModelDB)
		if originalQueryDB != nil {
			query.SetDefault(originalQueryDB)
		}
	})

	file := &model.BasicAuthFile{Name: "Staff", Slug: "staff", HashFormat: model.BasicAuthHashAPR1}
	require.NoError(t, basic_auth.Create(file))
	_, err = basic_auth.AddUser(file.ID, "alice", "x")
	require.NoError(t, err)
	return server, node, file
}

func pushStaff(node *model.Node) error {
	return PushPasswordFiles(context.Background(), []string{"staff"}, []uint64{node.ID})
}

func notifications(t *testing.T) []*model.Notification {
	t.Helper()
	list, err := query.Notification.Order(query.Notification.ID).Find()
	require.NoError(t, err)
	return list
}

func missesFiles(id uint64) bool {
	return len(passwordPushes.pending(id, nil)) > 0
}

func TestFailedPasswordPushIsReportedAndRetried(t *testing.T) {
	server, node, file := usePasswordNode(t)
	require.NoError(t, pushStaff(node))
	assert.Empty(t, notifications(t))

	server.setDown(true)
	passwordRetryDelays = []time.Duration{10 * time.Millisecond, 10 * time.Millisecond, time.Hour}
	_, err := basic_auth.DeleteUser(file.ID, "alice")
	require.NoError(t, err)
	require.Error(t, pushStaff(node))

	list := notifications(t)
	require.Len(t, list, 1)
	assert.Equal(t, model.NotificationError, list[0].Type)
	details := fmt.Sprint(list[0].Details)
	assert.Contains(t, details, "edge-1")
	assert.Contains(t, details, staffFile)

	// The retries are bounded and do not repeat the notification.
	failures := func() int {
		passwordPushes.mu.Lock()
		defer passwordPushes.mu.Unlock()
		return passwordPushes.nodes[node.ID].failures
	}
	require.Eventually(t, func() bool { return failures() == 3 }, 5*time.Second, 5*time.Millisecond)
	assert.Len(t, notifications(t), 1)
	content, _ := server.file(staffFile)
	assert.Contains(t, content, "alice")

	server.setDown(false)
	passwordPushes.retry(node.ID)
	content, _ = server.file(staffFile)
	assert.Empty(t, content, "the removed user is gone")
	assert.False(t, missesFiles(node.ID))
	list = notifications(t)
	require.Len(t, list, 2)
	assert.Equal(t, model.NotificationSuccess, list[1].Type)
}

// lockDatabase makes every other write fail until release is called.
func lockDatabase(t *testing.T) (release func()) {
	t.Helper()
	tx := model.UseDB().Begin()
	require.NoError(t, tx.Error)
	require.NoError(t, tx.Exec("DELETE FROM external_notifies").Error)
	release = sync.OnceFunc(func() { assert.NoError(t, tx.Rollback().Error) })
	t.Cleanup(release)
	return release
}

func TestFailureIsReportedOnceTheDatabaseIsFree(t *testing.T) {
	server, node, _ := usePasswordNodeWithDatabase(t, "?_busy_timeout=20")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	notification.Init(ctx)

	server.setDown(true)
	release := lockDatabase(t)
	require.Error(t, pushStaff(node))
	// The next failure does not add a second notification to the waiting one.
	passwordPushes.retry(node.ID)
	assert.Empty(t, notifications(t))
	passwordPushes.mu.Lock()
	pending := *passwordPushes.nodes[node.ID].pending["staff"]
	passwordPushes.mu.Unlock()
	assert.Equal(t, pendingPassword{isReporting: true}, pending, "a waiting notification is not a report yet")

	release()
	isReported := func() bool {
		passwordPushes.mu.Lock()
		defer passwordPushes.mu.Unlock()
		return passwordPushes.nodes[node.ID].pending["staff"].isReported
	}
	require.Eventually(t, isReported, 10*time.Second, 5*time.Millisecond)
	passwordPushes.retry(node.ID)
	list := notifications(t)
	require.Len(t, list, 1)
	assert.Equal(t, model.NotificationError, list[0].Type)

	server.setDown(false)
	passwordPushes.retry(node.ID)
	// The queue may still be finishing the first notification.
	require.Eventually(t, func() bool { return len(notifications(t)) == 2 }, 10*time.Second, 5*time.Millisecond)
	assert.Equal(t, model.NotificationSuccess, notifications(t)[1].Type)
}

func TestFailureWhoseNotificationIsLostIsReportedAgain(t *testing.T) {
	server, node, _ := usePasswordNodeWithDatabase(t, "?_busy_timeout=20")
	server.setDown(true)
	// The notification package does not retry here, as after a shutdown.
	release := lockDatabase(t)
	require.Error(t, pushStaff(node))
	release()
	assert.Empty(t, notifications(t))

	passwordPushes.retry(node.ID)
	assert.Len(t, notifications(t), 1)
	passwordPushes.retry(node.ID)
	assert.Len(t, notifications(t), 1)
}

func TestPasswordRetriesEnd(t *testing.T) {
	server, node, _ := usePasswordNode(t)
	server.setDown(true)
	passwordRetryDelays = nil
	require.Error(t, pushStaff(node))
	assert.Nil(t, passwordPushes.nodes[node.ID].timer)
	assert.True(t, missesFiles(node.ID), "the node is updated when it comes back")
}

func TestNodeThatComesBackGetsTheMissedFiles(t *testing.T) {
	server, node, _ := usePasswordNode(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	InitPasswordFileRetry(ctx)

	// Nothing is pushed to a node that misses nothing.
	event.PublishNodeStatusChanged(node.ID, true)

	server.setDown(true)
	require.Error(t, pushStaff(node))
	server.setDown(false)
	event.PublishNodeStatusChanged(node.ID, false)
	event.PublishNodeStatusChanged(node.ID, true)
	require.Eventually(t, func() bool { return len(notifications(t)) == 2 }, 5*time.Second, 5*time.Millisecond)
	assert.False(t, missesFiles(node.ID))
	assert.Equal(t, 1, server.batchCount())
	content, _ := server.file(staffFile)
	assert.Contains(t, content, "alice")
}

func TestDisabledNodeIsUpdatedWhenItIsBack(t *testing.T) {
	server, node, _ := usePasswordNode(t)
	require.NoError(t, model.UseDB().Model(node).Update("enabled", false).Error)
	require.NoError(t, pushStaff(node))
	assert.Zero(t, server.batchCount())
	assert.Empty(t, notifications(t))

	require.NoError(t, model.UseDB().Model(node).Update("enabled", true).Error)
	require.True(t, passwordPushes.restart(node.ID))
	passwordPushes.retry(node.ID)
	assert.Equal(t, 1, server.batchCount())
}

func TestPushesToOneNodeAreSerializedAndTheNewestContentWins(t *testing.T) {
	server, node, file := usePasswordNode(t)
	server.onBatch = func() { time.Sleep(5 * time.Millisecond) }

	var wg sync.WaitGroup
	// The pushes must not outlive a test that stops early.
	defer wg.Wait()
	for i := range 8 {
		_, err := basic_auth.AddUser(file.ID, fmt.Sprintf("user%d", i), "x")
		require.NoError(t, err)
		wg.Go(func() { assert.NoError(t, pushStaff(node)) })
	}
	_, err := basic_auth.DeleteUser(file.ID, "alice")
	require.NoError(t, err)
	wg.Go(func() { assert.NoError(t, pushStaff(node)) })
	wg.Wait()

	want, err := os.ReadFile(basic_auth.FilePath("staff"))
	require.NoError(t, err)
	content, _ := server.file(staffFile)
	assert.Equal(t, string(want), content)
	assert.False(t, server.overlap)
	assert.False(t, missesFiles(node.ID))
}

func TestAChangeDuringAPushIsNotLost(t *testing.T) {
	server, node, file := usePasswordNode(t)
	var second sync.WaitGroup
	defer second.Wait()
	var once sync.Once
	server.onBatch = func() {
		once.Do(func() {
			_, err := basic_auth.DeleteUser(file.ID, "alice")
			assert.NoError(t, err)
			second.Go(func() { assert.NoError(t, pushStaff(node)) })
			assert.Eventually(t, func() bool {
				passwordPushes.mu.Lock()
				defer passwordPushes.mu.Unlock()
				return len(passwordPushes.nodes[node.ID].pending) == 1
			}, time.Second, time.Millisecond)
		})
	}
	require.NoError(t, pushStaff(node))
	second.Wait()
	content, _ := server.file(staffFile)
	assert.Empty(t, content)
	assert.Equal(t, 2, server.batchCount())
}

func TestEarlierCollectedBatchCarriesTheNewestPasswordFile(t *testing.T) {
	server, node, file := usePasswordNode(t)
	contents, err := basic_auth.ReadFiles([]string{"staff"})
	require.NoError(t, err)
	files := append(passwordConfigFiles(contents), ConfigFile{BaseDir: "conf.d", Name: "a.conf", Content: "# a\n"})
	batch := configBatchItem("/ (2)", files, true)

	server.setDown(true)
	_, err = basic_auth.DeleteUser(file.ID, "alice")
	require.NoError(t, err)
	require.Error(t, pushStaff(node))
	server.setDown(false)

	refs, err := resolveNodes([]uint64{node.ID})
	require.NoError(t, err)
	require.Zero(t, run(context.Background(), refs, []item{batch}).Failed)
	content, ok := server.file(staffFile)
	assert.True(t, ok)
	assert.Empty(t, content, "the batch was collected before alice was removed")
	assert.False(t, missesFiles(node.ID), "the sync brought the node up to date")

	// A file that was deleted since is not brought back.
	require.NoError(t, basic_auth.Delete(file.ID))
	server.mu.Lock()
	clear(server.files)
	server.mu.Unlock()
	require.Zero(t, run(context.Background(), refs, []item{batch}).Failed)
	_, ok = server.file(staffFile)
	assert.False(t, ok)
	_, ok = server.file("conf.d/a.conf")
	assert.True(t, ok)
}

func TestDeletionReachesANodeThatMissedAChange(t *testing.T) {
	server, node, file := usePasswordNode(t)
	require.NoError(t, pushStaff(node))
	server.setDown(true)
	_, err := basic_auth.DeleteUser(file.ID, "alice")
	require.NoError(t, err)
	require.Error(t, pushStaff(node))
	require.NoError(t, basic_auth.Delete(file.ID))

	server.setDown(false)
	passwordPushes.retry(node.ID)
	_, exists := server.file(staffFile)
	assert.False(t, exists)
	assert.False(t, missesFiles(node.ID))

	// The node does not have the file any more.
	passwordPushes.mu.Lock()
	passwordPushes.node(node.ID).pending["staff"] = &pendingPassword{}
	passwordPushes.mu.Unlock()
	passwordPushes.retry(node.ID)
	assert.False(t, missesFiles(node.ID))
}

func TestFilesThatAreNotHereAreLeftAloneOnTheNode(t *testing.T) {
	server, node, _ := usePasswordNode(t)
	server.files["nginx-ui/auth/local.htpasswd"] = "bob:hash\n"
	require.NoError(t, PushPasswordFiles(context.Background(), []string{"local"}, []uint64{node.ID}))
	_, exists := server.file("nginx-ui/auth/local.htpasswd")
	assert.True(t, exists)
	assert.False(t, missesFiles(node.ID))
}

func TestUnreadablePasswordFileIsAFailure(t *testing.T) {
	_, node, _ := usePasswordNode(t)
	require.NoError(t, os.Remove(basic_auth.FilePath("staff")))
	require.NoError(t, os.Mkdir(basic_auth.FilePath("staff"), 0o755))
	require.Error(t, pushStaff(node))
	assert.True(t, missesFiles(node.ID))
	assert.Len(t, notifications(t), 1)
}

func TestPushToNodesFollowsIncludes(t *testing.T) {
	server, node, _ := usePasswordNode(t)
	withInclude := "server {\n    include snippets/auth.conf;\n}\n"
	require.NoError(t, os.MkdirAll(strings.TrimSuffix(basic_auth.FilePath("staff"), staffFile)+"snippets", 0o755))
	require.NoError(t, os.WriteFile(strings.TrimSuffix(basic_auth.FilePath("staff"), staffFile)+"snippets/auth.conf",
		[]byte("auth_basic x;\nauth_basic_user_file nginx-ui/auth/staff.htpasswd;\n"), 0o644))

	PushPasswordFilesToNodes(withInclude, []*model.Node{node})
	_, exists := server.file(staffFile)
	assert.True(t, exists)
	assert.Equal(t, []string{"staff"}, usedPasswordFiles([]ConfigFile{{Name: "a", Content: withInclude}}))
}

func TestMissingFileDoesNotSettleAMissedChange(t *testing.T) {
	server, node, file := usePasswordNode(t)
	require.NoError(t, pushStaff(node))
	server.setDown(true)
	_, err := basic_auth.DeleteUser(file.ID, "alice")
	require.NoError(t, err)
	require.Error(t, pushStaff(node))
	require.NoError(t, os.Remove(basic_auth.FilePath("staff")))

	server.setDown(false)
	passwordPushes.retry(node.ID)
	assert.True(t, missesFiles(node.ID), "the node still has the removed user")
	assert.Len(t, notifications(t), 1)
}
