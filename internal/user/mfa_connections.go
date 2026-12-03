package user

import (
	"net"
	"sync"
	"time"

	"github.com/0xJacky/Nginx-UI/model"
)

var mfaVersionPollInterval = time.Second

type mfaUserWatcher struct {
	conns   map[*mfaConnection]struct{}
	polling bool
	stop    chan struct{}
}

var mfaConnections = struct {
	sync.Mutex
	users map[uint64]*mfaUserWatcher
}{users: make(map[uint64]*mfaUserWatcher)}

type mfaConnection struct {
	net.Conn
	userID  uint64
	version uint64
	watch   bool
	once    sync.Once
}

func (c *mfaConnection) Close() error {
	c.once.Do(func() {
		mfaConnections.Lock()
		if watcher := mfaConnections.users[c.userID]; watcher != nil {
			delete(watcher.conns, c)
			if len(watcher.conns) == 0 {
				if watcher.polling && watcher.stop != nil {
					close(watcher.stop)
					watcher.stop = nil
					watcher.polling = false
				}
				delete(mfaConnections.users, c.userID)
			}
		}
		mfaConnections.Unlock()
	})
	return c.Conn.Close()
}

// TrackMFAConnection also detects resets performed by a separate CLI process.
func TrackMFAConnection(conn net.Conn, id, version uint64) net.Conn {
	return trackMFAConnection(conn, id, version, true)
}

// TrackMFAConnectionForUser tracks an authenticated connection and polls
// mfa_version only when the user actually has an MFA method configured.
func TrackMFAConnectionForUser(conn net.Conn, u *model.User) net.Conn {
	if u == nil {
		return conn
	}
	hasMFA, err := HasUsableMFA(u)
	return trackMFAConnection(conn, u.ID, u.MFAVersion, err != nil || hasMFA)
}

func trackMFAConnection(conn net.Conn, id, version uint64, watch bool) net.Conn {
	c := &mfaConnection{Conn: conn, userID: id, version: version, watch: watch}
	mfaConnections.Lock()
	watcher := mfaConnections.users[id]
	if watcher == nil {
		watcher = &mfaUserWatcher{conns: make(map[*mfaConnection]struct{})}
		mfaConnections.users[id] = watcher
	}
	watcher.conns[c] = struct{}{}
	var stopCh chan struct{}
	if watch && !watcher.polling {
		stopCh = make(chan struct{})
		watcher.stop = stopCh
		watcher.polling = true
	}
	mfaConnections.Unlock()
	if stopCh != nil {
		go pollMFAVersion(id, stopCh)
	}
	return c
}

func pollMFAVersion(id uint64, stop <-chan struct{}) {
	mfaConnections.Lock()
	interval := mfaVersionPollInterval
	mfaConnections.Unlock()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			current, err := MFAVersion(id)
			mfaConnections.Lock()
			watcher := mfaConnections.users[id]
			if watcher == nil || watcher.stop != stop {
				mfaConnections.Unlock()
				return
			}
			var stale []*mfaConnection
			for conn := range watcher.conns {
				if conn.watch && (err != nil || current != conn.version) {
					stale = append(stale, conn)
				}
			}
			mfaConnections.Unlock()
			for _, conn := range stale {
				_ = conn.Close()
			}
		}
	}
}

// StartMFAConnectionPolling enables periodic mfa_version polling for any
// existing tracked connections of user id (e.g. after enrolling an MFA factor).
func StartMFAConnectionPolling(id uint64) {
	mfaConnections.Lock()
	watcher := mfaConnections.users[id]
	if watcher == nil || len(watcher.conns) == 0 {
		mfaConnections.Unlock()
		return
	}
	for conn := range watcher.conns {
		conn.watch = true
	}
	var stopCh chan struct{}
	if !watcher.polling {
		stopCh = make(chan struct{})
		watcher.stop = stopCh
		watcher.polling = true
	}
	mfaConnections.Unlock()
	if stopCh != nil {
		go pollMFAVersion(id, stopCh)
	}
}

// StopMFAConnectionPolling stops periodic mfa_version polling for user id
// while keeping connections registered for in-process CloseMFAConnections.
func StopMFAConnectionPolling(id uint64) {
	mfaConnections.Lock()
	if watcher := mfaConnections.users[id]; watcher != nil {
		for conn := range watcher.conns {
			conn.watch = false
		}
		if watcher.polling && watcher.stop != nil {
			close(watcher.stop)
			watcher.stop = nil
			watcher.polling = false
		}
	}
	mfaConnections.Unlock()
}

func CloseMFAConnections(id uint64) {
	mfaConnections.Lock()
	watcher := mfaConnections.users[id]
	if watcher == nil {
		mfaConnections.Unlock()
		return
	}
	connections := make([]*mfaConnection, 0, len(watcher.conns))
	for conn := range watcher.conns {
		connections = append(connections, conn)
	}
	mfaConnections.Unlock()
	for _, conn := range connections {
		_ = conn.Close()
	}
}
