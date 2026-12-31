package inspect_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	apiaccess "github.com/0xJacky/Nginx-UI/api/access_list"
	apiblocklist "github.com/0xJacky/Nginx-UI/api/blocklist"
	"github.com/0xJacky/Nginx-UI/internal/cache"
	"github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/internal/inspect"
	"github.com/0xJacky/Nginx-UI/internal/security/blocklist"
	"github.com/0xJacky/Nginx-UI/internal/site"
	"github.com/0xJacky/Nginx-UI/internal/stream"
	"github.com/0xJacky/Nginx-UI/internal/upstream"
	"github.com/0xJacky/Nginx-UI/internal/upstream/convert"
	"github.com/0xJacky/Nginx-UI/internal/upstream/serverstate"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uozi-tech/cosy"
)

const (
	appServer = "upstream pool {\n    server 127.0.0.1:9001;\n    server 127.0.0.1:9002;\n}\n\n" +
		"server {\n    listen 8080;\n}\n\nserver {\n    listen 8081;\n}\n"
	turnOff    = "Turn Traffic Inspection off"
	copyMarker = "# nginx-ui inspect: inherited, removed with inspection: "
)

type fileKind struct {
	name, file string
	apply      func(ctx context.Context, name string, enable bool) error
	// confirmed saves content as the editor does after the confirmation.
	confirmed func(content string) error
}

var (
	siteKind = fileKind{"site", "sites-available/app", inspect.ApplySite, func(content string) error {
		return site.Save(context.Background(), "app", content, true, 0, nil, "", site.AllowRestrictedDirectives(true))
	}}
	streamKind = fileKind{"stream", "streams-available/app", inspect.ApplyStream, func(content string) error {
		return stream.Save(context.Background(), "app", content, true, nil, "", stream.AllowRestrictedDirectives(true))
	}}
)

// action is something Nginx UI does to a site or stream file by itself.
type action struct {
	name string
	kind fileKind
	run  func(t *testing.T, h inspect.Host) error
	// changed is in the written file afterwards, and file is that file when it
	// is not the edited one.
	changed, file string
}

func batchError(t *testing.T, recorder *httptest.ResponseRecorder) error {
	t.Helper()
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	var response struct {
		Results []struct {
			Success bool
			Error   string
		}
	}
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &response))
	require.Len(t, response.Results, 1)
	if response.Results[0].Success {
		return nil
	}
	return errors.New(response.Results[0].Error)
}

func post(router http.Handler, path, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodPost, path, bytes.NewBufferString(body))
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	return recorder
}

func applyBlocklist(t *testing.T, h inspect.Host) error {
	cache.InitInMemoryCache()
	t.Cleanup(cache.Shutdown)
	db := model.UseDB()
	require.NoError(t, db.AutoMigrate(&model.BlocklistSource{}))
	previous := blocklist.Default()
	blocklist.SetDefault(blocklist.NewRunner(context.Background(), blocklist.WithConfDir(func() string { return h.Path("") })))
	t.Cleanup(func() { blocklist.SetDefault(previous) })
	source := &model.BlocklistSource{Name: "list"}
	require.NoError(t, db.Create(source).Error)
	return batchError(t, post(adminRouter(t, apiblocklist.InitRouter), fmt.Sprintf("/blocklist_sources/%d/sites", source.ID), `{"add":["app"]}`))
}

// adminRouter serves the routes with their middleware to an administrator
// without two-factor authentication, who can confirm nothing.
func adminRouter(t *testing.T, routes func(*gin.RouterGroup)) http.Handler {
	t.Helper()
	require.NoError(t, model.UseDB().AutoMigrate(&model.User{}, &model.Passkey{}))
	admin := &model.User{Model: model.Model{ID: 301}, Name: "admin", Status: true}
	require.NoError(t, model.UseDB().Create(admin).Error)
	router := gin.New()
	router.Use(func(c *gin.Context) { c.Set("user", admin) })
	routes(router.Group("/"))
	return router
}

func applyAccessList(kind string) func(*testing.T, inspect.Host) error {
	return func(t *testing.T, h inspect.Host) error {
		require.NoError(t, model.UseDB().AutoMigrate(&model.AccessList{}))
		require.NoError(t, model.UseDB().Create(&model.AccessList{Name: "LAN", Slug: "lan"}).Error)
		require.NoError(t, os.MkdirAll(h.Path("nginx-ui/access"), 0o755))
		h.Write("nginx-ui/access/lan.conf", "deny all;\n")
		return batchError(t, post(adminRouter(t, apiaccess.InitRouter), "/access_control/batch", `{"kind":"`+kind+`","names":["app"],"mode":"list","slug":"lan"}`))
	}
}

func toggleServer(file string) func(*testing.T, inspect.Host) error {
	return func(t *testing.T, h inspect.Host) error {
		upstream.GetUpstreamService().ClearTargets()
		t.Cleanup(upstream.GetUpstreamService().ClearTargets)
		require.NoError(t, upstream.ScanConfig(h.Path(file), []byte(h.Read(file))))
		_, err := serverstate.SetEnabled(serverstate.Request{Upstream: "pool", ConfigPath: h.Path(file), Address: "127.0.0.1:9002"}, "")
		return err
	}
}

func convertUpstream(t *testing.T, h inspect.Host) error {
	require.NoError(t, model.UseDB().AutoMigrate(&model.Config{}))
	_, err := convert.Convert(context.Background(), convert.Request{Site: "app", Upstream: "pool"}, "")
	return err
}

var actions = []action{
	{"blocklist", siteKind, applyBlocklist, "include blocklists/1.conf;", ""},
	{"access list", siteKind, applyAccessList("site"), "include nginx-ui/access/lan.conf;", ""},
	{"access list", streamKind, applyAccessList("stream"), "include nginx-ui/access/lan.conf;", ""},
	{"upstream server", siteKind, toggleServer("sites-available/app"), "server 127.0.0.1:9002 down;", ""},
	{"upstream server", streamKind, toggleServer("streams-available/app"), "server 127.0.0.1:9002 down;", ""},
	{"convert", siteKind, convertUpstream, "listen 8080;", ""},
	{"duplicate", siteKind, func(*testing.T, inspect.Host) error { return site.Duplicate("app", "copy") }, "listen 8080;", "sites-available/copy"},
	{"duplicate", streamKind, func(*testing.T, inspect.Host) error { return stream.Duplicate("app", "copy") }, "listen 8080;", "streams-available/copy"},
}

func (a action) written() string {
	if a.file != "" {
		return a.file
	}
	return a.kind.file
}

// accessLogs are the lines of content about logs: the directives, and the
// markers of inspection.
func accessLogs(content string) []string {
	var logs []string
	for line := range strings.Lines(content) {
		if strings.Contains(line, "access_log") {
			logs = append(logs, line)
		}
	}
	return logs
}

// eachAction runs a test for every action, on a host whose nginx.conf has
// block at the http and the stream level.
func eachAction(t *testing.T, block string, test func(t *testing.T, h inspect.Host, a action)) {
	forActions(t, actions, block, test)
}

// onePath is one action for each way to the check: the save of a site and of a
// stream, a change that writes the file itself, and a copy to a new file.
var onePath = []action{actions[3], actions[4], actions[5], actions[7]}

func forActions(t *testing.T, actions []action, block string, test func(t *testing.T, h inspect.Host, a action)) {
	gin.SetMode(gin.TestMode)
	for _, a := range actions {
		t.Run(a.kind.name+"/"+a.name, func(t *testing.T) {
			h := inspect.NewHost(t)
			h.NginxConf(block, block)
			h.Write(a.kind.file, appServer)
			test(t, h, a)
		})
	}
}

func refused(t *testing.T, h inspect.Host, a action, message string) error {
	t.Helper()
	before := h.Read(a.kind.file)
	err := a.run(t, h)
	require.ErrorContains(t, err, message)
	assert.Equal(t, before, h.Read(a.kind.file), "a refused file stays as it was")
	if a.file != "" {
		assert.NoFileExists(t, h.Path(a.file))
	}
	return err
}

// An action that does not touch the copied log works while detection is on, and
// leaves the log as it is, so that turning detection off still takes it out.
func TestActionsKeepTheCopiedLog(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "access.log")
	eachAction(t, "access_log logs/access.log main;", keepsTheCopiedLog)
	for name, block := range map[string]string{
		"outside":      "access_log " + outside + " main;",
		"several logs": "access_log logs/a.log main;\n    access_log 'logs/$server_port.log'  main\n        buffer=32k;",
		"allowed":      "access_log /var/log/nginx/access.log main;",
	} {
		t.Run(name, func(t *testing.T) {
			forActions(t, onePath, block, keepsTheCopiedLog)
		})
	}
	// A stream has no built-in log.
	t.Run("built in", func(t *testing.T) {
		forActions(t, []action{actions[3], actions[5], actions[6]}, "", keepsTheCopiedLog)
	})
}

func keepsTheCopiedLog(t *testing.T, h inspect.Host, a action) {
	require.NoError(t, a.kind.apply(context.Background(), "app", true))
	logs := accessLogs(h.Read(a.kind.file))
	require.Contains(t, strings.Join(logs, ""), copyMarker, "a log was copied")

	require.NoError(t, a.run(t, h))
	after := h.Read(a.written())
	assert.Contains(t, after, a.changed)
	assert.Equal(t, logs, accessLogs(after))
	if a.name == "convert" {
		assert.NotContains(t, after, "upstream pool")
		assert.Contains(t, h.Read("conf.d/upstream-pool.conf"), "upstream pool")
	}

	require.NoError(t, a.kind.apply(context.Background(), filepath.Base(a.written()), false))
	assert.Empty(t, accessLogs(h.Read(a.written())))
}

// Without detection nothing changes: an ordinary file is written, and a
// restricted log in it is refused as before, also when nginx.conf has it.
func TestActionsWithoutDetection(t *testing.T) {
	const log = "access_log logs/access.log main;"
	t.Run("restricted log", func(t *testing.T) {
		eachAction(t, log, func(t *testing.T, h inspect.Host, a action) {
			h.Write(a.kind.file, strings.Replace(appServer, "listen 8080;", "listen 8080;\n    "+log, 1))
			err := refused(t, h, a, "is in a protected location")
			assert.NotContains(t, err.Error(), turnOff)
		})
	})
	t.Run("ordinary", func(t *testing.T) {
		eachAction(t, log, func(t *testing.T, h inspect.Host, a action) {
			require.NoError(t, a.run(t, h))
			assert.Contains(t, h.Read(a.written()), a.changed)
		})
	})
}

// A copy that is not certainly a log of nginx.conf any more is refused, and the
// message says what helps.
func TestActionsRefuseACopyThatIsNotInEffect(t *testing.T) {
	const log = "access_log logs/access.log main;"
	for _, test := range []struct {
		name string
		// change is made once detection is on.
		change func(t *testing.T, h inspect.Host, a action)
		// refused is the log the message names when turning detection off
		// would help, and empty when it would not.
		refused string
	}{
		{"nginx.conf logs elsewhere now", func(_ *testing.T, h inspect.Host, _ action) {
			h.NginxConf("access_log logs/new.log main;", "access_log logs/new.log main;")
		}, "logs/access.log"},
		{"nginx.conf logs nothing now", func(_ *testing.T, h inspect.Host, _ action) {
			h.NginxConf("access_log off;", "access_log off;")
		}, "logs/access.log"},
		{"an included file cannot be read", func(_ *testing.T, h inspect.Host, _ action) {
			h.NginxConf(log+"\n    include conf.d/missing.conf;", log+"\n    include conf.d/missing.conf;")
		}, "logs/access.log"},
		{"nginx.conf cannot be read", func(t *testing.T, h inspect.Host, _ action) {
			require.NoError(t, os.Remove(h.Path("nginx.conf")))
		}, "logs/access.log"},
		{"an edited path", func(t *testing.T, h inspect.Host, a action) {
			require.NoError(t, a.kind.confirmed(strings.ReplaceAll(h.Read(a.kind.file), "    "+log, "    access_log logs/other.log main;")))
		}, ""},
		{"an edited path with its marker", func(t *testing.T, h inspect.Host, a action) {
			require.NoError(t, a.kind.confirmed(strings.ReplaceAll(h.Read(a.kind.file), log, "access_log logs/other.log main;")))
		}, "logs/other.log"},
		{"a marker typed by a person", func(t *testing.T, h inspect.Host, a action) {
			require.NoError(t, a.kind.confirmed(strings.Replace(h.Read(a.kind.file), "listen 8081;",
				"listen 8081;\n    # nginx-ui inspect: inherited, removed with inspection: access_log logs/typed.log main;\n    access_log logs/typed.log main;", 1)))
		}, "logs/typed.log"},
		{"a log of its own in a location", func(t *testing.T, h inspect.Host, a action) {
			require.NoError(t, a.kind.confirmed(h.Read(a.kind.file)+"server {\n    location / {\n        access_log logs/own.log main;\n    }\n}\n"))
		}, ""},
		{"another restricted directive", func(t *testing.T, h inspect.Host, a action) {
			require.NoError(t, a.kind.confirmed("js_import x.js;\n"+h.Read(a.kind.file)))
		}, ""},
		{"the file of another site", func(t *testing.T, h inspect.Host, a action) {
			const theirs = "access_log logs/their.log main;"
			other := filepath.Dir(a.kind.file) + "/other"
			h.NginxConf(theirs, theirs)
			h.Write(other, appServer)
			require.NoError(t, a.kind.apply(context.Background(), "other", true))
			h.NginxConf(log, log)
			h.Write(a.kind.file, h.Read(other))
		}, "logs/their.log"},
		{"one of two logs is gone from nginx.conf", func(t *testing.T, h inspect.Host, a action) {
			const second = log + "\n    access_log logs/second.log main;"
			require.NoError(t, a.kind.apply(context.Background(), "app", false))
			h.NginxConf(second, second)
			require.NoError(t, a.kind.apply(context.Background(), "app", true))
			h.NginxConf(log, log)
		}, "logs/second.log"},
	} {
		t.Run(test.name, func(t *testing.T) {
			run := onePath
			if test.name == "nginx.conf logs elsewhere now" {
				run = actions
			}
			forActions(t, run, log, func(t *testing.T, h inspect.Host, a action) {
				require.NoError(t, a.kind.apply(context.Background(), "app", true))
				test.change(t, h, a)
				message := "logs/"
				if test.refused != "" {
					message = turnOff
				} else if test.name == "another restricted directive" {
					message = "js_import"
				}
				err := refused(t, h, a, message)
				if test.refused == "" {
					assert.NotContains(t, err.Error(), turnOff)
					return
				}
				assert.Contains(t, err.Error(), "the log "+test.refused+" from")
				// A batch returns only the text of its errors.
				if coded, ok := errors.AsType[*cosy.Error](err); ok {
					assert.EqualValues(t, 40038, coded.Code)
				} else {
					assert.Contains(t, []string{"blocklist", "access list"}, a.name)
				}
			})
		})
	}
}

// Following the message works: off, the action, on again.
func TestTurningDetectionOffHelps(t *testing.T) {
	forActions(t, onePath, "access_log logs/old.log main;", func(t *testing.T, h inspect.Host, a action) {
		require.NoError(t, a.kind.apply(context.Background(), "app", true))
		h.NginxConf("access_log logs/new.log main;", "access_log logs/new.log main;")
		require.NoError(t, a.kind.apply(context.Background(), "app", false))
		require.NoError(t, a.run(t, h))
		require.NoError(t, a.kind.apply(context.Background(), "app", true))
		assert.Contains(t, h.Read(a.kind.file), "\n    access_log logs/new.log main;")
	})
}

// With nginx in a container the files Nginx UI reads may not be the ones nginx
// reads, so what looks like the log of nginx.conf is no proof.
func TestActionsRefuseTheCopyForAContainer(t *testing.T) {
	const log = "access_log logs/access.log main;"
	h := inspect.NewHost(t)
	h.NginxConf(log, log)
	h.Write(siteKind.file, appServer)
	require.NoError(t, inspect.ApplySite(context.Background(), "app", true))
	// A save reads the settings in the background.
	site.WaitForSync()
	settings.NginxSettings.ContainerName = "nginx"
	defer func() { settings.NginxSettings.ContainerName = "" }()
	require.Error(t, site.Duplicate("app", "copy"))
	assert.NoFileExists(t, h.Path("sites-available/copy"))
}

// What a person types is checked as before, with the copied log in effect too.
func TestEditorStillAsksForTheCopiedLog(t *testing.T) {
	const log = "access_log logs/access.log main;"
	h := inspect.NewHost(t)
	h.NginxConf(log, log)
	for _, kind := range []fileKind{siteKind, streamKind} {
		h.Write(kind.file, appServer)
		require.NoError(t, kind.apply(context.Background(), "app", true))
	}
	var restricted *config.RestrictedDirectiveError
	require.ErrorAs(t, site.Save(context.Background(), "app", h.Read(siteKind.file), true, 0, nil, ""), &restricted)
	require.ErrorAs(t, stream.Save(context.Background(), "app", h.Read(streamKind.file), true, nil, ""), &restricted)
}

// These actions move or link the file, or derive another one from it, and never
// were stopped by a copied log.
func TestActionsThatDoNotRewriteTheFile(t *testing.T) {
	const log = "access_log logs/access.log main;"
	ctx := context.Background()
	h := inspect.NewHost(t)
	h.NginxConf(log, log)
	logs := map[string][]string{}
	for _, kind := range []fileKind{siteKind, streamKind} {
		h.Write(kind.file, appServer)
		require.NoError(t, kind.apply(ctx, "app", true))
		logs[kind.name] = accessLogs(h.Read(kind.file))
	}
	require.NoError(t, site.EnableMaintenance(ctx, "app"))
	require.NoError(t, site.DisableMaintenance(ctx, "app"))
	require.NoError(t, site.Disable(ctx, "app"))
	require.NoError(t, site.Enable(ctx, "app"))
	require.NoError(t, site.Rename(ctx, "app", "renamed"))
	require.NoError(t, stream.Disable(ctx, "app"))
	require.NoError(t, stream.Enable(ctx, "app"))
	require.NoError(t, stream.Rename(ctx, "app", "renamed"))
	assert.Equal(t, logs["site"], accessLogs(h.Read("sites-available/renamed")))
	assert.Equal(t, logs["stream"], accessLogs(h.Read("streams-available/renamed")))
	require.NoError(t, inspect.ApplySite(ctx, "renamed", false))
	require.NoError(t, inspect.ApplyStream(ctx, "renamed", false))
}

// Even code that says it made the change itself gets no log past the check that
// was added, changed or moved with it.
func TestOwnEditAcceptsNoOtherLog(t *testing.T) {
	const (
		log = "access_log logs/access.log main;"
	)
	replace := func(old, new string, n int) func(string) string {
		return func(content string) string { return strings.Replace(content, old, new, n) }
	}
	for _, kind := range []fileKind{siteKind, streamKind} {
		t.Run(kind.name, func(t *testing.T) {
			save := func(content string) error {
				return site.Save(context.Background(), "app", content, true, 0, nil, "", site.OwnEdit())
			}
			if kind.name == "stream" {
				save = func(content string) error {
					return stream.Save(context.Background(), "app", content, true, nil, "", stream.OwnEdit())
				}
			}
			h := inspect.NewHost(t)
			h.NginxConf(log, log)
			h.Write(kind.file, appServer)
			require.NoError(t, kind.apply(context.Background(), "app", true))
			before := h.Read(kind.file)
			for name, edit := range map[string]func(string) string{
				"changed":             replace("    "+log, "    access_log logs/other.log main;", 1),
				"changed with marker": replace(log, "access_log logs/other.log main;", -1),
				"changed format":      replace("    "+log, "    access_log logs/access.log other;", 1),
				"added":               replace("listen 8080;", "listen 8080;\n    access_log logs/other.log main;", 1),
				"added with marker":   replace("listen 8080;", "listen 8080;\n    "+copyMarker+"access_log logs/other.log main;\n    access_log logs/other.log main;", 1),
				"the same log again":  replace("listen 8080;", "listen 8080;\n    "+log, 1),
				"moved to a location": replace("    "+log, "    location / {\n        "+log+"\n    }", 1),
				"another directive":   replace("listen 8080;", "listen 8080;\n    error_log logs/access.log;", 1),
				"a server moved ahead": func(content string) string {
					return "server {\n    " + log + "\n}\n" + strings.Replace(content, "    "+log+"\n", "", 1)
				},
			} {
				t.Run(name, func(t *testing.T) {
					content := edit(before)
					require.NotEqual(t, before, content)
					require.ErrorContains(t, save(content), "is in a protected location")
					assert.Equal(t, before, h.Read(kind.file))
				})
			}
			require.NoError(t, save(before+"# edited\n"))
		})
	}
}

// Only the copy itself may stay. The same line that a person put elsewhere is
// refused as without detection, and since turning detection off leaves it there,
// the message does not suggest that.
func TestActionsRefuseTheSameLineOfAPerson(t *testing.T) {
	const log = "access_log logs/access.log main;"
	own := map[string]string{
		"in a server":         "server {\n    listen 8082;\n    " + log + "\n}\n",
		"in a location":       "server {\n    listen 8082;\n    access_log off;\n    location / {\n        " + log + "\n    }\n}\n",
		"in an included file": "server {\n    listen 8082;\n    access_log off;\n    include conf.d/own.inc;\n}\n",
	}
	for name, server := range own {
		for _, changed := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/nginx.conf changed %t", name, changed), func(t *testing.T) {
				forActions(t, onePath, log, func(t *testing.T, h inspect.Host, a action) {
					require.NoError(t, a.kind.apply(context.Background(), "app", true))
					h.Write("conf.d/own.inc", log+"\n")
					h.Write(a.kind.file, h.Read(a.kind.file)+server)
					if changed {
						h.NginxConf("access_log logs/new.log main;", "access_log logs/new.log main;")
					}
					err := refused(t, h, a, "log path of access_log")
					assert.NotContains(t, err.Error(), turnOff)
				})
			})
		}
	}
}

// An action waits for a running save, whose files nginx may still refuse, and
// works on what that save leaves behind.
func TestActionsWaitForTheApplyLock(t *testing.T) {
	eachAction(t, "access_log logs/access.log main;", func(t *testing.T, h inspect.Host, a action) {
		require.NoError(t, a.kind.apply(context.Background(), "app", true))
		site.WaitForSync()
		stream.WaitForSync()
		release := config.LockApply()
		done := make(chan error, 1)
		go func() { done <- a.run(t, h) }()
		select {
		case err := <-done:
			release()
			t.Fatalf("the action did not wait: %v", err)
		case <-time.After(400 * time.Millisecond):
		}
		if a.file != "" {
			assert.NoFileExists(t, h.Path(a.file))
		}
		h.Write(a.kind.file, h.Read(a.kind.file)+"# saved meanwhile\n")
		release()
		require.NoError(t, <-done)
		assert.Contains(t, h.Read(a.written()), a.changed)
		assert.Contains(t, h.Read(a.written()), "# saved meanwhile")
	})
}

// A restricted statement that converting would move to the new group file is
// refused beside a copied log as well.
func TestConvertRefusesARestrictedServer(t *testing.T) {
	h := inspect.NewHost(t)
	h.NginxConf("access_log logs/access.log main;", "")
	h.Write(siteKind.file, appServer)
	h.Write(streamKind.file, "")
	require.NoError(t, siteKind.apply(context.Background(), "app", true))
	require.NoError(t, siteKind.confirmed(strings.Replace(h.Read(siteKind.file), "127.0.0.1:9002", "unix:/var/run/docker.sock", 1)))
	before := h.Read(siteKind.file)
	require.ErrorContains(t, convertUpstream(t, h), "container runtime")
	assert.Equal(t, before, h.Read(siteKind.file))
	assert.NoFileExists(t, h.Path("conf.d/upstream-pool.conf"))
}
