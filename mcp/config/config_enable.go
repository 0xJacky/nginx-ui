package config

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"

	"github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/internal/ingress"
	"github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/internal/nginx"
	mcpgo "github.com/mark3labs/mcp-go/mcp"
)

const nginxConfigEnableToolName = "nginx_config_enable"

var nginxConfigEnableTool = mcpgo.NewTool(
	nginxConfigEnableToolName,
	mcpgo.WithDescription("Enable a previously created Nginx configuration (creates symlink in sites-enabled)"),
	mcpgo.WithString("name", mcpgo.Description("The name of the configuration file to enable")),
	mcpgo.WithString("base_dir", mcpgo.Description("The source directory (default: sites-available)")),
	mcpgo.WithBoolean("overwrite", mcpgo.Description("Whether to overwrite an existing enabled configuration")),
)

func handleNginxConfigEnable(ctx context.Context, request mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
	args := request.GetArguments()
	name := mcp.GetString(args, "name")
	baseDir := mcp.GetString(args, "base_dir")
	overwrite := mcp.GetBool(args, "overwrite")

	if name == "" {
		return nil, fmt.Errorf("argument 'name' is required")
	}

	// Default to sites-available if base_dir is not provided
	if baseDir == "" {
		baseDir = "sites-available"
	}

	// Resolve Source Path (e.g., /etc/nginx/sites-available/my-site)
	// This is the file that must already exist.
	srcPath, err := config.ResolveConfPath(baseDir, name)
	if err != nil {
		return nil, err
	}

	// Validate Source Exists
	if _, err := nginx.Stat(srcPath); err != nil {
		return nil, fmt.Errorf("source configuration file not found at %s: %w", srcPath, err)
	}

	if mcp.IsServiceTokenContext(ctx) {
		if err := config.ValidateConfigPathDataDirServe(srcPath); err != nil {
			return nil, err
		}
	}

	// The link is created directly in sites-enabled under the source's name.
	// Only its directory has to lie in sites-enabled: an entry already there
	// is a symlink into sites-available.
	sitesEnabledDir, err := config.ResolveConfPath("sites-enabled")
	if err != nil {
		return nil, err
	}
	dstTargetPath, err := config.ResolveConfPathInDirPreserveLeaf("sites-enabled", filepath.Base(srcPath))
	if err != nil {
		return nil, err
	}
	dstPath := nginx.GetConfSymlinkPath(dstTargetPath)
	if filepath.Dir(dstPath) != sitesEnabledDir {
		return nil, config.ErrPathIsNotUnderTheNginxConfDir
	}

	// Ensure destination directory exists
	dirExists, err := nginx.Exists(sitesEnabledDir)
	if err != nil {
		return nil, err
	}
	if !dirExists {
		if err := nginx.MkdirAll(sitesEnabledDir, 0755); err != nil {
			return nil, fmt.Errorf("failed to create sites-enabled directory: %w", err)
		}
	}

	// Check if Destination Already Exists
	dstExists, err := nginx.EntryExists(dstPath)
	if err != nil {
		return nil, err
	}
	if dstExists {
		if !overwrite {
			return nil, fmt.Errorf("configuration is already enabled (symlink exists at %s)", dstPath)
		}
		// MCP tools never replace the enabled entry of an ingress site.
		if err := ingress.CheckManagedPath(srcPath, false); err != nil {
			return nil, err
		}
		// Remove existing symlink/file if overwrite is true
		if err := nginx.Remove(dstPath); err != nil {
			return nil, fmt.Errorf("failed to remove existing configuration at %s: %w", dstPath, err)
		}
	}

	// Create Symlink
	// We link srcPath -> dstPath
	if err := nginx.Symlink(srcPath, dstPath); err != nil {
		return nil, fmt.Errorf("failed to create symlink: %w", err)
	}

	// Test Nginx Configuration
	// As per internal/site/enable.go, we must verify config before reloading
	res := nginx.Control(nginx.TestConfig)
	if res.IsError() {
		// Revert change (remove symlink) if test fails to prevent breaking Nginx
		return nil, config.RollbackError(
			fmt.Errorf("nginx config test failed: %v", res.GetError()),
			func() error { return config.RemoveEnabledLink(dstPath) },
		)
	}

	// Reload Nginx
	res = nginx.Control(nginx.Reload)
	if res.IsError() {
		// The symlink has to go as well, otherwise the configuration that just
		// failed to load stays enabled and breaks the next Nginx start.
		return nil, config.RollbackError(
			fmt.Errorf("nginx reload failed: %v", res.GetError()),
			func() error { return config.RemoveEnabledLinkAndReload(dstPath) },
		)
	}

	// Construct Success Response
	result := map[string]string{
		"status":      "success",
		"message":     "Site enabled and Nginx reloaded successfully",
		"source":      srcPath,
		"destination": dstPath,
	}
	jsonResult, _ := json.Marshal(result)

	return mcpgo.NewToolResultText(string(jsonResult)), nil

}
