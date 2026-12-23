package nginx_log

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/0xJacky/Nginx-UI/internal/cache"
	"github.com/0xJacky/Nginx-UI/internal/config"
	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/internal/nginx_log"
	"github.com/0xJacky/Nginx-UI/internal/nginx_log/utils"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"
)

// followMarkers tells the marker lines of one requireFollowing call from those
// of another, which may have written to a log the client followed before.
var followMarkers atomic.Int64

// requireFollowing returns once the feed follows the log that write appends
// to and the client has read every line written so far.
func requireFollowing(t *testing.T, frames <-chan string, write func(line string)) {
	t.Helper()
	marker := followMarkers.Add(1)
	probe, synced := fmt.Sprintf("probe %d", marker), fmt.Sprintf("synced %d", marker)
	deadline := time.After(keepaliveTestTimeout)
	for following := false; !following; {
		write(probe)
		select {
		case frame, ok := <-frames:
			require.True(t, ok, "websocket closed before the log was followed")
			following = frame == probe
		case <-time.After(50 * time.Millisecond):
		case <-deadline:
			t.Fatal("the feed never followed the log")
		}
	}
	write(synced)
	for waitForFrame(t, frames) != synced {
	}
}

func followTestLog(t *testing.T, ws *websocket.Conn, frames <-chan string, path string) {
	t.Helper()
	selectLogFile(t, ws, path)
	requireFollowing(t, frames, func(line string) { appendToLog(t, path, line+"\n") })
}

func requireHandlerExit(t *testing.T, exited <-chan struct{}) {
	t.Helper()
	select {
	case <-exited:
	case <-time.After(keepaliveTestTimeout):
		t.Fatal("log handler did not exit")
	}
}

// startScopedLogServer is startLogServer for a service token with scope.
func startScopedLogServer(t *testing.T, scope string) (string, http.Header, <-chan struct{}) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	exited := make(chan struct{})
	router := gin.New()
	router.GET("/nginx_log", func(c *gin.Context) {
		defer close(exited)
		c.Set(internalmcp.ServiceTokenPrincipalKey, &internalmcp.ServiceTokenPrincipal{Scopes: []string{scope}})
		Log(c)
	})
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	return "ws" + strings.TrimPrefix(server.URL, "http") + "/nginx_log", http.Header{"Origin": {server.URL}}, exited
}

// requireFeedEndsWith reads the rest of the feed, which must be want alone.
func requireFeedEndsWith(t *testing.T, frames <-chan string, want string) {
	t.Helper()
	var got []string
	deadline := time.After(keepaliveTestTimeout)
	for {
		select {
		case frame, ok := <-frames:
			if !ok {
				require.Equal(t, []string{want}, got)
				return
			}
			got = append(got, frame)
		case <-deadline:
			t.Fatalf("the feed did not end, it sent %q", got)
		}
	}
}

// replaceWithLink puts a symlink to target in the place of path at once.
func replaceWithLink(t *testing.T, target, path string) {
	t.Helper()
	link := path + ".next"
	require.NoError(t, os.Symlink(target, link))
	require.NoError(t, os.Rename(link, path))
}

// The client must not have to read everything a log has to offer before it can
// turn to another one: a log that grows faster than that never ends.
func TestLocalLogSwitchesWhileLogIsAheadOfClient(t *testing.T) {
	files := setupSecretLogDir(t)
	secondLog := filepath.Join(files.root, "second.log")
	require.NoError(t, os.WriteFile(secondLog, nil, 0o600))

	url, header, exited := startLogServer(t)
	ws, frames := dialLogSession(t, url, header)
	followTestLog(t, ws, frames, files.accessLog)

	const backlog = 64 << 10
	line := "old " + strings.Repeat("x", 1019)
	appendToLog(t, files.accessLog, strings.Repeat(line+"\n", backlog))
	require.Equal(t, line, waitForFrame(t, frames))
	selectLogFile(t, ws, secondLog)

	// The lines already on their way still arrive, the rest must not.
	oldLines := 1
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	deadline := time.After(6 * keepaliveTestTimeout)
	for switched := false; !switched; {
		select {
		case frame, ok := <-frames:
			require.True(t, ok, "websocket closed before the switch")
			if switched = frame == "new"; !switched {
				oldLines++
			}
		case <-ticker.C:
			appendToLog(t, secondLog, "new\n")
		case <-deadline:
			t.Fatal("the switch was not honoured")
		}
	}
	require.Less(t, oldLines, backlog/2, "the switch waited for the end of the first log")

	_ = ws.Close()
	requireHandlerExit(t, exited)
}

func TestLocalLogEndsWithClientWhileLogIsAhead(t *testing.T) {
	files := setupSecretLogDir(t)
	url, header, exited := startLogServer(t)
	ws, frames := dialLogSession(t, url, header)
	followTestLog(t, ws, frames, files.accessLog)

	appendToLog(t, files.accessLog, strings.Repeat(strings.Repeat("x", 1023)+"\n", 32<<10))
	waitForFrame(t, frames)
	_ = ws.Close()
	requireHandlerExit(t, exited)
}

// Every line arrives once and in order when the log is rotated while the
// client is still reading the old file.
func TestLocalLogKeepsLinesAcrossRotationWhileLogIsAhead(t *testing.T) {
	files := setupSecretLogDir(t)
	url, header, exited := startLogServer(t)
	ws, frames := dialLogSession(t, url, header)
	followTestLog(t, ws, frames, files.accessLog)

	const perFile = 5000
	batch := func(name string) (content string) {
		var b strings.Builder
		for i := range perFile {
			fmt.Fprintf(&b, "%s %d %s\n", name, i, strings.Repeat("x", 200))
		}
		return b.String()
	}
	appendToLog(t, files.accessLog, batch("old"))
	require.NoError(t, os.Rename(files.accessLog, files.accessLog+".1"))
	require.NoError(t, os.WriteFile(files.accessLog, []byte(batch("new")), 0o600))

	for _, name := range []string{"old", "new"} {
		for i := range perFile {
			require.Truef(t, strings.HasPrefix(waitForFrame(t, frames), fmt.Sprintf("%s %d ", name, i)),
				"line %d of the %s file is missing", i, name)
		}
	}

	_ = ws.Close()
	requireHandlerExit(t, exited)
}

// A log truncated while the client is still reading it is read on from its
// start.
func TestLocalLogFollowsCopyTruncateWhileLogIsAhead(t *testing.T) {
	files := setupSecretLogDir(t)
	url, header, exited := startLogServer(t)
	ws, frames := dialLogSession(t, url, header)
	followTestLog(t, ws, frames, files.accessLog)

	appendToLog(t, files.accessLog, strings.Repeat(strings.Repeat("x", 1023)+"\n", 16<<10))
	waitForFrame(t, frames)
	require.NoError(t, os.Truncate(files.accessLog, 0))
	appendToLog(t, files.accessLog, "after truncate\n")
	for waitForFrame(t, frames) != "after truncate" {
	}

	_ = ws.Close()
	requireHandlerExit(t, exited)
}

// A quiet log does not end the feed of a client that is still there.
func TestLocalLogKeepsIdleFeed(t *testing.T) {
	files := setupSecretLogDir(t)
	url, header, exited := startLogServer(t)
	ws, frames := dialLogSession(t, url, header)
	followTestLog(t, ws, frames, files.accessLog)

	select {
	case frame, ok := <-frames:
		t.Fatalf("an idle log sent %q, feed open: %v", frame, ok)
	case <-time.After(5 * localLogPollInterval):
	}
	appendToLog(t, files.accessLog, "after a while\n")
	require.Equal(t, "after a while", waitForFrame(t, frames))

	_ = ws.Close()
	requireHandlerExit(t, exited)
}

// A short log that is truncated has grown past its old size before the ticker
// looks at it again. It is read from its start all the same.
func TestLocalLogNoticesTruncationOfShortLog(t *testing.T) {
	files := setupSecretLogDir(t)
	url, header, exited := startLogServer(t)
	ws, frames := dialLogSession(t, url, header)
	followTestLog(t, ws, frames, files.accessLog)
	requireTruncationsNoticed(t, frames, files.accessLog)

	_ = ws.Close()
	requireHandlerExit(t, exited)
}

func requireTruncationsNoticed(t *testing.T, frames <-chan string, path string) {
	t.Helper()
	for i := range 4 {
		info, err := os.Stat(path)
		require.NoError(t, err)
		require.NoError(t, os.Truncate(path, 0))
		time.Sleep(localLogPollInterval / 2)
		line := fmt.Sprintf("%d %s", i, strings.Repeat("x", int(info.Size())))
		appendToLog(t, path, line+"\n")
		require.Equal(t, line, waitForFrame(t, frames))
	}
}

// A log that cannot be watched is polled more often instead.
func TestWatchLogFallsBackWhenLogCannotBeWatched(t *testing.T) {
	changed, stop := watchLog(filepath.Join(t.TempDir(), "missing.log"))
	stop()
	require.Nil(t, changed)
}

// fsnotify watches the cleaned path, and ".." behind a directory link makes
// that a name with no file. Truncations of the log are noticed all the same.
func TestLocalLogNoticesTruncationThroughParentOfDirectoryLink(t *testing.T) {
	files := setupSecretLogDir(t)
	require.NoError(t, os.MkdirAll(filepath.Join(files.root, "data", "site"), 0o700))
	require.NoError(t, os.Symlink(filepath.Join(files.root, "data", "site"), filepath.Join(files.root, "site")))
	target := filepath.Join(files.root, "data", "short.log")
	require.NoError(t, os.WriteFile(target, nil, 0o600))

	url, header, exited := startLogServer(t)
	ws, frames := dialLogSession(t, url, header)
	selectLogFile(t, ws, files.root+"/site/../short.log")
	requireFollowing(t, frames, func(line string) { appendToLog(t, target, line+"\n") })
	requireTruncationsNoticed(t, frames, target)

	_ = ws.Close()
	requireHandlerExit(t, exited)
}

// Nothing is created in place of the renamed log at first. nginx keeps writing
// to the old file until then, and the new one is read from its start.
func TestLocalLogFollowsLateRecreation(t *testing.T) {
	files := setupSecretLogDir(t)
	url, header, exited := startLogServer(t)
	ws, frames := dialLogSession(t, url, header)
	followTestLog(t, ws, frames, files.accessLog)

	rotated := files.accessLog + ".1"
	require.NoError(t, os.Rename(files.accessLog, rotated))
	appendToLog(t, rotated, "late line\n")
	require.Equal(t, "late line", waitForFrame(t, frames))

	require.NoError(t, os.WriteFile(files.accessLog, []byte("first line\n"), 0o600))
	require.Equal(t, "first line", waitForFrame(t, frames))
	appendToLog(t, files.accessLog, "second line\n")
	require.Equal(t, "second line", waitForFrame(t, frames))

	_ = ws.Close()
	requireHandlerExit(t, exited)
}

// A log that is a link to a dated file keeps being followed when the link
// moves on, also while the next file is not there yet.
func TestLocalLogFollowsLinkInsideAllowedDirectory(t *testing.T) {
	files := setupSecretLogDir(t)
	current := filepath.Join(files.root, "current.log")
	require.NoError(t, os.Symlink(files.accessLog, current))

	url, header, exited := startLogServer(t)
	ws, frames := dialLogSession(t, url, header)
	followTestLog(t, ws, frames, current)

	require.NoError(t, os.Mkdir(filepath.Join(files.root, "dated"), 0o700))
	next := filepath.Join(files.root, "dated", "next.log")
	replaceWithLink(t, next, current)
	// Others may ask about the link while it leads nowhere, and get a refusal
	// that is remembered. The write makes nginx-ui forget older verdicts.
	require.NoError(t, nginx.WriteFile(filepath.Join(files.root, "unrelated.conf"), nil, 0o600))
	require.False(t, utils.IsValidLogPath(current))
	appendToLog(t, files.accessLog, "last line of the old file\n")
	require.Equal(t, "last line of the old file", waitForFrame(t, frames))
	require.NoError(t, os.WriteFile(next, []byte("first line of the next file\n"), 0o600))
	require.Equal(t, "first line of the next file", waitForFrame(t, frames))

	_ = ws.Close()
	requireHandlerExit(t, exited)
}

// A followed path is held to the allowed directories whenever it is opened,
// not only when the client selects it.
func TestLocalLogChecksPathOnReopen(t *testing.T) {
	const outsideLine = "outside"
	for name, change := range map[string]func(t *testing.T, outsideDir, logPath, target string){
		"link moved": func(t *testing.T, outsideDir, logPath, _ string) {
			replaceWithLink(t, filepath.Join(outsideDir, "app.log"), logPath)
		},
		"link moved and old target written": func(t *testing.T, outsideDir, logPath, target string) {
			replaceWithLink(t, filepath.Join(outsideDir, "app.log"), logPath)
			appendToLog(t, target, "\n")
		},
		"file replaced by link": func(t *testing.T, outsideDir, logPath, _ string) {
			require.NoError(t, os.Remove(logPath))
			require.NoError(t, os.Symlink(filepath.Join(outsideDir, "app.log"), logPath))
		},
		"directory replaced by link": func(t *testing.T, outsideDir, logPath, _ string) {
			dir := filepath.Dir(logPath)
			require.NoError(t, os.Rename(dir, dir+".old"))
			require.NoError(t, os.Symlink(outsideDir, dir))
		},
	} {
		t.Run(name, func(t *testing.T) {
			files := setupSecretLogDir(t)
			outsideDir := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(outsideDir, "app.log"), []byte(outsideLine+"\n"), 0o600))

			dir := filepath.Join(files.root, "site")
			require.NoError(t, os.Mkdir(dir, 0o700))
			logPath, target := filepath.Join(dir, "app.log"), filepath.Join(dir, "target.log")
			require.NoError(t, os.WriteFile(target, nil, 0o600))
			if strings.HasPrefix(name, "link moved") {
				require.NoError(t, os.Symlink(target, logPath))
			} else {
				require.NoError(t, os.WriteFile(logPath, nil, 0o600))
			}

			url, header, exited := startLogServer(t)
			ws, frames := dialLogSession(t, url, header)
			followTestLog(t, ws, frames, logPath)
			change(t, outsideDir, logPath, target)

			want := nginx_log.ErrLogPathIsNotUnderTheLogDirWhiteList.Error()
			frame := waitForFrame(t, frames)
			if strings.HasSuffix(name, "old target written") && frame == "" {
				frame = waitForFrame(t, frames)
			}
			require.Equal(t, want, frame)
			requireHandlerExit(t, exited)
		})
	}
}

// A log replaced by a secret file is refused for a caller that may not read
// one, as it is when that file is selected.
func TestLocalLogChecksSecretsOnReopen(t *testing.T) {
	for name, secret := range map[string]func(files secretLogFiles) string{
		"key by content":         func(files secretLogFiles) string { return files.contentKey },
		"key by extension":       func(files secretLogFiles) string { return files.extensionKey },
		"file a directive names": func(files secretLogFiles) string { return files.referenced },
	} {
		t.Run(name, func(t *testing.T) {
			files := setupSecretLogDir(t)
			path := secret(files)
			content, err := os.ReadFile(path)
			require.NoError(t, err)
			firstLine, _, _ := strings.Cut(string(content), "\n")

			for _, scope := range []string{model.APITokenScopeRead, model.APITokenScopeWrite} {
				logPath := filepath.Join(files.root, scope+".log")
				require.NoError(t, os.WriteFile(logPath, nil, 0o600))
				url, header, exited := startScopedLogServer(t, scope)
				ws, frames := dialLogSession(t, url, header)
				followTestLog(t, ws, frames, logPath)
				replaceWithLink(t, path, logPath)

				if scope == model.APITokenScopeRead {
					requireFeedEndsWith(t, frames, config.ErrSecretFileHiddenFromReadOnly.Error())
				} else {
					require.Equal(t, firstLine, waitForFrame(t, frames))
				}
				_ = ws.Close()
				requireHandlerExit(t, exited)
			}
		})
	}
}

// The file that was opened counts, whatever its name leads to afterwards.
func TestRefuseSecretLogKnowsOpenFile(t *testing.T) {
	files := setupSecretLogDir(t)
	nginxConf := filepath.Join(files.root, "nginx.conf")
	content, err := os.ReadFile(nginxConf)
	require.NoError(t, err)

	for name, test := range map[string]struct {
		directive string // replaces the name of the password file
		opened    string
		// name is what the opened file went by, and leads to nginx.conf now.
		name string
		want error
	}{
		"password file":                  {files.referenced, files.referenced, "a.log", config.ErrSecretFileHiddenFromReadOnly},
		"log":                            {files.referenced, files.accessLog, "a.log", nil},
		"password file by a pattern":     {files.root + "/users-$host", files.accessLog, "users-a", config.ErrSecretFileHiddenFromReadOnly},
		"password file a variable names": {"$arg_users", files.accessLog, "a.log", config.ErrSecretFileHiddenFromReadOnly},
		"configuration":                  {"$arg_users", nginxConf, "a.log", nil},
	} {
		t.Run(name, func(t *testing.T) {
			require.NoError(t, os.WriteFile(nginxConf, []byte(strings.ReplaceAll(string(content), files.referenced, test.directive)), 0o600))
			path := filepath.Join(files.root, test.name)
			require.NoError(t, os.Symlink(nginxConf, path))
			defer os.Remove(path)
			info, err := os.Stat(test.opened)
			require.NoError(t, err)
			require.ErrorIs(t, refuseSecretLog(nil, info, path), test.want)
		})
	}
}

// ".." behind a directory link leads to the parent of the link's target, so
// the cleaned path names another file.
func TestLocalLogFollowsParentOfDirectoryLink(t *testing.T) {
	files := setupSecretLogDir(t)
	require.NoError(t, os.MkdirAll(filepath.Join(files.root, "data", "site"), 0o700))
	require.NoError(t, os.Symlink(filepath.Join(files.root, "data", "site"), filepath.Join(files.root, "site")))
	target := filepath.Join(files.root, "data", "access.log")
	require.NoError(t, os.WriteFile(target, []byte("existing\n"), 0o600))

	url, header, exited := startLogServer(t)
	ws, frames := dialLogSession(t, url, header)
	followTestLog(t, ws, frames, files.root+"/site/../access.log")
	select {
	case frame := <-frames:
		t.Fatalf("an idle log sent %q", frame)
	case <-time.After(3 * localLogPollInterval):
	}

	_ = ws.Close()
	requireHandlerExit(t, exited)
}

// A read-only caller keeps following an ordinary log across a rotation.
func TestLocalLogFollowsRotationForReadOnlyToken(t *testing.T) {
	files := setupSecretLogDir(t)
	url, header, exited := startScopedLogServer(t, model.APITokenScopeRead)
	ws, frames := dialLogSession(t, url, header)
	followTestLog(t, ws, frames, files.accessLog)

	require.NoError(t, os.Rename(files.accessLog, files.accessLog+".1"))
	require.NoError(t, os.WriteFile(files.accessLog, []byte("after rotation\n"), 0o600))
	require.Equal(t, "after rotation", waitForFrame(t, frames))

	_ = ws.Close()
	requireHandlerExit(t, exited)
}

// longSecretLogTestKey is a key file longer than a test log is when it is
// overwritten with it, so part of the key lies past the position the feed
// reads on from.
var longSecretLogTestKey = "-----BEGIN PRIVATE KEY-----\n" +
	strings.Repeat(strings.Repeat("A", 64)+"\n", 16) + "-----END PRIVATE KEY-----\n"

// overwriteInPlace gives the file at path new content but keeps the file
// itself. With truncate it is emptied first, as a plain write does; otherwise
// content is written over the old one from the first byte on.
func overwriteInPlace(t *testing.T, path, content string, truncate bool) {
	t.Helper()
	flag := os.O_WRONLY
	if truncate {
		flag |= os.O_TRUNC
	}
	file, err := os.OpenFile(path, flag, 0)
	require.NoError(t, err)
	defer file.Close()
	_, err = file.WriteAt([]byte(content), 0)
	require.NoError(t, err)
}

// requireSecretRefusedWhileReading follows a log with a read-only and with a
// write token. Once change puts a key into the log, the read-only feed must
// end without any line of it, and the other feed must send it.
func requireSecretRefusedWhileReading(t *testing.T, follow func(t *testing.T, ws *websocket.Conn, frames <-chan string, scope string), change func(t *testing.T, scope string)) {
	t.Helper()
	for _, scope := range []string{model.APITokenScopeRead, model.APITokenScopeWrite} {
		url, header, exited := startScopedLogServer(t, scope)
		ws, frames := dialLogSession(t, url, header)
		// A failure must not leave the feed running while the test is undone.
		t.Cleanup(func() {
			_ = ws.Close()
			requireHandlerExit(t, exited)
		})
		follow(t, ws, frames, scope)
		change(t, scope)

		if scope == model.APITokenScopeRead {
			requireFeedEndsWith(t, frames, config.ErrSecretFileHiddenFromReadOnly.Error())
		} else {
			for waitForFrame(t, frames) != "-----END PRIVATE KEY-----" {
			}
		}
		_ = ws.Close()
		requireHandlerExit(t, exited)
	}
}

// A followed log can turn into a key file without being replaced: it is
// overwritten in place, or the key lands in its first part, which the checks
// of a selection read. A caller that may not read secrets is refused the key
// then as well.
func TestLocalLogChecksSecretsWhileReading(t *testing.T) {
	const logLine = "203.0.113.9 - - \"GET / HTTP/1.1\" 200\n"
	longLog := strings.Repeat(logLine, 128)
	for name, test := range map[string]struct {
		initial string
		change  func(t *testing.T, path string)
	}{
		"short log truncated and rewritten": {"", func(t *testing.T, path string) {
			overwriteInPlace(t, path, longSecretLogTestKey, true)
		}},
		"short log rewritten without truncation": {"", func(t *testing.T, path string) {
			overwriteInPlace(t, path, longSecretLogTestKey, false)
		}},
		"long log truncated and rewritten": {longLog, func(t *testing.T, path string) {
			overwriteInPlace(t, path, longSecretLogTestKey, true)
		}},
		"key appended to a short log": {"", func(t *testing.T, path string) {
			appendToLog(t, path, longSecretLogTestKey)
		}},
		"key written over the end of a log": {longLog, func(t *testing.T, path string) {
			file, err := os.OpenFile(path, os.O_WRONLY, 0)
			require.NoError(t, err)
			defer file.Close()
			// Past the first kilobytes, and on past the end.
			_, err = file.WriteAt([]byte(longSecretLogTestKey), int64(len(longLog)-5*len(logLine)))
			require.NoError(t, err)
		}},
	} {
		t.Run(name, func(t *testing.T) {
			files := setupSecretLogDir(t)
			logPath := func(scope string) string { return filepath.Join(files.root, scope+".log") }
			requireSecretRefusedWhileReading(t,
				func(t *testing.T, ws *websocket.Conn, frames <-chan string, scope string) {
					require.NoError(t, os.WriteFile(logPath(scope), []byte(test.initial), 0o600))
					followTestLog(t, ws, frames, logPath(scope))
				},
				func(t *testing.T, scope string) { test.change(t, logPath(scope)) })
		})
	}
}

// A read-only caller keeps following a log that is truncated or overwritten in
// place with other lines, and a line that quotes a key label.
func TestLocalLogFollowsRewrittenLogForReadOnlyToken(t *testing.T) {
	files := setupSecretLogDir(t)
	url, header, exited := startScopedLogServer(t, model.APITokenScopeRead)
	ws, frames := dialLogSession(t, url, header)
	followTestLog(t, ws, frames, files.accessLog)
	write := func(line string) { appendToLog(t, files.accessLog, line+"\n") }

	require.NoError(t, os.Truncate(files.accessLog, 0))
	requireFollowing(t, frames, write)
	overwriteInPlace(t, files.accessLog, strings.Repeat("203.0.113.10 - - \"GET /other HTTP/1.1\" 200\n", 64), false)
	requireFollowing(t, frames, write)

	const quoting = "203.0.113.7 - - \"GET / HTTP/1.1\" 200 \"-----BEGIN PRIVATE KEY-----\""
	write(quoting)
	require.Equal(t, quoting, waitForFrame(t, frames))

	_ = ws.Close()
	requireHandlerExit(t, exited)
}

func openDescriptors(t *testing.T) int {
	t.Helper()
	entries, err := os.ReadDir("/dev/fd")
	if err != nil {
		t.Skip("cannot list the open descriptors:", err)
	}
	return len(entries)
}

// A session must not open the other files of the log directory, and must give
// back all it opened, whatever it went through.
func TestLocalLogReleasesDescriptorsAndGoroutines(t *testing.T) {
	files := setupSecretLogDir(t)
	for i := range 300 {
		require.NoError(t, os.WriteFile(filepath.Join(files.root, fmt.Sprintf("access.log.%d.gz", i)), nil, 0o600))
	}
	secondLog := filepath.Join(files.root, "second.log")
	require.NoError(t, os.WriteFile(secondLog, nil, 0o600))

	const sessions = 4
	type session struct {
		ws     *websocket.Conn
		frames <-chan string
		exited <-chan struct{}
	}
	var servers []func() session
	for range sessions {
		url, header, exited := startLogServer(t)
		servers = append(servers, func() session {
			ws, frames := dialLogSession(t, url, header)
			return session{ws, frames, exited}
		})
	}
	descriptors, goroutines := openDescriptors(t), runtime.NumGoroutine()

	var open []session
	for _, start := range servers {
		s := start()
		followTestLog(t, s.ws, s.frames, files.accessLog)
		for len(s.frames) > 0 {
			<-s.frames
		}
		open = append(open, s)
	}
	require.Less(t, openDescriptors(t)-descriptors, 100, "a session opened the other files of the log directory")

	for i := range open {
		// Markers of the other sessions arrive as well until the switch.
		followTestLog(t, open[i].ws, open[i].frames, secondLog)
	}
	require.NoError(t, os.Rename(secondLog, secondLog+".1"))
	require.NoError(t, os.WriteFile(secondLog, []byte("rotated\n"), 0o600))
	for _, s := range open {
		for waitForFrame(t, s.frames) != "rotated" {
		}
		_ = s.ws.Close()
		requireHandlerExit(t, s.exited)
	}

	deadline := time.Now().Add(keepaliveTestTimeout)
	for openDescriptors(t) > descriptors || runtime.NumGoroutine() > goroutines {
		if time.Now().After(deadline) {
			t.Fatalf("after disconnect: %d descriptors, %d before; %d goroutines, %d before",
				openDescriptors(t), descriptors, runtime.NumGoroutine(), goroutines)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestSplitLogLine(t *testing.T) {
	for name, test := range map[string]struct {
		line  string
		limit int
		want  int
	}{
		"ASCII":                       {"abcdef", 4, 4},
		"character ends at the limit": {"abcdéf", 6, 6},
		"two byte character":          {"abcéf", 4, 3},
		"three byte character":        {"ab世f", 4, 2},
		"four byte character":         {"a😀f", 4, 1},
		"CR before the limit":         {"abc\r\n", 4, 3},
		"no character to move":        {"\x80\x80\x80\x80\x80\x80", 4, 4},
		"character longer than limit": {"世界", 1, 1},
	} {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, test.want, splitLogLine([]byte(test.line), test.limit))
		})
	}
}

// Text frames must be valid UTF-8, or browsers close the connection.
func TestLocalLogSplitsLongLineBetweenCharacters(t *testing.T) {
	useMaxLogLineBytes(t, testLogLineCap)
	files := setupSecretLogDir(t)
	url, header, exited := startLogServer(t)
	ws, frames := dialLogSession(t, url, header)
	followTestLog(t, ws, frames, files.accessLog)

	requireLongLineSplitBetweenCharacters(t, frames, files.accessLog)

	_ = ws.Close()
	requireHandlerExit(t, exited)
}

// requireLongLineSplitBetweenCharacters appends a line of multibyte
// characters to the followed log at path, whose feed caps lines at
// testLogLineCap bytes. Each piece of it must be valid UTF-8.
func requireLongLineSplitBetweenCharacters(t *testing.T, frames <-chan string, path string) {
	t.Helper()
	line := "a" + strings.Repeat("é", 20) + strings.Repeat("世", 20) + strings.Repeat("😀", 20)
	appendToLog(t, path, line+"\nend\n")
	var got string
	for frame := waitForFrame(t, frames); frame != "end"; frame = waitForFrame(t, frames) {
		require.Truef(t, utf8.ValidString(frame), "frame %q is not valid UTF-8", frame)
		require.LessOrEqual(t, len(frame), testLogLineCap)
		got += frame
	}
	require.Equal(t, line, got)
}

// remoteFollowTargetBase is where the stand-in SFTP target keeps its files. It
// must not exist on the machine running the tests.
const remoteFollowTargetBase = "/nginxui-remote-log-follow-test"

// setupRemoteLogDir makes the nginx target an SFTP stand-in and returns the
// directory its files are found in locally.
func setupRemoteLogDir(t *testing.T) string {
	t.Helper()
	if _, err := os.Lstat(remoteFollowTargetBase); err == nil {
		t.Skip("the local disk holds the remote test path")
	}
	cache.InitInMemoryCache()
	previous := *settings.NginxSettings
	t.Cleanup(func() {
		cache.Shutdown()
		*settings.NginxSettings = previous
		nginx.ResetSSHClient()
	})
	logDir := filepath.Join(remoteFollowTargetBase, "log")
	settings.NginxSettings.ContainerName = ""
	settings.NginxSettings.HostMode = settings.HostModeSSH
	settings.NginxSettings.HostAccessMode = settings.HostAccessModeSFTP
	settings.NginxSettings.HostKnownHostsPath = filepath.Join(t.TempDir(), "known_hosts")
	settings.NginxSettings.LogDirWhiteList = []string{logDir}
	settings.NginxSettings.AccessLogPath = filepath.Join(logDir, "access.log")
	settings.NginxSettings.ErrorLogPath = filepath.Join(logDir, "error.log")

	root := t.TempDir()
	t.Cleanup(nginx.UseRootedTargetFilesystemForTesting(root))
	return filepath.Join(root, remoteFollowTargetBase)
}

// The remote feed opens the log again when it got shorter.
func TestRemoteLogChecksPathOnReopen(t *testing.T) {
	refused := nginx_log.ErrLogPathIsNotUnderTheLogDirWhiteList.Error()
	for name, test := range map[string]struct {
		path string
		// moved becomes a link to target, or a file of its own without one.
		moved, target string
		want          string
	}{
		"log moved inside the allowed directory": {"log/site/current.log", "log/site/current.log", "log/next/current.log", "short"},
		"log moved out of it":                    {"log/site/current.log", "log/site/current.log", "etc/current.log", refused},
		"directory moved out of it":              {"log/site/current.log", "log/site", "etc", refused},
		"link into it replaced by a file":        {"etc/link.log", "etc/link.log", "", refused},
	} {
		t.Run(name, func(t *testing.T) {
			localBase := setupRemoteLogDir(t)
			remote := func(name string) string { return filepath.Join(remoteFollowTargetBase, name) }
			for _, dir := range []string{"log/site", "log/next", "etc"} {
				require.NoError(t, nginx.MkdirAll(remote(dir), 0o755))
				require.NoError(t, nginx.WriteFile(remote(dir+"/current.log"), []byte("short\n"), 0o600))
			}

			require.NoError(t, nginx.Symlink(remote("log/site/current.log"), remote("etc/link.log")))

			url, header, exited := startLogServer(t)
			ws, frames := dialLogSession(t, url, header)
			selectLogFile(t, ws, remote(test.path))
			localLog := filepath.Join(localBase, "log", "site", "current.log")
			requireFollowing(t, frames, func(line string) { appendToLog(t, localLog, line+"\n") })

			// Changed behind the back of nginx-ui, which forgets its verdicts on
			// paths when it writes to the target itself.
			moved := filepath.Join(localBase, test.moved)
			require.NoError(t, os.Rename(moved, moved+".old"))
			if test.target == "" {
				require.NoError(t, os.WriteFile(moved, []byte("short\n"), 0o600))
			} else {
				require.NoError(t, os.Symlink(filepath.Join(localBase, test.target), moved))
			}
			require.Equal(t, test.want, waitForFrame(t, frames))

			_ = ws.Close()
			requireHandlerExit(t, exited)
		})
	}
}

// The first selection of a remote log does not go by a verdict on the allow
// list that was remembered before a directory on the way moved out of it.
func TestRemoteLogChecksPathOnFirstSelection(t *testing.T) {
	localBase := setupRemoteLogDir(t)
	remote := func(name string) string { return filepath.Join(remoteFollowTargetBase, name) }
	for _, dir := range []string{"log/site", "etc"} {
		require.NoError(t, nginx.MkdirAll(remote(dir), 0o755))
		require.NoError(t, nginx.WriteFile(remote(dir+"/current.log"), []byte("short\n"), 0o600))
	}
	require.NoError(t, nginx.WriteFile(remote("log/access.log"), nil, 0o600))
	logPath := remote("log/site/current.log")
	require.True(t, utils.IsValidLogPath(logPath))

	// Changed behind the back of nginx-ui, which keeps its verdict then.
	moved := filepath.Join(localBase, "log", "site")
	require.NoError(t, os.Rename(moved, moved+".old"))
	require.NoError(t, os.Symlink(filepath.Join(localBase, "etc"), moved))
	require.True(t, utils.IsValidLogPath(logPath), "the verdict is no longer remembered")

	url, header, exited := startLogServer(t)
	ws, frames := dialLogSession(t, url, header)
	selectLogFile(t, ws, logPath)
	require.Equal(t, nginx_log.ErrLogPathIsNotUnderTheLogDirWhiteList.Error(), waitForFrame(t, frames))
	requireHandlerExit(t, exited)

	// A log that is not there is reported as such.
	url, header, exited = startLogServer(t)
	ws, frames = dialLogSession(t, url, header)
	selectLogFile(t, ws, remote("log/missing.log"))
	require.Contains(t, waitForFrame(t, frames), nginx_log.ErrLogFileNotExists.Error())
	requireHandlerExit(t, exited)

	// The access log of the settings is still followed when it is chosen by
	// its type.
	url, header, exited = startLogServer(t)
	ws, frames = dialLogSession(t, url, header)
	require.NoError(t, ws.WriteJSON(controlStruct{Type: "access"}))
	localLog := filepath.Join(localBase, "log", "access.log")
	requireFollowing(t, frames, func(line string) { appendToLog(t, localLog, line+"\n") })
	_ = ws.Close()
	requireHandlerExit(t, exited)
}

// setupRemoteConfig gives the SFTP stand-in a configuration, which the checks
// for secret files read.
func setupRemoteConfig(t *testing.T) {
	t.Helper()
	confDir := filepath.Join(remoteFollowTargetBase, "etc", "nginx")
	settings.NginxSettings.ConfigDir = confDir
	settings.NginxSettings.ConfigPath = filepath.Join(confDir, "nginx.conf")
	require.NoError(t, nginx.MkdirAll(confDir, 0o755))
	require.NoError(t, nginx.WriteFile(settings.NginxSettings.ConfigPath, []byte("events {}\nhttp {}\n"), 0o600))
}

// The remote feed reads on from where it was as long as the log does not get
// shorter, so a log overwritten in place with a longer key is not opened again.
func TestRemoteLogChecksSecretsWhileReading(t *testing.T) {
	for name, truncate := range map[string]bool{"truncated and rewritten": true, "rewritten without truncation": false} {
		t.Run(name, func(t *testing.T) {
			localBase := setupRemoteLogDir(t)
			setupRemoteConfig(t)
			require.NoError(t, nginx.MkdirAll(filepath.Join(remoteFollowTargetBase, "log"), 0o755))
			localLog := func(scope string) string { return filepath.Join(localBase, "log", scope+".log") }
			requireSecretRefusedWhileReading(t,
				func(t *testing.T, ws *websocket.Conn, frames <-chan string, scope string) {
					remoteLog := filepath.Join(remoteFollowTargetBase, "log", scope+".log")
					require.NoError(t, nginx.WriteFile(remoteLog, nil, 0o600))
					selectLogFile(t, ws, remoteLog)
					requireFollowing(t, frames, func(line string) { appendToLog(t, localLog(scope), line+"\n") })
				},
				func(t *testing.T, scope string) { overwriteInPlace(t, localLog(scope), longSecretLogTestKey, truncate) })
		})
	}
}

// A read-only caller is refused a remote key file at its selection and still
// follows a remote log.
func TestRemoteLogChecksSecretsOnFirstSelection(t *testing.T) {
	localBase := setupRemoteLogDir(t)
	setupRemoteConfig(t)
	keyPath := filepath.Join(remoteFollowTargetBase, "log", "privkey.pem")
	logPath := filepath.Join(remoteFollowTargetBase, "log", "access.log")
	require.NoError(t, nginx.MkdirAll(filepath.Dir(keyPath), 0o755))
	require.NoError(t, nginx.WriteFile(keyPath, []byte(secretLogTestKey), 0o600))
	require.NoError(t, nginx.WriteFile(logPath, nil, 0o600))

	url, header, exited := startScopedLogServer(t, model.APITokenScopeRead)
	ws, frames := dialLogSession(t, url, header)
	selectLogFile(t, ws, keyPath)
	requireFeedEndsWith(t, frames, config.ErrSecretFileHiddenFromReadOnly.Error())
	requireHandlerExit(t, exited)

	url, header, exited = startScopedLogServer(t, model.APITokenScopeRead)
	ws, frames = dialLogSession(t, url, header)
	selectLogFile(t, ws, logPath)
	localLog := filepath.Join(localBase, "log", "access.log")
	requireFollowing(t, frames, func(line string) { appendToLog(t, localLog, line+"\n") })
	_ = ws.Close()
	requireHandlerExit(t, exited)
}

// A remote read can end inside a line, which a later read completes. A key
// that arrives that way is refused to a read-only caller.
func TestRemoteLogCompletesPartialLines(t *testing.T) {
	localBase := setupRemoteLogDir(t)
	setupRemoteConfig(t)
	require.NoError(t, nginx.MkdirAll(filepath.Join(remoteFollowTargetBase, "log"), 0o755))
	// Up to the middle of the second line of the key's body.
	cut := strings.Index(longSecretLogTestKey, "\n") + 1 + 65 + 38

	for _, scope := range []string{model.APITokenScopeRead, model.APITokenScopeWrite} {
		remoteLog := filepath.Join(remoteFollowTargetBase, "log", scope+".log")
		localLog := filepath.Join(localBase, "log", scope+".log")
		require.NoError(t, nginx.WriteFile(remoteLog, nil, 0o600))
		url, header, exited := startScopedLogServer(t, scope)
		ws, frames := dialLogSession(t, url, header)
		selectLogFile(t, ws, remoteLog)
		requireFollowing(t, frames, func(line string) { appendToLog(t, localLog, line+"\n") })

		appendToLog(t, localLog, "line one\nPART")
		require.Equal(t, "line one", waitForFrame(t, frames))
		appendToLog(t, localLog, "IAL\n")
		require.Equal(t, "PARTIAL", waitForFrame(t, frames))

		appendToLog(t, localLog, longSecretLogTestKey[:cut])
		if scope == model.APITokenScopeRead {
			requireFeedEndsWith(t, frames, config.ErrSecretFileHiddenFromReadOnly.Error())
		} else {
			require.Equal(t, "-----BEGIN PRIVATE KEY-----", waitForFrame(t, frames))
			require.Equal(t, strings.Repeat("A", 64), waitForFrame(t, frames))
			appendToLog(t, localLog, longSecretLogTestKey[cut:])
			for waitForFrame(t, frames) != "-----END PRIVATE KEY-----" {
			}
		}
		_ = ws.Close()
		requireHandlerExit(t, exited)
	}
}

// followRemoteTestLog follows an empty remote log. It returns the frames of
// the feed, the local file that holds the log, and settle, which returns once
// the feed has taken in what was done to the log before settle was called.
func followRemoteTestLog(t *testing.T) (frames <-chan string, localLog string, settle func()) {
	t.Helper()
	localBase := setupRemoteLogDir(t)
	remoteLog := filepath.Join(remoteFollowTargetBase, "log", "access.log")
	localLog = filepath.Join(localBase, "log", "access.log")
	require.NoError(t, nginx.MkdirAll(filepath.Dir(remoteLog), 0o755))
	require.NoError(t, nginx.WriteFile(remoteLog, nil, 0o600))

	url, header, exited := startLogServer(t)
	ws, frames := dialLogSession(t, url, header)
	t.Cleanup(func() {
		_ = ws.Close()
		requireHandlerExit(t, exited)
	})
	selectLogFile(t, ws, remoteLog)
	requireFollowing(t, frames, func(line string) { appendToLog(t, localLog, line+"\n") })
	return frames, localLog, func() { settleRemoteFeed(t, remoteLog) }
}

// settleRemoteFeed returns once the remote feed of logPath has taken in what
// was done to the log before the call. Each poll of the feed looks at the log
// before anything else, so a poll that looked at it after the call is over
// once the feed looks at it again. A poll that finds the log shorter looks at
// it a second time when it opens it again, after it sent what it had read of
// the old content; settle can return during that poll.
func settleRemoteFeed(t *testing.T, logPath string) {
	t.Helper()
	var looks atomic.Int64
	// The operations are only counted; each of them runs.
	restore := nginx.FailTargetFilesystemForTesting(func(op, path string) error {
		if op == "Stat" && path == logPath {
			looks.Add(1)
		}
		return nil
	})
	defer restore()
	deadline := time.After(keepaliveTestTimeout)
	for looks.Load() < 2 {
		select {
		case <-time.After(10 * time.Millisecond):
		case <-deadline:
			t.Fatal("the remote feed stopped polling the log")
		}
	}
}

// The remote feed drops the CR of a CRLF line ending, as the local feed does.
func TestRemoteLogDropsCarriageReturns(t *testing.T) {
	frames, localLog, settle := followRemoteTestLog(t)
	requireAppendedLines(t, frames, localLog, settle)

	// The CR and the LF of a line end can be read by different polls.
	appendToLog(t, localLog, "third line\r")
	settle()
	appendToLog(t, localLog, "\nfourth line\n")
	require.Equal(t, "third line", waitForFrame(t, frames))
	require.Equal(t, "fourth line", waitForFrame(t, frames))
}

// The remote feed caps lines as the local feed does, so content without a
// line end does not wait in memory beyond the cap.
func TestRemoteLogBoundsLongLines(t *testing.T) {
	useMaxLogLineBytes(t, testLogLineCap)
	frames, localLog, settle := followRemoteTestLog(t)
	requireBoundedLines(t, frames, localLog, settle)
	requireLongLineSplitBetweenCharacters(t, frames, localLog)
}

// The remote feed sends what it read of the last line of a log that is
// truncated, as the local feed does.
func TestRemoteLogFlushesPartialLastLineOnTruncation(t *testing.T) {
	frames, localLog, settle := followRemoteTestLog(t)
	requirePartialLineSentOnTruncation(t, frames, localLog, settle)
}

// What the remote feed sends of a line that has no end yet, a piece cut at the
// cap or what it read before the log was truncated, is judged as a line for a
// read-only caller.
func TestRemoteLogChecksCutAndFlushedLinesForReadOnlyToken(t *testing.T) {
	const begin, end = "-----BEGIN PRIVATE KEY-----", "-----END PRIVATE KEY-----"
	for name, change := range map[string]func(t *testing.T, localLog string, settle func()){
		"line longer than the cap": func(t *testing.T, localLog string, _ func()) {
			appendToLog(t, localLog, begin+strings.Repeat("A", defaultMaxLogLineBytes)+"\n"+end+"\n")
		},
		// The feed of a read-only caller ends at the truncation, so it is not
		// waited for. The log is shorter than before after the last write.
		"line read before a truncation": func(t *testing.T, localLog string, settle func()) {
			appendToLog(t, localLog, begin)
			settle()
			require.NoError(t, os.Truncate(localLog, 0))
			appendToLog(t, localLog, end+"\n")
		},
	} {
		t.Run(name, func(t *testing.T) {
			localBase := setupRemoteLogDir(t)
			setupRemoteConfig(t)
			require.NoError(t, nginx.MkdirAll(filepath.Join(remoteFollowTargetBase, "log"), 0o755))
			remoteLog := func(scope string) string { return filepath.Join(remoteFollowTargetBase, "log", scope+".log") }
			localLog := func(scope string) string { return filepath.Join(localBase, "log", scope+".log") }
			requireSecretRefusedWhileReading(t,
				func(t *testing.T, ws *websocket.Conn, frames <-chan string, scope string) {
					require.NoError(t, nginx.WriteFile(remoteLog(scope), nil, 0o600))
					selectLogFile(t, ws, remoteLog(scope))
					requireFollowing(t, frames, func(line string) { appendToLog(t, localLog(scope), line+"\n") })
				},
				func(t *testing.T, scope string) {
					change(t, localLog(scope), func() { settleRemoteFeed(t, remoteLog(scope)) })
				})
		})
	}
}

// The feed of a log on a remote target redacts like the local one.
func TestRemoteLogRedactsCredentials(t *testing.T) {
	localBase := setupRemoteLogDir(t)
	setupRemoteConfig(t)
	require.NoError(t, nginx.MkdirAll(filepath.Join(remoteFollowTargetBase, "log"), 0o755))
	remoteLog := filepath.Join(remoteFollowTargetBase, "log", "redact.log")
	localLog := filepath.Join(localBase, "log", "redact.log")
	require.NoError(t, nginx.WriteFile(remoteLog, []byte(`"GET /api/pty?token=sh0`), 0o600))

	url, header := startTokenLogServer(t, model.APITokenScopeRead)
	frames := followLog(t, url, header, remoteLog, 1, appendLine(t, localLog, "rt HTTP/1.1\" 101\n"+credentialEntry))
	require.Equal(t, []string{redactedEntry}, frames)
}

// Both feeds notice a log that got other content before anything was read of
// it. When it is past its old size again at the next look, the feed goes on
// inside a line, whose rest it leaves out. When the feed sees the log empty in
// between, it sends the new content from its first line on. A plain write
// empties the log first, and whether the feed looks in that moment is chance.
func TestLogFeedsNoticeReplacedLog(t *testing.T) {
	const old = "0123456789012345678901234567\n"
	begin := strings.Repeat("x", len(old)-len("?token=sh"))
	replaced := begin + "?token=sh0rt 200\nnext\n"

	for name, prepare := range map[string]func(t *testing.T) (logPath, localLog string){
		"local": func(t *testing.T) (string, string) {
			files := setupSecretLogDir(t)
			return files.accessLog, files.accessLog
		},
		"remote": func(t *testing.T) (string, string) {
			localBase := setupRemoteLogDir(t)
			setupRemoteConfig(t)
			require.NoError(t, nginx.MkdirAll(filepath.Join(remoteFollowTargetBase, "log"), 0o755))
			remoteLog := filepath.Join(remoteFollowTargetBase, "log", "replaced.log")
			require.NoError(t, nginx.WriteFile(remoteLog, nil, 0o600))
			return remoteLog, filepath.Join(localBase, "log", "replaced.log")
		},
	} {
		for _, truncate := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, emptied first: %v", name, truncate), func(t *testing.T) {
				logPath, localLog := prepare(t)
				overwriteInPlace(t, localLog, old, true)
				url, header, exited := startScopedLogServer(t, model.APITokenScopeRead)
				requireIdleFeeds(t, 0)
				ws, frames := dialLogSession(t, url, header)
				t.Cleanup(func() {
					_ = ws.Close()
					requireHandlerExit(t, exited)
				})
				selectLogFile(t, ws, logPath)
				requireIdleFeeds(t, 1)
				overwriteInPlace(t, localLog, replaced, truncate)

				frame := waitForFrame(t, frames)
				if truncate && frame != "next" {
					require.Equal(t, begin+"?token=[REDACTED] 200", frame)
					frame = waitForFrame(t, frames)
				}
				require.Equal(t, "next", frame)
			})
		}
	}
}
