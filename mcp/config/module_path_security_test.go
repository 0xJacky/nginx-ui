package config

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	internalconfig "github.com/0xJacky/Nginx-UI/internal/config"
	mcpgo "github.com/mark3labs/mcp-go/mcp"
	"github.com/uozi-tech/cosy"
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

	for name, content := range map[string]string{
		"reported path":    "load_module /etc/nginx/staged/0000000001;\nevents {}\n",
		"staged file":      "load_module " + staged + ";\nevents {}\n",
		"dotdot escape":    "load_module modules/../staged/0000000001;\nevents {}\n",
		"temp path staged": "http { client_body_temp_path " + modulesDir + "; }\n",
		"access log":       "http { access_log " + modulesDir + "/x.so; }\n",
	} {
		t.Run(name, func(t *testing.T) {
			wantParam := "load_module"
			if name == "temp path staged" {
				wantParam = "client_body_temp_path"
			} else if name == "access log" {
				wantParam = "access_log"
			}
			requireMCPRestrictedDirectiveError(t, callMCPTool(handleNginxConfigAdd, map[string]any{
				"name": "app.conf", "content": content,
			}), wantParam)
			requireMCPRestrictedDirectiveError(t, callMCPTool(handleNginxConfigModify, map[string]any{
				"relative_path": "nginx.conf", "content": content,
			}), wantParam)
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
