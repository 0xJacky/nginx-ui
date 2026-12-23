package config

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	internalconfig "github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/internal/testdb"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	appsettings "github.com/0xJacky/Nginx-UI/settings"
	mcpgo "github.com/mark3labs/mcp-go/mcp"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// remoteTargetBase holds the configuration of the stand-in SFTP target. It
// must not exist on the machine running the tests, so a tool that wrongly
// uses the local disk finds nothing there.
const remoteTargetBase = "/nginxui-remote-target-test"

var (
	remoteConfDir     = filepath.Join(remoteTargetBase, "etc", "nginx")
	remoteOutsideFile = filepath.Join(remoteTargetBase, "etc", "cron.d", "marker")
)

// setupMCPRemoteTarget runs the MCP configuration tools against a stand-in
// for an SFTP target, with an enabled site linked into sites-available and a
// symlinked file and directory that lead out of the configuration directory
// on the target only.
func setupMCPRemoteTarget(t *testing.T) {
	t.Helper()
	if _, err := os.Lstat(remoteTargetBase); err == nil {
		t.Skip("the local disk holds the remote test path")
	}
	previous := *appsettings.NginxSettings
	appsettings.NginxSettings.ConfigDir = remoteConfDir
	appsettings.NginxSettings.ConfigPath = filepath.Join(remoteConfDir, "nginx.conf")
	appsettings.NginxSettings.TestConfigCmd = "true"
	appsettings.NginxSettings.ReloadCmd = "true"
	appsettings.NginxSettings.RestartCmd = "true"
	t.Cleanup(func() { *appsettings.NginxSettings = previous })
	useMCPTestDB(t)

	t.Cleanup(nginx.UseRootedTargetFilesystemForTesting(t.TempDir()))
	for _, dir := range []string{"sites-available", "sites-enabled", "conf.d", "ssl"} {
		mustRemote(t, nginx.MkdirAll(filepath.Join(remoteConfDir, dir), 0o755))
	}
	mustRemote(t, nginx.MkdirAll(filepath.Dir(remoteOutsideFile), 0o755))
	writeRemote(t, "nginx.conf", "events {}\nhttp {\n    include conf.d/*.conf;\n    include sites-enabled/*;\n}\n")
	writeRemote(t, "sites-available/site", "server {\n    listen 443 ssl;\n    ssl_password_file "+
		filepath.Join(remoteConfDir, "ssl", "passwords.txt")+";\n}\n")
	writeRemote(t, "sites-available/other", "server { listen 8081; }\n")
	writeRemote(t, "ssl/passwords.txt", "hunter2\n")
	mustRemote(t, nginx.Symlink(filepath.Join(remoteConfDir, "sites-available", "site"), filepath.Join(remoteConfDir, "sites-enabled", "site")))
	mustRemote(t, nginx.WriteFile(remoteOutsideFile, []byte("ORIGINAL\n"), 0o644))
	mustRemote(t, nginx.Symlink(remoteOutsideFile, filepath.Join(remoteConfDir, "sites-enabled", "escape")))
	mustRemote(t, nginx.Symlink(filepath.Dir(remoteOutsideFile), filepath.Join(remoteConfDir, "conf.d", "outside")))
}

func useMCPTestDB(t *testing.T) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(testdb.DSN(t)), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.Config{}, &model.ConfigBackup{}, &model.LLMSession{}, &model.Site{}); err != nil {
		t.Fatal(err)
	}
	model.Use(db)
	query.Use(db)
	query.SetDefault(db)
}

func mustRemote(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func writeRemote(t *testing.T, name, content string) {
	t.Helper()
	mustRemote(t, nginx.WriteFile(filepath.Join(remoteConfDir, name), []byte(content), 0o644))
}

func readRemote(t *testing.T, path string) string {
	t.Helper()
	content, err := nginx.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(content)
}

func callTool(ctx context.Context, handler func(context.Context, mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error), args map[string]any) (string, error) {
	result, err := handler(ctx, mcpgo.CallToolRequest{Params: mcpgo.CallToolParams{Arguments: args}})
	if err != nil {
		return "", err
	}
	var text strings.Builder
	for _, content := range result.Content {
		if textContent, ok := content.(mcpgo.TextContent); ok {
			text.WriteString(textContent.Text)
		}
	}
	return text.String(), nil
}

// The MCP configuration tools read, write, rename, link and create
// directories on the target rather than on nginx-ui's own disk.
func TestMCPConfigToolsOperateOnTheTarget(t *testing.T) {
	setupMCPRemoteTarget(t)
	ctx := context.Background()

	steps := []struct {
		name    string
		handler func(context.Context, mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error)
		args    map[string]any
	}{
		{"add", handleNginxConfigAdd, map[string]any{"base_dir": "conf.d", "name": "app.conf", "content": "gzip on;\n"}},
		{"modify", handleNginxConfigModify, map[string]any{"relative_path": "conf.d/app.conf", "content": "gzip off;\n"}},
		{"mkdir", handleNginxConfigMkdir, map[string]any{"base_path": "conf.d", "folder_name": "snippets"}},
		{"rename", handleNginxConfigRename, map[string]any{"base_path": "conf.d", "orig_name": "app.conf", "new_name": "renamed.conf"}},
		{"enable", handleNginxConfigEnable, map[string]any{"name": "other"}},
		{"modify through enabled link", handleNginxConfigModify, map[string]any{"relative_path": "sites-enabled/site", "content": "server { listen 8443; }\n"}},
	}
	for _, step := range steps {
		if _, err := callTool(ctx, step.handler, step.args); err != nil {
			t.Fatalf("%s: %v", step.name, err)
		}
	}

	if got := readRemote(t, filepath.Join(remoteConfDir, "conf.d", "renamed.conf")); got != "gzip off;\n" {
		t.Fatalf("renamed file holds %q", got)
	}
	if info, err := nginx.Stat(filepath.Join(remoteConfDir, "conf.d", "snippets")); err != nil || !info.IsDir() {
		t.Fatalf("directory was not created on the target: %v", err)
	}
	if target, err := nginx.Readlink(filepath.Join(remoteConfDir, "sites-enabled", "other")); err != nil ||
		target != filepath.Join(remoteConfDir, "sites-available", "other") {
		t.Fatalf("enabled link points to %q (%v)", target, err)
	}
	if got := readRemote(t, filepath.Join(remoteConfDir, "sites-available", "site")); got != "server { listen 8443; }\n" {
		t.Fatalf("enabled site was not saved through its link: %q", got)
	}
	if _, err := os.Lstat(remoteConfDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a tool wrote to the local disk: %v", err)
	}

	got, err := callTool(ctx, handleNginxConfigGet, map[string]any{"relative_path": "sites-enabled/site"})
	if err != nil || !strings.Contains(got, "listen 8443") {
		t.Fatalf("get of an enabled site: %q (%v)", got, err)
	}
}

// A symlink on the target that leads out of the configuration directory is
// refused by every MCP configuration tool.
func TestMCPConfigToolsRefuseRemoteSymlinkEscape(t *testing.T) {
	setupMCPRemoteTarget(t)
	ctx := context.Background()
	content := "server { listen 8080; }\n"

	for name, step := range map[string]struct {
		handler func(context.Context, mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error)
		args    map[string]any
	}{
		"get":                 {handleNginxConfigGet, map[string]any{"relative_path": "sites-enabled/escape"}},
		"add over the link":   {handleNginxConfigAdd, map[string]any{"base_dir": "sites-enabled", "name": "escape", "content": content, "overwrite": true}},
		"add into linked dir": {handleNginxConfigAdd, map[string]any{"base_dir": "conf.d/outside", "name": "new.conf", "content": content}},
		"modify":              {handleNginxConfigModify, map[string]any{"relative_path": "sites-enabled/escape", "content": content}},
		"rename out":          {handleNginxConfigRename, map[string]any{"base_path": "conf.d/outside", "orig_name": "marker", "new_name": "moved"}},
		"mkdir":               {handleNginxConfigMkdir, map[string]any{"base_path": "conf.d/outside", "folder_name": "new-dir"}},
		"enable from outside": {handleNginxConfigEnable, map[string]any{"base_dir": "conf.d/outside", "name": "marker"}},
	} {
		if got, err := callTool(ctx, step.handler, step.args); err == nil {
			t.Errorf("%s was accepted: %s", name, got)
		} else if strings.Contains(got, "ORIGINAL") {
			t.Errorf("%s returned the outside file", name)
		}
	}
	if got := readRemote(t, remoteOutsideFile); got != "ORIGINAL\n" {
		t.Fatalf("outside file changed: %q", got)
	}
	for _, name := range []string{"new.conf", "moved", "new-dir"} {
		if exists, _ := nginx.EntryExists(filepath.Join(filepath.Dir(remoteOutsideFile), name)); exists {
			t.Fatalf("%s was created outside the configuration directory", name)
		}
	}
}

// Read-only MCP tokens are refused a file the target's configuration names in
// a secret directive, and its history is redacted for them.
func TestMCPReadOnlyConfigReadsWithholdRemoteReferencedSecret(t *testing.T) {
	setupMCPRemoteTarget(t)
	secret := filepath.Join(remoteConfDir, "ssl", "passwords.txt")
	readOnly := mcp.WithReadOnlyServiceToken(context.Background())

	if _, err := callTool(readOnly, handleNginxConfigGet, map[string]any{"relative_path": "ssl/passwords.txt"}); !errors.Is(err, internalconfig.ErrSecretFileHiddenFromReadOnly) {
		t.Fatalf("read-only get of a referenced secret: %v", err)
	}
	if got, err := callTool(context.Background(), handleNginxConfigGet, map[string]any{"relative_path": "ssl/passwords.txt"}); err != nil || !strings.Contains(got, "hunter2") {
		t.Fatalf("full-access get of the secret: %q (%v)", got, err)
	}

	mustRemote(t, query.ConfigBackup.Create(&model.ConfigBackup{Name: "passwords.txt", FilePath: secret, Content: "hunter1\n"}))
	got, err := callTool(readOnly, handleNginxConfigHistory, map[string]any{"filepath": secret})
	if err != nil || strings.Contains(got, "hunter1") || !strings.Contains(got, appsettings.RedactedSensitiveValue) {
		t.Fatalf("read-only history of a referenced secret: %q (%v)", got, err)
	}
}

// On a local target, and on a mounted host directory, an enabled site linked
// into sites-available is read and saved through its link, while a link out
// of the configuration directory is refused. Enabling and saving run nginx,
// which a mounted target reaches over SSH, so they are exercised locally.
func TestMCPConfigToolsOnLocalAndMountedTargets(t *testing.T) {
	for name, mode := range map[string]struct {
		hostMode, accessMode string
		runsNginx            bool
	}{
		"local":   {runsNginx: true},
		"mounted": {hostMode: appsettings.HostModeSSH, accessMode: appsettings.HostAccessModeMounted},
	} {
		t.Run(name, func(t *testing.T) {
			previous := *appsettings.NginxSettings
			t.Cleanup(func() { *appsettings.NginxSettings = previous })
			base, err := filepath.EvalSymlinks(t.TempDir())
			mustRemote(t, err)
			confDir := filepath.Join(base, "etc", "nginx")
			outside := filepath.Join(base, "etc", "cron.d", "marker")
			appsettings.NginxSettings.ContainerName = ""
			appsettings.NginxSettings.HostMode = mode.hostMode
			appsettings.NginxSettings.HostAccessMode = mode.accessMode
			appsettings.NginxSettings.ConfigDir = confDir
			appsettings.NginxSettings.ConfigPath = filepath.Join(confDir, "nginx.conf")
			appsettings.NginxSettings.TestConfigCmd = "true"
			appsettings.NginxSettings.ReloadCmd = "true"
			appsettings.NginxSettings.RestartCmd = "true"
			useMCPTestDB(t)

			for _, dir := range []string{"sites-available", "sites-enabled"} {
				mustRemote(t, os.MkdirAll(filepath.Join(confDir, dir), 0o755))
			}
			mustRemote(t, os.MkdirAll(filepath.Dir(outside), 0o755))
			mustRemote(t, os.WriteFile(filepath.Join(confDir, "nginx.conf"), []byte("events {}\nhttp {\n    include sites-enabled/*;\n}\n"), 0o644))
			site := filepath.Join(confDir, "sites-available", "site")
			mustRemote(t, os.WriteFile(site, []byte("server { listen 80; }\n"), 0o644))
			mustRemote(t, os.WriteFile(filepath.Join(confDir, "sites-available", "other"), []byte("server { listen 8081; }\n"), 0o644))
			mustRemote(t, os.WriteFile(outside, []byte("ORIGINAL\n"), 0o644))
			mustRemote(t, os.Symlink("../sites-available/site", filepath.Join(confDir, "sites-enabled", "site")))
			mustRemote(t, os.Symlink(outside, filepath.Join(confDir, "sites-enabled", "escape")))
			ctx := context.Background()

			got, err := callTool(ctx, handleNginxConfigGet, map[string]any{"relative_path": "sites-enabled/site"})
			if err != nil || !strings.Contains(got, "listen 80") {
				t.Fatalf("get of an enabled site: %q (%v)", got, err)
			}
			if got, err := callTool(ctx, handleNginxConfigGet, map[string]any{"relative_path": "sites-enabled/escape"}); err == nil || strings.Contains(got, "ORIGINAL") {
				t.Fatalf("get through an escaping link was accepted: %q", got)
			}
			if !mode.runsNginx {
				return
			}

			if _, err := callTool(ctx, handleNginxConfigModify, map[string]any{"relative_path": "sites-enabled/site", "content": "server { listen 8443; }\n"}); err != nil {
				t.Fatalf("modify through an enabled link: %v", err)
			}
			if content, err := os.ReadFile(site); err != nil || string(content) != "server { listen 8443; }\n" {
				t.Fatalf("enabled site was not saved through its link: %q (%v)", content, err)
			}
			if _, err := callTool(ctx, handleNginxConfigEnable, map[string]any{"name": "other"}); err != nil {
				t.Fatalf("enable: %v", err)
			}
			if target, err := os.Readlink(filepath.Join(confDir, "sites-enabled", "other")); err != nil ||
				target != filepath.Join(confDir, "sites-available", "other") {
				t.Fatalf("enabled link points to %q (%v)", target, err)
			}
			if _, err := callTool(ctx, handleNginxConfigModify, map[string]any{"relative_path": "sites-enabled/escape", "content": "x\n"}); err == nil {
				t.Fatal("modify through an escaping link was accepted")
			}
			if content, _ := os.ReadFile(outside); string(content) != "ORIGINAL\n" {
				t.Fatalf("outside file changed: %q", content)
			}
		})
	}
}

// Read-only MCP tokens are refused a log below the configuration directory,
// whose lines can hold credentials.
func TestMCPReadOnlyConfigReadsWithholdLogs(t *testing.T) {
	setupMCPRemoteTarget(t)
	mustRemote(t, nginx.WriteFile(filepath.Join(remoteConfDir, "access.log"), []byte("entry"), 0o600))
	arguments := map[string]any{"relative_path": "access.log"}

	readOnly := mcp.WithReadOnlyServiceToken(context.Background())
	if _, err := callTool(readOnly, handleNginxConfigGet, arguments); !errors.Is(err, internalconfig.ErrSecretFileHiddenFromReadOnly) {
		t.Fatalf("read-only get of a log: %v", err)
	}
	if got, err := callTool(context.Background(), handleNginxConfigGet, arguments); err != nil || !strings.Contains(got, "entry") {
		t.Fatalf("full-access get of a log: %q (%v)", got, err)
	}
}
