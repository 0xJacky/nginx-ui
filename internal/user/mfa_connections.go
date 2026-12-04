package user

import (
	"net"
	"sync"
	"time"
)

// mfaVersionPollInterval is how often a user's mfa_version is read while the
// user has tracked connections. Tests shorten it through setMFAPollInterval.
var mfaVersionPollInterval = time.Second

// mfaConnections holds every tracked connection, grouped by user. A group
// exists exactly while its user has at least one tracked connection, and one
// poller goroutine runs per group.
var mfaConnections = struct {
	sync.Mutex
	users map[uint64]*mfaUserConnections
}{users: make(map[uint64]*mfaUserConnections)}

type mfaUserConnections struct {
	conns map[*mfaConnection]struct{}
	// stop is closed when the last connection of the group is untracked.
	stop chan struct{}
	// done is closed when the poller goroutine of the group has returned, so
	// tests can wait for it.
	done chan struct{}
}

type mfaConnection struct {
	net.Conn
	userID  uint64
	version uint64
	group   *mfaUserConnections
	once    sync.Once
}

func (c *mfaConnection) Close() error {
	c.once.Do(c.untrack)
	return c.Conn.Close()
}

func (c *mfaConnection) untrack() {
	mfaConnections.Lock()
	defer mfaConnections.Unlock()
	delete(c.group.conns, c)
	if len(c.group.conns) > 0 {
		return
	}
	close(c.group.stop)
	// Always true, since an emptied group leaves the map at once; checked
	// anyway so a newer group of the user can never be dropped.
	if mfaConnections.users[c.userID] == c.group {
		delete(mfaConnections.users, c.userID)
	}
}

// TrackMFAConnection wraps an authenticated connection so that it is closed
// once the user's mfa_version no longer matches version. The version is read
// from the database, so resets performed by a separate CLI process are
// detected too. All connections of a user share one poller.
func TrackMFAConnection(conn net.Conn, id, version uint64) net.Conn {
	mfaConnections.Lock()
	defer mfaConnections.Unlock()
	group := mfaConnections.users[id]
	if group == nil {
		group = &mfaUserConnections{
			conns: make(map[*mfaConnection]struct{}),
			stop:  make(chan struct{}),
			done:  make(chan struct{}),
		}
		mfaConnections.users[id] = group
		go pollMFAVersion(id, group, mfaVersionPollInterval)
	}
	c := &mfaConnection{Conn: conn, userID: id, version: version, group: group}
	group.conns[c] = struct{}{}
	return c
}

// pollMFAVersion closes every connection of the group whose version differs
// from the stored one, or all of them when the version cannot be read. It
// returns once the group has no connections left.
func pollMFAVersion(id uint64, group *mfaUserConnections, interval time.Duration) {
	defer close(group.done)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-group.stop:
			return
		case <-ticker.C:
		}
		// select picks at random when both are ready; skip the query once
		// the group is gone.
		select {
		case <-group.stop:
			return
		default:
		}
		// Only connections tracked before the read are judged by it; one
		// tracked during the read may already hold the newer version and is
		// checked on the next tick.
		mfaConnections.Lock()
		watched := make([]*mfaConnection, 0, len(group.conns))
		for c := range group.conns {
			watched = append(watched, c)
		}
		mfaConnections.Unlock()
		current, err := MFAVersion(id)
		for _, c := range watched {
			if err != nil || c.version != current {
				_ = c.Close()
			}
		}
	}
}

func CloseMFAConnections(id uint64) {
	mfaConnections.Lock()
	var connections []*mfaConnection
	if group := mfaConnections.users[id]; group != nil {
		connections = make([]*mfaConnection, 0, len(group.conns))
		for c := range group.conns {
			connections = append(connections, c)
		}
	}
	mfaConnections.Unlock()
	for _, c := range connections {
		_ = c.Close()
	}
}
