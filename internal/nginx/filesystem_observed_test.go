package nginx

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"syscall"
	"testing"

	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/pkg/sftp"
)

// A lost or missing SFTP connection is a failure to reach the target even
// when the cause the client wraps is an errno or a missing file, while a
// status the server reports about the path is an answer.
func TestIsTargetFailureClassifiesSFTPErrors(t *testing.T) {
	for name, tc := range map[string]struct {
		err  error
		want bool
	}{
		"connection lost":               {sftp.ErrSSHFxConnectionLost, true},
		"connection lost with errno":    {fmt.Errorf("%w: %w", sftp.ErrSSHFxConnectionLost, syscall.ECONNRESET), true},
		"connection lost with eof":      {fmt.Errorf("%w: %w", sftp.ErrSSHFxConnectionLost, io.EOF), true},
		"connection lost with notexist": {fmt.Errorf("%w: %w", sftp.ErrSSHFxConnectionLost, os.ErrNotExist), true},
		"no connection":                 {sftp.ErrSSHFxNoConnection, true},
		"network error":                 {&net.OpError{Op: "dial", Err: syscall.ECONNREFUSED}, true},
		"unknown error":                 {errors.New("ssh: handshake failed"), true},
		"missing file":                  {&os.PathError{Op: "lstat", Path: "/etc/nginx/x", Err: os.ErrNotExist}, false},
		"permission denied":             {os.ErrPermission, false},
		"server status":                 {&sftp.StatusError{Code: 4}, false},
		"no error":                      {nil, false},
	} {
		if got := isTargetFailure(tc.err); got != tc.want {
			t.Errorf("%s: isTargetFailure(%v) = %v, want %v", name, tc.err, got, tc.want)
		}
	}
}

// When the target filesystem cannot be determined, nothing is accepted as
// lying in a directory.
func TestIsUnderDirectoryRefusesUndeterminedTarget(t *testing.T) {
	previous := *settings.NginxSettings
	t.Cleanup(func() { *settings.NginxSettings = previous })
	settings.NginxSettings.ContainerName = ""
	settings.NginxSettings.HostMode = settings.HostModeSSH
	settings.NginxSettings.HostAccessMode = "unknown"

	dir := t.TempDir()
	if IsUnderDirectory(dir+"/nginx.conf", dir) {
		t.Fatal("a path was accepted while the target filesystem is unknown")
	}
}
