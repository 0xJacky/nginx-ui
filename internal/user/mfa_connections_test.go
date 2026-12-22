package user

import (
	"bufio"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/cache"
	"github.com/0xJacky/Nginx-UI/internal/testdb"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

const testMFAPollInterval = 20 * time.Millisecond

// setMFAPollInterval changes the interval used by pollers started afterwards.
func setMFAPollInterval(t *testing.T, d time.Duration) {
	t.Helper()
	mfaConnections.Lock()
	previous := mfaVersionPollInterval
	mfaVersionPollInterval = d
	mfaConnections.Unlock()
	t.Cleanup(func() {
		mfaConnections.Lock()
		mfaVersionPollInterval = previous
		mfaConnections.Unlock()
	})
}

// setupMFAConnectionTest opens a database and returns it together with the
// number of mfa_version reads made so far.
func setupMFAConnectionTest(t *testing.T, interval time.Duration) (*gorm.DB, *atomic.Int64) {
	t.Helper()
	cache.InitInMemoryCache()
	db, err := gorm.Open(sqlite.Open(testdb.DSN(t)), &gorm.Config{
		Logger: gormlogger.Default.LogMode(gormlogger.Silent),
	})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	// One connection keeps the shared cache database free of table locks
	// between the pollers and the test.
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.Passkey{}, &model.AuthToken{}))

	reads := &atomic.Int64{}
	countRead := func(tx *gorm.DB) {
		if len(tx.Statement.Selects) == 2 && tx.Statement.Selects[0] == "mfa_version" {
			reads.Add(1)
		}
	}
	require.NoError(t, db.Callback().Row().After("gorm:row").Register("test:count_mfa_version_row", countRead))
	require.NoError(t, db.Callback().Query().After("gorm:query").Register("test:count_mfa_version_query", countRead))

	model.Use(db)
	setMFAPollInterval(t, interval)
	return db, reads
}

func createMFATestUser(t *testing.T, db *gorm.DB, name string, otpSecret []byte) *model.User {
	t.Helper()
	u := &model.User{Name: name, Status: true, OTPSecret: otpSecret}
	require.NoError(t, db.Create(u).Error)
	return u
}

func bumpMFAVersion(t *testing.T, db *gorm.DB, id uint64) {
	t.Helper()
	require.NoError(t, db.Model(&model.User{}).Where("id = ?", id).
		Update("mfa_version", gorm.Expr("mfa_version + 1")).Error)
}

func currentMFAVersion(t *testing.T, id uint64) uint64 {
	t.Helper()
	version, err := MFAVersion(id)
	require.NoError(t, err)
	return version
}

type trackedTestConn struct {
	conn  net.Conn // the tracked server side
	peer  net.Conn // the client side, which sees EOF once conn is closed
	group *mfaUserConnections
}

// trackTestConn tracks one end of a pipe for the user. The test waits for the
// user's poller to return before it ends, so no poller outlives the database.
func trackTestConn(t *testing.T, id, version uint64) trackedTestConn {
	t.Helper()
	server, peer := net.Pipe()
	conn := TrackMFAConnection(server, id, version, model.UserRoleAdmin)
	tc := trackedTestConn{conn: conn, peer: peer, group: conn.(*mfaConnection).group}
	t.Cleanup(func() {
		_ = conn.Close()
		_ = peer.Close()
		mfaConnections.Lock()
		last := len(tc.group.conns) == 0
		mfaConnections.Unlock()
		if last {
			waitPollerStopped(t, tc.group)
		}
	})
	return tc
}

func waitPollerStopped(t *testing.T, group *mfaUserConnections) {
	t.Helper()
	select {
	case <-group.done:
	case <-time.After(5 * time.Second):
		t.Fatal("the MFA version poller did not stop")
	}
}

func requireClosed(t *testing.T, peer net.Conn, within time.Duration) {
	t.Helper()
	_ = peer.SetReadDeadline(time.Now().Add(within))
	_, err := peer.Read(make([]byte, 1))
	require.Error(t, err)
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		t.Fatalf("connection still open after %s", within)
	}
}

func requireOpen(t *testing.T, peer net.Conn, during time.Duration) {
	t.Helper()
	_ = peer.SetReadDeadline(time.Now().Add(during))
	_, err := peer.Read(make([]byte, 1))
	var netErr net.Error
	require.True(t, errors.As(err, &netErr) && netErr.Timeout(), "connection was closed: %v", err)
}

func trackedGroup(id uint64) *mfaUserConnections {
	mfaConnections.Lock()
	defer mfaConnections.Unlock()
	return mfaConnections.users[id]
}

func trackedCount(id uint64) int {
	mfaConnections.Lock()
	defer mfaConnections.Unlock()
	if group := mfaConnections.users[id]; group != nil {
		return len(group.conns)
	}
	return 0
}

// A reset by the separate CLI process only changes mfa_version in the
// database, so the poller must notice it for every user, with or without MFA.
func TestExternalMFAVersionChangeClosesAllConnectionsOfUser(t *testing.T) {
	cases := []struct {
		name      string
		otpSecret []byte
		// afterConnect runs between connecting and the reset.
		afterConnect func(t *testing.T, db *gorm.DB, u *model.User)
	}{
		{name: "without MFA"},
		{name: "with OTP", otpSecret: []byte("secret")},
		{
			name: "enrolled after connecting",
			afterConnect: func(t *testing.T, db *gorm.DB, u *model.User) {
				require.NoError(t, SaveMFACredentials(u, func(tx *gorm.DB) error {
					return tx.Model(&model.User{}).Where("id = ?", u.ID).Update("otp_secret", []byte("secret")).Error
				}))
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db, _ := setupMFAConnectionTest(t, testMFAPollInterval)
			u := createMFATestUser(t, db, "reset-target", tc.otpSecret)
			bystander := createMFATestUser(t, db, "bystander", nil)
			first := trackTestConn(t, u.ID, u.MFAVersion)
			second := trackTestConn(t, u.ID, u.MFAVersion)
			other := trackTestConn(t, bystander.ID, bystander.MFAVersion)
			if tc.afterConnect != nil {
				tc.afterConnect(t, db, u)
			}
			requireOpen(t, first.peer, 5*testMFAPollInterval)

			bumpMFAVersion(t, db, u.ID)

			requireClosed(t, first.peer, 2*time.Second)
			requireClosed(t, second.peer, 2*time.Second)
			waitPollerStopped(t, first.group)
			assert.Nil(t, trackedGroup(u.ID))
			requireOpen(t, other.peer, 5*testMFAPollInterval)
		})
	}
}

func TestResetMFAClosesTrackedConnections(t *testing.T) {
	// The poller never ticks, so only ResetMFA itself can close them.
	db, _ := setupMFAConnectionTest(t, time.Hour)
	u := createMFATestUser(t, db, "reset", nil)
	first := trackTestConn(t, u.ID, u.MFAVersion)
	second := trackTestConn(t, u.ID, u.MFAVersion)

	require.NoError(t, ResetMFA(u.ID))

	requireClosed(t, first.peer, 100*time.Millisecond)
	requireClosed(t, second.peer, 100*time.Millisecond)
	waitPollerStopped(t, first.group)
	assert.Nil(t, trackedGroup(u.ID))
}

func TestConnectionsOfOneUserShareOnePoller(t *testing.T) {
	db, reads := setupMFAConnectionTest(t, testMFAPollInterval)
	u := createMFATestUser(t, db, "shared", nil)
	start := time.Now()
	conns := []trackedTestConn{
		trackTestConn(t, u.ID, u.MFAVersion),
		trackTestConn(t, u.ID, u.MFAVersion),
		trackTestConn(t, u.ID, u.MFAVersion),
	}
	for _, c := range conns[1:] {
		require.Same(t, conns[0].group, c.group)
	}
	require.Equal(t, 3, trackedCount(u.ID))

	require.Eventually(t, func() bool { return reads.Load() >= 5 }, 5*time.Second, testMFAPollInterval)
	// The shared group above is the proof; the count backs it up. A ticker
	// never fires more often than its interval, so one poller reads at most
	// once per interval.
	count := reads.Load()
	limit := int64(time.Since(start)/testMFAPollInterval) + 1
	assert.LessOrEqual(t, count, limit, "%d mfa_version reads in %s", count, time.Since(start))
}

func TestClosingOneConnectionKeepsTheOthersWatched(t *testing.T) {
	db, _ := setupMFAConnectionTest(t, testMFAPollInterval)
	u := createMFATestUser(t, db, "partial", []byte("secret"))
	first := trackTestConn(t, u.ID, u.MFAVersion)
	second := trackTestConn(t, u.ID, u.MFAVersion)

	require.NoError(t, first.conn.Close())
	require.Equal(t, 1, trackedCount(u.ID))
	select {
	case <-first.group.done:
		t.Fatal("the poller stopped while a connection was still tracked")
	case <-time.After(5 * testMFAPollInterval):
	}

	bumpMFAVersion(t, db, u.ID)
	requireClosed(t, second.peer, 2*time.Second)
	waitPollerStopped(t, second.group)
}

func TestClosingAllConnectionsStopsThePoller(t *testing.T) {
	db, reads := setupMFAConnectionTest(t, testMFAPollInterval)
	u := createMFATestUser(t, db, "all", nil)
	first := trackTestConn(t, u.ID, u.MFAVersion)
	second := trackTestConn(t, u.ID, u.MFAVersion)
	require.Eventually(t, func() bool { return reads.Load() > 0 }, 5*time.Second, testMFAPollInterval)

	require.NoError(t, first.conn.Close())
	require.NoError(t, second.conn.Close())

	waitPollerStopped(t, first.group)
	assert.Nil(t, trackedGroup(u.ID))
	count := reads.Load()
	time.Sleep(5 * testMFAPollInterval)
	assert.Equal(t, count, reads.Load(), "mfa_version was read after the last connection closed")
}

func TestReconnectAfterAllClosedStartsANewPoller(t *testing.T) {
	db, reads := setupMFAConnectionTest(t, testMFAPollInterval)
	u := createMFATestUser(t, db, "reconnect", nil)
	old := trackTestConn(t, u.ID, u.MFAVersion)
	bumpMFAVersion(t, db, u.ID)
	requireClosed(t, old.peer, 2*time.Second)
	waitPollerStopped(t, old.group)

	// The client logs in again and reconnects at the new version.
	fresh := trackTestConn(t, u.ID, currentMFAVersion(t, u.ID))
	require.NotSame(t, old.group, fresh.group)
	before := reads.Load()
	requireOpen(t, fresh.peer, 5*testMFAPollInterval)
	assert.Greater(t, reads.Load(), before, "the new connection is not polled")

	bumpMFAVersion(t, db, u.ID)
	requireClosed(t, fresh.peer, 2*time.Second)
	waitPollerStopped(t, fresh.group)
}

// A connection opened after the change, at the new version, stays open while
// the connections from before the change are closed.
func TestPollerClosesOnlyConnectionsOfAnOldVersion(t *testing.T) {
	db, _ := setupMFAConnectionTest(t, testMFAPollInterval)
	u := createMFATestUser(t, db, "mixed", nil)
	stale := trackTestConn(t, u.ID, u.MFAVersion)
	bumpMFAVersion(t, db, u.ID)
	// Usually both share the poller; if it already closed the stale one, the
	// new connection starts a poller of its own, which must keep it open too.
	current := trackTestConn(t, u.ID, currentMFAVersion(t, u.ID))

	requireClosed(t, stale.peer, 2*time.Second)
	requireOpen(t, current.peer, 5*testMFAPollInterval)
	require.Equal(t, 1, trackedCount(u.ID))

	bumpMFAVersion(t, db, u.ID)
	requireClosed(t, current.peer, 2*time.Second)
	waitPollerStopped(t, current.group)
}

// A connection authenticated with an already outdated version, for example
// from a cached user, is closed on the next tick.
func TestConnectionTrackedWithOutdatedVersionIsClosed(t *testing.T) {
	db, _ := setupMFAConnectionTest(t, testMFAPollInterval)
	u := createMFATestUser(t, db, "outdated", nil)
	bumpMFAVersion(t, db, u.ID)
	outdated := trackTestConn(t, u.ID, u.MFAVersion)
	requireClosed(t, outdated.peer, 2*time.Second)
	waitPollerStopped(t, outdated.group)
}

// failMFAVersionReads makes every mfa_version read fail with a database error.
func failMFAVersionReads(t *testing.T, db *gorm.DB) {
	t.Helper()
	failRead := func(tx *gorm.DB) {
		if len(tx.Statement.Selects) == 2 && tx.Statement.Selects[0] == "mfa_version" {
			_ = tx.AddError(errors.New("database unavailable"))
		}
	}
	require.NoError(t, db.Callback().Row().Before("gorm:row").Register("test:fail_mfa_version_row", failRead))
	require.NoError(t, db.Callback().Query().Before("gorm:query").Register("test:fail_mfa_version_query", failRead))
}

// A read error is not proof that the user is still active, so the
// connections are closed rather than kept.
func TestFailedVersionReadClosesConnections(t *testing.T) {
	db, _ := setupMFAConnectionTest(t, testMFAPollInterval)
	u := createMFATestUser(t, db, "db-error", nil)
	failMFAVersionReads(t, db)
	c := trackTestConn(t, u.ID, u.MFAVersion)
	requireClosed(t, c.peer, 2*time.Second)
	waitPollerStopped(t, c.group)
}

// Disabling or deleting a user only changes the users table, as another
// process such as the CLI would, so the poller must notice each change. The
// default mfa_version of 0 is kept, so a deleted row that reads as version 0
// cannot pass for a match.
func TestExternalUserDeactivationClosesAllConnectionsOfUser(t *testing.T) {
	cases := []struct {
		name       string
		deactivate func(t *testing.T, db *gorm.DB, id uint64)
	}{
		{
			name: "disabled",
			deactivate: func(t *testing.T, db *gorm.DB, id uint64) {
				require.NoError(t, db.Model(&model.User{}).Where("id = ?", id).Update("status", false).Error)
			},
		},
		{
			name: "soft deleted",
			deactivate: func(t *testing.T, db *gorm.DB, id uint64) {
				require.NoError(t, db.Delete(&model.User{}, id).Error)
			},
		},
		{
			name: "permanently deleted",
			deactivate: func(t *testing.T, db *gorm.DB, id uint64) {
				require.NoError(t, db.Unscoped().Delete(&model.User{}, id).Error)
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db, reads := setupMFAConnectionTest(t, testMFAPollInterval)
			u := createMFATestUser(t, db, "deactivated", nil)
			bystander := createMFATestUser(t, db, "bystander", nil)
			require.Zero(t, u.MFAVersion)
			first := trackTestConn(t, u.ID, u.MFAVersion)
			second := trackTestConn(t, u.ID, u.MFAVersion)
			other := trackTestConn(t, bystander.ID, bystander.MFAVersion)

			// An active user stays connected across several polls.
			before := reads.Load()
			requireOpen(t, first.peer, 5*testMFAPollInterval)
			require.Greater(t, reads.Load(), before, "the connections are not polled")

			tc.deactivate(t, db, u.ID)

			requireClosed(t, first.peer, 2*time.Second)
			requireClosed(t, second.peer, 2*time.Second)
			waitPollerStopped(t, first.group)
			assert.Nil(t, trackedGroup(u.ID))
			requireOpen(t, other.peer, 5*testMFAPollInterval)
		})
	}
}

// Revoking all sessions of a user closes the user's connections at once,
// without waiting for the poller, and leaves other users connected.
func TestDeleteUserTokensClosesTrackedConnections(t *testing.T) {
	// The poller never ticks, so only DeleteUserTokens can close them.
	db, _ := setupMFAConnectionTest(t, time.Hour)
	u := createMFATestUser(t, db, "revoked", nil)
	bystander := createMFATestUser(t, db, "bystander", nil)
	require.NoError(t, db.Create(&model.AuthToken{UserID: u.ID, Token: "revoked-token", ShortToken: "revoked-short"}).Error)
	first := trackTestConn(t, u.ID, u.MFAVersion)
	second := trackTestConn(t, u.ID, u.MFAVersion)
	other := trackTestConn(t, bystander.ID, bystander.MFAVersion)

	DeleteUserTokens(u.ID)

	requireClosed(t, first.peer, 100*time.Millisecond)
	requireClosed(t, second.peer, 100*time.Millisecond)
	waitPollerStopped(t, first.group)
	assert.Nil(t, trackedGroup(u.ID))
	var remaining int64
	require.NoError(t, db.Model(&model.AuthToken{}).Where("user_id = ?", u.ID).Count(&remaining).Error)
	assert.Zero(t, remaining)
	requireOpen(t, other.peer, 5*testMFAPollInterval)
}

type trackingResponseWriter struct {
	http.ResponseWriter
	id, version uint64
}

func (w trackingResponseWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	conn, rw, err := http.NewResponseController(w.ResponseWriter).Hijack()
	if err != nil {
		return nil, nil, err
	}
	return TrackMFAConnection(conn, w.id, w.version, model.UserRoleAdmin), rw, nil
}

// WebSocket handlers close their connection once the client goes away, which
// must untrack it and stop the poller.
func TestClientDisconnectUntracksWebSocketConnection(t *testing.T) {
	db, _ := setupMFAConnectionTest(t, testMFAPollInterval)
	u := createMFATestUser(t, db, "websocket", nil)
	upgrader := websocket.Upgrader{}
	handlerDone := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(handlerDone)
		ws, err := upgrader.Upgrade(trackingResponseWriter{ResponseWriter: w, id: u.ID, version: u.MFAVersion}, r, nil)
		if err != nil {
			return
		}
		defer ws.Close()
		for {
			if _, _, err := ws.ReadMessage(); err != nil {
				return
			}
		}
	}))
	t.Cleanup(server.Close)

	client, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	require.NoError(t, err)
	require.Eventually(t, func() bool { return trackedCount(u.ID) == 1 }, 5*time.Second, 5*time.Millisecond)
	group := trackedGroup(u.ID)

	require.NoError(t, client.Close())

	select {
	case <-handlerDone:
	case <-time.After(5 * time.Second):
		t.Fatal("the handler did not notice the client closing")
	}
	waitPollerStopped(t, group)
	assert.Nil(t, trackedGroup(u.ID))
}

// Concurrent tracking, closing, resets and version changes must not race,
// panic on a double close, or leave a poller or a group behind.
func TestConcurrentTrackingAndClosing(t *testing.T) {
	db, _ := setupMFAConnectionTest(t, time.Millisecond)
	users := []*model.User{
		createMFATestUser(t, db, "concurrent-a", nil),
		createMFATestUser(t, db, "concurrent-b", []byte("secret")),
	}

	var (
		wg      sync.WaitGroup
		groupMu sync.Mutex
		groups  = map[*mfaUserConnections]struct{}{}
	)
	for i := 0; i < 40; i++ {
		u := users[i%len(users)]
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			server, peer := net.Pipe()
			defer peer.Close()
			conn := TrackMFAConnection(server, u.ID, u.MFAVersion, u.Role)
			groupMu.Lock()
			groups[conn.(*mfaConnection).group] = struct{}{}
			groupMu.Unlock()
			switch i % 4 {
			case 0:
				CloseMFAConnections(u.ID)
			case 1:
				assert.NoError(t, db.Model(&model.User{}).Where("id = ?", u.ID).
					Update("mfa_version", gorm.Expr("mfa_version + 1")).Error)
			}
			time.Sleep(time.Duration(i%5) * time.Millisecond)
			_ = conn.Close()
			_ = conn.Close()
		}(i)
	}
	wg.Wait()

	for group := range groups {
		waitPollerStopped(t, group)
	}
	mfaConnections.Lock()
	defer mfaConnections.Unlock()
	for _, u := range users {
		assert.Nil(t, mfaConnections.users[u.ID])
	}
}

// A role change that no request of this process made, or that raced with the
// handshake, closes the connection as well.
func TestExternalRoleChangeClosesConnections(t *testing.T) {
	db, _ := setupMFAConnectionTest(t, testMFAPollInterval)
	u := createMFATestUser(t, db, "demoted", nil)
	tracked := trackTestConn(t, u.ID, u.MFAVersion)
	requireOpen(t, tracked.peer, 5*testMFAPollInterval)

	require.NoError(t, db.Model(&model.User{}).Where("id = ?", u.ID).Update("role", model.UserRoleReadOnly).Error)

	requireClosed(t, tracked.peer, 2*time.Second)
}
