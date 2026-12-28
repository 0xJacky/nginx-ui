package inspect

import (
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/inspect"
	"github.com/0xJacky/Nginx-UI/internal/mcp"
	mcpgo "github.com/mark3labs/mcp-go/mcp"
	"github.com/spf13/cast"
)

var errBadTime = errors.New("argument 'since' takes a duration such as 15m, 6h or 7d, and 'from' and 'to' an RFC 3339 time or Unix seconds")

// filterOptions are the parameters of every tool that reads traffic. They
// are the fields of inspect.Filter, so a value one tool returns, such as a
// host or a rule, narrows the next call.
func filterOptions() []mcpgo.ToolOption {
	str := func(name, description string) mcpgo.ToolOption {
		return mcpgo.WithString(name, mcpgo.Description(description))
	}
	num := func(name, description string) mcpgo.ToolOption {
		return mcpgo.WithNumber(name, mcpgo.Description(description))
	}
	return []mcpgo.ToolOption{
		str("since", "How far back to look, such as 15m, 6h or 7d. Defaults to the last hour. Ignored when from is given"),
		str("from", "Start of the time range, RFC 3339 or Unix seconds"),
		str("to", "End of the time range, RFC 3339 or Unix seconds. Defaults to now"),
		mcpgo.WithString("kind", mcpgo.Enum(string(inspect.KindHTTP), string(inspect.KindStream)), mcpgo.Description("Only HTTP requests or only stream sessions")),
		str("host", "Exact host (the Host header, or the SNI of a stream)"),
		str("client", "Exact client address"),
		str("country", "Two-letter country code of the client"),
		str("method", "HTTP method"),
		str("path", "Exact path, without the query string"),
		str("path_like", "Text the path contains"),
		str("status", "Exact status such as 404, or a class such as 5xx"),
		str("upstream", "Exact upstream address"),
		str("sni", "Exact TLS server name"),
		str("tls_protocol", "TLS protocol, such as TLSv1.3"),
		str("user_agent", "Exact user agent"),
		num("server_port", "Port nginx received the request on"),
		str("rule", "Detection rule id, such as sqli"),
		str("category", "Detection category, such as injection"),
		mcpgo.WithString("min_severity", mcpgo.Enum(string(inspect.SeverityInfo), string(inspect.SeverityLow), string(inspect.SeverityMedium), string(inspect.SeverityHigh), string(inspect.SeverityCritical)), mcpgo.Description("Keep requests and findings at least this severe")),
		mcpgo.WithBoolean("flagged", mcpgo.Description("Keep only requests with at least one finding")),
		num("min_duration_ms", "Keep requests that took at least this long"),
		num("min_bytes_received", "Keep requests at least this large, such as uploads"),
		str("where", `Conditions the single fields cannot express, as JSON: {"op":"and","groups":[{"op":"or","conditions":[{"field":"status","operator":"gte","value":"500"}]}]}`),
	}
}

// filterOf reads the filter parameters of a call.
func filterOf(args map[string]any, now time.Time) (inspect.Filter, error) {
	f := inspect.Filter{
		Kind:             mcp.GetString(args, "kind"),
		Host:             mcp.GetString(args, "host"),
		Client:           mcp.GetString(args, "client"),
		Country:          strings.ToUpper(mcp.GetString(args, "country")),
		Method:           strings.ToUpper(mcp.GetString(args, "method")),
		Path:             mcp.GetString(args, "path"),
		PathLike:         mcp.GetString(args, "path_like"),
		Status:           mcp.GetString(args, "status"),
		Upstream:         mcp.GetString(args, "upstream"),
		SNI:              mcp.GetString(args, "sni"),
		TLSProtocol:      mcp.GetString(args, "tls_protocol"),
		UserAgent:        mcp.GetString(args, "user_agent"),
		ServerPort:       cast.ToInt(args["server_port"]),
		Rule:             mcp.GetString(args, "rule"),
		Category:         mcp.GetString(args, "category"),
		MinSeverity:      inspect.Severity(mcp.GetString(args, "min_severity")),
		Flagged:          cast.ToBool(args["flagged"]),
		MinDurationMs:    cast.ToInt64(args["min_duration_ms"]),
		MinBytesReceived: cast.ToInt64(args["min_bytes_received"]),
		Where:            mcp.GetString(args, "where"),
	}
	var err error
	if f.To, err = timeOf(mcp.GetString(args, "to")); err != nil {
		return f, err
	}
	if f.From, err = timeOf(mcp.GetString(args, "from")); err != nil {
		return f, err
	}
	if since := mcp.GetString(args, "since"); since != "" && f.From.IsZero() {
		d, err := durationOf(since)
		if err != nil {
			return f, err
		}
		end := now
		if !f.To.IsZero() && f.To.Before(now) {
			end = f.To
		}
		f.From = end.Add(-d)
	}
	return f, nil
}

func timeOf(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, nil
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		return time.Unix(n, 0), nil
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}, errBadTime
	}
	return t, nil
}

// durationOf reads a Go duration, or a whole number of days such as 7d.
func durationOf(s string) (time.Duration, error) {
	s = strings.TrimSpace(s)
	if days, ok := strings.CutSuffix(s, "d"); ok {
		n, err := strconv.Atoi(days)
		if err != nil || n <= 0 {
			return 0, errBadTime
		}
		return time.Duration(n) * 24 * time.Hour, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil || d <= 0 {
		return 0, errBadTime
	}
	return d, nil
}
