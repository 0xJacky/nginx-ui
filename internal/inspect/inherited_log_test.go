package inspect

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/internal/inspect/inherit"
	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/internal/site"
	"github.com/0xJacky/Nginx-UI/internal/stream"
	"github.com/0xJacky/Nginx-UI/internal/testdb"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// applyHost is an nginx installation whose prefix is its configuration
// directory, as packages such as those of Debian have it, with one site and
// one stream enabled. nginx itself is a script that answers -V.
type applyHost struct {
	t   *testing.T
	dir string
}

func newApplyHost(t *testing.T) *applyHost {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("nginx is a shell script here, and Windows keeps the rules of a save")
	}
	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	h := &applyHost{t: t, dir: dir}
	for _, sub := range []string{"sites-available", "sites-enabled", "streams-available", "streams-enabled", "conf.d"} {
		require.NoError(t, os.MkdirAll(filepath.Join(dir, sub), 0o755))
	}
	for _, kind := range []string{"sites", "streams"} {
		require.NoError(t, os.Symlink(filepath.Join(dir, kind+"-available", "app"), filepath.Join(dir, kind+"-enabled", "app")))
	}

	previousNginx, previousInspect, previousListening := *settings.NginxSettings, *settings.InspectSettings, listening
	t.Cleanup(func() {
		site.WaitForSync()
		stream.WaitForSync()
		*settings.NginxSettings, *settings.InspectSettings, listening = previousNginx, previousInspect, previousListening
		nginx.ResetHostNginxState()
		nginx.ClearModulesCache()
	})
	n := settings.NginxSettings
	*n = settings.Nginx{
		ConfigDir:     dir,
		ConfigPath:    filepath.Join(dir, "nginx.conf"),
		PIDPath:       filepath.Join(dir, "nginx.pid"),
		TestConfigCmd: "true",
		ReloadCmd:     "true",
		RestartCmd:    "true",
	}
	h.write("nginx.pid", strconv.Itoa(os.Getpid()))
	h.build("--http-log-path=" + filepath.Join(dir, "logs", "access.log"))
	settings.InspectSettings.Enabled = true
	settings.InspectSettings.DatabasePath = filepath.Join(dir, "data", "inspect.db")
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "data"), 0o755))
	listening = func() bool { return true }

	db, err := gorm.Open(sqlite.Open(testdb.DSN(t)), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.Site{}, &model.Stream{}, &model.Namespace{}, &model.Node{},
		&model.ConfigBackup{}, &model.LLMSession{}, &model.Cert{}))
	model.Use(db)
	query.Use(db)
	query.SetDefault(db)
	return h
}

// build makes nginx -V report the configure arguments, or fail without any.
func (h *applyHost) build(arguments string) {
	script := "#!/bin/sh\nexit 1\n"
	if arguments != "" {
		script = fmt.Sprintf("#!/bin/sh\n[ \"$1\" = -V ] && echo 'nginx version: nginx/1.28.0\nconfigure arguments: --prefix=%s --with-stream --with-http_ssl_module %s'\nexit 0\n",
			h.dir, arguments)
	}
	path := filepath.Join(h.dir, "nginx.sh")
	require.NoError(h.t, os.WriteFile(path, []byte(script), 0o755))
	settings.NginxSettings.SbinPath = path
	nginx.ResetHostNginxState()
	nginx.ClearModulesCache()
}

func (h *applyHost) write(name, content string) {
	h.t.Helper()
	require.NoError(h.t, os.WriteFile(filepath.Join(h.dir, name), []byte(content), 0o644))
}

func (h *applyHost) read(name string) string {
	h.t.Helper()
	content, err := os.ReadFile(filepath.Join(h.dir, name))
	require.NoError(h.t, err)
	return string(content)
}

// nginxConf writes an nginx.conf with these lines in its http and its stream
// block.
func (h *applyHost) nginxConf(http, stream string) {
	h.write("nginx.conf", "events {}\nhttp {\n    log_format main '$remote_addr';\n"+http+"\n    include sites-enabled/*;\n}\n"+
		"stream {\n    log_format main '$remote_addr';\n"+stream+"\n    include streams-enabled/*;\n}\n")
}

// kind is a site or a stream, which inspection handles alike.
type kind struct {
	name, file string
	apply      func(ctx context.Context, name string, enable bool) error
	save       func(content string, confirmed bool) error
}

var kinds = []kind{
	{"site", "sites-available/app", ApplySite, func(content string, confirmed bool) error {
		return site.Save(context.Background(), "app", content, true, 0, nil, "", site.AllowRestrictedDirectives(confirmed))
	}},
	{"stream", "streams-available/app", ApplyStream, func(content string, confirmed bool) error {
		return stream.Save(context.Background(), "app", content, true, nil, "", stream.AllowRestrictedDirectives(confirmed))
	}},
}

const (
	plainServer = "server {\n    listen 8080;\n}\n"
	restricted  = "is in a protected location"
)

// Inspection copies the log a server inherits, so that the server keeps it.
// Where nginx.conf points that log decides nothing: nginx writes it already.
func TestInspectionKeepsTheInheritedLog(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "access.log")
	for _, test := range []struct {
		name string
		// block is what nginx.conf has at the http or the stream level.
		block, server string
		files         map[string]string
		// copied are the logs of the server afterwards, besides the one to
		// inspection.
		copied []string
		only   string
	}{
		{name: "A: relative path below the configuration directory",
			block: "access_log logs/access.log main;", copied: []string{"access_log logs/access.log main;"}},
		{name: "B: the default log below the configuration directory",
			copied: []string{"access_log {dir}/logs/access.log combined;"}, only: "site"},
		{name: "B: a stream has no default log", only: "stream"},
		{name: "C: below /var/log/nginx",
			block: "access_log /var/log/nginx/access.log main;", copied: []string{"access_log /var/log/nginx/access.log main;"}},
		{name: "D: off in nginx.conf", block: "access_log off;"},
		{name: "E: off in the server", block: "access_log logs/access.log main;",
			server: "server {\n    listen 8080;\n    access_log off;\n}\n"},
		{name: "F: a log of its own", block: "access_log logs/access.log main;",
			server: "server {\n    listen 8080;\n    access_log /var/log/nginx/own.log main;\n}\n",
			copied: []string{"access_log /var/log/nginx/own.log main;"}},
		{name: "H: outside every log directory",
			block: "access_log " + outside + " main;", copied: []string{"access_log " + outside + " main;"}},
		{name: "options, a variable and quotes stay as they are",
			block:  "access_log 'logs/$server_port.log'  main\n        buffer=32k if=$status;",
			copied: []string{"access_log 'logs/$server_port.log' main buffer=32k if=$status;"}},
		{name: "several logs, in included files too",
			block: "access_log logs/a.log main;\n    include conf.d/*.conf;",
			files: map[string]string{
				"conf.d/one.conf":  "access_log logs/b.log main;\ninclude conf.d/two.inc;\n",
				"conf.d/two.inc":   "access_log logs/c.log main;\n",
				"conf.d/three.inc": "access_log logs/not-included.log main;\n",
			},
			copied: []string{"access_log logs/a.log main;", "access_log logs/b.log main;", "access_log logs/c.log main;"}},
	} {
		for _, k := range kinds {
			if test.only != "" && test.only != k.name {
				continue
			}
			t.Run(k.name+"/"+test.name, func(t *testing.T) {
				h := newApplyHost(t)
				h.nginxConf(test.block, test.block)
				for name, content := range test.files {
					h.write(name, content)
				}
				before := test.server
				if before == "" {
					before = plainServer + plainServer
				}
				h.write(k.file, before)

				require.NoError(t, k.apply(context.Background(), "app", true))
				after := h.read(k.file)
				all, _, err := Inspected(after)
				require.NoError(t, err)
				assert.True(t, all, after)
				var logs []string
				for line := range strings.Lines(after) {
					if line = strings.TrimSpace(line); strings.HasPrefix(line, "access_log ") && !strings.Contains(line, "syslog:") {
						logs = append(logs, line)
					}
				}
				var want []string
				for range strings.Count(before, "server {") {
					for _, line := range test.copied {
						want = append(want, strings.ReplaceAll(line, "{dir}", h.dir))
					}
				}
				assert.Equal(t, want, logs)

				require.NoError(t, k.apply(context.Background(), "app", false))
				assert.Equal(t, before, h.read(k.file), "turning it off restores the file")
			})
		}
	}
}

// Only a log that is in effect passes. Everything else a file holds is held to
// the rules of a save, and a refused file stays as it was.
func TestInspectionAcceptsNoOtherLog(t *testing.T) {
	inLocation := func(log string) string {
		return "server {\n    listen 8080;\n    location / {\n        " + log + "\n    }\n}\n"
	}
	for _, test := range []struct {
		name          string
		block, server string
		files         map[string]string
		only          string
		// message is part of the refusal, restricted when empty.
		message string
	}{
		{name: "a log only the file has", block: "access_log logs/access.log main;",
			server: inLocation("access_log logs/other.log main;")},
		{name: "the same path with other options", block: "access_log logs/access.log main;",
			server: inLocation("access_log logs/access.log other;")},
		{name: "another spelling of the path", block: "access_log logs/access.log main;",
			server: inLocation("access_log ./logs/access.log main;")},
		{name: "another directive with the same path", block: "access_log logs/access.log main;",
			server: inLocation("error_log logs/access.log;")},
		{name: "a log of another server in nginx.conf", block: "access_log off;\n    server { access_log logs/x.log main; }",
			server: inLocation("access_log logs/x.log main;")},
		{name: "a log in another block of nginx.conf", block: "access_log off;\n    map $a $b { access_log logs/x.log; }\n    types { http { access_log logs/x.log; } }",
			server: inLocation("access_log logs/x.log;")},
		{name: "off cancels the logs beside it", block: "access_log logs/x.log main;\n    access_log off;",
			server: inLocation("access_log logs/x.log main;")},
		{name: "a log the file itself adds to the block", server: "access_log logs/x.log main;\n" + plainServer},
		{name: "a log in a file nginx.conf does not include", block: "access_log logs/access.log main;",
			files:  map[string]string{"conf.d/planted.inc": "access_log logs/x.log main;\n"},
			server: "server {\n    listen 8080;\n    include conf.d/planted.inc;\n}\n", message: "conf.d/planted.inc"},
		{name: "a commented log", block: "access_log off;\n    # access_log logs/x.log main;",
			server: inLocation("access_log logs/x.log main;")},
		{name: "an included file that cannot be parsed", block: "access_log logs/access.log main;\n    include conf.d/broken.conf;",
			files: map[string]string{"conf.d/broken.conf": "access_log off;\n}\n"}},
		{name: "an included file that cannot be read", block: "access_log logs/access.log main;\n    include conf.*;"},
		{name: "a line break in the path", block: "access_log \"logs/a\nb.log\" main;", message: ErrLogLineBreak.Error()},
		{name: "a line break in a path that is allowed", block: "access_log \"/var/log/nginx/a\nb.log\" main;", message: ErrLogLineBreak.Error()},
		{name: "an included file that is missing", block: "access_log logs/access.log main;\n    include conf.d/missing.conf;"},
		{name: "a restricted directive of another kind", block: "access_log logs/access.log main;",
			server: "server {\n    listen 8080;\n    ssl_engine x;\n    js_content main.x;\n}\n", message: "restricted nginx directive"},
	} {
		for _, k := range kinds {
			t.Run(k.name+"/"+test.name, func(t *testing.T) {
				h := newApplyHost(t)
				h.nginxConf(test.block, test.block)
				for name, content := range test.files {
					h.write(name, content)
				}
				before := test.server
				if before == "" {
					before = plainServer
				}
				h.write(k.file, before)
				message := test.message
				if message == "" {
					message = restricted
				}
				require.ErrorContains(t, k.apply(context.Background(), "app", true), message)
				assert.Equal(t, before, h.read(k.file))
			})
		}
	}
}

// The default log is the one nginx was built with. The access log setting of
// Nginx UI, which tells it where to read, does not make nginx write there.
func TestDefaultLogIsTheOneOfNginx(t *testing.T) {
	h := newApplyHost(t)
	h.nginxConf("", "")
	h.write("sites-available/app", plainServer)
	settings.NginxSettings.AccessLogPath = filepath.Join(h.dir, "conf.d", "log.conf")

	h.build("")
	require.ErrorContains(t, ApplySite(context.Background(), "app", true), restricted, "without nginx -V its default is unknown")
	assert.Equal(t, plainServer, h.read("sites-available/app"))

	h.build("--http-log-path=" + filepath.Join(h.dir, "logs dir", "access.log"))
	require.NoError(t, ApplySite(context.Background(), "app", true))
	assert.Contains(t, h.read("sites-available/app"), "\n    access_log \""+h.dir+"/logs dir/access.log\" combined;")
	require.NoError(t, ApplySite(context.Background(), "app", false))
	assert.Equal(t, plainServer, h.read("sites-available/app"))

	h.build("--with-http_v2_module")
	require.NoError(t, ApplySite(context.Background(), "app", true))
	assert.Contains(t, h.read("sites-available/app"), "\n    access_log "+h.dir+"/logs/access.log combined;")
}

// A copied log can stop being the one of nginx.conf. Inspection can still be
// moved to another address and turned off, and turning it on again copies the
// log of now.
func TestCopiedLogOutlivesNginxConf(t *testing.T) {
	for _, k := range kinds {
		t.Run(k.name, func(t *testing.T) {
			h := newApplyHost(t)
			h.nginxConf("access_log logs/old.log main;", "access_log logs/old.log main;")
			h.write(k.file, plainServer)
			settings.InspectSettings.ListenAddress = "127.0.0.1:51400"
			require.NoError(t, k.apply(context.Background(), "app", true))
			copied := h.read(k.file)

			// The editor asks for the confirmation it always asks for.
			err := k.save(copied+"# edited\n", false)
			var refused *config.RestrictedDirectiveError
			require.ErrorAs(t, err, &refused)
			require.NoError(t, k.save(copied+"# edited\n", true))
			require.NoError(t, k.save(copied, true))

			h.nginxConf("access_log logs/new.log main;", "access_log logs/new.log main;")
			settings.InspectSettings.ListenAddress = "127.0.0.1:51500"
			moving := context.WithValue(context.Background(), movedFrom{}, []string{SyslogTarget("127.0.0.1:51400")})
			require.NoError(t, k.apply(moving, "app", true))
			assert.Equal(t, strings.ReplaceAll(copied, "51400", "51500"), h.read(k.file))

			require.NoError(t, k.apply(context.Background(), "app", false))
			assert.Equal(t, plainServer, h.read(k.file))
			require.NoError(t, k.apply(context.Background(), "app", true))
			assert.Contains(t, h.read(k.file), "\n    access_log logs/new.log main;")
		})
	}
}

// A restricted directive that got into the file through the confirmation, or
// into a file it includes, does not keep inspection from being turned off.
func TestInspectionTurnsOffBesideRestrictedDirectives(t *testing.T) {
	for _, k := range kinds {
		t.Run(k.name, func(t *testing.T) {
			h := newApplyHost(t)
			h.nginxConf("access_log logs/access.log main;", "access_log logs/access.log main;")
			h.write(k.file, "server {\n    listen 8080;\n    include conf.d/extra.inc;\n}\n")
			h.write("conf.d/extra.inc", "")
			require.NoError(t, k.apply(context.Background(), "app", true))
			h.write("conf.d/extra.inc", "error_log logs/error.log;\n")
			require.NoError(t, k.apply(context.Background(), "app", false))
			assert.NotContains(t, h.read(k.file), "access_log")
		})
	}
}

// The built-in log is only in effect while nothing replaces it, so a file that
// cannot be seen takes the exception away from it as well.
func TestDefaultLogNeedsEveryIncludedFile(t *testing.T) {
	h := newApplyHost(t)
	h.write("sites-available/app", plainServer)
	h.nginxConf("include conf.d/missing.conf;", "")
	require.ErrorContains(t, ApplySite(context.Background(), "app", true), restricted)
	h.write("conf.d/missing.conf", "")
	require.NoError(t, ApplySite(context.Background(), "app", true))
}

// A log the edited file adds to the block is recognised when nginx.conf
// includes the file by a hard link, and the exception needs the files nginx
// itself reads.
func TestInEffectNeedsTheFilesOfNginx(t *testing.T) {
	h := newApplyHost(t)
	h.nginxConf("access_log logs/access.log main;", "")
	path := filepath.Join(h.dir, "sites-available", "app")
	h.write("sites-available/app", plainServer)
	found, err := inherit.Read(path, "http")
	require.NoError(t, err)
	assert.Equal(t, []string{"access_log logs/access.log main;"}, found.InEffect)

	settings.NginxSettings.ContainerName = "nginx"
	found, err = inherit.Read(path, "http")
	settings.NginxSettings.ContainerName = ""
	require.NoError(t, err)
	assert.NotEmpty(t, found.Lines)
	assert.Empty(t, found.InEffect, "a container has files of its own")

	found, err = inherit.Read(filepath.Join(h.dir, "sites-available", "gone"), "http")
	require.NoError(t, err)
	assert.Empty(t, found.InEffect, "the edited file cannot be recognised")

	h.write("sites-available/app", "access_log logs/x.log main;\n"+plainServer)
	require.NoError(t, os.Remove(filepath.Join(h.dir, "sites-enabled", "app")))
	require.NoError(t, os.Link(path, filepath.Join(h.dir, "sites-enabled", "app")))
	found, err = inherit.Read(path, "http")
	require.NoError(t, err)
	assert.Equal(t, []string{"access_log logs/access.log main;"}, found.InEffect)
}

// A site that is not enabled is not tested by nginx, so inspection itself has
// to leave it readable.
func TestLineBreakDoesNotReachADisabledSite(t *testing.T) {
	h := newApplyHost(t)
	h.nginxConf("access_log \"/var/log/nginx/a\nb.log\" main;", "")
	require.NoError(t, os.Remove(filepath.Join(h.dir, "sites-enabled", "app")))
	h.write("sites-available/app", plainServer)
	require.ErrorIs(t, ApplySite(context.Background(), "app", true), ErrLogLineBreak)
	assert.Equal(t, plainServer, h.read("sites-available/app"))

	own := "server {\n    listen 8080;\n    access_log /var/log/nginx/own.log main;\n}\n"
	h.write("sites-available/app", own)
	require.NoError(t, ApplySite(context.Background(), "app", true), "a server that copies nothing is not concerned")
}

// stream.Save waits for the lock before it looks at the files, as site.Save
// does.
func TestStreamSaveWaitsForTheApplyLock(t *testing.T) {
	h := newApplyHost(t)
	h.nginxConf("", "")
	release := config.LockApply()
	done := make(chan error, 1)
	go func() {
		done <- stream.Save(context.Background(), "app", "server { js_content x; }", true, nil, "")
	}()
	select {
	case err := <-done:
		release()
		t.Fatalf("the save did not wait: %v", err)
	case <-time.After(200 * time.Millisecond):
	}
	release()
	require.Error(t, <-done)
}
