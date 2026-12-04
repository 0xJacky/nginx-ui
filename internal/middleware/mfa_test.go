package middleware

import (
	"bufio"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/cache"
	"github.com/0xJacky/Nginx-UI/internal/testdb"
	"github.com/0xJacky/Nginx-UI/internal/user"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

type pipeHijackWriter struct {
	gin.ResponseWriter
	conn net.Conn
}

func (w pipeHijackWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return w.conn, nil, nil
}

func setupMFAHijackDB(t *testing.T) *gorm.DB {
	t.Helper()
	cache.InitInMemoryCache()
	db, err := gorm.Open(sqlite.Open(testdb.DSN(t)), &gorm.Config{
		Logger: gormlogger.Default.LogMode(gormlogger.Silent),
	})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.Passkey{}, &model.AuthToken{}))
	model.Use(db)
	return db
}

// hijackFor hijacks a WebSocket-style connection for u through the writer the
// authentication middleware installs, and returns the client side of it.
// Every test here ends with its connections closed by the poller or before
// the first 1s tick, so no poller reads the database after the test.
func hijackFor(t *testing.T, u *model.User) net.Conn {
	t.Helper()
	server, peer := net.Pipe()
	w := &mfaResponseWriter{ResponseWriter: pipeHijackWriter{conn: server}, user: u}
	conn, _, err := w.Hijack()
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = conn.Close()
		_ = peer.Close()
	})
	return peer
}

func requirePeerClosed(t *testing.T, peer net.Conn, within time.Duration) {
	t.Helper()
	_ = peer.SetReadDeadline(time.Now().Add(within))
	_, err := peer.Read(make([]byte, 1))
	require.Error(t, err)
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		t.Fatalf("connection still open %s after the MFA version changed", within)
	}
}

// `nginx-ui reset-mfa` runs in another process and only bumps mfa_version, so
// every authenticated connection must be watched, also for users without MFA.
func TestHijackedConnectionClosesOnExternalMFAReset(t *testing.T) {
	db := setupMFAHijackDB(t)
	u := &model.User{Name: "no-mfa", Status: true}
	require.NoError(t, db.Create(u).Error)
	first := hijackFor(t, u)
	second := hijackFor(t, u)

	require.NoError(t, db.Model(&model.User{}).Where("id = ?", u.ID).
		Update("mfa_version", gorm.Expr("mfa_version + 1")).Error)

	requirePeerClosed(t, first, 3*time.Second)
	requirePeerClosed(t, second, 3*time.Second)
}

func TestHijackedConnectionClosesOnInProcessMFAReset(t *testing.T) {
	db := setupMFAHijackDB(t)
	u := &model.User{Name: "in-process", Status: true}
	require.NoError(t, db.Create(u).Error)
	peer := hijackFor(t, u)

	require.NoError(t, user.ResetMFA(u.ID))

	requirePeerClosed(t, peer, 300*time.Millisecond)
}
