package inspect

import (
	"context"
	"net/netip"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/security/blocklist"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func netsOf(values ...string) []netip.Prefix {
	out := make([]netip.Prefix, 0, len(values))
	for _, v := range values {
		p, ok := blocklist.ParseEntry(v)
		if !ok {
			panic(v)
		}
		out = append(out, p)
	}
	return out
}

func covers(networks []netip.Prefix, addr string) bool {
	a := netip.MustParseAddr(addr)
	for _, p := range networks {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

func TestSubtract(t *testing.T) {
	block := netsOf("203.0.113.0/24")[0]

	assert.Equal(t, []netip.Prefix{block}, subtract(block, netsOf("198.51.100.7", "2001:db8::/32")), "no overlap")
	assert.Empty(t, subtract(block, netsOf("203.0.0.0/16")), "inside an exception")
	assert.Empty(t, subtract(block, netsOf("203.0.113.0/24")), "the same network")

	// One address out of a /24 leaves 8 networks that cover the other 255.
	rest := subtract(block, netsOf("203.0.113.7"))
	assert.Len(t, rest, 8)
	assert.False(t, covers(rest, "203.0.113.7"))
	for _, addr := range []string{"203.0.113.0", "203.0.113.6", "203.0.113.8", "203.0.113.255"} {
		assert.True(t, covers(rest, addr), addr)
	}

	// Two holes, and IPv6.
	rest = subtract(block, netsOf("203.0.113.7", "203.0.113.128/25"))
	assert.False(t, covers(rest, "203.0.113.7"))
	assert.False(t, covers(rest, "203.0.113.200"))
	assert.True(t, covers(rest, "203.0.113.100"))

	v6 := subtract(netsOf("2001:db8::/32")[0], netsOf("2001:db8::42"))
	assert.Len(t, v6, 96)
	assert.False(t, covers(v6, "2001:db8::42"))
	assert.True(t, covers(v6, "2001:db8::43"))
	assert.True(t, covers(v6, "2001:db8:ffff::1"))
}

func TestExceptEntries(t *testing.T) {
	entries := []blocklist.Entry{
		{CIDR: "198.51.100.0/30", Reason: "abuse"},
		{CIDR: "203.0.113.7", Reason: "scan"},
		{CIDR: "garbage"},
	}
	assert.Equal(t, entries, exceptEntries(entries, nil))

	got := exceptEntries(entries, netsOf("198.51.100.1", "203.0.113.7"))
	assert.ElementsMatch(t, []blocklist.Entry{
		{CIDR: "198.51.100.0", Reason: "abuse"},
		{CIDR: "198.51.100.2/31", Reason: "abuse"},
		{CIDR: "garbage"},
	}, got)
}

func TestExceptionsLifecycle(t *testing.T) {
	setupBlocks(t)
	ctx := context.Background()
	now := time.Now()

	_, _, err := AddException(ctx, ExceptionRequest{CIDR: "not-an-ip"}, now)
	assert.ErrorIs(t, err, ErrBadNetwork)

	// Blocks inside a new exception are removed, others stay.
	_, err = AddBlock(ctx, BlockRequest{CIDR: "198.51.100.9"}, now)
	require.NoError(t, err)
	_, err = AddBlock(ctx, BlockRequest{CIDR: "198.51.100.0/24"}, now)
	require.NoError(t, err)
	_, err = AddBlock(ctx, BlockRequest{CIDR: "203.0.113.5"}, now)
	require.NoError(t, err)

	exception, removed, err := AddException(ctx, ExceptionRequest{CIDR: " 198.51.100.9/30 ", Reason: "monitor", By: "admin"}, now)
	require.NoError(t, err)
	assert.Equal(t, "198.51.100.8/30", exception.CIDR)
	assert.Equal(t, 1, removed)

	// The same network again updates the reason.
	again, _, err := AddException(ctx, ExceptionRequest{CIDR: "198.51.100.8/30", Reason: "health checks"}, now)
	require.NoError(t, err)
	assert.Equal(t, exception.ID, again.ID)
	list, err := Exceptions(ctx)
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, "health checks", list[0].Reason)

	// A block inside the exception is refused; one around it is kept.
	_, err = AddBlock(ctx, BlockRequest{CIDR: "198.51.100.10"}, now)
	assert.ErrorIs(t, err, ErrExcepted)
	_, err = AddBlock(ctx, BlockRequest{CIDR: "198.51.0.0/16"}, now)
	require.NoError(t, err)

	// The served list leaves the exception out of the networks around it.
	result, err := blockSource{}.Fetch(ctx, "", nil)
	require.NoError(t, err)
	var served []netip.Prefix
	for _, entry := range result.Entries {
		served = append(served, netsOf(entry.CIDR)...)
	}
	assert.False(t, covers(served, "198.51.100.9"))
	assert.True(t, covers(served, "198.51.100.12"))
	assert.True(t, covers(served, "198.51.7.1"))
	assert.True(t, covers(served, "203.0.113.5"))

	require.NoError(t, RemoveException(ctx, exception.ID))
	list, err = Exceptions(ctx)
	require.NoError(t, err)
	assert.Empty(t, list)
	count, err := query.InspectException.Count()
	require.NoError(t, err)
	assert.Zero(t, count)
}

func TestAutoBlockSkipsExceptions(t *testing.T) {
	b, rec := newTestBlocker()
	b.add = func(context.Context, BlockRequest, time.Time) (*model.InspectBlock, error) {
		return nil, ErrExcepted
	}
	req := autoBlockRequest{addr: netip.MustParseAddr("203.0.113.7"), score: 40, rule: "sqli", duration: time.Hour}
	now := time.Now()
	assert.False(t, b.block(context.Background(), req, now))
	assert.Zero(t, b.blocked.Load())
	assert.Empty(t, rec.requests)

	// Remembered, so its next events are not offered again.
	b.consider(enforcing(10, 60), "203.0.113.7", critical, now.Add(time.Minute))
	assert.Empty(t, b.in)
}
