package nginx_log

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/cache"
	"github.com/0xJacky/Nginx-UI/internal/config"
	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/internal/nodeauth"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"
	cosysettings "github.com/uozi-tech/cosy/settings"
)

const secretLogTestKey = "-----BEGIN PRIVATE KEY-----\nMC4CAQAwBQYDK2VwBCIEIA==\n-----END PRIVATE KEY-----\n"

// secretLogFiles are the files setupSecretLogDir creates in a directory that
// is both the nginx configuration directory and on the log allowlist, as it
// is when the nginx prefix is the configuration directory.
type secretLogFiles struct {
	root      string
	accessLog string
	// quotingLog is a log with an entry that quotes a key label.
	quotingLog string
	// extensionKey is secret by its extension, contentKey by its content and
	// referenced because a secret directive names it.
	extensionKey string
	contentKey   string
	referenced   string
	// linkedKey is a symlink with a log name that leads to extensionKey.
	linkedKey string
	missing   string
}

func setupSecretLogDir(t *testing.T) secretLogFiles {
	t.Helper()
	cache.InitInMemoryCache()
	previous := *settings.NginxSettings
	t.Cleanup(func() {
		cache.Shutdown()
		*settings.NginxSettings = previous
	})

	root := t.TempDir()
	files := secretLogFiles{
		root:         root,
		accessLog:    filepath.Join(root, "access.log"),
		quotingLog:   filepath.Join(root, "quoting.log"),
		extensionKey: filepath.Join(root, "ssl", "site.key"),
		contentKey:   filepath.Join(root, "ssl", "privkey.pem"),
		referenced:   filepath.Join(root, "users.db"),
		linkedKey:    filepath.Join(root, "linked.log"),
		missing:      filepath.Join(root, "ssl", "next.pem"),
	}
	mainConfig := "events {}\nhttp {\n    server {\n        listen 80;\n        auth_basic_user_file " +
		files.referenced + ";\n    }\n}\n"

	require.NoError(t, os.MkdirAll(filepath.Join(root, "ssl"), 0o700))
	for path, content := range map[string]string{
		filepath.Join(root, "nginx.conf"): mainConfig,
		files.accessLog:                   "203.0.113.7 - - \"GET / HTTP/1.1\" 200\n",
		files.quotingLog:                  "203.0.113.7 - - \"GET / HTTP/1.1\" 200 \"-----BEGIN PRIVATE KEY-----\"\n",
		files.extensionKey:                "opaque key material\n",
		files.contentKey:                  secretLogTestKey,
		files.referenced:                  "alice:$apr1$salt$hash\n",
	} {
		require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	}
	require.NoError(t, os.Symlink(files.extensionKey, files.linkedKey))

	settings.NginxSettings.ConfigDir = root
	settings.NginxSettings.ConfigPath = filepath.Join(root, "nginx.conf")
	settings.NginxSettings.HostMode = ""
	settings.NginxSettings.ContainerName = ""
	settings.NginxSettings.LogDirWhiteList = []string{root}
	return files
}

// The log allowlist can cover the configuration directory, so a caller that
// may not read secret files must not follow one as a log.
func TestCheckRemoteLogPathRefusesSecretFilesWhenWithheld(t *testing.T) {
	files := setupSecretLogDir(t)

	for name, path := range map[string]string{
		"key by extension":        files.extensionKey,
		"key by content":          files.contentKey,
		"file a directive names":  files.referenced,
		"symlink to a key":        files.linkedKey,
		"missing file":            files.missing,
		"access log":              files.accessLog,
		"log quoting a key label": files.quotingLog,
	} {
		t.Run(name, func(t *testing.T) {
			for _, withholdSecrets := range []bool{false, true} {
				got, info, err := checkRemoteLogPath(path, withholdSecrets, false)
				switch {
				case path == files.missing:
					require.ErrorIs(t, err, os.ErrNotExist)
				// Callers that may read secret files are not checked for them.
				case !withholdSecrets || path == files.accessLog || path == files.quotingLog:
					require.NoError(t, err)
					want, err := filepath.EvalSymlinks(path)
					require.NoError(t, err)
					require.Equal(t, want, got)
					require.True(t, info.Mode().IsRegular())
					continue
				default:
					require.ErrorIs(t, err, config.ErrSecretFileHiddenFromReadOnly)
				}
				require.Empty(t, got)
				require.Nil(t, info)
			}
		})
	}
}

// followedHead judges what a feed reads from the first part of a file, and
// the whole of that part again when the file no longer holds what was read
// right in front of the read position.
func TestFollowedHeadJudgesWhatIsRead(t *testing.T) {
	const logLine = "203.0.113.9 - - \"GET / HTTP/1.1\" 200\n"
	logLines := strings.Repeat(logLine, 256)
	appended := "203.0.113.9 - - \"GET /next HTTP/1.1\" 200\n"
	// lastLines is where the last lines of logLines start.
	lastLines := len(logLines) - 3*len(logLine)
	overwrite := func(content string, at int, with string) string {
		return content[:at] + with + content[min(len(content), at+len(with)):]
	}

	// bigLog reaches past the first part, and headLines is where a line
	// starts a little before the end of that part.
	bigLog := strings.Repeat(logLine, secretLogHeadBytes/len(logLine)+4)
	headLines := (secretLogHeadBytes/len(logLine) - 8) * len(logLine)

	for name, test := range map[string]struct {
		// log is what the feed read, from the first byte to its position, and
		// file what the file holds once it reads on.
		log, file string
		want      error
	}{
		"appended log line":         {logLines, logLines + appended, nil},
		"appended key":              {logLines, logLines + secretLogTestKey, nil}, // judged line by line
		"rewritten from the start":  {logLines, overwrite(logLines, 0, longSecretLogTestKey) + appended, nil},
		"key over the end":          {logLines, overwrite(logLines, lastLines, longSecretLogTestKey), config.ErrSecretFileHiddenFromReadOnly},
		"key over the whole":        {logLines, overwrite(logLines+logLines, 0, secretLogTestKey+strings.Repeat("A", len(logLines))), config.ErrSecretFileHiddenFromReadOnly},
		"log lines over the end":    {logLines, overwrite(logLines, lastLines, appended+appended+appended+appended), nil},
		"key written before, alone": {logLines, overwrite(logLines, 100, secretLogTestKey) + appended, nil},
		"key from the first part over the end of a longer log": {bigLog, overwrite(bigLog, headLines, longSecretLogTestKey), config.ErrSecretFileHiddenFromReadOnly},
		"log lines over the end of a longer log":               {bigLog, overwrite(bigLog, headLines, strings.Repeat(appended, 30)), nil},
	} {
		t.Run(name, func(t *testing.T) {
			var head followedHead
			// What was read up to the read position, while the file held it.
			require.NoError(t, head.checkRead(strings.NewReader(test.log), 0, []byte(test.log)))
			read := len(test.log)
			require.ErrorIs(t, head.checkRead(strings.NewReader(test.file), int64(read), []byte(test.file[read:])), test.want)
		})
	}

	// A key line in the first part of the file is refused, a label inside a
	// line or a key past that part is not.
	var head followedHead
	require.ErrorIs(t, head.checkLine(0, []byte("-----BEGIN PRIVATE KEY-----")), config.ErrSecretFileHiddenFromReadOnly)
	require.ErrorIs(t, head.checkLine(secretLogHeadBytes-1, []byte("  -----BEGIN EC PRIVATE KEY-----")), config.ErrSecretFileHiddenFromReadOnly)
	require.NoError(t, head.checkLine(0, []byte("GET / \"-----BEGIN PRIVATE KEY-----\"")))
	require.NoError(t, head.checkLine(secretLogHeadBytes, []byte("-----BEGIN PRIVATE KEY-----")))

	// Once what lies in front of the read position is past the first part,
	// nothing is read again.
	require.NoError(t, head.checkRead(failingReaderAt{}, secretLogHeadBytes+secretLogTailBytes, []byte("x")))
	require.Error(t, head.checkRead(failingReaderAt{}, secretLogHeadBytes+secretLogTailBytes-1, []byte("x")))
}

// Right past the first part the head is read once after a selection, and
// then only what lies in front of the read position.
func TestFollowedHeadReadsHeadOnceAfterSelection(t *testing.T) {
	const logLine = "203.0.113.9 - - \"GET / HTTP/1.1\" 200\n"
	selected := strings.Repeat(logLine, secretLogHeadBytes/len(logLine)+1)
	file := &countingReaderAt{Reader: strings.NewReader(selected + strings.Repeat(logLine, 40))}

	var head followedHead
	for from := len(selected); from < int(file.Size()); from += len(logLine) {
		file.reads = 0
		require.NoError(t, head.checkRead(file, int64(from), []byte(logLine)))
		if from > len(selected) {
			require.Equal(t, 1, file.reads, "reads at %d", from)
		} else {
			require.Greater(t, file.reads, 1, "the head was not read")
		}
	}
}

// countingReaderAt counts the reads of a file.
type countingReaderAt struct {
	*strings.Reader
	reads int
}

func (file *countingReaderAt) ReadAt(p []byte, off int64) (int, error) {
	file.reads++
	return file.Reader.ReadAt(p, off)
}

// failingReaderAt fails every read.
type failingReaderAt struct{}

func (failingReaderAt) ReadAt([]byte, int64) (int, error) { return 0, os.ErrClosed }

// startTokenLogServer serves Log to a caller holding a service token with the
// given scopes.
func startTokenLogServer(t *testing.T, scopes ...string) (string, http.Header) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/nginx_log", func(c *gin.Context) {
		c.Set(internalmcp.ServiceTokenPrincipalKey, &internalmcp.ServiceTokenPrincipal{Scopes: scopes})
		Log(c)
	})
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	return "ws" + strings.TrimPrefix(server.URL, "http") + "/nginx_log", http.Header{"Origin": {server.URL}}
}

// idleFeeds counts the feeds that have opened their log and wait for something
// to happen to it.
func idleFeeds() int {
	stacks := make([]byte, 1<<20)
	for {
		n := runtime.Stack(stacks, true)
		if n < len(stacks) {
			stacks = stacks[:n]
			break
		}
		stacks = make([]byte, 2*len(stacks))
	}
	count := 0
	for stack := range strings.SplitSeq(string(stacks), "\n\n") {
		header, frames, _ := strings.Cut(stack, "\n")
		innermost, _, _ := strings.Cut(frames, "\n")
		if strings.Contains(header, "[select") &&
			(strings.Contains(innermost, ".followLocalLog(") || strings.Contains(innermost, ".tailSFTPNginxLog(")) {
			count++
		}
	}
	return count
}

// requireIdleFeeds returns once want feeds wait for something to happen to
// their log. A feed sends nothing when it has opened a log, and only what is
// done to the log afterwards is sure to reach the client.
func requireIdleFeeds(t *testing.T, want int) {
	t.Helper()
	deadline := time.After(keepaliveTestTimeout)
	for idleFeeds() != want {
		select {
		case <-time.After(5 * time.Millisecond):
		case <-deadline:
			t.Fatalf("%d feeds wait for their log, want %d", idleFeeds(), want)
		}
	}
}

// followLog opens the feed, selects path and returns the text frames that
// arrive until the feed ends, enough of them arrived or the wait is over.
// change, when set, runs once the feed has opened the file.
func followLog(t *testing.T, url string, header http.Header, path string, enough int, change func()) []string {
	t.Helper()
	// The feed of an earlier call may still be ending.
	requireIdleFeeds(t, 0)
	ws, _, err := websocket.DefaultDialer.Dial(url, header)
	require.NoError(t, err)
	defer ws.Close()

	control, err := json.Marshal(controlStruct{Path: path})
	require.NoError(t, err)
	require.NoError(t, ws.WriteMessage(websocket.TextMessage, control))

	frames := make(chan string, 16)
	go func() {
		defer close(frames)
		for {
			_, payload, err := ws.ReadMessage()
			if err != nil {
				return
			}
			frames <- string(payload)
		}
	}()

	if change != nil {
		requireIdleFeeds(t, 1)
		change()
	}
	deadline := time.After(keepaliveTestTimeout)
	var got []string
	for len(got) < enough {
		select {
		case frame, open := <-frames:
			if !open {
				return got
			}
			got = append(got, frame)
		case <-deadline:
			return got
		}
	}
	return got
}

// appendLine returns a change that adds one line to the file at path.
func appendLine(t *testing.T, path, line string) func() {
	return func() {
		file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			t.Error(err)
			return
		}
		defer file.Close()
		if _, err = file.WriteString(line + "\n"); err != nil {
			t.Error(err)
		}
	}
}

// A feed can send a replaced file from its first byte, so a read-only service
// token that followed a private key could receive the renewed key.
func TestLogWebSocketRefusesKeyFileForReadOnlyToken(t *testing.T) {
	useShortKeepalive(t)
	files := setupSecretLogDir(t)

	// The feed is refused before it opens the file, so it ends by itself.
	url, header := startTokenLogServer(t, model.APITokenScopeRead)
	frames := followLog(t, url, header, files.contentKey, 2, nil)
	require.Equal(t, []string{config.ErrSecretFileHiddenFromReadOnly.Error()}, frames)

	// A token that may read secret files still follows the file.
	url, header = startTokenLogServer(t, model.APITokenScopeWrite)
	frames = followLog(t, url, header, files.contentKey, 1, appendLine(t, files.contentKey, "appended"))
	require.Equal(t, []string{"appended"}, frames)
}

// The read-only token still follows an ordinary log.
func TestLogWebSocketKeepsLogsForReadOnlyToken(t *testing.T) {
	useShortKeepalive(t)
	files := setupSecretLogDir(t)

	const entry = "203.0.113.8 - - \"GET /next HTTP/1.1\" 200"
	url, header := startTokenLogServer(t, model.APITokenScopeRead)
	frames := followLog(t, url, header, files.accessLog, 1, appendLine(t, files.accessLog, entry))
	require.Equal(t, []string{entry}, frames)
}

// The log of Nginx UI itself repeats what plugins write to theirs.
func TestLogWebSocketRefusesOwnLogForReadOnlyToken(t *testing.T) {
	useShortKeepalive(t)
	files := setupSecretLogDir(t)
	previous := *cosysettings.LogSettings
	t.Cleanup(func() { *cosysettings.LogSettings = previous })
	cosysettings.LogSettings.EnableFileLog = true
	cosysettings.LogSettings.Dir = filepath.Join(files.root, "nginx-ui")
	require.NoError(t, os.Mkdir(cosysettings.LogSettings.Dir, 0o700))
	infoLog := filepath.Join(cosysettings.LogSettings.Dir, "info.log")
	errorLog := filepath.Join(cosysettings.LogSettings.Dir, "error.log")
	backup := filepath.Join(cosysettings.LogSettings.Dir, "info-2026-01-02T03-04-05.000.log")
	otherLog := filepath.Join(cosysettings.LogSettings.Dir, "info-site.log")
	linked := filepath.Join(files.root, "ui.log")
	nginxErrorLog := filepath.Join(files.root, "error.log")
	for _, path := range []string{infoLog, errorLog, backup, otherLog, nginxErrorLog} {
		require.NoError(t, os.WriteFile(path, []byte("started\n"), 0o600))
	}
	require.NoError(t, os.Symlink(infoLog, linked))

	const line = "[plugin:com.example.demo] written by the plugin"
	readURL, readHeader := startTokenLogServer(t, model.APITokenScopeRead)
	writeURL, writeHeader := startTokenLogServer(t, model.APITokenScopeWrite)
	for _, path := range []string{infoLog, errorLog, backup, linked} {
		require.Equal(t, []string{config.ErrSecretFileHiddenFromReadOnly.Error()},
			followLog(t, readURL, readHeader, path, 2, nil), path)
		require.Equal(t, []string{line},
			followLog(t, writeURL, writeHeader, path, 1, appendLine(t, path, line)), path)
	}
	// The output of Nginx UI holds the same lines, also without log files.
	cosysettings.LogSettings.EnableFileLog = false
	stdout, stderr := os.Stdout, os.Stderr
	t.Cleanup(func() { os.Stdout, os.Stderr = stdout, stderr })
	for name, output := range map[string]**os.File{"stdout.log": &os.Stdout, "stderr.log": &os.Stderr} {
		path := filepath.Join(files.root, name)
		file, err := os.Create(path)
		require.NoError(t, err)
		original := *output
		*output = file
		frames := followLog(t, readURL, readHeader, path, 2, nil)
		*output = original
		require.NoError(t, file.Close())
		require.Equal(t, []string{config.ErrSecretFileHiddenFromReadOnly.Error()}, frames, name)
	}
	cosysettings.LogSettings.EnableFileLog = true

	// A log of nginx with the same name or in the same directory is not affected.
	for _, path := range []string{nginxErrorLog, otherLog} {
		require.Equal(t, []string{"nginx error"},
			followLog(t, readURL, readHeader, path, 1, appendLine(t, path, "nginx error")), path)
	}
}

// credentialEntry is the entry of a WebSocket handshake, as the combined format
// writes it, and redactedEntry what a caller other than an administrator sees.
const (
	credentialEntry = `203.0.113.8 - - "GET /api/pty?X-Secure-Session-ID=s3ss10n&token=sh0rt HTTP/1.1" 101 0 "https://ui/?token=r3f" "agent"`
	redactedEntry   = `203.0.113.8 - - "GET /api/pty?X-Secure-Session-ID=[REDACTED]&token=[REDACTED] HTTP/1.1" 101 0 "https://ui/?token=[REDACTED]" "agent"`
)

func TestLogWebSocketRedactsCredentials(t *testing.T) {
	useShortKeepalive(t)
	for name, tt := range map[string]struct {
		set  func(c *gin.Context)
		want string
	}{
		"read token": {func(c *gin.Context) {
			c.Set(internalmcp.ServiceTokenPrincipalKey, &internalmcp.ServiceTokenPrincipal{Scopes: []string{model.APITokenScopeRead}})
		}, redactedEntry},
		"write token": {func(c *gin.Context) {
			c.Set(internalmcp.ServiceTokenPrincipalKey, &internalmcp.ServiceTokenPrincipal{Scopes: []string{model.APITokenScopeWrite}})
		}, redactedEntry},
		"read-only user": {func(c *gin.Context) {
			c.Set(internalmcp.ServiceTokenPrincipalKey, internalmcp.ReadOnlyUserPrincipal(&model.User{Role: model.UserRoleReadOnly}))
		}, redactedEntry},
		"another node":  {func(c *gin.Context) { c.Set(nodeauth.GinPrincipalKey, &nodeauth.Principal{}) }, redactedEntry},
		"administrator": {func(*gin.Context) {}, credentialEntry},
	} {
		t.Run(name, func(t *testing.T) {
			files := setupSecretLogDir(t)
			gin.SetMode(gin.TestMode)
			router := gin.New()
			router.GET("/nginx_log", func(c *gin.Context) {
				tt.set(c)
				Log(c)
			})
			server := httptest.NewServer(router)
			t.Cleanup(server.Close)
			frames := followLog(t, "ws"+strings.TrimPrefix(server.URL, "http")+"/nginx_log",
				http.Header{"Origin": {server.URL}}, files.accessLog, 1, appendLine(t, files.accessLog, credentialEntry))
			require.Equal(t, []string{tt.want}, frames)
		})
	}
}

// The rest of a line whose beginning the feed did not read, or sent as a piece,
// may start inside a value, so it is left out.
func TestLogWebSocketLeavesOutPartialLines(t *testing.T) {
	useShortKeepalive(t)

	t.Run("selected inside a line", func(t *testing.T) {
		files := setupSecretLogDir(t)
		appendToLog(t, files.accessLog, `"GET /api/pty?token=sh0`)
		url, header := startTokenLogServer(t, model.APITokenScopeRead)
		frames := followLog(t, url, header, files.accessLog, 1,
			appendLine(t, files.accessLog, "rt HTTP/1.1\" 101\nnext"))
		require.Equal(t, []string{"next"}, frames)
	})

	t.Run("longer than a piece", func(t *testing.T) {
		useMaxLogLineBytes(t, 32)
		files := setupSecretLogDir(t)
		url, header := startTokenLogServer(t, model.APITokenScopeRead)
		frames := followLog(t, url, header, files.accessLog, 2,
			appendLine(t, files.accessLog, `"GET /api/some/long/path/x?token=sh0rt&token=sh0rt HTTP/1.1" 101`+"\nnext"))
		require.Equal(t, []string{`"GET /api/some/long/path/x?token`, "next"}, frames)
	})

	t.Run("written in several parts", func(t *testing.T) {
		files := setupSecretLogDir(t)
		url, header := startTokenLogServer(t, model.APITokenScopeRead)
		frames := followLog(t, url, header, files.accessLog, 1, func() {
			for _, part := range []string{`"GET /x?tok`, `en=sh`, `0rt&a=1 HTTP/1.1" 200`, "\n"} {
				appendToLog(t, files.accessLog, part)
				time.Sleep(2 * unwatchedLogPollInterval)
			}
		})
		require.Equal(t, []string{`"GET /x?token=[REDACTED]&a=1 HTTP/1.1" 200`}, frames)
	})
}

// A log that is truncated and has grown past its old size before the feed
// looks again is read on inside another line.
func TestLogLinesNoticeReplacedLog(t *testing.T) {
	const old = "first line\nsecond line\n"
	var sent []string
	lines := newLogLines(strings.NewReader(""), 0)
	send := func(line []byte, _ int) bool {
		if redacted, visible := lines.redact(line); visible {
			sent = append(sent, string(redacted))
		}
		return true
	}
	read := func(content string, offset int) {
		data := []byte(content[offset:])
		lines.follows(strings.NewReader(content), int64(offset), data)
		require.True(t, lines.add(data, send))
	}
	read(old, 0)
	read(old+"third?tok", len(old))
	read(old+"third?token=sh0rt\n", len(old)+len("third?tok"))
	require.Equal(t, []string{"first line", "second line", "third?token=[REDACTED]"}, sent)

	sent = nil
	offset := len(old) + len("third?token=sh0rt\n")
	inValue := strings.Repeat("x", offset-len("?token=sh")) + "?token=sh0rt 200\nnext\n"
	read(inValue, offset)
	require.Equal(t, []string{"next"}, sent)

	// The new content may start a line at the offset as well.
	sent = nil
	offset = len(inValue)
	read(strings.Repeat("y", offset-1)+"\nwhole\n", offset)
	require.Equal(t, []string{"whole"}, sent)

	// The same before the feed has read anything.
	sent = nil
	lines = newLogLines(strings.NewReader(old), int64(len(old)))
	read(strings.Repeat("x", len(old)-len("?token=sh"))+"?token=sh0rt 200\nnext\n", len(old))
	require.Equal(t, []string{"next"}, sent)
}
