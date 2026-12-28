package inspect

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func waitRunning(t *testing.T) *Service {
	t.Helper()
	require.Eventually(t, func() bool {
		svc := Current()
		return svc != nil && svc.running.Load()
	}, 5*time.Second, 10*time.Millisecond)
	return Current()
}

func TestRestartFollowsTheSettings(t *testing.T) {
	previous := *settings.InspectSettings
	t.Cleanup(func() {
		*settings.InspectSettings = previous
		Restart()
		lifecycle.Lock()
		lifecycle.root = nil
		lifecycle.Unlock()
	})
	dir := t.TempDir()
	cfg := settings.InspectSettings
	cfg.Enabled = false
	cfg.ListenAddress = "127.0.0.1:0"
	cfg.DatabasePath = filepath.Join(dir, "inspect.db")
	cfg.CountryLookup = false

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Restart before Start does nothing.
	Restart()
	assert.Nil(t, Current())

	Start(ctx)
	assert.Nil(t, Current(), "disabled inspection does not run")

	cfg.Enabled = true
	Restart()
	first := waitRunning(t)

	// A restart replaces the service and lets the old one close its
	// database first.
	Restart()
	second := waitRunning(t)
	assert.NotSame(t, first, second)
	// It keeps the socket, so nginx is never refused in between: a new
	// socket on port 0 would have another port.
	assert.Equal(t, first.address, second.address)
	assert.False(t, first.running.Load())

	cfg.Enabled = false
	Restart()
	assert.Nil(t, Current())
	assert.False(t, second.running.Load())

	// A receiver that cannot listen is reported in the status.
	cfg.Enabled = true
	cfg.ListenAddress = "127.0.0.1:99999"
	Restart()
	failed := Current()
	require.NotNil(t, failed)
	assert.NotEmpty(t, failed.Status().Error)
	assert.False(t, failed.Status().Running)
}

// Nginx UI hands over to a new process on an upgrade or a restart from the
// web interface. The new one starts while the old one still listens, and the
// old one lives on as the connection proxy, so it must give up the socket and
// the new one must try again.
func TestHandoverOfTheSocket(t *testing.T) {
	previous, delay, oldList := *settings.InspectSettings, retryDelay, listStates
	t.Cleanup(func() {
		*settings.InspectSettings = previous
		Restart()
		lifecycle.Lock()
		lifecycle.root = nil
		lifecycle.Unlock()
		following.Wait()
		retryDelay, listStates = delay, oldList
	})
	retryDelay = 20 * time.Millisecond
	listStates = func(string) ([]FileState, error) { return nil, nil }

	// The socket of the old process.
	old, err := net.ListenPacket("udp", "127.0.0.1:0")
	require.NoError(t, err)
	cfg := settings.InspectSettings
	cfg.Enabled = true
	cfg.ListenAddress = old.LocalAddr().String()
	cfg.DatabasePath = filepath.Join(t.TempDir(), "inspect.db")
	cfg.CountryLookup = false

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	Start(ctx)
	require.NotNil(t, Current())
	assert.NotEmpty(t, Current().Status().Error, "the address is taken")

	require.NoError(t, old.Close())
	require.Eventually(t, func() bool {
		svc := Current()
		return svc != nil && svc.running.Load()
	}, 5*time.Second, 10*time.Millisecond)

	// A socket that breaks is opened again, and the live views end.
	svc := Current()
	live, stop := svc.Subscribe()
	defer stop()
	lifecycle.Lock()
	broken := lifecycle.socket
	lifecycle.Unlock()
	require.NoError(t, broken.Close())
	require.Eventually(t, func() bool {
		next := Current()
		return next != nil && next != svc && next.running.Load()
	}, 5*time.Second, 10*time.Millisecond)
	for range live {
		continue
	}
	late, _ := svc.Subscribe()
	_, open := <-late
	assert.False(t, open, "a service that ended has no live view")

	// The end of the program gives up the socket although the process stays.
	cancel()
	require.Eventually(t, func() bool {
		conn, err := net.ListenPacket("udp", cfg.ListenAddress)
		if err != nil {
			return false
		}
		_ = conn.Close()
		return true
	}, 5*time.Second, 10*time.Millisecond)
	assert.Nil(t, Current())

	// What a retry started still writes next to the database.
	lifecycle.Lock()
	lifecycle.Unlock() //nolint:staticcheck // waits for a retry that holds it
	following.Wait()
}

// Sites that are inspected already keep sending when the database fails, so
// the socket is open all the same.
func TestSocketStaysOpenWithoutADatabase(t *testing.T) {
	previous, root := *settings.InspectSettings, lifecycle.root
	t.Cleanup(func() {
		*settings.InspectSettings = previous
		lifecycle.Lock()
		defer lifecycle.Unlock()
		halt()
		current.Store(nil)
		closeSocket()
		lifecycle.root = root
	})
	path := filepath.Join(t.TempDir(), "inspect.db")
	require.NoError(t, os.WriteFile(path, []byte(strings.Repeat("no database ", 1000)), 0o600))
	cfg := settings.InspectSettings
	cfg.Enabled, cfg.ListenAddress, cfg.DatabasePath = true, "127.0.0.1:0", path
	lifecycle.Lock()
	lifecycle.root = context.Background()
	lifecycle.Unlock()

	Restart()
	require.NotNil(t, Current())
	assert.NotEmpty(t, Current().Status().Error)
	assert.False(t, listening())
	lifecycle.Lock()
	defer lifecycle.Unlock()
	assert.NotNil(t, lifecycle.socket)
}
