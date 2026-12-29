package upstream

import (
	"context"
	"encoding/json"
	"net"
	"sort"
	"strings"

	"github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/internal/upstream"
	"github.com/0xJacky/Nginx-UI/internal/upstream/serverstate"
	"github.com/0xJacky/Nginx-UI/settings"
	mcpgo "github.com/mark3labs/mcp-go/mcp"
	"github.com/spf13/cast"
)

const upstreamStatusToolName = "upstream_status"

// Health of a server as the availability check last saw it.
const (
	healthOnline      = "online"
	healthOffline     = "offline"
	healthCheckFailed = "check_failed"
	healthUnknown     = "unknown"
)

var upstreamStatusTool = mcpgo.NewTool(
	upstreamStatusToolName,
	mcpgo.WithDescription("Show the servers Nginx proxies to and whether their host:port answers: every upstream block with its servers, and the addresses sites and streams proxy to directly. Use it to find out why a site returns 502 or 504. It only checks addresses the Nginx configuration already uses."),
	mcpgo.WithString("filter", mcpgo.Description("Only show upstreams and addresses whose name, address or configuration file contains this text")),
	mcpgo.WithBoolean("refresh", mcpgo.Description("Check every server now instead of returning the last periodic results. It takes a few seconds when servers do not answer.")),
	mcpgo.WithReadOnlyHintAnnotation(true),
)

type healthView struct {
	Health string `json:"health"`
	// LatencyMS is how long the connection took, for a server that answered.
	LatencyMS float32 `json:"latency_ms,omitempty"`
	Message   string  `json:"message,omitempty"`
}

type serverView struct {
	Address string `json:"address"`
	// State is what the configuration says: on, drain or down.
	State  string `json:"state"`
	Backup bool   `json:"backup,omitempty"`
	Weight int    `json:"weight,omitempty"`
	healthView
}

type groupView struct {
	Name       string       `json:"name"`
	ConfigPath string       `json:"config_path"`
	Servers    []serverView `json:"servers"`
}

type directView struct {
	Address    string `json:"address"`
	ConfigPath string `json:"config_path"`
	healthView
}

// Seams for tests.
var (
	listGroups  = serverstate.List
	checkNow    = func() { upstream.GetUpstreamService().PerformAvailabilityTest() }
	targetInfos = func() []*upstream.TargetInfo { return upstream.GetUpstreamService().GetTargetInfos() }
	results     = func() map[string]*upstream.Status { return upstream.GetUpstreamService().GetAvailabilityMap() }
)

func handleUpstreamStatus(ctx context.Context, request mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
	args := request.GetArguments()
	filter := strings.ToLower(strings.TrimSpace(mcp.GetString(args, "filter")))
	matches := func(parts ...string) bool {
		return filter == "" || strings.Contains(strings.ToLower(strings.Join(parts, "\n")), filter)
	}

	if cast.ToBool(args["refresh"]) {
		checkNow()
	}
	statuses := results()
	if mcp.IsReadOnlyServiceTokenContext(ctx) {
		// What a probe reports can quote an address.
		for _, status := range statuses {
			if status != nil {
				status.Message = mcp.RedactAddressesInText(status.Message)
			}
		}
	}

	inGroup := make(map[string]bool)
	groups := make([]groupView, 0)
	for _, group := range listGroups() {
		view := groupView{Name: group.Name, ConfigPath: group.ConfigPath, Servers: make([]serverView, 0, len(group.Servers))}
		addresses := make([]string, 0, len(group.Servers))
		for _, server := range group.Servers {
			inGroup[server.Socket] = true
			addresses = append(addresses, server.Address)
			view.Servers = append(view.Servers, serverView{
				Address:    server.Address,
				State:      serverState(server),
				Backup:     server.Backup,
				Weight:     server.Weight,
				healthView: newHealthView(statuses[server.Socket]),
			})
		}
		if matches(append(addresses, group.Name, group.ConfigPath)...) {
			groups = append(groups, view)
		}
	}

	direct := make([]directView, 0)
	for _, target := range targetInfos() {
		socket := upstream.SocketAddress(net.JoinHostPort(strings.Trim(target.Host, "[]"), target.Port))
		if target.Host == "" || inGroup[socket] || !matches(socket, target.ConfigPath) {
			continue
		}
		direct = append(direct, directView{
			Address: socket, ConfigPath: target.ConfigPath, healthView: newHealthView(statuses[socket]),
		})
	}
	sort.Slice(direct, func(i, j int) bool { return direct[i].Address < direct[j].Address })

	content, err := json.Marshal(map[string]any{
		"check_enabled": settings.UpstreamCheckSettings.Enabled,
		"upstreams":     groups,
		"direct":        direct,
	})
	if err != nil {
		return nil, err
	}
	return mcpgo.NewToolResultText(string(content)), nil
}

func serverState(server serverstate.Server) string {
	switch {
	case server.Down:
		return "down"
	case server.Drain:
		return "drain"
	default:
		return "on"
	}
}

// newHealthView describes a check result. No result means the check is off for
// the server or has not run yet, which says nothing about the server.
func newHealthView(status *upstream.Status) healthView {
	switch {
	case status == nil:
		return healthView{Health: healthUnknown}
	case status.CheckFailed:
		return healthView{Health: healthCheckFailed, Message: status.Message}
	case status.Online:
		return healthView{Health: healthOnline, LatencyMS: status.Latency, Message: status.Message}
	default:
		return healthView{Health: healthOffline, Message: status.Message}
	}
}
