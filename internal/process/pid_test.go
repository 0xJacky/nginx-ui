package process

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestWritePIDFileEmptyPath(t *testing.T) {
	managed, err := WritePIDFile("")
	if err != nil {
		t.Fatalf("WritePIDFile empty path error = %v", err)
	}
	if managed {
		t.Fatal("WritePIDFile empty path reported managed")
	}
}

func TestWritePIDFileWritesOwnPID(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nginx-ui.pid")
	managed, err := WritePIDFile(path)
	if err != nil {
		t.Fatalf("WritePIDFile error = %v", err)
	}
	if !managed {
		t.Fatal("WritePIDFile did not report managing the file")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile error = %v", err)
	}
	if got, want := strings.TrimSpace(string(data)), strconv.Itoa(os.Getpid()); got != want {
		t.Fatalf("PID file = %q, want %q", got, want)
	}
}

func TestWritePIDFileLeavesParentPIDAlone(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nginx-ui.pid")
	parent := strconv.Itoa(os.Getppid())
	if err := os.WriteFile(path, []byte(parent), 0644); err != nil {
		t.Fatalf("WriteFile error = %v", err)
	}

	managed, err := WritePIDFile(path)
	if err != nil {
		t.Fatalf("WritePIDFile error = %v", err)
	}
	if managed {
		t.Fatal("WritePIDFile took over a file holding the parent PID")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile error = %v", err)
	}
	if got := string(data); got != parent {
		t.Fatalf("PID file = %q, want parent %q", got, parent)
	}
}
