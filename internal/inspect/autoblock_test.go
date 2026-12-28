package inspect

import (
	"context"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type blockRecorder struct {
	mu        sync.Mutex
	requests  []BlockRequest
	refreshed chan struct{}
}

func newTestBlocker() (*autoBlocker, *blockRecorder) {
	rec := &blockRecorder{refreshed: make(chan struct{}, 8)}
	b := newAutoBlocker()
	b.delay = 10 * time.Millisecond
	b.add = func(_ context.Context, req BlockRequest, now time.Time) (*model.InspectBlock, error) {
		rec.mu.Lock()
		defer rec.mu.Unlock()
		rec.requests = append(rec.requests, req)
		end := now.Add(req.Duration)
		return &model.InspectBlock{CIDR: req.CIDR, Reason: req.Reason, ExpiresAt: &end}, nil
	}
	b.refresh = func(context.Context) error {
		rec.refreshed <- struct{}{}
		return nil
	}
	return b, rec
}

func enforcing(score, minutes int) *settings.Inspect {
	return &settings.Inspect{Mode: settings.InspectModeEnforce, AutoBlockScore: score, AutoBlockMinutes: minutes}
}

var critical = Result{Score: 40, Findings: []Finding{
	{Rule: "scanner_ua", Severity: SeverityLow},
	{Rule: "sqli", Severity: SeverityCritical},
}}

func TestConsiderOnlyOffersWhenEnforcingOverTheThreshold(t *testing.T) {
	b, _ := newTestBlocker()
	now := time.Now()

	b.consider(&settings.Inspect{AutoBlockScore: 10}, "203.0.113.7", critical, now)
	b.consider(enforcing(50, 60), "203.0.113.7", critical, now)
	b.consider(enforcing(10, 60), "203.0.113.7", Result{Score: 40}, now)
	b.consider(enforcing(10, 60), "not-an-address", critical, now)
	assert.Empty(t, b.in)

	b.consider(enforcing(10, 5), "::ffff:203.0.113.7", critical, now)
	require.Len(t, b.in, 1)
	req := <-b.in
	assert.Equal(t, netip.MustParseAddr("203.0.113.7"), req.addr)
	assert.Equal(t, "sqli", req.rule)
	assert.Equal(t, 5*time.Minute, req.duration)

	var nilBlocker *autoBlocker
	nilBlocker.consider(enforcing(10, 5), "203.0.113.7", critical, now)
}

func TestBlockStoresOnceAndSkipsExempt(t *testing.T) {
	b, rec := newTestBlocker()
	ctx := context.Background()
	now := time.Now()
	req := autoBlockRequest{addr: netip.MustParseAddr("203.0.113.7"), score: 40, rule: "sqli", duration: time.Hour}

	assert.True(t, b.block(ctx, req, now))
	assert.False(t, b.block(ctx, req, now.Add(time.Minute)), "a client blocked is not blocked again")
	require.Len(t, rec.requests, 1)
	assert.Equal(t, model.InspectBlockAuto, rec.requests[0].Origin)
	assert.Equal(t, "sqli", rec.requests[0].Rule)
	assert.Equal(t, "risk score 40, sqli", rec.requests[0].Reason)
	assert.EqualValues(t, 1, b.blocked.Load())

	// Once the block ended the client is blocked again.
	assert.True(t, b.block(ctx, req, now.Add(2*time.Hour)))

	// Remembered clients are not offered by consider either.
	b.consider(enforcing(10, 60), "203.0.113.7", critical, now.Add(2*time.Hour))
	assert.Empty(t, b.in)

	for _, addr := range []string{"127.0.0.1", "10.1.2.3", "192.168.0.9", "fe80::1", "fd00::1", "::1"} {
		assert.False(t, b.block(ctx, autoBlockRequest{addr: netip.MustParseAddr(addr), duration: time.Hour}, now), addr)
	}
	assert.Len(t, rec.requests, 2)
}

func TestExemptHonorsWhitelistAndTrustedProxies(t *testing.T) {
	white, proxies := settings.AuthSettings.IPWhiteList, settings.AuthSettings.TrustedProxies
	t.Cleanup(func() { settings.AuthSettings.IPWhiteList, settings.AuthSettings.TrustedProxies = white, proxies })
	settings.AuthSettings.IPWhiteList = []string{"198.51.100.0/24"}
	settings.AuthSettings.TrustedProxies = []string{"2001:db8::7"}

	assert.True(t, exempt(netip.MustParseAddr("198.51.100.20")))
	assert.True(t, exempt(netip.MustParseAddr("2001:db8::7")))
	assert.False(t, exempt(netip.MustParseAddr("2001:db8::8")))
	assert.False(t, exempt(netip.MustParseAddr("203.0.113.7")))
}

func TestRunGathersABurstIntoOneRefresh(t *testing.T) {
	b, rec := newTestBlocker()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { b.run(ctx); close(done) }()

	now := time.Now()
	for _, addr := range []string{"203.0.113.1", "203.0.113.2", "203.0.113.3"} {
		b.consider(enforcing(10, 60), addr, critical, now)
	}
	select {
	case <-rec.refreshed:
	case <-time.After(5 * time.Second):
		t.Fatal("the sources were not refreshed")
	}
	select {
	case <-rec.refreshed:
		t.Fatal("a burst must refresh once")
	case <-time.After(100 * time.Millisecond):
	}
	cancel()
	<-done
	rec.mu.Lock()
	defer rec.mu.Unlock()
	assert.Len(t, rec.requests, 3)
}

func TestRememberIsBounded(t *testing.T) {
	b, _ := newTestBlocker()
	now := time.Now()
	for i := range maxRemembered + 10 {
		addr := netip.AddrFrom4([4]byte{100, byte(i >> 16), byte(i >> 8), byte(i)})
		b.remember(addr, now.Add(time.Hour), now)
	}
	assert.LessOrEqual(t, len(b.until), maxRemembered)
}

func TestClientProven(t *testing.T) {
	for peer, want := range map[string]bool{"": true, "127.0.0.1": true, "10.0.0.3": true, "unix:": true, "198.51.100.9": false, "junk": false} {
		if got := clientProven(&Event{RemoteAddr: "203.0.113.7", PeerAddr: peer}); got != want {
			t.Errorf("peer %q: %v", peer, got)
		}
	}
}
