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

	"github.com/0xJacky/Nginx-UI/api/audit"
	"github.com/0xJacky/Nginx-UI/internal/helper"
	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/internal/middleware"
	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/internal/nginx_log"
	"github.com/0xJacky/Nginx-UI/internal/nginx_log/utils"
	"github.com/0xJacky/Nginx-UI/internal/nodeauth"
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

// feedPolicy is what a feed keeps from its caller.
type feedPolicy struct {
	// withholdSecrets refuses the files a caller that may not read secrets
	// must not follow, see openLocalLog, checkRemoteLogPath and followedHead.
	withholdSecrets bool
	// withholdDataFiles refuses Nginx UI's own data files for every service
	// token, by path and by content.
	withholdDataFiles bool
	// redactCredentials hides the values of credential parameters, such as
	// the token of a WebSocket handshake, see audit.RedactLogLine.
	redactCredentials bool
}

func (policy feedPolicy) checksHead() bool {
	return policy.withholdSecrets || policy.withholdDataFiles
}

func (policy feedPolicy) newFollowedHead() followedHead {
	return followedHead{
		dataFilesOnly: !policy.withholdSecrets && policy.withholdDataFiles,
	}
}

// tailNginxLog tails the specified log file and sends each line to the websocket
// until done is closed, under the policy of the caller.
func tailNginxLog(done <-chan struct{}, writer *helper.SafeWebSocketWriter, controlChan <-chan controlStruct, errChan chan<- error, policy feedPolicy) {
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
		tailSFTPNginxLog(done, writer, controlChan, errChan, policy)
		return
	}
	tailLocalNginxLog(done, writer, controlChan, errChan, policy)
}

const (
	localLogPollInterval = 250 * time.Millisecond
	// unwatchedLogPollInterval applies without a watch, see watchLog.
	unwatchedLogPollInterval = 50 * time.Millisecond
	defaultMaxLogLineBytes   = 1 << 20 // 1 MiB
)

// maxLogLineBytes is the longest line a feed sends in one piece, see logLines.
var maxLogLineBytes = defaultMaxLogLineBytes

func tailLocalNginxLog(done <-chan struct{}, writer *helper.SafeWebSocketWriter, controlChan <-chan controlStruct, errChan chan<- error, policy feedPolicy) {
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

		file, openStat, err := openLocalLog(logPath, policy.withholdSecrets, policy.withholdDataFiles)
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

		control, ok = followLocalLog(done, logPath, policy, file, openStat, offset, writer, controlChan, errChan)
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

// logLineAnchorBytes is how much of what it read last a redacting feed compares.
const logLineAnchorBytes = 256

// logLines cuts what a feed reads from a log into the lines it sends. A line
// ends at a '\n' and is sent without it and without a '\r' in front of it. A
// line longer than limit is sent in pieces of at most limit bytes, cut between
// characters, so at most limit bytes of a line without its end wait in memory,
// one more for a '\r'.
type logLines struct {
	limit int
	// pending is what was read past the last line sent.
	pending []byte
	// partial is set while pending continues a line whose beginning is not in it,
	// because it was sent as a piece or stands in front of where the feed
	// began to read. See redact.
	partial bool
	// last is what stands in front of the next read, see follows.
	last []byte
}

// newLogLines returns the lines of a feed that begins to read file at offset.
func newLogLines(file io.ReaderAt, offset int64) logLines {
	limit := maxLogLineBytes
	if limit <= 0 {
		limit = defaultMaxLogLineBytes
	}
	lines := logLines{limit: limit}
	lines.seek(file, offset)
	return lines
}

// seek prepares for data that is read at offset and does not continue what was
// read before. It lies inside a line unless a '\n' stands in front of it.
func (lines *logLines) seek(file io.ReaderAt, offset int64) {
	lines.reset()
	if offset <= 0 {
		return
	}
	last := make([]byte, min(offset, logLineAnchorBytes))
	if n, _ := file.ReadAt(last, offset-int64(len(last))); n != len(last) {
		lines.partial = true
		return
	}
	lines.last = last
	lines.partial = last[len(last)-1] != '\n'
}

// follows is called for a feed that redacts with data that was read at offset,
// before add. When the log was replaced in place and has grown past offset
// again, its size does not show that, and data does not continue what was read.
// What waits is dropped then, and data may start inside a line.
func (lines *logLines) follows(file io.ReaderAt, offset int64, data []byte) {
	if len(lines.last) > 0 {
		current := make([]byte, len(lines.last))
		n, _ := file.ReadAt(current, offset-int64(len(current)))
		if n != len(current) || !bytes.Equal(current, lines.last) {
			lines.seek(file, offset)
		}
	}
	lines.last = append(lines.last, data[max(0, len(data)-logLineAnchorBytes):]...)
	lines.last = bytes.Clone(lines.last[max(0, len(lines.last)-logLineAnchorBytes):])
}

// redact returns a line that is about to be sent without the credentials in
// it. It reports false for the rest of a line whose beginning is missing, which
// is left out: it may start inside a value, with the name out of sight.
func (lines *logLines) redact(line []byte) ([]byte, bool) {
	if lines.partial {
		return nil, false
	}
	return []byte(audit.RedactLogLine(string(line))), true
}

// add takes in data, read right after what was read before, and passes each
// line it completes, and each piece of a line longer than the limit, to send,
// with how many bytes of what was read are not sent yet from the first byte of
// the line or piece on. It reports false as soon as send does.
func (lines *logLines) add(data []byte, send func(line []byte, unsent int) bool) bool {
	lines.pending = append(lines.pending, data...)
	read := len(lines.pending)
	for {
		pending := lines.pending
		// A '\n' further on makes no difference, and a single SFTP poll can
		// read far more than one line.
		idx := bytes.IndexByte(pending[:min(len(pending), lines.limit+2)], '\n')
		if idx >= 0 && (idx <= lines.limit || (idx == lines.limit+1 && pending[lines.limit] == '\r')) {
			if !send(bytes.TrimSuffix(pending[:idx], []byte{'\r'}), len(pending)) {
				return false
			}
			lines.pending = pending[idx+1:]
			lines.partial = false
			continue
		}
		if len(pending) <= lines.limit {
			break
		}
		// If the buffer ends with '\r' right at limit+1, wait for one more byte
		// so a CRLF line of length limit is not split into a trailing empty
		// frame.
		if idx < 0 && len(pending) == lines.limit+1 && pending[lines.limit] == '\r' {
			break
		}
		splitLen := splitLogLine(pending, lines.limit)
		if !send(pending[:splitLen], len(pending)) {
			return false
		}
		lines.pending = pending[splitLen:]
		lines.partial = true
	}
	switch {
	case len(lines.pending) == 0:
		lines.pending = nil
	case len(lines.pending) < read:
		// A copy, so that the memory of what was sent, which is a whole poll
		// on the SFTP feed, is not kept for the rest.
		lines.pending = bytes.Clone(lines.pending)
	}
	return true
}

// flush sends what was read of a line that has no end yet, as no more of it
// will be read, see add.
func (lines *logLines) flush(send func(line []byte, unsent int) bool) bool {
	if len(lines.pending) == 0 {
		return true
	}
	if !send(bytes.TrimSuffix(lines.pending, []byte{'\r'}), len(lines.pending)) {
		return false
	}
	lines.pending = nil
	return true
}

// reset forgets what was read, as the log is read from its first byte again.
func (lines *logLines) reset() {
	lines.pending = nil
	lines.partial = false
	lines.last = nil
}

// followLocalLog streams lines appended to logPath until the client selects
// another log, which it returns with true. It returns false once the session
// ends or an unrecoverable error occurs. Both the open file handle and the
// filesystem watcher are closed on every return.
func followLocalLog(
	done <-chan struct{},
	logPath string,
	policy feedPolicy,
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
	lines := newLogLines(file, offset)
	head := policy.newFollowedHead()

	// send writes one line. It reports false when the session is over, or when
	// the client selected another log, which is then kept in next. Looking for
	// that before every line matters while the log grows faster than the
	// client reads it, because the end of the file is never reached then.
	send := func(line []byte, unsent int) bool {
		select {
		case <-done:
			return false
		case next = <-controlChan:
			switched = true
			return false
		default:
		}
		// A piece of a line longer than the cap is judged as a line; with the
		// default cap, the size of the head, a piece starts at most a few bytes
		// before the end of the head, inside a line.
		if policy.checksHead() {
			if err := head.checkLine(offset-int64(unsent), line); err != nil {
				reportLogError(errChan, err)
				return false
			}
		}
		if policy.redactCredentials {
			redacted, visible := lines.redact(line)
			if !visible {
				return true
			}
			line = redacted
		}
		if err := writer.WriteMessage(websocket.TextMessage, line); err != nil {
			reportLogWriteError(errChan, err, "error tailNginxLog write message")
			return false
		}
		return true
	}

	drainFile := func() bool {
		if file == nil {
			return true
		}
		for {
			n, readErr := file.Read(buf)
			if n > 0 {
				if policy.checksHead() {
					if err := head.checkRead(file, offset, buf[:n]); err != nil {
						reportLogError(errChan, err)
						return false
					}
				}
				if policy.redactCredentials {
					lines.follows(file, offset, buf[:n])
				}
				offset += int64(n)
				if !lines.add(buf[:n], send) {
					return false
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
		newFile, newStat, err := openLocalLog(logPath, policy.withholdSecrets, policy.withholdDataFiles)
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
		lines.reset()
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
			if !lines.flush(send) {
				return false
			}
			if _, seekErr := file.Seek(0, io.SeekStart); seekErr != nil {
				reportLogError(errChan, fmt.Errorf("error tailing log: %w", seekErr))
				return false
			}
			offset = 0
			lines.reset()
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
			if !lines.flush(send) {
				return false
			}
			_ = file.Close()
			file = nil
			openStat = nil
			offset = 0
			lines.reset()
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

func tailSFTPNginxLog(done <-chan struct{}, writer *helper.SafeWebSocketWriter, controlChan <-chan controlStruct, errChan chan<- error, policy feedPolicy) {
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
		resolved, stat, err := checkRemoteLogPath(logPath, policy.withholdSecrets, policy.withholdDataFiles)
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
		lines := newLogLines(file, offset)
		head := policy.newFollowedHead()
		// send writes one line, which may be a piece of a long one, see the
		// send of followLocalLog.
		send := func(line []byte, unsent int) bool {
			if policy.checksHead() {
				if err := head.checkLine(offset-int64(unsent), line); err != nil {
					reportLogError(errChan, err)
					return false
				}
			}
			if policy.redactCredentials {
				redacted, visible := lines.redact(line)
				if !visible {
					return true
				}
				line = redacted
			}
			if err := writer.WriteMessage(websocket.TextMessage, line); err != nil {
				reportLogWriteError(errChan, err, "error tailSFTPNginxLog write message")
				return false
			}
			return true
		}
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
					// The end of the line read last is not coming any more.
					if !lines.flush(send) {
						ticker.Stop()
						_ = file.Close()
						return
					}
					_ = file.Close()
					resolved, _, checkErr := checkRemoteLogPath(logPath, policy.withholdSecrets, policy.withholdDataFiles)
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
					lines.reset()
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
				if readErr == nil && policy.checksHead() {
					readErr = head.checkRead(file, offset, chunk)
				}
				if readErr != nil {
					ticker.Stop()
					_ = file.Close()
					reportLogError(errChan, readErr)
					return
				}
				if policy.redactCredentials {
					lines.follows(file, offset, chunk)
				}
				offset += int64(len(chunk))
				if !lines.add(chunk, send) {
					ticker.Stop()
					_ = file.Close()
					return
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
	//
	// Only an administrator signed in to this node sees credentials in the
	// lines. A request another node relays may come from a read-only caller
	// there: a controller that predates the refusal in the node proxy does not
	// tell.
	_, isNode := c.Get(nodeauth.GinPrincipalKey)
	policy := feedPolicy{
		withholdSecrets:   middleware.WithholdSecretFiles(c),
		withholdDataFiles: middleware.WithholdDataFiles(c),
		redactCredentials: isNode || internalmcp.IsServiceTokenRequest(c),
	}

	var upGrader = websocket.Upgrader{
		CheckOrigin: middleware.CheckWebSocketOrigin,
	}
	// upgrade http to websocket
	ws, err := upGrader.Upgrade(c.Writer, c.Request, middleware.DataFilesWithheldResponseHeader(c))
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
		tailNginxLog(done, wsWriter, controlChan, errChan, policy)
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
