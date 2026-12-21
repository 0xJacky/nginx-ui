//go:build !windows

package nginx_log

import (
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/nginx_log/sink"
	"github.com/stretchr/testify/require"
)

// A FIFO that took the place of the log after the check is opened without
// waiting for a writer.
func TestOpenLogDoesNotWaitForFIFOWriter(t *testing.T) {
	path := filepath.Join(t.TempDir(), "access.log")
	require.NoError(t, syscall.Mkfifo(path, 0o600))

	opened := make(chan error, 1)
	go func() {
		file, err := sink.OpenLog(path)
		if err == nil {
			err = file.Close()
		}
		opened <- err
	}()
	select {
	case err := <-opened:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		// Let the blocked open return.
		if file, err := os.OpenFile(path, os.O_RDWR, 0); err == nil {
			defer file.Close()
		}
		t.Fatal("opening a FIFO waited for a writer")
	}
}

// A log directory may be searchable only, as /var/log/nginx is on some
// distributions. A log in it can still be opened.
func TestOpenLogFileInSearchOnlyDirectory(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("permissions do not bind root")
	}
	logDir, _ := setupOpenLogDirs(t)
	names := []string{"access.log"}
	// Elsewhere os.Root has to list every directory on the way.
	if runtime.GOOS == "linux" {
		names = append(names, filepath.Join("site", "nested", "access.log"))
	}
	for _, name := range names {
		writeTestLog(t, filepath.Join(logDir, name), "access")
	}
	for _, dir := range []string{filepath.Join(logDir, "site"), logDir} {
		if _, err := os.Stat(dir); err == nil {
			require.NoError(t, os.Chmod(dir, 0o311))
			t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
		}
	}

	for _, name := range names {
		file, _, err := OpenLogFile(filepath.Join(logDir, name))
		require.NoError(t, err)
		require.NoError(t, file.Close())
	}
}
