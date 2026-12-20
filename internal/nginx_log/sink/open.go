package sink

import "os"

// OpenLog opens a log file for reading without blocking log rotation on
// Windows. A path that names a FIFO by now is opened without waiting for a
// writer, so the caller can tell it from a log.
func OpenLog(path string) (*os.File, error) {
	return openLog(path)
}
