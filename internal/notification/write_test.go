package notification

import (
	"context"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/event"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// writeProbe records what happened to the notifications of a test.
type writeProbe struct {
	mu        sync.Mutex
	delivered []string
	reports   map[string][]bool
}

func (p *writeProbe) push(title string) {
	pushWithExternalTargets(model.NotificationError, title, "content", nil, nil, false, func(isStored bool) {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.reports[title] = append(p.reports[title], isStored)
	})
}

func (p *writeProbe) deliveries() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string{}, p.delivered...)
}

func (p *writeProbe) results(title string) []bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]bool{}, p.reports[title]...)
}

// useWriteQueue gives the test a database file like in production, but with a
// short busy timeout, and a queue of its own, which stop ends.
func useWriteQueue(t *testing.T) (probe *writeProbe, stop context.CancelFunc) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "write.db")+"?_busy_timeout=20"), &gorm.Config{PrepareStmt: true})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.Notification{}, &model.ExternalNotify{}))
	previousDB, previousWrites := query.Q.UnderlyingDB(), writes
	query.SetDefault(db)
	writes = &writeQueue{interval: 5 * time.Millisecond, maxAge: time.Hour, limit: 1000}
	ctx, stop := context.WithCancel(context.Background())
	Init(ctx)

	probe = &writeProbe{reports: map[string][]bool{}}
	unsubscribe := event.Subscribe(func(e event.Event) {
		if data, ok := e.Data.(*model.Notification); ok && e.Type == event.TypeNotification {
			probe.mu.Lock()
			defer probe.mu.Unlock()
			probe.delivered = append(probe.delivered, data.Title)
		}
	})
	t.Cleanup(func() {
		stop()
		waitForWrites(t)
		unsubscribe()
		writes = previousWrites
		if previousDB != nil {
			query.SetDefault(previousDB)
		}
		sqlDB, err := db.DB()
		if assert.NoError(t, err) {
			_ = sqlDB.Close()
		}
	})
	return probe, stop
}

// lockDatabase makes every other write fail until release is called.
func lockDatabase(t *testing.T) (release func()) {
	t.Helper()
	tx := query.Q.UnderlyingDB().Begin()
	require.NoError(t, tx.Error)
	require.NoError(t, tx.Exec("DELETE FROM external_notifies").Error)
	release = sync.OnceFunc(func() { assert.NoError(t, tx.Rollback().Error) })
	t.Cleanup(release)
	return release
}

func waitingWrites() int {
	writes.mu.Lock()
	defer writes.mu.Unlock()
	return len(writes.waiting)
}

func waitForWrites(t *testing.T) {
	t.Helper()
	require.Eventually(t, func() bool { return waitingWrites() == 0 }, 10*time.Second, time.Millisecond)
}

func storedNotifications(t *testing.T) []*model.Notification {
	t.Helper()
	list, err := query.Notification.Order(query.Notification.ID).Find()
	require.NoError(t, err)
	return list
}

func storedTitles(t *testing.T) []string {
	t.Helper()
	titles := []string{}
	for _, n := range storedNotifications(t) {
		titles = append(titles, n.Title)
	}
	return titles
}

func TestWriteStoresOneNotification(t *testing.T) {
	probe, _ := useWriteQueue(t)
	probe.push("first")
	// Nothing waits for the queue while the database is free.
	assert.Equal(t, []string{"first"}, storedTitles(t))
	assert.Equal(t, []string{"first"}, probe.deliveries())
	assert.Equal(t, []bool{true}, probe.results("first"))
	assert.Zero(t, waitingWrites())
}

func TestWriteIsRetriedWhileTheDatabaseIsLocked(t *testing.T) {
	probe, _ := useWriteQueue(t)
	release := lockDatabase(t)
	want := []string{"first", "second", "third"}
	for _, title := range want {
		probe.push(title)
	}
	// Several attempts fail in the meantime.
	time.Sleep(100 * time.Millisecond)
	assert.Empty(t, storedTitles(t))
	assert.Empty(t, probe.deliveries(), "clients only hear about stored notifications")
	assert.Empty(t, probe.results("first"))

	unlockedAt := time.Now()
	release()
	waitForWrites(t)
	assert.Equal(t, want, storedTitles(t))
	assert.Equal(t, want, probe.deliveries())
	for _, title := range want {
		assert.Equal(t, []bool{true}, probe.results(title))
	}
	assert.True(t, storedNotifications(t)[0].CreatedAt.Before(unlockedAt), "the time of the event is kept")

	// The queue is used again after it ran empty.
	probe.push("fourth")
	assert.Equal(t, append(want, "fourth"), storedTitles(t))
	release = lockDatabase(t)
	probe.push("fifth")
	assert.Equal(t, 1, waitingWrites())
	release()
	waitForWrites(t)
	assert.Equal(t, append(want, "fourth", "fifth"), storedTitles(t))
}

func TestConcurrentWritesAreStoredOnce(t *testing.T) {
	probe, _ := useWriteQueue(t)
	release := lockDatabase(t)
	want := make([]string, 40)
	var wg sync.WaitGroup
	defer wg.Wait()
	for i := range want {
		want[i] = fmt.Sprintf("n%d", i)
		wg.Go(func() {
			time.Sleep(time.Duration(i) * time.Millisecond)
			probe.push(want[i])
		})
	}
	time.Sleep(30 * time.Millisecond)
	release()
	wg.Wait()
	waitForWrites(t)
	assert.ElementsMatch(t, want, storedTitles(t))
	assert.ElementsMatch(t, want, probe.deliveries())
}

// A reader blocks the commit, not the insert, so the failed attempt has
// already assigned an ID.
func TestFailedCommitDoesNotKeepTheID(t *testing.T) {
	useWriteQueue(t)
	require.NoError(t, query.Notification.Create(&model.Notification{Title: "old"}))
	rows, err := query.Q.UnderlyingDB().Raw("SELECT id FROM notifications").Rows()
	require.NoError(t, err)
	defer rows.Close()
	require.True(t, rows.Next())

	w := &notificationWrite{data: &model.Notification{Title: "retried"}}
	err = w.store()
	require.True(t, isDatabaseLocked(err), "%v", err)
	require.NotZero(t, w.data.ID)
	require.NoError(t, rows.Close())

	require.NoError(t, query.Notification.Create(&model.Notification{Title: "other"}))
	require.NoError(t, w.store())
	assert.Equal(t, []string{"old", "other", "retried"}, storedTitles(t))
}

func TestWriteRetriesEndOnShutdown(t *testing.T) {
	probe, stop := useWriteQueue(t)
	release := lockDatabase(t)
	probe.push("first")
	probe.push("second")
	stop()
	waitForWrites(t)
	assert.Equal(t, []bool{false}, probe.results("first"))
	assert.Equal(t, []bool{false}, probe.results("second"))

	probe.push("third")
	assert.Zero(t, waitingWrites(), "nothing is queued after the shutdown")
	assert.Equal(t, []bool{false}, probe.results("third"))
	release()
	assert.Empty(t, storedTitles(t))
	assert.Empty(t, probe.deliveries())
}

func TestWaitingWritesGetALastAttemptOnShutdown(t *testing.T) {
	probe, stop := useWriteQueue(t)
	writes.interval = time.Hour
	release := lockDatabase(t)
	probe.push("first")
	// Let the attempt fail, so that the queue pauses.
	time.Sleep(100 * time.Millisecond)
	release()
	probe.push("second")
	stop()
	waitForWrites(t)
	assert.Equal(t, []string{"first", "second"}, storedTitles(t))
	assert.Equal(t, []bool{true}, probe.results("first"))
	assert.Equal(t, []bool{true}, probe.results("second"))
}

func TestWriteRetriesAreBounded(t *testing.T) {
	probe, _ := useWriteQueue(t)
	writes.limit = 1
	release := lockDatabase(t)
	probe.push("first")
	probe.push("second")
	assert.Equal(t, []bool{false}, probe.results("second"), "the queue is full")
	release()
	waitForWrites(t)
	assert.Equal(t, []string{"first"}, storedTitles(t))

	writes.maxAge = 50 * time.Millisecond
	lockDatabase(t)
	probe.push("expired")
	waitForWrites(t)
	assert.Equal(t, []bool{false}, probe.results("expired"))
	assert.Equal(t, []string{"first"}, probe.deliveries())
}

func TestOtherWriteErrorsAreNotRetried(t *testing.T) {
	probe, _ := useWriteQueue(t)
	require.NoError(t, query.Q.UnderlyingDB().Migrator().DropTable(&model.Notification{}))
	probe.push("first")
	assert.Equal(t, []bool{false}, probe.results("first"))
	assert.Empty(t, probe.deliveries())
	assert.Zero(t, waitingWrites())
}
