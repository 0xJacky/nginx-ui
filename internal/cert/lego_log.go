package cert

import (
	"log/slog"
	"sync"

	legolog "github.com/go-acme/lego/v5/log"
	"github.com/uozi-tech/cosy/logger"
)

// captureLegoLog hands every line lego logs to sink until restore is called.
// lego has one logger for the whole process, and a goroutine that picked ours
// up can still write to it after restore, so sink must accept a line at any
// time.
func captureLegoLog(sink func(line string)) (restore func()) {
	previous := legolog.Default()
	legolog.SetDefault(slog.New(slog.NewTextHandler(lineWriter(sink), nil)))
	return func() { legolog.SetDefault(previous) }
}

// lineWriter receives one line per Write, as slog handlers guarantee.
type lineWriter func(line string)

func (w lineWriter) Write(p []byte) (int, error) {
	w(string(p))
	return len(p), nil
}

// lineChannel owns the sending side of a channel of log lines, so that closing
// it cannot race with a line that is still on its way.
type lineChannel struct {
	mu     sync.Mutex
	ch     chan<- string
	closed bool
}

// send waits until the reader takes the line. After close the line only goes
// to the application log.
func (c *lineChannel) send(line string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		logger.Info("AutoCert", line)
		return
	}
	c.ch <- line
}

func (c *lineChannel) close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
	close(c.ch)
}
