// Package inspect offers MCP tools over traffic inspection: read-only tools
// for the summaries, clients and blocks, and write tools that return the
// stored requests and findings, block clients and keep others from being
// blocked.
package inspect

import (
	"context"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/mcp"
	mcpgo "github.com/mark3labs/mcp-go/mcp"
)

// queryTimeout is how long a tool may query the database, as in the API.
const queryTimeout = 30 * time.Second

type toolHandler = func(context.Context, mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error)

func limited(handler toolHandler) toolHandler {
	return func(ctx context.Context, request mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
		ctx, cancel := context.WithTimeout(ctx, queryTimeout)
		defer cancel()
		return handler(ctx, request)
	}
}

// ReadTools and WriteTools name the tools by the scope they need. The tools
// that return single requests and findings, with their paths, user agents
// and evidence, need the write scope, like their REST routes.
var (
	ReadTools = []string{
		statusTool.Name, overviewTool.Name, topTool.Name, clientsTool.Name, blocksTool.Name,
	}
	WriteTools = []string{
		eventsTool.Name, eventTool.Name, findingsTool.Name,
		blockAddTool.Name, blockRemoveTool.Name, exceptionAddTool.Name, exceptionRemoveTool.Name,
	}
)

func Init() {
	mcp.AddTool(statusTool, limited(handleStatus))
	mcp.AddTool(overviewTool, limited(handleOverview))
	mcp.AddTool(topTool, limited(handleTop))
	mcp.AddTool(eventsTool, limited(handleEvents))
	mcp.AddTool(eventTool, limited(handleEvent))
	mcp.AddTool(findingsTool, limited(handleFindings))
	mcp.AddTool(clientsTool, handleClients)
	mcp.AddTool(blocksTool, handleBlocks)
	mcp.AddTool(blockAddTool, handleBlockAdd)
	mcp.AddTool(blockRemoveTool, handleBlockRemove)
	mcp.AddTool(exceptionAddTool, handleExceptionAdd)
	mcp.AddTool(exceptionRemoveTool, handleExceptionRemove)
}
