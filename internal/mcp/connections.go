package mcp

import (
	"net"
	"slices"
	"sync"
	"time"

	"github.com/0xJacky/Nginx-UI/model"
)

// tokenPollInterval is how often the service token of an open connection is
// checked. Tests shorten it.
var tokenPollInterval = time.Second

// trackedTokenConnection is a connection a service token opened.
type trackedTokenConnection struct {
	net.Conn
	// done is closed by Close, finished when the check has ended.
	done     chan struct{}
	finished chan struct{}
	once     sync.Once
}

// Close closes the connection and waits for a check that is running.
func (c *trackedTokenConnection) Close() error {
	c.once.Do(func() { close(c.done) })
	err := c.Conn.Close()
	<-c.finished
	return err
}

// TrackServiceTokenConnection wraps a connection that was authenticated with a
// service token, so that it is closed once a new request with that token would
// be refused or get other scopes: the token is revoked, rotated or expired, or
// its creator is disabled, deleted or has another role. The database is read
// for that, so a change made by another process is noticed too.
func TrackServiceTokenConnection(conn net.Conn, principal *ServiceTokenPrincipal) net.Conn {
	tracked := &trackedTokenConnection{Conn: conn, done: make(chan struct{}), finished: make(chan struct{})}
	go tracked.watch(*principal, tokenPollInterval)
	return tracked
}

func (c *trackedTokenConnection) watch(principal ServiceTokenPrincipal, interval time.Duration) {
	defer close(c.finished)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-c.done:
			return
		case <-ticker.C:
		}
		if !principal.stillValid(time.Now()) {
			_ = c.Conn.Close()
			return
		}
	}
}

// stillValid reports whether the token still authenticates the principal it
// did. A database that cannot be read counts as a no, as it does for the
// connections of a session.
func (principal *ServiceTokenPrincipal) stillValid(now time.Time) bool {
	database := model.UseDB()
	if database == nil {
		return false
	}
	var record model.MCPServiceToken
	if err := database.Where("public_id = ? AND revoked_at IS NULL", principal.PublicID).Take(&record).Error; err != nil {
		return false
	}
	if record.ExpiresAt != nil && !record.ExpiresAt.After(now) || !slices.Equal(record.Verifier, principal.verifier) {
		return false
	}
	creator, err := activeServiceTokenCreator(database, record.CreatorID)
	return err == nil && creator != nil && creator.IsAdmin() == !principal.ReadOnlyCreator
}
