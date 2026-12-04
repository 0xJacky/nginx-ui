package user

import (
	"net"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setTestMFAPollInterval(t *testing.T, d time.Duration) {
	t.Helper()
	mfaConnections.Lock()
	prev := mfaVersionPollInterval
	mfaVersionPollInterval = d
	mfaConnections.Unlock()
	t.Cleanup(func() {
		mfaConnections.Lock()
		mfaVersionPollInterval = prev
		mfaConnections.Unlock()
	})
}

func countMFAVersionQueries(t *testing.T, db *gorm.DB) *atomic.Int64 {
	t.Helper()
	var count atomic.Int64
	cb := func(tx *gorm.DB) {
		if tx.Statement == nil {
			return
		}
		if slices.Contains(tx.Statement.Selects, "mfa_version") ||
			strings.Contains(tx.Statement.SQL.String(), "mfa_version") {
			count.Add(1)
		}
	}
	queryName := "test:count_mfa_version_query_" + t.Name()
	rowName := "test:count_mfa_version_row_" + t.Name()
	require.NoError(t, db.Callback().Query().After("gorm:query").Register(queryName, cb))
	require.NoError(t, db.Callback().Row().After("gorm:row").Register(rowName, cb))
	t.Cleanup(func() {
		_ = db.Callback().Query().Remove(queryName)
		_ = db.Callback().Row().Remove(rowName)
	})
	return &count
}

func newPipeConn(t *testing.T) (server, client net.Conn) {
	t.Helper()
	s, c := net.Pipe()
	t.Cleanup(func() {
		_ = s.Close()
		_ = c.Close()
	})
	return s, c
}

func assertConnClosed(t *testing.T, peer net.Conn) {
	t.Helper()
	require.Eventually(t, func() bool {
		_ = peer.SetReadDeadline(time.Now().Add(20 * time.Millisecond))
		var buf [1]byte
		_, err := peer.Read(buf[:])
		if netErr, ok := err.(net.Error); ok && netErr.Timeout() {
			return false
		}
		return err != nil
	}, 2*time.Second, 10*time.Millisecond)
}

func TestTrackMFAConnectionSharesPollerAndLifecycle(t *testing.T) {
	db := setupOTPTestDB(t)
	setTestMFAPollInterval(t, 15*time.Millisecond)

	u := &model.User{
		Name:       "shared-poller-user",
		Status:     true,
		OTPSecret:  []byte("encrypted-otp-secret"),
		MFAVersion: 1,
	}
	require.NoError(t, db.Create(u).Error)

	queries := countMFAVersionQueries(t, db)

	const numConns = 3
	tracked := make([]net.Conn, 0, numConns)
	peers := make([]net.Conn, 0, numConns)
	for range numConns {
		s, c := newPipeConn(t)
		tracked = append(tracked, TrackMFAConnection(s, u.ID, u.MFAVersion))
		peers = append(peers, c)
	}
	t.Cleanup(func() {
		for _, tc := range tracked {
			_ = tc.Close()
		}
	})

	require.Eventually(t, func() bool {
		return queries.Load() >= 2
	}, time.Second, 10*time.Millisecond)
	time.Sleep(50 * time.Millisecond)
	assert.LessOrEqual(t, queries.Load(), int64(8), "expected one shared poller per user rather than one per connection")

	// Closing one connection leaves the remaining connections watched.
	require.NoError(t, tracked[0].Close())
	assertConnClosed(t, peers[0])

	// Closing the remaining connections stops the shared poller cleanly.
	require.NoError(t, tracked[1].Close())
	require.NoError(t, tracked[2].Close())
	time.Sleep(25 * time.Millisecond)
	stoppedCount := queries.Load()
	time.Sleep(60 * time.Millisecond)
	assert.Equal(t, stoppedCount, queries.Load(), "poller must stop after the last connection closes")

	// A reconnect starts a fresh poller and reacts to an external mfa_version bump.
	sNew, cNew := newPipeConn(t)
	tNew := TrackMFAConnection(sNew, u.ID, u.MFAVersion)
	t.Cleanup(func() { _ = tNew.Close() })
	require.Eventually(t, func() bool {
		return queries.Load() > stoppedCount
	}, time.Second, 10*time.Millisecond)

	require.NoError(t, db.Model(&model.User{}).Where("id = ?", u.ID).Update("mfa_version", 2).Error)
	assertConnClosed(t, cNew)
}

func TestTrackMFAConnectionDetectsExternalBumpWithoutMFA(t *testing.T) {
	db := setupOTPTestDB(t)
	setTestMFAPollInterval(t, 15*time.Millisecond)

	u := &model.User{
		Name:       "no-mfa-user",
		Status:     true,
		MFAVersion: 1,
	}
	require.NoError(t, db.Create(u).Error)

	const numConns = 2
	tracked := make([]net.Conn, 0, numConns)
	peers := make([]net.Conn, 0, numConns)
	for range numConns {
		s, c := newPipeConn(t)
		tracked = append(tracked, TrackMFAConnection(s, u.ID, u.MFAVersion))
		peers = append(peers, c)
	}
	t.Cleanup(func() {
		for _, tc := range tracked {
			_ = tc.Close()
		}
	})

	// Simulate an external CLI reset-mfa or admin session revocation bumping mfa_version.
	require.NoError(t, db.Model(&model.User{}).Where("id = ?", u.ID).Update("mfa_version", 2).Error)
	for _, peer := range peers {
		assertConnClosed(t, peer)
	}
}
