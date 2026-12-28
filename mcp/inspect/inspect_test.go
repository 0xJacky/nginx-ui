package inspect

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/inspect"
	"github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	mcpgo "github.com/mark3labs/mcp-go/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uozi-tech/cosy"
	cosyModel "github.com/uozi-tech/cosy/model"
	"gorm.io/driver/sqlite"
)

var t0 = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

func call(t *testing.T, handler func(context.Context, mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error), ctx context.Context, args map[string]any) map[string]any {
	t.Helper()
	var request mcpgo.CallToolRequest
	request.Params.Arguments = args
	res, err := handler(ctx, request)
	require.NoError(t, err)
	require.Len(t, res.Content, 1)
	text, ok := res.Content[0].(mcpgo.TextContent)
	require.True(t, ok)
	var out map[string]any
	require.NoError(t, json.Unmarshal([]byte(text.Text), &out))
	return out
}

func callErr(handler func(context.Context, mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error), ctx context.Context, args map[string]any) error {
	var request mcpgo.CallToolRequest
	request.Params.Arguments = args
	_, err := handler(ctx, request)
	return err
}

// running gives the tools a service over a store with a minute of traffic:
// ten requests from ten clients to two hosts, and one SQL injection.
func running(t *testing.T) {
	t.Helper()
	store, err := inspect.OpenStore(filepath.Join(t.TempDir(), "inspect.db"))
	require.NoError(t, err)
	detector := inspect.NewDetector(0)
	var batch inspect.Batch
	add := func(ev *inspect.Event) {
		batch.Add(inspect.Record{Event: ev, Result: detector.Inspect(ev), Store: true, StoredBy: "sample"})
	}
	for i := range 10 {
		host := "a.example"
		if i%2 == 1 {
			host = "b.example"
		}
		add(&inspect.Event{
			Kind: inspect.KindHTTP, Time: t0.Add(time.Duration(i) * time.Second), RemoteAddr: fmt.Sprintf("192.0.2.%d", i),
			Host: host, Method: "GET", URI: "/page", Status: 200, BytesSent: int64(100 * (i + 1)),
		})
	}
	add(&inspect.Event{
		Kind: inspect.KindHTTP, Time: t0.Add(30 * time.Second), RemoteAddr: "203.0.113.9",
		Host: "a.example", Method: "GET", URI: "/item", Query: "id=1%27%20UNION%20SELECT%20password%20FROM%20users--", Status: 500,
	})
	require.NoError(t, store.Write(context.Background(), &batch))

	svc := &inspect.Service{Store: store, Detector: detector}
	current = func() *inspect.Service { return svc }
	nowFunc = func() time.Time { return t0.Add(time.Hour) }
	t.Cleanup(func() {
		current, nowFunc = inspect.Current, time.Now
		_ = store.Close()
	})
}

func TestFilterOf(t *testing.T) {
	now := t0
	f, err := filterOf(map[string]any{"since": "7d", "method": "post", "country": "de", "status": "5xx", "flagged": true, "server_port": float64(443)}, now)
	require.NoError(t, err)
	assert.Equal(t, now.Add(-7*24*time.Hour), f.From)
	assert.True(t, f.To.IsZero())
	assert.Equal(t, "POST", f.Method)
	assert.Equal(t, "DE", f.Country)
	assert.Equal(t, "5xx", f.Status)
	assert.True(t, f.Flagged)
	assert.Equal(t, 443, f.ServerPort)

	// since counts back from to, and from wins over since.
	f, err = filterOf(map[string]any{"since": "30m", "to": "2026-12-01T11:00:00Z"}, now)
	require.NoError(t, err)
	assert.Equal(t, t0.Add(-90*time.Minute), f.From)
	f, err = filterOf(map[string]any{"since": "30m", "from": fmt.Sprint(t0.Add(-5 * time.Hour).Unix())}, now)
	require.NoError(t, err)
	assert.True(t, f.From.Equal(t0.Add(-5*time.Hour)))

	for _, bad := range []map[string]any{{"since": "soon"}, {"since": "-1h"}, {"since": "0d"}, {"from": "yesterday"}} {
		_, err := filterOf(bad, now)
		assert.ErrorIs(t, err, errBadTime, bad)
	}
}

func TestReadToolsNeedARunningService(t *testing.T) {
	current = func() *inspect.Service { return nil }
	t.Cleanup(func() { current = inspect.Current })
	for _, handler := range []func(context.Context, mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error){
		handleOverview, handleTop, handleEvents, handleEvent, handleFindings, handleClients,
	} {
		assert.ErrorIs(t, callErr(handler, context.Background(), map[string]any{"dimension": "host", "id": 1}), errNotRunning)
	}
}

func TestReadTools(t *testing.T) {
	running(t)
	ctx := context.Background()
	window := map[string]any{"from": t0.Add(-time.Minute).Format(time.RFC3339)}
	with := func(extra map[string]any) map[string]any {
		args := map[string]any{}
		for k, v := range window {
			args[k] = v
		}
		for k, v := range extra {
			args[k] = v
		}
		return args
	}

	out := call(t, handleOverview, ctx, with(map[string]any{"series": true}))
	assert.EqualValues(t, 11, out["overview"].(map[string]any)["requests"])
	assert.NotEmpty(t, out["points"])

	out = call(t, handleTop, ctx, with(map[string]any{"dimension": "host"}))
	rows := out["rows"].([]any)
	require.Len(t, rows, 2)
	assert.Equal(t, "a.example", rows[0].(map[string]any)["value"])
	assert.NotNil(t, out["total"])
	assert.ErrorIs(t, callErr(handleTop, ctx, with(map[string]any{"dimension": "password"})), errBadDimension)

	// Sorted by size, a page at a time.
	out = call(t, handleEvents, ctx, with(map[string]any{"sort": "bytes_sent", "limit": 3}))
	events := out["events"].([]any)
	require.Len(t, events, 3)
	assert.EqualValues(t, 1000, events[0].(map[string]any)["bytes_sent"])
	assert.EqualValues(t, 3, out["next_offset"])
	assert.ErrorIs(t, callErr(handleEvents, ctx, with(map[string]any{"sort": "detail"})), errBadSort)

	// The injection is a finding that leads to its request.
	out = call(t, handleFindings, ctx, with(map[string]any{"rule": "sqli"}))
	findings := out["findings"].([]any)
	require.NotEmpty(t, findings)
	finding := findings[0].(map[string]any)
	assert.Equal(t, "203.0.113.9", finding["client"])
	out = call(t, handleEvent, ctx, map[string]any{"id": finding["event_id"]})
	assert.NotEmpty(t, out["findings"])
	assert.ErrorIs(t, callErr(handleEvent, ctx, map[string]any{}), errNoID)

	out = call(t, handleClients, ctx, map[string]any{"limit": 1})
	clients := out["clients"].([]any)
	require.Len(t, clients, 1)
	assert.Equal(t, "203.0.113.9", clients[0].(map[string]any)["addr"])
	out = call(t, handleClients, ctx, map[string]any{"address": "192.0.2.3"})
	assert.EqualValues(t, 1, out["requests"])
	assert.ErrorIs(t, callErr(handleClients, ctx, map[string]any{"address": "198.51.100.1"}), errNoClient)
}

func setupBlocks(t *testing.T) {
	t.Helper()
	cosyModel.ClearCollection()
	cosy.RegisterModels(model.InspectBlock{}, model.InspectException{}, model.BlocklistSource{})
	db := cosy.InitDB(sqlite.Open(filepath.Join(t.TempDir(), "app.db")))
	model.Use(db)
	query.SetDefault(db)
	refreshes := 0
	refreshSources = func(context.Context) error { refreshes++; return nil }
	nowFunc = func() time.Time { return t0 }
	t.Cleanup(func() {
		refreshSources, nowFunc = inspect.RefreshSources, time.Now
		model.Use(nil)
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
}

func TestBlockAndExceptionTools(t *testing.T) {
	setupBlocks(t)
	ctx := mcp.WithCaller(context.Background(), mcp.Caller{Address: "198.51.100.20", Name: "token:agent"})

	// The caller's own network and missing arguments are refused.
	err := callErr(handleBlockAdd, ctx, map[string]any{"cidr": "198.51.100.0/24"})
	assert.ErrorIs(t, err, inspect.ErrBlocksSelf)
	assert.ErrorIs(t, callErr(handleBlockAdd, ctx, map[string]any{}), errNoTarget)
	assert.ErrorIs(t, callErr(handleBlockAdd, ctx, map[string]any{"cidr": "203.0.113.7", "reason": string(make([]rune, 256))}), errReasonTooLong)

	// A timed block records who made it.
	out := call(t, handleBlockAdd, ctx, map[string]any{"cidr": "203.0.113.7", "reason": "sqli", "minutes": 30})
	block := out["block"].(map[string]any)
	assert.Equal(t, "203.0.113.7", block["cidr"])
	assert.Equal(t, "token:agent", block["created_by"])
	assert.NotNil(t, block["expires_at"])

	out = call(t, handleBlocks, ctx, nil)
	assert.Len(t, out["blocks"], 1)
	assert.Empty(t, out["sources"])

	// An exception around the block removes it, and refuses a new one inside.
	out = call(t, handleExceptionAdd, ctx, map[string]any{"cidr": "203.0.113.0/24", "reason": "partner"})
	assert.EqualValues(t, 1, out["removed"])
	exception := out["exception"].(map[string]any)
	assert.Equal(t, "token:agent", exception["created_by"])
	assert.ErrorIs(t, callErr(handleBlockAdd, ctx, map[string]any{"cidr": "203.0.113.8"}), inspect.ErrExcepted)

	out = call(t, handleExceptionRemove, ctx, map[string]any{"id": exception["id"]})
	assert.Equal(t, exception["id"], out["removed"])
	out = call(t, handleBlockAdd, ctx, map[string]any{"cidr": "203.0.113.8"})
	id := out["block"].(map[string]any)["id"]
	call(t, handleBlockRemove, ctx, map[string]any{"id": id})
	out = call(t, handleBlocks, ctx, nil)
	assert.Empty(t, out["blocks"])
	assert.Empty(t, out["exceptions"])
	assert.ErrorIs(t, callErr(handleBlockRemove, ctx, map[string]any{}), errNoID)
}

func TestReadOnlyUsersSeeNoRequests(t *testing.T) {
	running(t)
	ctx := mcp.WithCaller(context.Background(), mcp.Caller{Name: "viewer", ReadOnlyUser: true})
	for _, handler := range []func(context.Context, mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error){
		handleEvents, handleEvent, handleFindings,
	} {
		assert.ErrorIs(t, callErr(handler, ctx, map[string]any{"id": 1}), errReadOnlyUser)
	}
	// The sums stay readable.
	out := call(t, handleTop, ctx, map[string]any{"dimension": "host", "from": t0.Add(-time.Minute).Format(time.RFC3339)})
	assert.Len(t, out["rows"], 2)

	// Paths and user agents are not, as a ranking or as a filter, for a
	// read-only user and for a token with the mcp:read scope alone.
	for _, ctx := range []context.Context{ctx, mcp.WithReadOnlyServiceToken(context.Background())} {
		for _, args := range []map[string]any{
			{"dimension": "path"}, {"dimension": "user_agent"},
			{"dimension": "host", "path_like": "item"}, {"dimension": "host", "path": "/item"},
			{"dimension": "client", "user_agent": "curl"},
			{"dimension": "host", "where": `{"groups":[{"conditions":[{"field":"path","operator":"prefix","value":"/i"}]}]}`},
		} {
			assert.ErrorIs(t, callErr(handleTop, ctx, args), inspect.ErrRequestDetail, args)
			if args["dimension"] != "path" && args["dimension"] != "user_agent" {
				assert.ErrorIs(t, callErr(handleOverview, ctx, args), inspect.ErrRequestDetail, args)
			}
		}
		assert.NoError(t, callErr(handleOverview, ctx, map[string]any{"client": "203.0.113.9", "series": true}))
		assert.NoError(t, callErr(handleTop, ctx, map[string]any{"dimension": "client"}))
	}
	// An administrator, or a token with the mcp:write scope, sees them.
	assert.NoError(t, callErr(handleTop, context.Background(), map[string]any{"dimension": "path", "path_like": "item"}))
}
