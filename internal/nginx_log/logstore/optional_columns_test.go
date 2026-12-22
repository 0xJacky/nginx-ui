package logstore

import (
	"context"
	"testing"

	"github.com/klauspost/compress/zstd"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Blocks without upstream values are written the way they were before the
// columns existed, and are read next to blocks that have them.
func TestOptionalColumns(t *testing.T) {
	const group = "/var/log/nginx/access.log"
	store, err := Open(t.TempDir(), Options{BlockRows: 8})
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	w, err := store.Writer(group, group)
	require.NoError(t, err)
	// The first block has no value, the second one from its second row on.
	addrs := []string{"", "", "", "", "10.0.0.1:80", "10.0.0.2:80"}
	for i, addr := range addrs {
		if i == 3 {
			require.NoError(t, w.Flush())
		}
		require.NoError(t, w.Append(&Row{Timestamp: int64(100 + i), Method: "GET", UpstreamAddr: addr, Raw: "x"}, int64(i)))
	}
	require.NoError(t, w.Flush())

	check := func() {
		t.Helper()
		res, err := store.Search(context.Background(), &Query{}, SearchOptions{Limit: 10})
		require.NoError(t, err)
		got := map[int64]string{}
		for _, hit := range res.Hits {
			got[hit.Row.Timestamp] = hit.Row.UpstreamAddr
			assert.Equal(t, "GET", hit.Row.Method)
		}
		require.Len(t, got, len(addrs))
		for i, addr := range addrs {
			assert.Equal(t, addr, got[int64(100+i)])
		}
	}
	check()
	compacted, err := store.Compact(group)
	require.NoError(t, err)
	require.True(t, compacted)
	check()
}

func TestBlocksWithoutUpstreamValuesOmitTheColumns(t *testing.T) {
	enc, err := zstd.NewWriter(nil)
	require.NoError(t, err)
	b := newBlockBuilder()
	b.add(&Row{Timestamp: 1, Raw: "x"}, 0)
	meta, err := parseBlockHeader(b.encode(enc), 0)
	require.NoError(t, err)
	for _, p := range meta.payloads {
		assert.LessOrEqual(t, p.col, ColLevel)
	}
}
