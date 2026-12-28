package process

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

// WritePIDFile writes the current process ID to pidFile and reports whether
// the file should be removed when the process exits. An empty path is ignored.
// When pidFile already contains the parent process ID, as OpenRC's
// supervise-daemon does, the file is left alone so the supervisor keeps
// ownership of it.
func WritePIDFile(pidFile string) (bool, error) {
	if pidFile == "" {
		return false, nil
	}
	if pidFileHasPID(pidFile, os.Getppid()) {
		return false, nil
	}

	pid := os.Getpid()
	if pid == 0 {
		return false, fmt.Errorf("failed to get process ID")
	}

	pidStr := strconv.Itoa(pid)
	if err := os.WriteFile(pidFile, []byte(pidStr), 0644); err != nil {
		return false, fmt.Errorf("failed to write PID file: %w", err)
	}

	return true, nil
}

// pidFileHasPID reports whether pidFile contains pid as its only content.
// A parent PID of 0 or 1 is not treated as a supervisor.
func pidFileHasPID(pidFile string, pid int) bool {
	if pid <= 1 {
		return false
	}
	data, err := os.ReadFile(pidFile)
	if err != nil {
		return false
	}
	recorded, err := strconv.Atoi(strings.TrimSpace(string(data)))
	return err == nil && recorded == pid
}

func RemovePIDFile(pidFile string) {
	_ = os.Remove(pidFile)
}
