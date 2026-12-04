package user

import (
	"net"
	"sync"
	"time"
)

var mfaVersionPollInterval = time.Second

type mfaUserWatcher struct {
	conns map[*mfaConnection]struct{}
	stop  chan struct{}
}

var mfaConnections = struct {
	sync.Mutex
	users map[uint64]*mfaUserWatcher
}{users: make(map[uint64]*mfaUserWatcher)}

type mfaConnection struct {
	net.Conn
	userID  uint64
	version uint64
	once    sync.Once
}

func (c *mfaConnection) Close() error {
	c.once.Do(func() {
		mfaConnections.Lock()
		if watcher := mfaConnections.users[c.userID]; watcher != nil {
			delete(watcher.conns, c)
			if len(watcher.conns) == 0 {
				close(watcher.stop)
				delete(mfaConnections.users, c.userID)
			}
		}
		mfaConnections.Unlock()
	})
	return c.Conn.Close()
}

// TrackMFAConnection also detects resets performed by a separate CLI process.
func TrackMFAConnection(conn net.Conn, id, version uint64) net.Conn {
	c := &mfaConnection{Conn: conn, userID: id, version: version}
	mfaConnections.Lock()
	watcher := mfaConnections.users[id]
	var stopCh chan struct{}
	if watcher == nil {
		stopCh = make(chan struct{})
		watcher = &mfaUserWatcher{
			conns: make(map[*mfaConnection]struct{}),
			stop:  stopCh,
		}
		mfaConnections.users[id] = watcher
	}
	watcher.conns[c] = struct{}{}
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
				if err != nil || current != conn.version {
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
