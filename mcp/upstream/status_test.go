package upstream

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/internal/upstream"
	"github.com/0xJacky/Nginx-UI/internal/upstream/serverstate"
	mcpgo "github.com/mark3labs/mcp-go/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type response struct {
	Upstreams []groupView  `json:"upstreams"`
	Direct    []directView `json:"direct"`
}

// setup replaces the scanner and the checker, and returns how often a check
// was started.
func setup(t *testing.T) *int {
	t.Helper()
	groups, check, targets, statuses := listGroups, checkNow, targetInfos, results
	t.Cleanup(func() { listGroups, checkNow, targetInfos, results = groups, check, targets, statuses })

	checks := 0
	checkNow = func() { checks++ }
	listGroups = func() []serverstate.Group {
		return []serverstate.Group{
			{Name: "app", ConfigPath: "/etc/nginx/conf.d/upstream-app.conf", Servers: []serverstate.Server{
				{Address: "10.0.0.1", Socket: "10.0.0.1:80", Weight: 2},
				{Address: "10.0.0.2:80", Socket: "10.0.0.2:80", Drain: true},
				{Address: "10.0.0.3:80", Socket: "10.0.0.3:80", Down: true, Backup: true},
			}},
			{Name: "db", ConfigPath: "/etc/nginx/streams-available/db", Servers: []serverstate.Server{
				{Address: "10.0.0.9:5432", Socket: "10.0.0.9:5432"},
			}},
		}
	}
	targetInfos = func() []*upstream.TargetInfo {
		return []*upstream.TargetInfo{
			{ProxyTarget: upstream.ProxyTarget{Host: "2001:db8::1", Port: "8080"}, ConfigPath: "/etc/nginx/sites-available/v6"},
			{ProxyTarget: upstream.ProxyTarget{Host: "127.0.0.1", Port: "9000"}, ConfigPath: "/etc/nginx/sites-available/blog"},
			{ProxyTarget: upstream.ProxyTarget{Host: "unix", Port: "/run/app.sock"}, ConfigPath: "/etc/nginx/sites-available/php"},
			// Part of the group above, so it is not listed twice.
			{ProxyTarget: upstream.ProxyTarget{Host: "10.0.0.1", Port: "80"}, ConfigPath: "/etc/nginx/conf.d/upstream-app.conf"},
		}
	}
	results = func() map[string]*upstream.Status {
		return map[string]*upstream.Status{
			"10.0.0.1:80":        {Online: true, Latency: 1.5},
			"10.0.0.2:80":        {},
			"10.0.0.9:5432":      {CheckFailed: true, Message: "plugin is disabled"},
			"127.0.0.1:9000":     {Online: true},
			"[2001:db8::1]:8080": {Online: true},
		}
	}
	return &checks
}

func call(t *testing.T, args map[string]any) response {
	t.Helper()
	request := mcpgo.CallToolRequest{}
	request.Params.Arguments = args
	result, err := handleUpstreamStatus(context.Background(), request)
	require.NoError(t, err)
	require.Len(t, result.Content, 1)
	text, ok := result.Content[0].(mcpgo.TextContent)
	require.True(t, ok)
	var body response
	require.NoError(t, json.Unmarshal([]byte(text.Text), &body))
	return body
}

func TestUpstreamStatusCombinesConfigurationAndHealth(t *testing.T) {
	checks := setup(t)

	body := call(t, nil)
	require.Len(t, body.Upstreams, 2)
	assert.Equal(t, []serverView{
		{Address: "10.0.0.1", State: "on", Weight: 2, healthView: healthView{Health: "online", LatencyMS: 1.5}},
		{Address: "10.0.0.2:80", State: "drain", healthView: healthView{Health: "offline"}},
		{Address: "10.0.0.3:80", State: "down", Backup: true, healthView: healthView{Health: "unknown"}},
	}, body.Upstreams[0].Servers)
	assert.Equal(t, healthView{Health: "check_failed", Message: "plugin is disabled"}, body.Upstreams[1].Servers[0].healthView)

	require.Len(t, body.Direct, 3)
	assert.Equal(t, "127.0.0.1:9000", body.Direct[0].Address)
	assert.Equal(t, "[2001:db8::1]:8080", body.Direct[1].Address)
	assert.Equal(t, "online", body.Direct[1].Health)
	assert.Equal(t, "unix:/run/app.sock", body.Direct[2].Address)
	assert.Zero(t, *checks)
}

func TestUpstreamStatusRefreshChecksOnce(t *testing.T) {
	checks := setup(t)
	call(t, map[string]any{"refresh": true})
	assert.Equal(t, 1, *checks)
}

func TestUpstreamStatusFilter(t *testing.T) {
	setup(t)

	// By name, by the address of one server, and by file; a matching group
	// keeps all its servers.
	body := call(t, map[string]any{"filter": "APP.conf"})
	require.Len(t, body.Upstreams, 1)
	assert.Empty(t, body.Direct)

	body = call(t, map[string]any{"filter": "10.0.0.2"})
	require.Len(t, body.Upstreams, 1)
	assert.Len(t, body.Upstreams[0].Servers, 3)

	body = call(t, map[string]any{"filter": "blog"})
	assert.Empty(t, body.Upstreams)
	require.Len(t, body.Direct, 1)

	// Nothing found is an empty list, not null.
	body = call(t, map[string]any{"filter": "nothing"})
	assert.NotNil(t, body.Upstreams)
	assert.NotNil(t, body.Direct)
}

// What a probe reports can quote an address.
func TestUpstreamStatusShortensAddressesForReadOnlyClients(t *testing.T) {
	setup(t)
	results = func() map[string]*upstream.Status {
		status := upstream.Status{Message: `Get "https://u:MARK@check.example/": EOF`}
		failed := status
		return map[string]*upstream.Status{"10.0.0.9:5432": &status, "127.0.0.1:9000": &failed}
	}
	for ctx, short := range map[context.Context]bool{
		context.Background(): false,
		mcp.WithReadOnlyServiceToken(context.Background()): true,
	} {
		result, err := handleUpstreamStatus(ctx, mcpgo.CallToolRequest{})
		require.NoError(t, err)
		text := result.Content[0].(mcpgo.TextContent).Text
		assert.Equal(t, 2, strings.Count(text, "check.example"))
		assert.Equal(t, !short, strings.Contains(text, "MARK"))
		assert.Equal(t, short, strings.Contains(text, "https://check.example"))
	}
}
