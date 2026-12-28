package inspect

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/security/blocklist"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/uozi-tech/cosy/logger"
)

const (
	// autoBlockQueue bounds the clients waiting to be blocked. A client
	// that does not fit is offered again by its next event.
	autoBlockQueue = 256
	// refreshDelay gathers the blocks of a burst into one write of the
	// sources and one reload of nginx.
	refreshDelay = 5 * time.Second
	// maxRemembered bounds the clients the blocker remembers as blocked.
	maxRemembered = 10000
)

// autoBlockRequest is a client the detector scored over the threshold.
type autoBlockRequest struct {
	addr     netip.Addr
	score    float64
	rule     string
	duration time.Duration
}

// autoBlocker blocks clients in the enforce mode. The pipeline only offers
// clients to it; the database and nginx are reached from its own goroutine,
// so a slow reload never holds up the inspection of traffic.
type autoBlocker struct {
	in chan autoBlockRequest

	mu sync.Mutex
	// until remembers the clients already blocked, so that their next
	// events are not offered again.
	until map[netip.Addr]time.Time

	add     func(context.Context, BlockRequest, time.Time) (*model.InspectBlock, error)
	refresh func(context.Context) error
	exempt  func(netip.Addr) bool
	delay   time.Duration

	blocked atomic.Uint64
}

func newAutoBlocker() *autoBlocker {
	return &autoBlocker{
		in:      make(chan autoBlockRequest, autoBlockQueue),
		until:   map[netip.Addr]time.Time{},
		add:     AddBlock,
		refresh: RefreshSources,
		exempt:  exempt,
		delay:   refreshDelay,
	}
}

// consider offers the client of an event when the enforce mode is on and its
// score reached the threshold. It never blocks.
func (b *autoBlocker) consider(cfg *settings.Inspect, remote string, res Result, now time.Time) {
	if b == nil || !cfg.IsEnforcing() || len(res.Findings) == 0 || res.Score < cfg.GetAutoBlockScore() {
		return
	}
	addr, err := netip.ParseAddr(remote)
	if err != nil {
		return
	}
	addr = addr.Unmap()
	b.mu.Lock()
	until, known := b.until[addr]
	b.mu.Unlock()
	if known && now.Before(until) {
		return
	}
	select {
	case b.in <- autoBlockRequest{addr: addr, score: res.Score, rule: worstRule(res.Findings), duration: cfg.GetAutoBlockDuration()}:
	default:
	}
}

// clientProven reports whether the client of an event is who it says. An
// address from the PROXY protocol is as good as the peer that sent it: anybody
// who reaches such a port directly can name somebody else.
func clientProven(ev *Event) bool {
	if ev.PeerAddr == "" {
		return true
	}
	if ev.PeerAddr == "unix:" {
		return true
	}
	peer, err := netip.ParseAddr(ev.PeerAddr)
	return err == nil && exempt(peer.Unmap())
}

// worstRule is the rule of the most severe finding.
func worstRule(findings []Finding) string {
	rule, rank := "", -1
	for _, f := range findings {
		if r := severityRank(f.Severity); r > rank {
			rule, rank = f.Rule, r
		}
	}
	return rule
}

// run blocks the offered clients until ctx ends.
func (b *autoBlocker) run(ctx context.Context) {
	timer := time.NewTimer(b.delay)
	timer.Stop()
	pending := false
	for {
		select {
		case <-ctx.Done():
			if pending {
				// Blocks stored but not yet written still reach nginx at
				// the next refresh of the source.
				logger.Info("inspect: blocks wait for the next refresh of the blocklist sources")
			}
			return
		case req := <-b.in:
			if b.block(ctx, req, time.Now()) && !pending {
				pending = true
				timer.Reset(b.delay)
			}
		case <-timer.C:
			pending = false
			if err := b.refresh(ctx); err != nil {
				logger.Warn("inspect: refresh blocklist sources:", err)
			}
		}
	}
}

// block stores the block of one client and reports whether it is new.
func (b *autoBlocker) block(ctx context.Context, req autoBlockRequest, now time.Time) bool {
	b.mu.Lock()
	if until, ok := b.until[req.addr]; ok && now.Before(until) {
		b.mu.Unlock()
		return false
	}
	b.mu.Unlock()
	if b.exempt(req.addr) {
		// Remembered so that its events are not offered on every request.
		b.remember(req.addr, now.Add(req.duration), now)
		return false
	}
	block, err := b.add(ctx, BlockRequest{
		CIDR:     req.addr.String(),
		Reason:   fmt.Sprintf("risk score %.0f, %s", req.score, req.rule),
		Rule:     req.rule,
		Origin:   model.InspectBlockAuto,
		By:       "inspect",
		Duration: req.duration,
	}, now)
	if errors.Is(err, ErrExcepted) {
		b.remember(req.addr, now.Add(req.duration), now)
		return false
	}
	if err != nil {
		logger.Warn("inspect: block", req.addr, ":", err)
		return false
	}
	until := now.Add(req.duration)
	if block.ExpiresAt == nil {
		until = now.Add(24 * time.Hour)
	} else if block.ExpiresAt.After(until) {
		until = *block.ExpiresAt
	}
	b.remember(req.addr, until, now)
	b.blocked.Add(1)
	logger.Info("inspect: blocked", req.addr, "with", block.Reason)
	return true
}

func (b *autoBlocker) remember(addr netip.Addr, until, now time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.until) >= maxRemembered {
		for a, u := range b.until {
			if !now.Before(u) {
				delete(b.until, a)
			}
		}
		if len(b.until) >= maxRemembered {
			// Every one is still blocked: forget all, a client offered
			// again is only looked up in the database once more.
			clear(b.until)
		}
	}
	b.until[addr] = until
}

// exempt reports whether an address is never blocked automatically: the
// local host and private networks, which include Nginx UI, nginx and the
// proxies in front of them, and the IP whitelist and trusted proxies of the
// settings. The exceptions of traffic inspection are checked by AddBlock.
func exempt(addr netip.Addr) bool {
	if addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() ||
		addr.IsUnspecified() || addr.IsMulticast() {
		return true
	}
	for _, list := range [][]string{settings.AuthSettings.IPWhiteList, settings.AuthSettings.TrustedProxies} {
		for _, entry := range list {
			if prefix, ok := blocklist.ParseEntry(entry); ok && prefix.Contains(addr) {
				return true
			}
		}
	}
	return false
}
