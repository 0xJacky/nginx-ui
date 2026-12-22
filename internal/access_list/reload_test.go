package access_list

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/internal/event"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type reloadEnv struct {
	*serviceEnv
	lan *model.AccessList

	mu         sync.Mutex
	loadedAt   time.Time
	loadedFile string
	stopped    atomic.Bool
	failure    atomic.Pointer[error]
	fileTests  atomic.Int32
	deferred   atomic.Int32
	replicated chan []string
}

// setupReload prepares a list a site uses, with an Nginx that loaded its
// configuration a moment ago.
func setupReload(t *testing.T) *reloadEnv {
	t.Helper()
	env := &reloadEnv{serviceEnv: setupService(t), replicated: make(chan []string, 8)}
	require.NoError(t, model.UseDB().AutoMigrate(&model.Notification{}, &model.ExternalNotify{}))

	// Save reports immediate reloads through the hook of setupService.
	env.onTest = func() { env.load() }
	previousTest, previousLoad, previousRunning, previousReload := testOnly, lastConfigLoad, isNginxRunning, reloadPending
	testOnly = func(tx *config.FileTransaction) error {
		env.fileTests.Add(1)
		if err := env.failure.Load(); err != nil {
			return config.RollbackError(*err, tx.Rollback)
		}
		return nil
	}
	lastConfigLoad = func() time.Time {
		env.mu.Lock()
		defer env.mu.Unlock()
		return env.loadedAt
	}
	isNginxRunning = func() bool { return !env.stopped.Load() }
	reloadPending = func() error {
		env.deferred.Add(1)
		if err := env.failure.Load(); err != nil {
			return *err
		}
		env.load()
		return nil
	}

	ctx, cancel := context.WithCancel(context.Background())
	InitDeferredReload(ctx, func(slugs []string, _ []Reference) { env.replicated <- slugs })
	t.Cleanup(func() {
		cancel()
		// Wait for a deferred reload that is still running before the hooks and
		// the database go away.
		deferred.reset()
		release := config.LockApply()
		deferred.reset()
		release()
		testOnly, lastConfigLoad, isNginxRunning, reloadPending = previousTest, previousLoad, previousRunning, previousReload
	})

	result, err := Save(newList("LAN", "lan", allow("192.168.1.0/24")))
	require.NoError(t, err)
	assert.Equal(t, config.ApplyStateNotEnabled, result.ApplyState)
	env.lan = result.List
	env.writeSite(t, "nas", "server {\n    include nginx-ui/access/lan.conf;\n}\n")
	env.load()
	return env
}

func (env *reloadEnv) load() {
	content, _ := os.ReadFile(filepath.Join(env.dir, "nginx-ui", "access", "lan.conf"))
	env.mu.Lock()
	defer env.mu.Unlock()
	env.loadedAt = time.Now()
	env.loadedFile = string(content)
}

func (env *reloadEnv) loaded() string {
	env.mu.Lock()
	defer env.mu.Unlock()
	return env.loadedFile
}

func (env *reloadEnv) update(t *testing.T, address string, interval time.Duration) *SaveResult {
	t.Helper()
	changed := newList("LAN", "lan", allow(address))
	changed.ID = env.lan.ID
	result, err := SaveCoalesced(changed, interval)
	require.NoError(t, err)
	return result
}

func (env *reloadEnv) isPending(t *testing.T) bool {
	t.Helper()
	stored, err := Get(env.lan.ID)
	require.NoError(t, err)
	return stored.ReloadPending
}

func (env *reloadEnv) awaitReplicated(t *testing.T) []string {
	t.Helper()
	select {
	case slugs := <-env.replicated:
		return slugs
	case <-time.After(5 * time.Second):
		t.Fatal("the lists were not replicated")
		return nil
	}
}

func TestSaveCoalescedSharesOneReload(t *testing.T) {
	env := setupReload(t)

	for _, address := range []string{"10.0.0.1", "10.0.0.2", "10.0.0.3"} {
		result := env.update(t, address, 500*time.Millisecond)
		assert.Equal(t, config.ApplyStateReloadPending, result.ApplyState)
		assert.Contains(t, env.read(t, "lan"), address, "the file is written at once")
	}
	assert.True(t, env.isPending(t))
	assert.EqualValues(t, 3, env.fileTests.Load(), "every update is tested")
	assert.NotContains(t, env.loaded(), "10.0.0.")
	pending := CurrentPendingReload()
	require.NotNil(t, pending)
	assert.Empty(t, pending.Error)

	assert.Equal(t, []string{"lan"}, env.awaitReplicated(t))
	assert.EqualValues(t, 1, env.deferred.Load())
	assert.Contains(t, env.loaded(), "10.0.0.3")
	assert.False(t, env.isPending(t))
	assert.Nil(t, CurrentPendingReload())
}

func TestSaveCoalescedAppliesTheFirstUpdateAtOnce(t *testing.T) {
	env := setupReload(t)
	env.mu.Lock()
	env.loadedAt = time.Now().Add(-time.Minute)
	env.mu.Unlock()

	result := env.update(t, "10.0.0.1", 30*time.Second)
	assert.Equal(t, config.ApplyStateApplied, result.ApplyState)
	assert.Equal(t, 1, env.tests)
	assert.Nil(t, CurrentPendingReload())

	result = env.update(t, "10.0.0.2", 30*time.Second)
	assert.Equal(t, config.ApplyStateReloadPending, result.ApplyState)
	assert.Equal(t, 1, env.tests)
	assert.WithinDuration(t, time.Now().Add(30*time.Second), CurrentPendingReload().ReloadAt, 5*time.Second)
}

func TestSaveAppliesAtOnceAndSettlesPendingLists(t *testing.T) {
	env := setupReload(t)
	env.update(t, "10.0.0.1", time.Hour)
	require.True(t, env.isPending(t))

	other, err := Save(newList("Office", "office", allow("::1")))
	require.NoError(t, err)
	assert.True(t, env.isPending(t), "a list nothing uses does not reload Nginx")

	env.writeSite(t, "app", "server {\n    include nginx-ui/access/office.conf;\n}\n")
	changed := newList("Office", "office", allow("::2"))
	changed.ID = other.List.ID
	result, err := Save(changed)
	require.NoError(t, err)

	assert.Equal(t, config.ApplyStateApplied, result.ApplyState)
	assert.False(t, env.isPending(t))
	assert.Nil(t, CurrentPendingReload())
	assert.Equal(t, []string{"lan"}, env.awaitReplicated(t))
	assert.Zero(t, env.deferred.Load())
}

func TestSaveCoalescedRejectsInvalidUpdate(t *testing.T) {
	env := setupReload(t)
	env.update(t, "10.0.0.1", time.Hour)
	before := env.read(t, "lan")

	failure := errors.New("emerg: unexpected")
	env.failure.Store(&failure)
	changed := newList("LAN", "lan", allow("10.0.0.2"))
	changed.ID = env.lan.ID
	_, err := SaveCoalesced(changed, time.Hour)
	assertErrCode(t, err, ErrNginxTestFailed)

	assert.Equal(t, before, env.read(t, "lan"))
	stored, err := Get(env.lan.ID)
	require.NoError(t, err)
	assert.Equal(t, "10.0.0.1", stored.Rules[0].Value)
	assert.True(t, stored.ReloadPending, "the accepted update still waits")
}

func TestSaveCoalescedRestoresFileWhenDatabaseWriteFails(t *testing.T) {
	env := setupReload(t)
	before := env.read(t, "lan")

	failure := errors.New("disk I/O error")
	require.NoError(t, model.UseDB().Callback().Update().Before("gorm:update").
		Register("test:fail_update", func(db *gorm.DB) { db.AddError(failure) }))
	changed := newList("LAN", "lan", allow("10.0.0.1"))
	changed.ID = env.lan.ID
	_, err := SaveCoalesced(changed, time.Hour)
	require.ErrorIs(t, err, failure)

	assert.Equal(t, before, env.read(t, "lan"))
	assert.Zero(t, env.reloads, "Nginx never loaded the file")
	assert.Nil(t, CurrentPendingReload())
}

func TestDeferredReloadKeepsListsWhenNginxRejects(t *testing.T) {
	env := setupReload(t)
	env.update(t, "10.0.0.1", time.Hour)

	failure := errors.New("emerg: another site is broken")
	env.failure.Store(&failure)
	runDeferredReload(true)
	runDeferredReload(true)

	assert.True(t, env.isPending(t))
	assert.Contains(t, env.read(t, "lan"), "10.0.0.1", "the stored list passed its own test")
	pending := CurrentPendingReload()
	require.NotNil(t, pending)
	assert.Contains(t, pending.Error, "another site is broken")
	assert.WithinDuration(t, time.Now().Add(reloadRetryInterval), pending.ReloadAt, 5*time.Second)
	assert.Empty(t, env.replicated, "nodes do not receive a list that is not live here")
	var notifications int64
	require.NoError(t, model.UseDB().Model(&model.Notification{}).Count(&notifications).Error)
	assert.EqualValues(t, 1, notifications, "one notification for a run of failures")

	env.failure.Store(nil)
	runDeferredReload(true)
	assert.False(t, env.isPending(t))
	assert.Equal(t, []string{"lan"}, env.awaitReplicated(t))
}

func TestDeferredReloadDoesNotStartNginx(t *testing.T) {
	env := setupReload(t)
	env.update(t, "10.0.0.1", time.Hour)

	env.stopped.Store(true)
	runDeferredReload(true)
	assert.Zero(t, env.deferred.Load())
	assert.True(t, env.isPending(t))
}

func TestAnotherReloadSettlesPendingLists(t *testing.T) {
	env := setupReload(t)
	env.update(t, "10.0.0.1", time.Hour)

	// A failed reload changes nothing.
	event.PublishNginxReloaded(false, "")
	time.Sleep(50 * time.Millisecond)
	assert.True(t, env.isPending(t))

	env.load()
	event.PublishNginxReloaded(true, "")
	assert.Equal(t, []string{"lan"}, env.awaitReplicated(t))
	assert.False(t, env.isPending(t))
	assert.Zero(t, env.deferred.Load())
}

func TestInitDeferredReloadResumesAfterRestart(t *testing.T) {
	env := setupReload(t)
	env.update(t, "10.0.0.1", time.Hour)
	// The timer of the previous process is gone.
	deferred.reset()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	InitDeferredReload(ctx, func(slugs []string, _ []Reference) { env.replicated <- slugs })
	assert.Equal(t, []string{"lan"}, env.awaitReplicated(t))
	assert.Contains(t, env.loaded(), "10.0.0.1")
	assert.False(t, env.isPending(t))
}

func TestDeferredReloadReplicatesDependents(t *testing.T) {
	env := setupReload(t)
	_, err := Save(newList("Office", "office", model.AccessRule{Type: model.AccessRuleRef, RefID: env.lan.ID}))
	require.NoError(t, err)

	env.update(t, "10.0.0.1", time.Hour)
	assert.Contains(t, env.read(t, "office"), "10.0.0.1")
	runDeferredReload(true)
	assert.Equal(t, []string{"lan", "office"}, env.awaitReplicated(t))
}
