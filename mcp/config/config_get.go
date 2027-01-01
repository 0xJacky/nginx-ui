package config

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"

	"github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/query"
	mcpgo "github.com/mark3labs/mcp-go/mcp"
)

const nginxConfigGetToolName = "nginx_config_get"

var nginxConfigGetTool = mcpgo.NewTool(
	nginxConfigGetToolName,
	mcpgo.WithDescription("Get a specific Nginx configuration file"),
	mcpgo.WithString("relative_path", mcpgo.Description("The relative path to the configuration file")),
)

func handleNginxConfigGet(ctx context.Context, request mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
	args := request.GetArguments()
	relativePath := mcp.GetString(args, "relative_path")

	if relativePath == "" {
		return nil, fmt.Errorf("argument 'relative_path' is required")
	}

	absPath, err := config.ResolveAbsoluteOrRelativeConfPath(relativePath)
	if err != nil {
		return nil, err
	}

	stat, err := nginx.Stat(absPath)
	if err != nil {
		return nil, err
	}

	content, err := nginx.ReadFile(absPath)
	if err != nil {
		return nil, err
	}

	// mcp:read follows the same rule as api:read: configuration stays
	// readable, the secret files and the logs stored next to it do not.
	// All service tokens are also refused Nginx UI's own data files.
	guard := config.CallerReadGuard(mcp.IsReadOnlyServiceTokenContext(ctx), mcp.IsServiceTokenContext(ctx))
	if err := guard.Check(absPath, content); err != nil {
		return nil, err
	}

	q := query.Config
	cfg, err := q.Where(q.Filepath.Eq(absPath)).FirstOrInit()
	if err != nil {
		return nil, err
	}

	result := map[string]any{
		"name":           stat.Name(),
		"content":        string(content),
		"file_path":      absPath,
		"modified_at":    stat.ModTime(),
		"dir":            filepath.Dir(relativePath),
		"sync_node_ids":  cfg.SyncNodeIds,
		"sync_overwrite": cfg.SyncOverwrite,
	}

	jsonResult, _ := json.Marshal(result)
	return mcpgo.NewToolResultText(string(jsonResult)), nil
}
