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

func TestTrackMFAConnectionForUserSkipsPollingWithoutMFA(t *testing.T) {
	db := setupOTPTestDB(t)
	setTestMFAPollInterval(t, 10*time.Millisecond)

	u := &model.User{
		Name:       "no-mfa-user",
		Status:     true,
		MFAVersion: 1,
	}
	require.NoError(t, db.Create(u).Error)

	queries := countMFAVersionQueries(t, db)

	const numConns = 3
	tracked := make([]net.Conn, 0, numConns)
	peers := make([]net.Conn, 0, numConns)
	for range numConns {
		s, c := newPipeConn(t)
		tracked = append(tracked, TrackMFAConnectionForUser(s, u))
		peers = append(peers, c)
	}
	t.Cleanup(func() {
		for _, tc := range tracked {
			_ = tc.Close()
		}
	})

	time.Sleep(80 * time.Millisecond)
	assert.Zero(t, queries.Load(), "user without MFA configured must not trigger periodic mfa_version DB polling")

	// In-process CloseMFAConnections (used by ResetMFA) must still close all open connections.
	CloseMFAConnections(u.ID)
	for _, peer := range peers {
		assertConnClosed(t, peer)
	}
}

func TestTrackMFAConnectionForUserSharesPollerAndDetectsExternalReset(t *testing.T) {
	db := setupOTPTestDB(t)
	setTestMFAPollInterval(t, 15*time.Millisecond)

	u := &model.User{
		Name:       "otp-user",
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
		tracked = append(tracked, TrackMFAConnectionForUser(s, u))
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
	// Give enough time for ~4 ticks; with a single shared poller this stays well below 3x per tick.
	time.Sleep(50 * time.Millisecond)
	assert.LessOrEqual(t, queries.Load(), int64(8), "expected one shared poller per user rather than one per connection")

	// Simulate an external CLI ResetMFA bumping mfa_version in the database directly.
	require.NoError(t, db.Model(&model.User{}).Where("id = ?", u.ID).Update("mfa_version", 2).Error)
	for _, peer := range peers {
		assertConnClosed(t, peer)
	}
}

func TestSaveMFACredentialsAndChangeMFAToggleConnectionPolling(t *testing.T) {
	db := setupOTPTestDB(t)
	setTestMFAPollInterval(t, 10*time.Millisecond)

	u := &model.User{
		Name:       "toggle-mfa-user",
		Status:     true,
		MFAVersion: 1,
	}
	require.NoError(t, db.Create(u).Error)

	queries := countMFAVersionQueries(t, db)
	s, _ := newPipeConn(t)
	tracked := TrackMFAConnectionForUser(s, u)
	t.Cleanup(func() { _ = tracked.Close() })

	time.Sleep(60 * time.Millisecond)
	require.Zero(t, queries.Load())

	// Enrolling OTP mid-session activates polling for open connections.
	require.NoError(t, SaveMFACredentials(u, func(tx *gorm.DB) error {
		return tx.Model(u).Update("otp_secret", []byte("encrypted-otp-secret")).Error
	}))
	require.Eventually(t, func() bool {
		return queries.Load() >= 2
	}, time.Second, 10*time.Millisecond)

	// Removing the last MFA factor under optional policy stops periodic polling again.
	require.NoError(t, ChangeMFA(u.ID, func(tx *gorm.DB, cur *model.User) error {
		cur.OTPSecret = nil
		return tx.Model(cur).Select("otp_secret").Updates(cur).Error
	}, u.MFAVersion))

	// Wait briefly for any in-flight tick to settle, then verify no further queries happen.
	time.Sleep(25 * time.Millisecond)
	baseline := queries.Load()
	time.Sleep(60 * time.Millisecond)
	assert.Equal(t, baseline, queries.Load(), "polling should stop after removing last MFA factor")
}
