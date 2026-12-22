package certificate

import (
	"context"
	"errors"
	"strings"

	"github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	mcpgo "github.com/mark3labs/mcp-go/mcp"
	"github.com/spf13/cast"
	"gorm.io/gorm"
)

const (
	certificateListToolName = "certificate_list"
	certificateGetToolName  = "certificate_get"
)

var errCertificateNotFound = errors.New("certificate not found")

var certificateListTool = mcpgo.NewTool(
	certificateListToolName,
	mcpgo.WithDescription("List the certificates Nginx UI manages with their domains, state, expiry, renewal and file paths. Private keys are never returned."),
	mcpgo.WithString("filter_by_domain", mcpgo.Description("Only list certificates whose name or domains contain this text")),
)

var certificateGetTool = mcpgo.NewTool(
	certificateGetToolName,
	mcpgo.WithDescription("Get one certificate by id. Use it to follow an issuance started with certificate_issue: the state is issuing while it runs, failed with last_error when it did not succeed, and valid afterwards."),
	mcpgo.WithNumber("id", mcpgo.Required(), mcpgo.Description("The id from certificate_list or certificate_issue")),
)

func handleCertificateList(_ context.Context, request mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
	filter := strings.ToLower(strings.TrimSpace(mcp.GetString(request.GetArguments(), "filter_by_domain")))

	c := query.Cert
	records, err := c.Order(c.ID).Find()
	if err != nil {
		return nil, err
	}

	views := make([]certificateView, 0, len(records))
	for _, record := range records {
		view := newCertificateView(record)
		if filter == "" || strings.Contains(strings.ToLower(view.Name+"\n"+strings.Join(view.Domains, "\n")), filter) {
			views = append(views, view)
		}
	}
	return jsonResult(map[string]any{"certificates": views})
}

func handleCertificateGet(_ context.Context, request mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
	record, err := certificateByID(cast.ToUint64(request.GetArguments()["id"]))
	if err != nil {
		return nil, err
	}
	return jsonResult(newCertificateView(record))
}

func certificateByID(id uint64) (*model.Cert, error) {
	c := query.Cert
	record, err := c.Where(c.ID.Eq(id)).First()
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, errCertificateNotFound
	}
	return record, err
}
