package nginx_log

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/0xJacky/Nginx-UI/internal/helper"
	"github.com/0xJacky/Nginx-UI/internal/middleware"
	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/internal/nginx_log"
	"github.com/0xJacky/Nginx-UI/internal/nginx_log/utils"
	"github.com/fsnotify/fsnotify"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/uozi-tech/cosy"
	"github.com/uozi-tech/cosy/logger"
)

// getLogPath resolves the log file path based on the provided control parameters
// It checks if the path is under the whitelist directories
func getLogPath(control *controlStruct) (logPath string, err error) {
	// If direct log path is provided, use it
	if control.Path != "" {
		logPath = control.Path
		// Check if logPath is under one of the paths in LogDirWhiteList
		if !utils.IsValidLogPath(logPath) {
			return "", nginx_log.ErrLogPathIsNotUnderTheLogDirWhiteList
		}
		return
	}

	// Otherwise, use default log path based on type
	switch control.Type {
	case "error":
		path := nginx.GetErrorLogPath()

		if path == "" {
			err = nginx_log.ErrErrorLogPathIsEmpty
			return
		}

		logPath = path
	case "access":
		fallthrough
	default:
		path := nginx.GetAccessLogPath()

		if path == "" {
			err = nginx_log.ErrAccessLogPathIsEmpty
			return
		}

		logPath = path
	}

	// check if logPath is under one of the paths in LogDirWhiteList
	if !utils.IsValidLogPath(logPath) {
		return "", nginx_log.ErrLogPathIsNotUnderTheLogDirWhiteList
	}
	return
}

// reportLogError hands err, or nil for a quiet end, to the session without
// blocking. The channel has room for one report from each session goroutine,
// so a full channel only means the session is already ending.
func reportLogError(errChan chan<- error, err error) {
	select {
	case errChan <- err:
	default:
	}
}

// reportLogWriteError ends the session after a failed WebSocket write, logging
// only failures other than the peer going away.
func reportLogWriteError(errChan chan<- error, err error, message string) {
	if helper.IsUnexpectedWebsocketError(err) {
		reportLogError(errChan, fmt.Errorf("%s: %w", message, err))
		return
	}
	reportLogError(errChan, nil)
}

// waitForLogControl waits for the client to choose a log. It reports false
// when the session ends first.
func waitForLogControl(done <-chan struct{}, controlChan <-chan controlStruct) (controlStruct, bool) {
	select {
	case control := <-controlChan:
		return control, true
	case <-done:
		return controlStruct{}, false
	}
}

// tailNginxLog tails the specified log file and sends each line to the websocket
// until done is closed. withholdSecrets refuses the files a caller that may
// not read secrets must not follow, see openLocalLog, checkRemoteLogPath and
// followedHead.
func tailNginxLog(done <-chan struct{}, writer *helper.SafeWebSocketWriter, controlChan <-chan controlStruct, errChan chan<- error, withholdSecrets bool) {
	defer func() {
		if err := recover(); err != nil {
			buf := make([]byte, 1024)
			runtime.Stack(buf, false)
			logger.Errorf("%s\n%s", err, buf)
			return
		}
	}()

	usesSFTP, err := nginx.UsesSFTPTarget()
	if err != nil {
		reportLogError(errChan, err)
		return
	}
	if usesSFTP {
		tailSFTPNginxLog(done, writer, controlChan, errChan, withholdSecrets)
		return
	}
	tailLocalNginxLog(done, writer, controlChan, errChan, withholdSecrets)
}

const (
	localLogPollInterval = 250 * time.Millisecond
	// unwatchedLogPollInterval applies without a watch, see watchLog.
	unwatchedLogPollInterval    = 50 * time.Millisecond
	defaultMaxLocalLogLineBytes = 1 << 20 // 1 MiB
)

var maxLocalLogLineBytes = defaultMaxLocalLogLineBytes

func tailLocalNginxLog(done <-chan struct{}, writer *helper.SafeWebSocketWriter, controlChan <-chan controlStruct, errChan chan<- error, withholdSecrets bool) {
	control, ok := waitForLogControl(done, controlChan)
	if !ok {
		return
	}

	for {
		logPath, err := getLogPath(&control)
		if err != nil {
			reportLogError(errChan, err)
			return
		}

		file, openStat, err := openLocalLog(logPath, withholdSecrets)
		if errors.Is(err, os.ErrNotExist) {
			reportLogError(errChan, cosy.WrapErrorWithParams(nginx_log.ErrLogFileNotExists, logPath))
			return
		}
		if err != nil {
			reportLogError(errChan, err)
			return
		}

		offset, err := file.Seek(0, io.SeekEnd)
		if err != nil {
			_ = file.Close()
			reportLogError(errChan, fmt.Errorf("error tailing log: %w", err))
			return
		}

		control, ok = followLocalLog(done, logPath, withholdSecrets, file, openStat, offset, writer, controlChan, errChan)
		if !ok {
			return
		}
	}
}

// watchLog signals changes of the log at path until stop is called. changed is
// nil when the log cannot be watched and has to be polled more often.
//
// That includes every platform with kqueue: around a rotation fsnotify closes
// some descriptors twice there, which by then may belong to someone else, and
// a watch on the directory would open every file in it. On Windows, Add waits
// until the events before it are taken in, so each opened file gets a watcher
// of its own, with a goroutine that does nothing else.
func watchLog(path string) (changed <-chan struct{}, stop func()) {
	switch runtime.GOOS {
	case "darwin", "dragonfly", "freebsd", "ios", "netbsd", "openbsd":
		return nil, func() {}
	}
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, func() {}
	}

	signal := make(chan struct{}, 1)
	go func() {
		for {
			select {
			case _, ok := <-watcher.Events:
				if !ok {
					return
				}
				select {
				case signal <- struct{}{}:
				default:
				}
			case _, ok := <-watcher.Errors:
				if !ok {
					return
				}
			}
		}
	}()
	if err := watcher.Add(path); err != nil {
		_ = watcher.Close()
		return nil, func() {}
	}
	return signal, func() { _ = watcher.Close() }
}

// splitLogLine returns where to cut a line longer than limit, so that the cut
// does not fall inside a UTF-8 character or between a trailing CR and its LF.
func splitLogLine(line []byte, limit int) int {
	if limit > 1 && line[limit-1] == '\r' {
		limit--
	}
	for cut := limit; cut > 0 && cut > limit-utf8.UTFMax; cut-- {
		if utf8.RuneStart(line[cut]) {
			return cut
		}
	}
	return limit
}

// followLocalLog streams lines appended to logPath until the client selects
// another log, which it returns with true. It returns false once the session
// ends or an unrecoverable error occurs. Both the open file handle and the
// filesystem watcher are closed on every return.
func followLocalLog(
	done <-chan struct{},
	logPath string,
	withholdSecrets bool,
	file *os.File,
	openStat os.FileInfo,
	offset int64,
	writer *helper.SafeWebSocketWriter,
	controlChan <-chan controlStruct,
	errChan chan<- error,
) (next controlStruct, switched bool) {
	defer func() {
		if file != nil {
			_ = file.Close()
		}
	}()

	// The ticker finds everything, also a log that was rotated or created
	// again. The watch makes new lines arrive at once and a truncation be
	// noticed before the log grows past its old size.
	ticker := time.NewTicker(localLogPollInterval)
	defer ticker.Stop()
	var changed <-chan struct{}
	stopWatch := func() {}
	watch := func() {
		stopWatch()
		interval := localLogPollInterval
		if changed, stopWatch = watchLog(logPath); changed == nil {
			interval = unwatchedLogPollInterval
		}
		ticker.Reset(interval)
	}
	watch()
	defer func() { stopWatch() }()

	buf := make([]byte, 32*1024)
	var pending []byte
	var head followedHead
	maxLineBytes := maxLocalLogLineBytes
	if maxLineBytes <= 0 {
		maxLineBytes = defaultMaxLocalLogLineBytes
	}

	// send writes one line. It reports false when the session is over, or when
	// the client selected another log, which is then kept in next. Looking for
	// that before every line matters while the log grows faster than the
	// client reads it, because the end of the file is never reached then.
	send := func(line []byte) bool {
		select {
		case <-done:
			return false
		case next = <-controlChan:
			switched = true
			return false
		default:
		}
		// pending holds what is left of the data read, from the start of this
		// line on. A piece of a line longer than maxLineBytes is judged as a
		// line; with the default cap, the size of the head, a piece starts at
		// most a few bytes before the end of the head, inside a line.
		if withholdSecrets {
			if err := head.checkLine(offset-int64(len(pending)), line); err != nil {
				reportLogError(errChan, err)
				return false
			}
		}
		if err := writer.WriteMessage(websocket.TextMessage, line); err != nil {
			reportLogWriteError(errChan, err, "error tailNginxLog write message")
			return false
		}
		return true
	}

	flushPending := func() bool {
		if len(pending) == 0 {
			return true
		}
		line := pending
		if line[len(line)-1] == '\r' {
			line = line[:len(line)-1]
		}
		if !send(line) {
			return false
		}
		pending = nil
		return true
	}

	drainFile := func() bool {
		if file == nil {
			return true
		}
		for {
			n, readErr := file.Read(buf)
			if n > 0 {
				if withholdSecrets {
					if err := head.checkRead(file, offset, buf[:n]); err != nil {
						reportLogError(errChan, err)
						return false
					}
				}
				offset += int64(n)
				pending = append(pending, buf[:n]...)
				for {
					idx := bytes.IndexByte(pending, '\n')
					if idx >= 0 && (idx <= maxLineBytes || (idx == maxLineBytes+1 && pending[maxLineBytes] == '\r')) {
						line := pending[:idx]
						if len(line) > 0 && line[len(line)-1] == '\r' {
							line = line[:len(line)-1]
						}
						if !send(line) {
							return false
						}
						pending = pending[idx+1:]
						continue
					}
					if len(pending) <= maxLineBytes {
						break
					}
					// If the buffer ends with '\r' right at maxLineBytes+1, wait
					// for one more byte so a CRLF line of length maxLineBytes is
					// not split into a trailing empty frame.
					if idx < 0 && len(pending) == maxLineBytes+1 && pending[maxLineBytes] == '\r' {
						break
					}
					splitLen := splitLogLine(pending, maxLineBytes)
					if !send(pending[:splitLen]) {
						return false
					}
					pending = pending[splitLen:]
				}
				if len(pending) == 0 {
					pending = nil
				} else if len(pending) < cap(pending)/2 {
					pending = append([]byte(nil), pending...)
				}
			}
			if readErr != nil {
				if errors.Is(readErr, io.EOF) {
					return true
				}
				reportLogError(errChan, fmt.Errorf("error tailing log: %w", readErr))
				return false
			}
			if n == 0 {
				return true
			}
		}
	}

	reopenFile := func() bool {
		newFile, newStat, err := openLocalLog(logPath, withholdSecrets)
		if errors.Is(err, os.ErrNotExist) {
			return true
		}
		if err != nil {
			reportLogError(errChan, err)
			return false
		}
		file = newFile
		openStat = newStat
		offset = 0
		pending = nil
		head.restart()
		watch()
		return drainFile()
	}

	checkAndRead := func() bool {
		if file == nil {
			return reopenFile()
		}

		// Handle copy-truncate rotation on the currently open descriptor.
		if fi, err := file.Stat(); err == nil && fi.Size() < offset {
			if !flushPending() {
				return false
			}
			if _, seekErr := file.Seek(0, io.SeekStart); seekErr != nil {
				reportLogError(errChan, fmt.Errorf("error tailing log: %w", seekErr))
				return false
			}
			offset = 0
			pending = nil
			head.restart()
		}

		if !drainFile() {
			return false
		}

		// Handle rename/create log rotation.
		currentStat, statErr := os.Stat(logPath)
		if statErr != nil {
			if os.IsNotExist(statErr) {
				return true
			}
			return true
		}
		if !os.SameFile(openStat, currentStat) {
			// Drain any final bytes written to the old file before switching.
			if !drainFile() {
				return false
			}
			if !flushPending() {
				return false
			}
			_ = file.Close()
			file = nil
			openStat = nil
			offset = 0
			pending = nil
			return reopenFile()
		}
		return true
	}

	for {
		select {
		case <-changed:
			if !checkAndRead() {
				return next, switched
			}
		case <-ticker.C:
			if !checkAndRead() {
				return next, switched
			}
		case control := <-controlChan:
			return control, true
		case <-done:
			return controlStruct{}, false
		}
	}
}

func tailSFTPNginxLog(done <-chan struct{}, writer *helper.SafeWebSocketWriter, controlChan <-chan controlStruct, errChan chan<- error, withholdSecrets bool) {
	control, ok := waitForLogControl(done, controlChan)
	if !ok {
		return
	}

	for {
		logPath, err := getLogPath(&control)
		if err != nil {
			reportLogError(errChan, err)
			return
		}

		// getLogPath may go by a verdict on the allow list that is minutes
		// old, so the checks of a reopen are made as well.
		resolved, stat, err := checkRemoteLogPath(logPath, withholdSecrets)
		if errors.Is(err, os.ErrNotExist) {
			reportLogError(errChan, cosy.WrapErrorWithParams(nginx_log.ErrLogFileNotExists, logPath))
			return
		}
		if err != nil {
			reportLogError(errChan, err)
			return
		}

		file, err := nginx.Open(resolved)
		if err != nil {
			reportLogError(errChan, err)
			return
		}
		offset := stat.Size()
		var pending []byte
		var head followedHead
		ticker := time.NewTicker(500 * time.Millisecond)
		next := false

		for !next {
			select {
			case control = <-controlChan:
				next = true
			case <-done:
				ticker.Stop()
				_ = file.Close()
				return
			case <-ticker.C:
				current, statErr := nginx.Stat(logPath)
				if statErr != nil {
					ticker.Stop()
					_ = file.Close()
					reportLogError(errChan, statErr)
					return
				}
				if current.Size() < offset {
					_ = file.Close()
					resolved, _, checkErr := checkRemoteLogPath(logPath, withholdSecrets)
					if checkErr != nil {
						ticker.Stop()
						reportLogError(errChan, checkErr)
						return
					}
					file, err = nginx.Open(resolved)
					if err != nil {
						ticker.Stop()
						reportLogError(errChan, err)
						return
					}
					offset = 0
					pending = nil
					head.restart()
				}
				if current.Size() == offset {
					continue
				}
				if _, err = file.Seek(offset, io.SeekStart); err != nil {
					ticker.Stop()
					_ = file.Close()
					reportLogError(errChan, err)
					return
				}
				chunk, readErr := io.ReadAll(io.LimitReader(file, current.Size()-offset))
				if readErr == nil && withholdSecrets {
					readErr = head.checkRead(file, offset, chunk)
				}
				if readErr != nil {
					ticker.Stop()
					_ = file.Close()
					reportLogError(errChan, readErr)
					return
				}
				offset += int64(len(chunk))
				pending = append(pending, chunk...)
				start := offset - int64(len(pending))
				lines := bytes.Split(pending, []byte{'\n'})
				// A copy, as the lines share pending's memory.
				pending = bytes.Clone(lines[len(lines)-1])
				for _, line := range lines[:len(lines)-1] {
					if withholdSecrets {
						if err = head.checkLine(start, line); err != nil {
							ticker.Stop()
							_ = file.Close()
							reportLogError(errChan, err)
							return
						}
					}
					start += int64(len(line)) + 1
					if err = writer.WriteMessage(websocket.TextMessage, line); err != nil {
						ticker.Stop()
						_ = file.Close()
						reportLogWriteError(errChan, err, "error tailSFTPNginxLog write message")
						return
					}
				}
			}
		}

		ticker.Stop()
		_ = file.Close()
	}
}

// handleLogControl processes websocket control messages. It is the
// connection's only reader, so it reads through the keepalive.
func handleLogControl(done <-chan struct{}, keepalive *helper.WebSocketKeepalive, controlChan chan<- controlStruct, errChan chan<- error) {
	defer func() {
		if err := recover(); err != nil {
			buf := make([]byte, 1024)
			runtime.Stack(buf, false)
			logger.Errorf("%s\n%s", err, buf)
			return
		}
	}()

	for {
		msgType, payload, err := keepalive.ReadMessage()
		if err != nil {
			if helper.IsUnexpectedWebsocketError(err) {
				reportLogError(errChan, fmt.Errorf("error handleLogControl read message: %w", err))
				return
			}
			// The client closed the connection or stopped answering pings.
			reportLogError(errChan, nil)
			return
		}

		if msgType != websocket.TextMessage {
			reportLogError(errChan, nginx_log.ErrInvalidWebSocketMessageType)
			return
		}

		var msg controlStruct
		err = json.Unmarshal(payload, &msg)
		if err != nil {
			reportLogError(errChan, fmt.Errorf("error ReadWsAndWritePty json.Unmarshal: %w", err))
			return
		}

		select {
		case controlChan <- msg:
		case <-done:
			return
		}
	}
}

// Log handles websocket connection for real-time log viewing
func Log(c *gin.Context) {
	// Decided before the upgrade: it reads the caller from the request.
	withholdSecrets := middleware.WithholdSecretFiles(c)

	var upGrader = websocket.Upgrader{
		CheckOrigin: middleware.CheckWebSocketOrigin,
	}
	// upgrade http to websocket
	ws, err := upGrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		logger.Error(err)
		return
	}

	var wg sync.WaitGroup
	defer wg.Wait()
	defer ws.Close()

	// Arm the keepalive before handleLogControl starts reading. A client that
	// vanished without a close frame then ends the session, and the tail it
	// drives, within the pong wait.
	keepalive := helper.StartWebSocketKeepalive(ws)
	defer keepalive.Stop()

	wsWriter := helper.NewSafeWebSocketWriter(ws)

	// Room for one report from each session goroutine, so neither blocks.
	errChan := make(chan error, 2)
	controlChan := make(chan controlStruct, 1)

	// Closing done stops the tail and control goroutines with the session.
	done := make(chan struct{})
	defer close(done)

	wg.Add(2)
	go func() {
		defer wg.Done()
		tailNginxLog(done, wsWriter, controlChan, errChan, withholdSecrets)
	}()
	go func() {
		defer wg.Done()
		handleLogControl(done, keepalive, controlChan, errChan)
	}()

	if err = <-errChan; err != nil {
		logger.Error(err)
		_ = wsWriter.WriteMessage(websocket.TextMessage, []byte(err.Error()))
	}
}
