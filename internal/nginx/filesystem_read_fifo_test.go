//go:build !windows

package nginx

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// A FIFO is refused before it is opened, so the read never waits for a
// writer.
func TestReadRegularFileRefusesFIFO(t *testing.T) {
	useLocalTargetFilesystem(t)
	path := filepath.Join(t.TempDir(), "pipe.conf")
	if err := syscall.Mkfifo(path, 0o644); err != nil {
		t.Skipf("mkfifo: %v", err)
	}
	if _, err := readWithin(t, func() ([]byte, error) { return ReadRegularFile(path, 1024) }); !errors.Is(err, ErrNotRegularFile) {
		t.Fatalf("got %v, want ErrNotRegularFile", err)
	}

	// Opened directly, as after a swap between the stat and the open, the
	// FIFO does not block the open either.
	stat := func(string) (os.FileInfo, error) { return fakeFileInfo{size: 1}, nil }
	_, err := readWithin(t, func() ([]byte, error) {
		return readRegularFile(path, 1024, stat, func(path string) (statFile, error) {
			return os.OpenFile(path, os.O_RDONLY|openNonblockFlag, 0)
		})
	})
	if !errors.Is(err, ErrNotRegularFile) {
		t.Fatalf("swapped in FIFO: got %v, want ErrNotRegularFile", err)
	}
}
