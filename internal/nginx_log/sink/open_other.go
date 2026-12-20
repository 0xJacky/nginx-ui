//go:build !windows

package sink

import (
	"os"
	"syscall"
)

// openLog opens a log for reading. O_NONBLOCK does not change how a regular
// file is read, but opening a FIFO would otherwise wait for a writer.
func openLog(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
}
