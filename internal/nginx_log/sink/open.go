package sink

import "os"

// OpenLog opens a log file for reading without blocking log rotation on Windows.
func OpenLog(path string) (*os.File, error) {
	return openLog(path)
}
