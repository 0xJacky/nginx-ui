package inspect

import (
	"context"
	"errors"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/inspect"
	"github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/internal/middleware"
	"github.com/0xJacky/Nginx-UI/model"
	mcpgo "github.com/mark3labs/mcp-go/mcp"
	"github.com/spf13/cast"
	"github.com/uozi-tech/cosy/logger"
)

var (
	errInDemo        = errors.New("blocks and exceptions cannot be changed in the demo")
	errNoTarget      = errors.New("argument 'cidr' or 'country' is required")
	errNoCIDR        = errors.New("argument 'cidr' is required")
	errReasonTooLong = errors.New("argument 'reason' is longer than 255 characters")
)

// maxBlockMinutes bounds a timed block to a year, like the API does.
const maxBlockMinutes = 525600

// refreshSources writes the blocklist sources, so nginx denies or lets in the
// change at once. The change is stored either way, and the sources pick it up
// at their next refresh, so a failure is only reported.
var refreshSources = inspect.RefreshSources

func refreshed(ctx context.Context, res map[string]any) map[string]any {
	if err := refreshSources(ctx); err != nil {
		logger.Warn("inspect: refresh blocklist sources:", err)
		res["refresh_error"] = err.Error()
	}
	return res
}

func checkWrite(args map[string]any) error {
	if middleware.DemoMode() {
		return errInDemo
	}
	if len([]rune(mcp.GetString(args, "reason"))) > 255 {
		return errReasonTooLong
	}
	return nil
}

var blockAddTool = mcpgo.NewTool(
	"inspect_block_add",
	mcpgo.WithDescription("Block an address, a network or a country. The block takes effect where a blocklist source of the kind inspect is applied to sites (see inspect_blocks); nginx is reloaded when sources change. Refused for a network that contains the loopback address or the caller's address, the caller's country, and anything inside an exception. Check the client with inspect_clients and inspect_findings first: blocking a shared address, such as a proxy or a carrier NAT, also blocks everyone behind it."),
	mcpgo.WithString("cidr", mcpgo.Description("An address such as 203.0.113.7 or a network such as 203.0.113.0/24")),
	mcpgo.WithString("country", mcpgo.Description("A two-letter country code, instead of cidr. Needs the GeoLite database")),
	mcpgo.WithString("reason", mcpgo.Description("Why, for the people who read the list later. At most 255 characters")),
	mcpgo.WithNumber("minutes", mcpgo.Description("Lift the block after this many minutes. Leave out to keep it until removed")),
	mcpgo.WithDestructiveHintAnnotation(true),
)

func handleBlockAdd(ctx context.Context, request mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
	args := request.GetArguments()
	if err := checkWrite(args); err != nil {
		return nil, err
	}
	cidr, country := mcp.GetString(args, "cidr"), mcp.GetString(args, "country")
	if cidr == "" && country == "" {
		return nil, errNoTarget
	}
	caller := mcp.CallerOf(ctx)
	minutes := min(max(cast.ToInt(args["minutes"]), 0), maxBlockMinutes)
	block, err := inspect.AddBlock(ctx, inspect.BlockRequest{
		CIDR:      cidr,
		Country:   country,
		Reason:    mcp.GetString(args, "reason"),
		Origin:    model.InspectBlockManual,
		By:        caller.Name,
		Duration:  time.Duration(minutes) * time.Minute,
		Requester: caller.Address,
	}, nowFunc())
	if err != nil {
		return nil, err
	}
	return result(refreshed(ctx, map[string]any{"block": block}))
}

var blockRemoveTool = mcpgo.NewTool(
	"inspect_block_remove",
	mcpgo.WithDescription("Lift a block by its id from inspect_blocks. Nginx lets the address, network or country in again once the sources are written."),
	mcpgo.WithNumber("id", mcpgo.Required(), mcpgo.Description("The id of the block")),
	mcpgo.WithIdempotentHintAnnotation(true),
)

func handleBlockRemove(ctx context.Context, request mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
	args := request.GetArguments()
	if err := checkWrite(args); err != nil {
		return nil, err
	}
	id := cast.ToUint64(args["id"])
	if id == 0 {
		return nil, errNoID
	}
	if err := inspect.RemoveBlock(ctx, id); err != nil {
		return nil, err
	}
	return result(refreshed(ctx, map[string]any{"removed": id}))
}

var exceptionAddTool = mcpgo.NewTool(
	"inspect_exception_add",
	mcpgo.WithDescription("Never block an address or network, such as a monitor or a partner that must always reach the sites. Automatic blocks skip it, a manual block inside it is refused, and blocked networks and countries around it let it in. Blocks inside it are removed; removed says how many."),
	mcpgo.WithString("cidr", mcpgo.Required(), mcpgo.Description("An address such as 198.51.100.4 or a network such as 198.51.100.0/24")),
	mcpgo.WithString("reason", mcpgo.Description("Why, for the people who read the list later. At most 255 characters")),
	mcpgo.WithIdempotentHintAnnotation(true),
)

func handleExceptionAdd(ctx context.Context, request mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
	args := request.GetArguments()
	if err := checkWrite(args); err != nil {
		return nil, err
	}
	cidr := mcp.GetString(args, "cidr")
	if cidr == "" {
		return nil, errNoCIDR
	}
	exception, removed, err := inspect.AddException(ctx, inspect.ExceptionRequest{
		CIDR:   cidr,
		Reason: mcp.GetString(args, "reason"),
		By:     mcp.CallerOf(ctx).Name,
	}, nowFunc())
	if err != nil {
		return nil, err
	}
	return result(refreshed(ctx, map[string]any{"exception": exception, "removed": removed}))
}

var exceptionRemoveTool = mcpgo.NewTool(
	"inspect_exception_remove",
	mcpgo.WithDescription("Remove an exception by its id from inspect_blocks, so the address or network can be blocked again."),
	mcpgo.WithNumber("id", mcpgo.Required(), mcpgo.Description("The id of the exception")),
	mcpgo.WithIdempotentHintAnnotation(true),
)

func handleExceptionRemove(ctx context.Context, request mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
	args := request.GetArguments()
	if err := checkWrite(args); err != nil {
		return nil, err
	}
	id := cast.ToUint64(args["id"])
	if id == 0 {
		return nil, errNoID
	}
	if err := inspect.RemoveException(ctx, id); err != nil {
		return nil, err
	}
	return result(refreshed(ctx, map[string]any{"removed": id}))
}
