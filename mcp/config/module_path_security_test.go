package config

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	internalconfig "github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/internal/testdb"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	appsettings "github.com/0xJacky/Nginx-UI/settings"
	mcpgo "github.com/mark3labs/mcp-go/mcp"
	"github.com/uozi-tech/cosy"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// setupMCPModulesLayout puts the nginx modules directory inside the config
// directory, the layout of a build whose prefix is the config directory and
// that sets no --modules-path. There nothing but the modules check keeps a
// write out of it.
func setupMCPModulesLayout(t *testing.T) (confDir, modulesDir string) {
	t.Helper()
	confDir = setupMCPConfigValidationTest(t)
	modulesDir = filepath.Join(confDir, "modules")
	if err := os.MkdirAll(modulesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(modulesDir, "ngx_stream_module.so"), []byte("\x7fELF synthetic"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(internalconfig.SetNginxPathLayoutForTesting(confDir, modulesDir))
	return confDir, modulesDir
}

func callMCPTool(handler func(context.Context, mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error), args map[string]any) error {
	_, err := handler(context.Background(), mcpgo.CallToolRequest{Params: mcpgo.CallToolParams{Arguments: args}})
	return err
}

func requireMCPCosyError(t *testing.T, err error, want error) {
	t.Helper()
	got, ok := errors.AsType[*cosy.Error](err)
	if !ok {
		t.Fatalf("expected cosy error, got %v", err)
	}
	wantErr, _ := errors.AsType[*cosy.Error](want)
	if got.Scope != wantErr.Scope || got.Code != wantErr.Code {
		t.Fatalf("expected %s:%d, got %s:%d %v", wantErr.Scope, wantErr.Code, got.Scope, got.Code, got.Params)
	}
}

// requireMCPPathError checks that a tool refused a statement for its path and
// says so: the text names the directive and the path.
func requireMCPPathError(t *testing.T, err error, want error, directive, path string) {
	t.Helper()
	requireMCPCosyError(t, err, want)
	got, _ := errors.AsType[*cosy.Error](err)
	if !slices.Equal(got.Params, []string{directive, path}) {
		t.Fatalf("expected params [%q %q], got %q", directive, path, got.Params)
	}
	if text := err.Error(); !strings.Contains(text, directive) || !strings.Contains(text, path) || !strings.Contains(text, "path") {
		t.Fatalf("the message must name the directive and the path, got %q", text)
	}
}

// An mcp:write token can never pass the step-up, so it must not load a file
// from outside the modules directory, nor stage one inside it.
func TestMCPConfigToolsRejectLoadModuleOutsideModulesDir(t *testing.T) {
	confDir, modulesDir := setupMCPModulesLayout(t)
	staged := filepath.Join(confDir, "staged", "0000000001")
	if err := os.MkdirAll(filepath.Dir(staged), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(staged, []byte("\x7fELF synthetic"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(confDir, "nginx.conf"), []byte("events {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	for name, tc := range map[string]struct {
		directive, path string
		want            error
	}{
		"reported path":    {"load_module", "/etc/nginx/staged/0000000001", internalconfig.ErrConfigModulePathNotTrusted},
		"staged file":      {"load_module", staged, internalconfig.ErrConfigModulePathNotTrusted},
		"dotdot escape":    {"load_module", "modules/../staged/0000000001", internalconfig.ErrConfigModulePathNotTrusted},
		"temp path staged": {"client_body_temp_path", modulesDir, internalconfig.ErrConfigWritePathProtected},
		"access log":       {"access_log", modulesDir + "/x.so", internalconfig.ErrConfigLogPathProtected},
	} {
		t.Run(name, func(t *testing.T) {
			content := tc.directive + " " + tc.path + ";\nevents {}\n"
			if tc.directive != "load_module" {
				content = "http { " + tc.directive + " " + tc.path + "; }\n"
			}
			requireMCPPathError(t, callMCPTool(handleNginxConfigAdd, map[string]any{
				"name": "app.conf", "content": content,
			}), tc.want, tc.directive, tc.path)
			requireMCPPathError(t, callMCPTool(handleNginxConfigModify, map[string]any{
				"relative_path": "nginx.conf", "content": content,
			}), tc.want, tc.directive, tc.path)
		})
	}
}

func TestMCPConfigToolsRefuseWritesIntoModulesDir(t *testing.T) {
	confDir, modulesDir := setupMCPModulesLayout(t)
	if err := os.WriteFile(filepath.Join(confDir, "app.conf"), []byte("events {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(confDir, "snippets"), 0o755); err != nil {
		t.Fatal(err)
	}

	requireMCPCosyError(t, callMCPTool(handleNginxConfigAdd, map[string]any{
		"base_dir": "modules", "name": "x.conf", "content": "events {}\n",
	}), internalconfig.ErrPathInNginxModulesDir)
	requireMCPCosyError(t, callMCPTool(handleNginxConfigRename, map[string]any{
		"base_path": "", "orig_name": "app.conf", "new_name": "modules/app.conf",
	}), internalconfig.ErrPathInNginxModulesDir)
	requireMCPCosyError(t, callMCPTool(handleNginxConfigRename, map[string]any{
		"base_path": "", "orig_name": "snippets", "new_name": "modules/snippets",
	}), internalconfig.ErrPathInNginxModulesDir)
	requireMCPCosyError(t, callMCPTool(handleNginxConfigMkdir, map[string]any{
		"base_path": "modules", "folder_name": "sub",
	}), internalconfig.ErrPathInNginxModulesDir)

	for _, path := range []string{
		filepath.Join(modulesDir, "x.conf"),
		filepath.Join(modulesDir, "app.conf"),
		filepath.Join(modulesDir, "snippets"),
		filepath.Join(modulesDir, "sub"),
	} {
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s was created: %v", path, err)
		}
	}
}

// OpenSSL engines and "master_process off" need the step-up, which an MCP
// token never has.
func TestMCPConfigToolsRejectEnginesAndMasterProcessOff(t *testing.T) {
	setupMCPModulesLayout(t)
	for content, param := range map[string]string{
		"ssl_engine pkcs11;\nevents {}\n":                                        "ssl_engine",
		"events {}\nhttp { server { ssl_certificate_key engine:pkcs11:id; } }\n": "ssl_certificate_key",
		"master_process off;\nevents {}\n":                                       "master_process",
	} {
		requireMCPRestrictedDirectiveError(t, callMCPTool(handleNginxConfigAdd, map[string]any{
			"name": "app.conf", "content": content,
		}), param)
	}
}

// An mcp:write token keeps editing configurations that load installed
// modules: they need no step-up.
func TestMCPConfigToolsKeepLoadingInstalledModules(t *testing.T) {
	confDir, _ := setupMCPModulesLayout(t)
	db, err := gorm.Open(sqlite.Open(testdb.DSN(t)), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.Site{}, &model.Ingress{}, &model.Config{}, &model.ConfigBackup{}, &model.LLMSession{}); err != nil {
		t.Fatal(err)
	}
	model.Use(db)
	query.SetDefault(db)

	previous := *appsettings.NginxSettings
	appsettings.NginxSettings.TestConfigCmd = "true"
	appsettings.NginxSettings.ReloadCmd = "true"
	appsettings.NginxSettings.RestartCmd = "true"
	t.Cleanup(func() { *appsettings.NginxSettings = previous })

	content := "load_module modules/ngx_stream_module.so;\nevents {}\nhttp {\n    access_log /var/log/nginx/access.log;\n}\n"
	if err := callMCPTool(handleNginxConfigAdd, map[string]any{"name": "app.conf", "content": content}); err != nil {
		t.Fatalf("add with an installed module rejected: %v", err)
	}
	if written, err := os.ReadFile(filepath.Join(confDir, "app.conf")); err != nil || string(written) != content {
		t.Fatalf("expected app.conf to be written, got %q (%v)", written, err)
	}

	if err := os.WriteFile(filepath.Join(confDir, "nginx.conf"), []byte("events {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := callMCPTool(handleNginxConfigModify, map[string]any{"relative_path": "nginx.conf", "content": content}); err != nil {
		t.Fatalf("modify with an installed module rejected: %v", err)
	}
	if written, err := os.ReadFile(filepath.Join(confDir, "nginx.conf")); err != nil || string(written) != content {
		t.Fatalf("expected nginx.conf to be modified, got %q (%v)", written, err)
	}
}

// An mcp:write token cannot have nginx write configuration either: a log in
// the config directory, or an include of a directory nginx writes to, needs
// the step-up it never has.
func TestMCPConfigToolsRejectNginxWritesIntoConfigDir(t *testing.T) {
	confDir, _ := setupMCPModulesLayout(t)
	logs := t.TempDir()
	target := filepath.Join(confDir, "modules-enabled", "zz-stage.conf")
	pattern := filepath.Join(logs, "stage*.conf")
	for _, tc := range []struct {
		content, directive, path string
		want                     error
	}{
		{"http { log_format stage 'load_module $request_body_file;'; server { client_body_in_file_only on; access_log " + target + " stage; } }\n",
			"access_log", target, internalconfig.ErrConfigLogPathProtected},
		{"include " + pattern + ";\nevents {}\n", "include", pattern, internalconfig.ErrConfigIncludePathNotTrusted},
	} {
		requireMCPPathError(t, callMCPTool(handleNginxConfigAdd, map[string]any{
			"name": "app.conf", "content": tc.content,
		}), tc.want, tc.directive, tc.path)
	}
}

// A rename may not move a directory that holds the modules directory, nor
// put something in its place.
func TestMCPConfigRenameRefusesModulesDirAncestors(t *testing.T) {
	confDir := setupMCPConfigValidationTest(t)
	modulesDir := filepath.Join(confDir, "lib", "nginx", "modules")
	if err := os.MkdirAll(modulesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(internalconfig.SetNginxPathLayoutForTesting(confDir, modulesDir))
	if err := os.MkdirAll(filepath.Join(confDir, "snippets"), 0o755); err != nil {
		t.Fatal(err)
	}

	requireMCPCosyError(t, callMCPTool(handleNginxConfigRename, map[string]any{
		"base_path": "", "orig_name": "lib", "new_name": "lib-old",
	}), internalconfig.ErrPathHoldsNginxModulesDir)
	requireMCPCosyError(t, callMCPTool(handleNginxConfigRename, map[string]any{
		"base_path": "lib", "orig_name": "nginx", "new_name": "nginx-old",
	}), internalconfig.ErrPathHoldsNginxModulesDir)
	requireMCPCosyError(t, callMCPTool(handleNginxConfigRename, map[string]any{
		"base_path": "", "orig_name": "snippets", "new_name": "lib",
	}), internalconfig.ErrPathHoldsNginxModulesDir)
	if _, err := os.Stat(modulesDir); err != nil {
		t.Fatalf("modules directory moved: %v", err)
	}
	if _, err := os.Stat(filepath.Join(confDir, "lib-old")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("lib was renamed: %v", err)
	}
}

// A rename keeps the file name rules of the other write tools: a
// configuration file cannot take an extension they refuse.
func TestMCPConfigRenameRefusesDisallowedFilenames(t *testing.T) {
	confDir := setupMCPConfigValidationTest(t)
	source := filepath.Join(confDir, "conf.d", "app.conf")
	if err := os.MkdirAll(filepath.Dir(source), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(source, []byte("# app\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, name := range []string{"app.html", "app.sh", "app.so"} {
		requireMCPCosyError(t, callMCPTool(handleNginxConfigRename, map[string]any{
			"base_path": "conf.d", "orig_name": "app.conf", "new_name": name,
		}), internalconfig.ErrConfigFilenameNotAllowed)
		if _, err := os.Stat(filepath.Join(confDir, "conf.d", name)); !os.IsNotExist(err) {
			t.Fatalf("%s was created: %v", name, err)
		}
	}
	if _, err := os.Stat(source); err != nil {
		t.Fatalf("source was moved: %v", err)
	}
}
