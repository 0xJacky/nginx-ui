package analytics

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/nginx_log/indexer"
	"github.com/0xJacky/Nginx-UI/internal/nginx_log/logstore"
	"github.com/0xJacky/Nginx-UI/internal/nginx_log/searcher"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// upstreamService indexes raw lines and returns the service that reads them.
func upstreamService(t *testing.T, group string, lines []string) Service {
	t.Helper()
	indexer.InitLogParser()
	store, err := logstore.Open(t.TempDir(), logstore.Options{BlockRows: 3})
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	w, err := store.Writer(group, group)
	require.NoError(t, err)
	_, _, err = indexer.ParseLogStreamBatches(context.Background(), strings.NewReader(strings.Join(lines, "\n")+"\n"), group,
		func(docs []*indexer.LogDocument) error {
			for _, doc := range docs {
				if err := w.Append(indexer.LogDocumentToRow(doc), 0); err != nil {
					return err
				}
			}
			return nil
		})
	require.NoError(t, err)
	require.NoError(t, w.Flush())
	return NewService(searcher.NewColumnarSearcher(searcher.DefaultSearcherConfig(), store))
}

func upstreamLine(at time.Time, sent int, addr, status, seconds, received string) string {
	line := fmt.Sprintf(`203.0.113.7 - - [%s] "GET / HTTP/1.1" 200 %d "-" "curl/8.4.0"`, at.Format("02/Jan/2006:15:04:05 -0700"), sent)
	if addr == "" {
		return line
	}
	return line + fmt.Sprintf(` 0.500 upstream_addr="%s" upstream_status="%s" upstream_response_time="%s" upstream_bytes_received="%s"`,
		addr, status, seconds, received)
}

func TestUpstreamStats(t *testing.T) {
	const group = "/var/log/nginx/access.log"
	at := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	s := upstreamService(t, group, []string{
		upstreamLine(at, 10, "", "", "", ""),
		upstreamLine(at, 20, "-", "-", "-", "-"),
		upstreamLine(at, 100, "a:80", "200", "0.100", "300"),
		upstreamLine(at, 100, "a:80, b:80", "502, 200", "0.300, 0.050", "0, 400"),
		upstreamLine(at, 100, "a:80, b:80 : c:80", "504, 404 : 200", "-, 0.150 : 0.200", "0, 10 : 20"),
		upstreamLine(at.Add(24*time.Hour), 100, "a:80", "200", "9.000", "300"),
	})

	stats, err := s.GetUpstreamStats(context.Background(), &UpstreamQueryRequest{
		LogPaths:  []string{group},
		StartTime: at.Add(-time.Hour).Unix(),
		EndTime:   at.Add(time.Hour).Unix(),
	})
	require.NoError(t, err)
	assert.EqualValues(t, 3, stats.Requests)
	require.Len(t, stats.Servers, 3)

	a, b, c := stats.Servers[0], stats.Servers[1], stats.Servers[2]
	assert.Equal(t, "a:80", a.Address)
	assert.EqualValues(t, 3, a.Requests)
	assert.EqualValues(t, 2, a.ServerErrors)
	assert.EqualValues(t, 300, a.Bytes)
	assert.InDelta(t, 0.2, *a.AvgResponseTime, 1e-9)
	assert.InDelta(t, 0.3, *a.MaxResponseTime, 1e-9)

	assert.Equal(t, "b:80", b.Address)
	assert.EqualValues(t, 2, b.Requests)
	assert.EqualValues(t, 1, b.ClientErrors)
	assert.EqualValues(t, 410, b.Bytes)

	assert.Equal(t, "c:80", c.Address)
	assert.EqualValues(t, 20, c.Bytes)

	all, err := s.GetUpstreamStats(context.Background(), &UpstreamQueryRequest{})
	require.NoError(t, err)
	assert.EqualValues(t, 4, all.Requests)

	other, err := s.GetUpstreamStats(context.Background(), &UpstreamQueryRequest{LogPaths: []string{"/var/log/nginx/other.log"}})
	require.NoError(t, err)
	assert.Empty(t, other.Servers)
}

// Without a size per server, what the client received counts for the server
// that answered it.
func TestUpstreamStatsWithoutUpstreamSizes(t *testing.T) {
	const group = "/var/log/nginx/access.log"
	at := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	s := upstreamService(t, group, []string{upstreamLine(at, 100, "a:80, b:80", "502, 200", "0.1, 0.1", "-")})
	stats, err := s.GetUpstreamStats(context.Background(), &UpstreamQueryRequest{})
	require.NoError(t, err)
	require.Len(t, stats.Servers, 2)
	assert.Zero(t, stats.Servers[0].Bytes)
	assert.EqualValues(t, 100, stats.Servers[1].Bytes)
}
