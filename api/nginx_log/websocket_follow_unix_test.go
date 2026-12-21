//go:build !windows

package nginx_log

import (
	"os"
	"syscall"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/nginx_log"
	"github.com/stretchr/testify/require"
	"github.com/uozi-tech/cosy"
)

// Opening a FIFO nobody writes to must not keep the handler alive.
func TestLocalLogEndsWhenLogBecomesFIFO(t *testing.T) {
	useShortKeepalive(t)
	files := setupSecretLogDir(t)
	url, header, exited := startLogServer(t)
	ws, frames := dialLogSession(t, url, header)
	followTestLog(t, ws, frames, files.accessLog)

	fifo := files.accessLog + ".fifo"
	require.NoError(t, syscall.Mkfifo(fifo, 0o600))
	require.NoError(t, os.Rename(fifo, files.accessLog))
	t.Cleanup(func() {
		// Release a handler that waits for a writer after all.
		if file, err := os.OpenFile(files.accessLog, os.O_RDWR|syscall.O_NONBLOCK, 0); err == nil {
			_ = file.Close()
		}
	})

	requireFeedEndsWith(t, frames, cosy.WrapErrorWithParams(nginx_log.ErrLogFileNotRegular, files.accessLog).Error())
	_ = ws.Close()
	requireHandlerExit(t, exited)
}
