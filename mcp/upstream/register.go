// Package upstream offers a read-only MCP tool that shows the upstream servers
// Nginx uses and whether they answer.
package upstream

import (
	"github.com/0xJacky/Nginx-UI/internal/mcp"
)

func Init() {
	mcp.AddTool(upstreamStatusTool, handleUpstreamStatus)
}
