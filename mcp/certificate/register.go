// Package certificate offers MCP tools to list certificates and to issue them
// through the ACME code of the certificate pages. No tool returns a private
// key or the content of a credential.
package certificate

import (
	"github.com/0xJacky/Nginx-UI/internal/mcp"
)

func Init() {
	mcp.AddTool(certificateListTool, handleCertificateList)
	mcp.AddTool(certificateGetTool, handleCertificateGet)
	mcp.AddTool(certificateIssueTool, handleCertificateIssue)
}
