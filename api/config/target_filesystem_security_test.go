package config

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	internalconfig "github.com/0xJacky/Nginx-UI/internal/config"
	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/model"
	appsettings "github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
)

// remoteTargetBase holds the configuration of the stand-in SFTP target. It
// must not exist on the machine running the tests, so a check that wrongly
// looks at the local disk finds nothing there.
const remoteTargetBase = "/nginxui-remote-target-test"

var remoteConfDir = filepath.Join(remoteTargetBase, "etc", "nginx")

// setupRemoteConfigTarget runs the configuration API against a stand-in for
// an SFTP target. Its configuration directory holds an enabled site linked
// into sites-available, plus a symlinked file and a symlinked directory that
// lead out of it on the target only.
func setupRemoteConfigTarget(t *testing.T) configAuthFixture {
	t.Helper()
	if _, err := os.Lstat(remoteTargetBase); err == nil {
		t.Skip("the local disk holds the remote test path")
	}
	_, auth := setupConfigSecurityTest(t)
	if err := model.UseDB().AutoMigrate(&model.Site{}); err != nil {
		t.Fatal(err)
	}
	originalConfigDir := appsettings.NginxSettings.ConfigDir
	originalConfigPath := appsettings.NginxSettings.ConfigPath
	appsettings.NginxSettings.ConfigDir = remoteConfDir
	appsettings.NginxSettings.ConfigPath = filepath.Join(remoteConfDir, "nginx.conf")
	t.Cleanup(func() {
		appsettings.NginxSettings.ConfigDir = originalConfigDir
		appsettings.NginxSettings.ConfigPath = originalConfigPath
	})
	t.Cleanup(nginx.UseRootedTargetFilesystemForTesting(t.TempDir()))

	for _, dir := range []string{"sites-available", "sites-enabled", "conf.d", "ssl"} {
		mustRemoteMkdir(t, filepath.Join(remoteConfDir, dir))
	}
	mustRemoteMkdir(t, filepath.Join(remoteTargetBase, "etc", "cron.d"))
	mustRemoteWrite(t, "nginx.conf", "events {}\nhttp {\n    include conf.d/*.conf;\n    include sites-enabled/*;\n}\n")
	mustRemoteWrite(t, "sites-available/site", "server {\n    listen 443 ssl;\n    ssl_password_file "+
		filepath.Join(remoteConfDir, "ssl", "passwords.txt")+";\n}\n")
	mustRemoteWrite(t, "conf.d/gzip.conf", "gzip on;\n")
	mustRemoteWrite(t, "ssl/passwords.txt", "hunter2\n")
	mustRemoteWrite(t, "ssl/notes.txt", "notes\n")
	mustRemoteSymlink(t, filepath.Join(remoteConfDir, "sites-available", "site"), "sites-enabled/site")

	if err := nginx.WriteFile(remoteOutsideFile, []byte("ORIGINAL\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mustRemoteSymlink(t, remoteOutsideFile, "sites-enabled/escape")
	mustRemoteSymlink(t, filepath.Dir(remoteOutsideFile), "conf.d/outside")
	return auth
}

var remoteOutsideFile = filepath.Join(remoteTargetBase, "etc", "cron.d", "marker")

func mustRemoteMkdir(t *testing.T, dir string) {
	t.Helper()
	if err := nginx.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
}

func mustRemoteWrite(t *testing.T, name, content string) {
	t.Helper()
	if err := nginx.WriteFile(filepath.Join(remoteConfDir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func mustRemoteSymlink(t *testing.T, target, name string) {
	t.Helper()
	if err := nginx.Symlink(target, filepath.Join(remoteConfDir, name)); err != nil {
		t.Fatal(err)
	}
}

func remoteContent(t *testing.T, path string) string {
	t.Helper()
	content, err := nginx.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(content)
}

func remoteExists(t *testing.T, path string) bool {
	t.Helper()
	exists, err := nginx.EntryExists(path)
	if err != nil {
		t.Fatal(err)
	}
	return exists
}

// issueReadOnlyConfigServiceToken returns the headers of an api:read token
// and of an api:write token, which has full access.
func issueReadOnlyConfigServiceToken(t *testing.T) (readOnly, fullAccess map[string]string) {
	t.Helper()
	fullAccess = issueConfigServiceToken(t)
	_, token, err := internalmcp.CreateServiceToken("reader", []string{model.APITokenScopeRead}, nil, 2)
	if err != nil {
		t.Fatalf("failed to create service token: %v", err)
	}
	return map[string]string{"Authorization": "Bearer " + token}, fullAccess
}

func getConfig(t *testing.T, path string, headers map[string]string) (int, string) {
	t.Helper()
	recorder := performJSONRequest(t, newConfigMutationRouter(), http.MethodGet, "/config?path="+url.QueryEscape(path), nil, headers)
	return recorder.Code, recorder.Body.String()
}

// Every configuration route resolves paths on the SFTP target: a symlink
// there that leads out of the configuration directory is refused for reads,
// writes, deletes, renames and new directories, and the file it points to is
// left alone.
func TestConfigRoutesRefuseRemoteSymlinkEscape(t *testing.T) {
	auth := setupRemoteConfigTarget(t)
	headers := map[string]string{"Authorization": auth.plainToken}
	router := newConfigMutationRouter()
	notUnderConfDirScope, notUnderConfDirCode := mustCosyErrorMeta(t, internalconfig.ErrPathIsNotUnderTheNginxConfDir)

	if code, body := getConfig(t, "sites-enabled/escape", headers); code == http.StatusOK || strings.Contains(body, "ORIGINAL") {
		t.Fatalf("read through a remote escape: %d %s", code, body)
	}
	if code, body := getConfig(t, filepath.Join(remoteConfDir, "conf.d", "outside", "marker"), headers); code == http.StatusOK || strings.Contains(body, "ORIGINAL") {
		t.Fatalf("absolute read through a remote escape: %d %s", code, body)
	}

	content := "server { listen 8080; }\n"
	for name, request := range map[string]struct {
		path string
		body gin.H
	}{
		"add over the link":    {"/configs", gin.H{"base_dir": "sites-enabled", "name": "escape", "content": content, "overwrite": true}},
		"add into linked dir":  {"/configs", gin.H{"base_dir": "conf.d/outside", "name": "new.conf", "content": content}},
		"modify the link":      {"/config", gin.H{"path": "sites-enabled/escape", "content": content}},
		"delete in linked dir": {"/config_delete", gin.H{"base_path": "conf.d/outside", "name": "marker"}},
		"rename out":           {"/config_rename", gin.H{"base_path": "conf.d/outside", "orig_name": "marker", "new_name": "moved"}},
		"rename in":            {"/config_rename", gin.H{"base_path": "conf.d", "orig_name": "gzip.conf", "new_name": "outside/gzip.conf"}},
		"mkdir in linked dir":  {"/config_mkdir", gin.H{"base_path": "conf.d/outside", "folder_name": "new-dir"}},
	} {
		recorder := performJSONRequest(t, router, http.MethodPost, request.path, request.body, headers)
		var response cosyErrorResponse
		_ = json.Unmarshal(recorder.Body.Bytes(), &response)
		if recorder.Code == http.StatusOK || response.Scope != notUnderConfDirScope || response.Code != notUnderConfDirCode {
			t.Errorf("%s was not refused as outside the configuration directory: %d %s", name, recorder.Code, recorder.Body.String())
		}
	}

	if got := remoteContent(t, remoteOutsideFile); got != "ORIGINAL\n" {
		t.Fatalf("outside file changed: %q", got)
	}
	outsideDir := filepath.Dir(remoteOutsideFile)
	for _, name := range []string{"new.conf", "moved", "gzip.conf", "new-dir"} {
		if remoteExists(t, filepath.Join(outsideDir, name)) {
			t.Fatalf("%s was created outside the configuration directory", name)
		}
	}
	if !remoteExists(t, filepath.Join(remoteConfDir, "conf.d", "gzip.conf")) {
		t.Fatal("the rename source was moved")
	}
}

// Symlinks that stay in the configuration directory keep working, and every
// route acts on the target.
func TestConfigRoutesFollowRemoteInRootSymlinks(t *testing.T) {
	auth := setupRemoteConfigTarget(t)
	headers := map[string]string{"Authorization": auth.plainToken}
	router := newConfigMutationRouter()

	if code, body := getConfig(t, "sites-enabled/site", headers); code != http.StatusOK || !strings.Contains(body, "ssl_password_file") {
		t.Fatalf("read of an enabled site: %d %s", code, body)
	}

	content := "server {\n    listen 8443 ssl;\n}\n"
	steps := []struct {
		name, path string
		body       gin.H
	}{
		{"modify enabled site", "/config", gin.H{"path": "sites-enabled/site", "content": content}},
		{"add", "/configs", gin.H{"base_dir": "conf.d", "name": "app.conf", "content": "gzip off;\n"}},
		{"mkdir", "/config_mkdir", gin.H{"base_path": "conf.d", "folder_name": "snippets"}},
		{"rename", "/config_rename", gin.H{"base_path": "conf.d", "orig_name": "app.conf", "new_name": "renamed.conf"}},
		{"delete", "/config_delete", gin.H{"base_path": "conf.d", "name": "renamed.conf"}},
	}
	for _, step := range steps {
		recorder := performJSONRequest(t, router, http.MethodPost, step.path, step.body, headers)
		if recorder.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", step.name, recorder.Code, recorder.Body.String())
		}
	}

	if got := remoteContent(t, filepath.Join(remoteConfDir, "sites-available", "site")); got != content {
		t.Fatalf("enabled site was not saved through its link: %q", got)
	}
	if !remoteExists(t, filepath.Join(remoteConfDir, "conf.d", "snippets")) {
		t.Fatal("directory was not created on the target")
	}
	for _, name := range []string{"app.conf", "renamed.conf"} {
		if remoteExists(t, filepath.Join(remoteConfDir, "conf.d", name)) {
			t.Fatalf("%s is still on the target", name)
		}
	}
}

// A read-only token is refused a file the target's configuration names in a
// secret directive, while a full-access token still reads it. The history
// route applies the same classification through config.SecretBackupRedactor,
// which internal/config tests against the target.
func TestReadOnlyTokenCannotReadRemoteReferencedSecret(t *testing.T) {
	setupRemoteConfigTarget(t)
	readOnly, fullAccess := issueReadOnlyConfigServiceToken(t)

	if code, body := getConfig(t, "ssl/passwords.txt", readOnly); code != http.StatusForbidden || strings.Contains(body, "hunter2") {
		t.Fatalf("read-only token read a referenced secret: %d %s", code, body)
	}
	if code, body := getConfig(t, "ssl/notes.txt", readOnly); code != http.StatusOK || !strings.Contains(body, "notes") {
		t.Fatalf("read-only token was refused an ordinary file: %d %s", code, body)
	}
	if code, body := getConfig(t, "ssl/passwords.txt", fullAccess); code != http.StatusOK || !strings.Contains(body, "hunter2") {
		t.Fatalf("full-access read of the secret: %d %s", code, body)
	}
}

// When the target cannot be scanned, a read-only token is refused every file,
// configuration included; full-access reads still work.
func TestReadOnlyTokenRefusedWhenRemoteScanFails(t *testing.T) {
	setupRemoteConfigTarget(t)
	readOnly, fullAccess := issueReadOnlyConfigServiceToken(t)
	t.Cleanup(nginx.FailTargetFilesystemForTesting(func(op, path string) error {
		if op == "ReadDir" && path == filepath.Join(remoteConfDir, "sites-available") {
			return errors.New("connection lost")
		}
		return nil
	}))

	for _, path := range []string{"ssl/notes.txt", "conf.d/gzip.conf"} {
		if code, body := getConfig(t, path, readOnly); code != http.StatusForbidden || strings.Contains(body, "notes") || strings.Contains(body, "gzip on") {
			t.Fatalf("read-only token read %s after a failed scan: %d %s", path, code, body)
		}
	}
	if code, body := getConfig(t, "ssl/notes.txt", fullAccess); code != http.StatusOK || !strings.Contains(body, "notes") {
		t.Fatalf("full-access read after a failed scan: %d %s", code, body)
	}
}
