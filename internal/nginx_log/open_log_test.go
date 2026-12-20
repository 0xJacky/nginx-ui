package nginx_log

import (
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/cache"
	"github.com/0xJacky/Nginx-UI/internal/nginx_log/utils"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/require"
)

// setupOpenLogDirs returns an allowed log directory and one that is not.
func setupOpenLogDirs(t *testing.T) (logDir, outsideDir string) {
	t.Helper()
	cache.InitInMemoryCache()
	previous := *settings.NginxSettings
	t.Cleanup(func() {
		cache.Shutdown()
		*settings.NginxSettings = previous
	})
	logDir, outsideDir = t.TempDir(), t.TempDir()
	settings.NginxSettings.HostMode = ""
	settings.NginxSettings.ContainerName = ""
	settings.NginxSettings.LogDirWhiteList = []string{logDir}
	settings.NginxSettings.AccessLogPath = filepath.Join(logDir, "access.log")
	settings.NginxSettings.ErrorLogPath = filepath.Join(logDir, "error.log")
	return logDir, outsideDir
}

func writeTestLog(t *testing.T, path, content string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
}

func TestOpenLogFile(t *testing.T) {
	logDir, outsideDir := setupOpenLogDirs(t)
	inside := func(names ...string) string { return filepath.Join(append([]string{logDir}, names...)...) }
	writeTestLog(t, inside("access.log"), "access")
	writeTestLog(t, inside("site", "a.log"), "site")
	writeTestLog(t, filepath.Join(outsideDir, "a.log"), "outside")
	writeTestLog(t, filepath.Join(outsideDir, "listed.log"), "listed")
	// "/" in the list covers nothing, see IsValidLogPath.
	settings.NginxSettings.LogDirWhiteList = append(settings.NginxSettings.LogDirWhiteList, "/", filepath.Join(outsideDir, "listed.log"))
	for link, target := range map[string]string{
		"current.log": inside("access.log"),
		"site-link":   inside("site"),
		"escape.log":  filepath.Join(outsideDir, "a.log"),
		"escape-dir":  outsideDir,
		"dangling":    inside("next.log"),
	} {
		require.NoError(t, os.Symlink(target, inside(link)))
	}

	for name, test := range map[string]struct {
		path    string
		content string
		err     error
	}{
		"log":                        {path: inside("access.log"), content: "access"},
		"log below the directory":    {path: inside("site", "a.log"), content: "site"},
		"link to a log":              {path: inside("current.log"), content: "access"},
		"link to a directory":        {path: inside("site-link", "a.log"), content: "site"},
		"link out of the directory":  {path: inside("escape.log"), err: ErrLogPathIsNotUnderTheLogDirWhiteList},
		"directory link out of it":   {path: inside("escape-dir", "a.log"), err: ErrLogPathIsNotUnderTheLogDirWhiteList},
		"path outside the directory": {path: filepath.Join(outsideDir, "a.log"), err: ErrLogPathIsNotUnderTheLogDirWhiteList},
		"missing log":                {path: inside("missing.log"), err: os.ErrNotExist},
		"link to a missing log":      {path: inside("dangling"), err: os.ErrNotExist},
		"log the list names itself":  {path: filepath.Join(outsideDir, "listed.log"), content: "listed"},
	} {
		t.Run(name, func(t *testing.T) {
			file, resolved, err := OpenLogFile(test.path)
			if test.err != nil {
				require.ErrorIs(t, err, test.err)
				require.Nil(t, file)
				return
			}
			require.NoError(t, err)
			defer file.Close()
			content, err := io.ReadAll(file)
			require.NoError(t, err)
			require.Equal(t, test.content, string(content))
			want, err := filepath.EvalSymlinks(test.path)
			require.NoError(t, err)
			require.Equal(t, want, resolved)
		})
	}

	_, _, err := OpenLogFile(inside("site"))
	require.ErrorContains(t, err, "not a regular file")
}

// The verdict on a path is cached. A directory on the way that became a link
// out of the allowed directory must be noticed all the same.
func TestOpenLogFileIgnoresOutdatedVerdict(t *testing.T) {
	logDir, outsideDir := setupOpenLogDirs(t)
	path := filepath.Join(logDir, "site", "a.log")
	writeTestLog(t, path, "site")
	writeTestLog(t, filepath.Join(outsideDir, "a.log"), "outside")
	require.True(t, utils.IsValidLogPath(path))

	require.NoError(t, os.RemoveAll(filepath.Join(logDir, "site")))
	require.NoError(t, os.Symlink(outsideDir, filepath.Join(logDir, "site")))
	require.True(t, utils.IsValidLogPath(path), "the verdict is no longer cached, so this test checks nothing")

	file, _, err := OpenLogFile(path)
	require.ErrorIs(t, err, ErrLogPathIsNotUnderTheLogDirWhiteList)
	require.Nil(t, file)
}

// The allowed directory is a link that moves on to the next release while the
// log is opened. Both releases hold the log, so it is not refused.
func TestOpenLogFileWhileAllowedDirectoryMoves(t *testing.T) {
	base, _ := setupOpenLogDirs(t)
	current, next := filepath.Join(base, "current"), filepath.Join(base, "next")
	settings.NginxSettings.LogDirWhiteList = []string{current}
	settings.NginxSettings.AccessLogPath = filepath.Join(current, "access.log")
	settings.NginxSettings.ErrorLogPath = filepath.Join(current, "error.log")
	releases := []string{filepath.Join(base, "a"), filepath.Join(base, "b")}
	for _, release := range releases {
		writeTestLog(t, filepath.Join(release, "access.log"), "access")
	}
	require.NoError(t, os.Symlink(releases[1], current))

	for i := range 1000 {
		require.NoError(t, os.Symlink(releases[i%2], next))
		moved := make(chan error, 1)
		go func() {
			time.Sleep(time.Duration(i%50) * 10 * time.Microsecond)
			moved <- os.Rename(next, current)
		}()
		file, _, err := OpenLogFile(filepath.Join(current, "access.log"))
		require.NoError(t, <-moved)
		require.NoError(t, err)
		require.NoError(t, file.Close())
	}
}

// The directory of the log becomes a link after the path was resolved.
func TestCheckOpenLogFileStaysInAllowedDirectory(t *testing.T) {
	logDir, outsideDir := setupOpenLogDirs(t)
	path, outside := filepath.Join(logDir, "site", "a.log"), filepath.Join(outsideDir, "a.log")
	writeTestLog(t, path, "site")
	writeTestLog(t, outside, "outside")
	resolved, err := filepath.EvalSymlinks(path)
	require.NoError(t, err)
	entries := allowedEntries(resolved)
	require.NotEmpty(t, entries)

	inside, err := os.Open(path)
	require.NoError(t, err)
	defer inside.Close()
	require.NoError(t, checkOpenLogFile(inside, entries))

	require.NoError(t, os.Rename(filepath.Join(logDir, "site"), filepath.Join(logDir, "old")))
	require.NoError(t, os.Symlink(outsideDir, filepath.Join(logDir, "site")))
	opened, err := os.Open(resolved)
	require.NoError(t, err)
	defer opened.Close()
	require.Error(t, checkOpenLogFile(opened, entries))
}

// Whatever happens to the path while the log is opened, the opened file is
// one of the allowed directory.
func TestOpenLogFileWhilePathChanges(t *testing.T) {
	for name, nested := range map[string]bool{"log is swapped": false, "directory is swapped": true} {
		t.Run(name, func(t *testing.T) {
			logDir, outsideDir := setupOpenLogDirs(t)
			writeTestLog(t, filepath.Join(outsideDir, "a.log"), "outside")
			path := filepath.Join(logDir, "a.log")
			swapped, outside := path, filepath.Join(outsideDir, "a.log")
			if nested {
				path = filepath.Join(logDir, "site", "a.log")
				swapped, outside = filepath.Dir(path), outsideDir
			}
			writeTestLog(t, path, "inside")
			spare, link := filepath.Join(logDir, "spare"), filepath.Join(logDir, "link")
			require.NoError(t, os.Symlink(outside, link))

			stop, stopped := make(chan struct{}), make(chan struct{})
			go func() {
				defer close(stopped)
				for {
					select {
					case <-stop:
						return
					default:
						_ = os.Rename(swapped, spare)
						_ = os.Rename(link, swapped)
						_ = os.Rename(swapped, link)
						_ = os.Rename(spare, swapped)
						// Leave the log in place long enough to be opened.
						time.Sleep(200 * time.Microsecond)
					}
				}
			}()
			defer func() { close(stop); <-stopped }()

			opened, start := 0, time.Now()
			for opened == 0 || time.Since(start) < 500*time.Millisecond {
				require.Less(t, time.Since(start), 20*time.Second, "the log was never opened")
				file, _, err := OpenLogFile(path)
				if err != nil {
					continue
				}
				opened++
				content, err := io.ReadAll(file)
				_ = file.Close()
				require.NoError(t, err)
				require.Equal(t, "inside", string(content))
			}
		})
	}
}
