package inspect

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/inspect"
	"github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/0xJacky/Nginx-UI/settings"
	mcpgo "github.com/mark3labs/mcp-go/mcp"
	"github.com/spf13/cast"
)

var (
	errNotRunning   = errors.New("traffic inspection is not running: turn it on in the inspect section of the settings")
	errBadDimension = errors.New("unknown dimension, call inspect_top with one of the listed values")
	errBadSort      = errors.New("unknown sort column")
	errNoID         = errors.New("argument 'id' is required")
	errNoClient     = errors.New("the client has not been seen since inspection started")
	// Read-only users see the sums of the traffic, not the requests, like in
	// the API.
	errReadOnlyUser = errors.New("read-only users cannot see requests or findings, only the overview, rankings, clients and blocks")
)

// maxRows caps the rows one call returns, so a reply fits in the context of
// a model. Pages continue with before or offset.
const maxRows = 200

// Seams for tests.
var (
	current = inspect.Current
	nowFunc = time.Now
	states  = inspect.States
)

func service() (*inspect.Service, error) {
	svc := current()
	if svc == nil || svc.Store == nil {
		return nil, errNotRunning
	}
	return svc, nil
}

func result(v any) (*mcpgo.CallToolResult, error) {
	content, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return mcpgo.NewToolResultText(string(content)), nil
}

// readOnly reports whether the caller may not see paths and user agents: a
// token without mcp:write, or a read-only user.
func readOnly(ctx context.Context) bool {
	return mcp.IsReadOnlyServiceTokenContext(ctx) || mcp.CallerOf(ctx).ReadOnlyUser
}

func rowsLimit(args map[string]any, fallback int) int {
	n := cast.ToInt(args["limit"])
	if n <= 0 {
		n = fallback
	}
	return min(n, maxRows)
}

func withFilter(name string, options ...mcpgo.ToolOption) mcpgo.Tool {
	return mcpgo.NewTool(name, append(append(options, filterOptions()...), mcpgo.WithReadOnlyHintAnnotation(true))...)
}

var statusTool = mcpgo.NewTool(
	"inspect_status",
	mcpgo.WithDescription("Show whether traffic inspection runs, what it received and dropped, the size of its database, the mode (observe, or enforce, which blocks clients automatically and is experimental), and which sites and streams send their traffic to it. Call it first: the other inspect tools only have data for inspected sites and streams."),
	mcpgo.WithReadOnlyHintAnnotation(true),
)

func handleStatus(ctx context.Context, _ mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
	res := map[string]any{}
	if svc := current(); svc != nil {
		res["status"] = svc.Status()
		if svc.Store != nil {
			res["usage"] = svc.Store.Usage(ctx)
		}
	} else {
		res["status"] = inspect.Status{
			Enabled:       settings.InspectSettings.Enabled,
			ListenAddress: settings.InspectSettings.GetListenAddress(),
		}
	}
	for key, dir := range map[string]string{"sites": "sites-available", "streams": "streams-available"} {
		list, err := states(dir)
		if err != nil {
			res[key+"_error"] = err.Error()
			continue
		}
		res[key] = list
	}
	return result(res)
}

var overviewTool = withFilter(
	"inspect_overview",
	mcpgo.WithDescription("Sum up the traffic a filter selects: requests and sessions, status classes, bytes, latency percentiles, findings by severity and the busiest values. Add series=true for the same traffic over time, to see when a spike or an attack started."),
	mcpgo.WithBoolean("series", mcpgo.Description("Also return the traffic over time")),
	mcpgo.WithNumber("bucket", mcpgo.Description("Seconds per point of the series. Picked for the range when left out")),
)

func handleOverview(ctx context.Context, request mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
	svc, err := service()
	if err != nil {
		return nil, err
	}
	args := request.GetArguments()
	now := nowFunc()
	f, err := filterOf(args, now)
	if err != nil {
		return nil, err
	}
	if readOnly(ctx) {
		if err := inspect.ReadOnlyQuery(f, ""); err != nil {
			return nil, err
		}
	}
	overview, err := svc.Store.Overview(ctx, f, now)
	if err != nil {
		return nil, err
	}
	res := map[string]any{"overview": overview}
	if cast.ToBool(args["series"]) {
		points, bucket, err := svc.Store.Timeseries(ctx, f, cast.ToInt64(args["bucket"]), now)
		if err != nil {
			return nil, err
		}
		res["bucket"] = bucket
		res["points"] = points
	}
	return result(res)
}

var topTool = withFilter(
	"inspect_top",
	mcpgo.WithDescription("Rank the values of one dimension in the traffic a filter selects: the busiest clients, hosts, paths, upstreams, user agents, countries, or the rules that fired most. Every value can narrow the next call through the filter parameter of the same name. Paths and user agents, as dimension or as filter, need the mcp:write scope."),
	mcpgo.WithString("dimension", mcpgo.Required(), mcpgo.Enum(inspect.Dimensions()...), mcpgo.Description("What to group by")),
	mcpgo.WithString("by", mcpgo.Enum("requests", "bytes", "bytes_sent", "bytes_received"), mcpgo.Description("What to rank by. Defaults to requests")),
	mcpgo.WithNumber("limit", mcpgo.Description("How many values, 10 by default")),
)

func handleTop(ctx context.Context, request mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
	svc, err := service()
	if err != nil {
		return nil, err
	}
	args := request.GetArguments()
	now := nowFunc()
	f, err := filterOf(args, now)
	if err != nil {
		return nil, err
	}
	dimension := mcp.GetString(args, "dimension")
	if !slices.Contains(inspect.Dimensions(), dimension) {
		return nil, errBadDimension
	}
	if readOnly(ctx) {
		if err := inspect.ReadOnlyQuery(f, dimension); err != nil {
			return nil, err
		}
	}
	by := mcp.GetString(args, "by")
	if by == "" {
		by = "requests"
	}
	rows, err := svc.Store.TopBy(ctx, f, dimension, by, rowsLimit(args, 10), now)
	if err != nil {
		return nil, err
	}
	res := map[string]any{"dimension": dimension, "by": by, "rows": rows}
	if !inspect.FindingsDimension(dimension) {
		total, err := svc.Store.TopTotals(ctx, f, now)
		if err != nil {
			return nil, err
		}
		res["total"] = total
	}
	return result(res)
}

var eventsTool = withFilter(
	"inspect_events",
	mcpgo.WithDescription("List the stored requests and stream sessions a filter selects, newest first, or sorted by a column, such as the slowest or largest first. Stored requests are a sample when traffic is heavy; requests with findings and errors are kept first. Call inspect_event with an id for the headers, body, TLS and upstream details."),
	mcpgo.WithString("sort", mcpgo.Enum("ts", "client", "country", "host", "method", "path", "status", "duration_ms", "bytes_sent", "bytes_received", "score", "severity"), mcpgo.Description("Sort by this column instead of newest first")),
	mcpgo.WithString("order", mcpgo.Enum("desc", "asc"), mcpgo.Description("Sort order, desc by default")),
	mcpgo.WithNumber("limit", mcpgo.Description("Rows per page, 50 by default, 200 at most")),
	mcpgo.WithNumber("before", mcpgo.Description("The next value of the previous page, without sort")),
	mcpgo.WithNumber("offset", mcpgo.Description("The next_offset of the previous page, with sort")),
)

func handleEvents(ctx context.Context, request mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
	if mcp.CallerOf(ctx).ReadOnlyUser {
		return nil, errReadOnlyUser
	}
	svc, err := service()
	if err != nil {
		return nil, err
	}
	args := request.GetArguments()
	now := nowFunc()
	f, err := filterOf(args, now)
	if err != nil {
		return nil, err
	}
	limit := rowsLimit(args, 50)
	var page *inspect.Page
	if sortBy := mcp.GetString(args, "sort"); sortBy != "" {
		if !inspect.EventSortable(sortBy) {
			return nil, errBadSort
		}
		page, err = svc.Store.SortedEvents(ctx, f, sortBy, mcp.GetString(args, "order") != "asc", cast.ToInt(args["offset"]), limit, now)
	} else {
		page, err = svc.Store.Events(ctx, f, cast.ToUint64(args["before"]), limit, now)
	}
	if err != nil {
		return nil, err
	}
	return result(page)
}

var eventTool = mcpgo.NewTool(
	"inspect_event",
	mcpgo.WithDescription("Show one stored request or stream session with everything nginx sent: headers, query, body when captured, TLS, every upstream tried with its timings, and its findings. Credentials are redacted before they are stored."),
	mcpgo.WithNumber("id", mcpgo.Required(), mcpgo.Description("The id from inspect_events or inspect_findings")),
	mcpgo.WithReadOnlyHintAnnotation(true),
)

func handleEvent(ctx context.Context, request mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
	if mcp.CallerOf(ctx).ReadOnlyUser {
		return nil, errReadOnlyUser
	}
	svc, err := service()
	if err != nil {
		return nil, err
	}
	id := cast.ToUint64(request.GetArguments()["id"])
	if id == 0 {
		return nil, errNoID
	}
	detail, err := svc.Store.Event(ctx, id)
	if err != nil {
		return nil, err
	}
	return result(detail)
}

var findingsTool = withFilter(
	"inspect_findings",
	mcpgo.WithDescription("List what detection found in the traffic a filter selects, newest first: injection, XSS, path traversal, request forgery, probes, scanners, floods, 404 scans, repeated 401/403, 5xx bursts and slow requests. Each finding names the rule, the client, the field it matched with an excerpt, and the id of the request while it is stored."),
	mcpgo.WithNumber("limit", mcpgo.Description("Rows per page, 50 by default, 200 at most")),
	mcpgo.WithNumber("before", mcpgo.Description("The next value of the previous page")),
)

func handleFindings(ctx context.Context, request mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
	if mcp.CallerOf(ctx).ReadOnlyUser {
		return nil, errReadOnlyUser
	}
	svc, err := service()
	if err != nil {
		return nil, err
	}
	args := request.GetArguments()
	now := nowFunc()
	f, err := filterOf(args, now)
	if err != nil {
		return nil, err
	}
	page, err := svc.Store.Findings(ctx, f, cast.ToUint64(args["before"]), rowsLimit(args, 50), now)
	if err != nil {
		return nil, err
	}
	return result(page)
}

var clientsTool = mcpgo.NewTool(
	"inspect_clients",
	mcpgo.WithDescription("List the clients with the highest risk score now, or with address the profile of one client: requests, errors, findings, the rules it triggered and its score. The score is the sum of the weights of its findings, halved every hour. Profiles are kept in memory since inspection started, for a bounded number of clients."),
	mcpgo.WithString("address", mcpgo.Description("The profile of this client address only")),
	mcpgo.WithNumber("limit", mcpgo.Description("How many clients, 20 by default, 200 at most")),
	mcpgo.WithReadOnlyHintAnnotation(true),
)

func handleClients(_ context.Context, request mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
	svc, err := service()
	if err != nil {
		return nil, err
	}
	if svc.Detector == nil {
		return nil, errNotRunning
	}
	args := request.GetArguments()
	if addr := mcp.GetString(args, "address"); addr != "" {
		profile, ok := svc.Detector.Client(addr, nowFunc())
		if !ok {
			return nil, errNoClient
		}
		return result(profile)
	}
	return result(map[string]any{"clients": svc.Detector.TopClients(rowsLimit(args, 20), nowFunc())})
}

var blocksTool = mcpgo.NewTool(
	"inspect_blocks",
	mcpgo.WithDescription("List the active blocks of addresses, networks and countries, the exceptions that are never blocked, and the blocklist sources that serve the blocks to nginx. A block denies nothing until a blocklist source of the kind inspect is applied to sites: when sources is empty, say so."),
	mcpgo.WithReadOnlyHintAnnotation(true),
)

func handleBlocks(ctx context.Context, _ mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
	blocks, err := inspect.ActiveBlocks(ctx, nowFunc())
	if err != nil {
		return nil, err
	}
	exceptions, err := inspect.Exceptions(ctx)
	if err != nil {
		return nil, err
	}
	q := query.BlocklistSource
	var sources []uint64
	if err := q.WithContext(ctx).Where(q.Kind.Eq(inspect.BlocklistKind), q.Enabled.Is(true)).Pluck(q.ID, &sources); err != nil {
		return nil, err
	}
	return result(map[string]any{
		"blocks":     nonNil(blocks),
		"exceptions": nonNil(exceptions),
		"sources":    nonNil(sources),
		"country_db": inspect.CountryDBAvailable(),
	})
}

func nonNil[T any](list []T) []T {
	if list == nil {
		return []T{}
	}
	return list
}
