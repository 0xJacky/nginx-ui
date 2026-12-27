// Package inspect offers MCP tools over traffic inspection: read-only tools
// for the summaries, clients and blocks, and write tools that return the
// stored requests and findings, block clients and keep others from being
// blocked.
package inspect

import (
	"github.com/0xJacky/Nginx-UI/internal/mcp"
)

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
	mcp.AddTool(statusTool, handleStatus)
	mcp.AddTool(overviewTool, handleOverview)
	mcp.AddTool(topTool, handleTop)
	mcp.AddTool(eventsTool, handleEvents)
	mcp.AddTool(eventTool, handleEvent)
	mcp.AddTool(findingsTool, handleFindings)
	mcp.AddTool(clientsTool, handleClients)
	mcp.AddTool(blocksTool, handleBlocks)
	mcp.AddTool(blockAddTool, handleBlockAdd)
	mcp.AddTool(blockRemoveTool, handleBlockRemove)
	mcp.AddTool(exceptionAddTool, handleExceptionAdd)
	mcp.AddTool(exceptionRemoveTool, handleExceptionRemove)
}
