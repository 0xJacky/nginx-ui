package analytics

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"

	"github.com/0xJacky/Nginx-UI/internal/nginx_log/logformat"
	"github.com/0xJacky/Nginx-UI/internal/nginx_log/logstore"
	"github.com/0xJacky/Nginx-UI/internal/nginx_log/searcher"
)

// UpstreamQueryRequest selects the traffic to sum up per upstream server.
type UpstreamQueryRequest struct {
	LogPaths  []string // main log paths, all logs when empty
	StartTime int64
	EndTime   int64
}

// UpstreamServerStats sums up the traffic of one upstream server. A request
// that nginx passed to several servers in turn counts for each of them.
type UpstreamServerStats struct {
	Address string `json:"address"`
	// Requests is how often nginx passed a request to the server.
	Requests int64 `json:"requests"`
	// ServerErrors counts the 5xx answers. nginx records 502 for a server it
	// could not connect to and 504 for one that did not answer in time.
	ServerErrors int64 `json:"server_errors"`
	ClientErrors int64 `json:"client_errors"`
	// Bytes is what the server sent, or what the client received when the log
	// format does not record the former.
	Bytes int64 `json:"bytes"`
	// AvgResponseTime and MaxResponseTime are in seconds and nil when no
	// response time was recorded.
	AvgResponseTime *float64 `json:"avg_response_time"`
	MaxResponseTime *float64 `json:"max_response_time"`

	responseTime  float64
	responseCount int64
}

// UpstreamStats is the traffic of every upstream server.
type UpstreamStats struct {
	// Requests counts the client requests an upstream server was involved in.
	Requests int64                  `json:"requests"`
	Servers  []*UpstreamServerStats `json:"servers"`
}

// GetUpstreamStats sums up the traffic per upstream server.
func (s *service) GetUpstreamStats(ctx context.Context, req *UpstreamQueryRequest) (*UpstreamStats, error) {
	if err := s.ValidateTimeRange(req.StartTime, req.EndTime); err != nil {
		return nil, fmt.Errorf("invalid time range: %w", err)
	}
	scanner, ok := s.searcher.(searcher.BlockScanner)
	if !ok {
		return nil, fmt.Errorf("the log index cannot be scanned")
	}

	stats := &UpstreamStats{}
	servers := map[string]*UpstreamServerStats{}
	searchReq := &searcher.SearchRequest{LogPaths: req.LogPaths, UseMainLogPath: true}
	if req.StartTime > 0 {
		searchReq.StartTime = &req.StartTime
	}
	if req.EndTime > 0 {
		searchReq.EndTime = &req.EndTime
	}
	columns := []string{"upstream_addr", "upstream_status", "upstream_times", "upstream_bytes", "bytes_sent"}
	err := scanner.Scan(ctx, searchReq, columns, func(v *logstore.BlockView) error {
		stats.addBlock(v, servers)
		return nil
	})
	if err != nil {
		return nil, err
	}

	stats.Servers = make([]*UpstreamServerStats, 0, len(servers))
	for _, server := range servers {
		if server.responseCount > 0 {
			avg := server.responseTime / float64(server.responseCount)
			server.AvgResponseTime = &avg
		}
		stats.Servers = append(stats.Servers, server)
	}
	slices.SortFunc(stats.Servers, func(a, b *UpstreamServerStats) int {
		return cmp.Or(cmp.Compare(b.Requests, a.Requests), cmp.Compare(a.Address, b.Address))
	})
	return stats, nil
}

func (stats *UpstreamStats) addBlock(v *logstore.BlockView, servers map[string]*UpstreamServerStats) {
	addrs := splitColumn{view: v, col: logstore.ColUpstreamAddr}
	statuses := splitColumn{view: v, col: logstore.ColUpstreamStatus}
	times := splitColumn{view: v, col: logstore.ColUpstreamTimes}
	sizes := splitColumn{view: v, col: logstore.ColUpstreamBytes}

	for _, row := range v.Rows {
		tried := addrs.values(row)
		if len(tried) == 0 {
			continue
		}
		stats.Requests++
		status, responseTime, size := statuses.values(row), times.values(row), sizes.values(row)
		for i, addr := range tried {
			if addr == "" || addr == "-" {
				continue
			}
			server := servers[addr]
			if server == nil {
				server = &UpstreamServerStats{Address: addr}
				servers[addr] = server
			}
			server.Requests++
			switch code, _ := strconv.Atoi(at(status, i)); {
			case code >= 500:
				server.ServerErrors++
			case code >= 400:
				server.ClientErrors++
			}
			if seconds, err := strconv.ParseFloat(at(responseTime, i), 64); err == nil {
				server.responseTime += seconds
				server.responseCount++
				if server.MaxResponseTime == nil || seconds > *server.MaxResponseTime {
					server.MaxResponseTime = &seconds
				}
			}
			if n, err := strconv.ParseInt(at(size, i), 10, 64); err == nil {
				server.Bytes += n
			} else if len(size) == 0 && i == len(tried)-1 {
				// The last server is the one whose answer the client got.
				server.Bytes += v.BytesSent(row)
			}
		}
	}
}

func at(values []string, i int) string {
	if i < len(values) {
		return values[i]
	}
	return ""
}

// splitColumn splits the lists of a column, each distinct one only once.
type splitColumn struct {
	view  *logstore.BlockView
	col   logstore.Column
	lists map[uint32][]string
}

func (c *splitColumn) values(row int) []string {
	id, dict := c.view.StringID(c.col, row)
	list, ok := c.lists[id]
	if !ok {
		if c.lists == nil {
			c.lists = map[uint32][]string{}
		}
		list = logformat.Split(dict[id])
		c.lists[id] = list
	}
	return list
}
