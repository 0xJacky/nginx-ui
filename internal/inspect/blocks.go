package inspect

import (
	"context"
	"errors"
	"net/netip"
	"strings"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/security/blocklist"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/uozi-tech/cosy/logger"
)

// BlocklistKind is the blocklist source kind that serves the inspection
// blocks. A block denies nothing until a person creates a blocklist source of
// this kind and applies it to sites: that is where enforcement is enabled.
const BlocklistKind = "inspect"

// Block errors.
var (
	ErrBadNetwork = errors.New("inspect: not an address or network that can be blocked")
	// ErrBlocksSelf refuses a block that would lock out the person asking.
	ErrBlocksSelf = errors.New("inspect: the network contains your own address")
	// ErrBlocksLoopback refuses a block of the local host, which Nginx UI and
	// nginx use to reach each other.
	ErrBlocksLoopback = errors.New("inspect: the network contains the loopback address")
)

// minBlockTTL bounds how soon the blocklist runner is asked to come back for
// the next expiry.
const minBlockTTL = 30

// blockSource serves the active blocks as a blocklist source kind.
type blockSource struct{}

func init() { blocklist.RegisterSource(blockSource{}) }

// Kinds implements blocklist.Source.
func (blockSource) Kinds() []blocklist.Kind {
	return []blocklist.Kind{{
		Kind:           BlocklistKind,
		Name:           "Traffic inspection blocks",
		Fields:         []blocklist.KindField{},
		RefreshSeconds: 300,
	}}
}

// Fetch implements blocklist.Source: the active network blocks, and the time
// until the next one expires so that it leaves the file on time.
func (blockSource) Fetch(ctx context.Context, _ string, _ map[string]string) (blocklist.Result, error) {
	blocks, err := ActiveBlocks(ctx, time.Now())
	if err != nil {
		return blocklist.Result{}, err
	}
	return resultOf(blocks, time.Now()), nil
}

func resultOf(blocks []*model.InspectBlock, now time.Time) blocklist.Result {
	var result blocklist.Result
	var next time.Time
	for _, b := range blocks {
		if b.ExpiresAt != nil && (next.IsZero() || b.ExpiresAt.Before(next)) {
			next = *b.ExpiresAt
		}
		if b.CIDR != "" {
			result.Entries = append(result.Entries, blocklist.Entry{CIDR: b.CIDR, Reason: b.Reason})
		}
	}
	if !next.IsZero() {
		result.TTLSeconds = max(int(next.Sub(now).Seconds())+1, minBlockTTL)
	}
	return result
}

// ActiveBlocks returns the blocks that have not expired.
func ActiveBlocks(ctx context.Context, now time.Time) ([]*model.InspectBlock, error) {
	q := query.InspectBlock
	return q.WithContext(ctx).Where(q.Where(q.ExpiresAt.IsNull()).Or(q.ExpiresAt.Gt(now))).Order(q.ID).Find()
}

// BlockRequest describes a block to add.
type BlockRequest struct {
	CIDR   string
	Reason string
	Rule   string
	Origin string
	By     string
	// Duration ends the block after this long; 0 keeps it.
	Duration time.Duration
	// Requester is the address of the person asking, which the block must
	// not contain. Empty for automatic blocks.
	Requester string
}

// normalize parses a network the way the blocklist renders it.
func normalize(cidr string) (string, netip.Prefix, error) {
	prefix, ok := blocklist.ParseEntry(cidr)
	if !ok {
		return "", netip.Prefix{}, ErrBadNetwork
	}
	return blocklist.FormatPrefix(prefix), prefix, nil
}

// AddBlock stores a block. An active block of the same network is updated
// instead: its reason, and its end when the new one lasts longer.
func AddBlock(ctx context.Context, req BlockRequest, now time.Time) (*model.InspectBlock, error) {
	cidr, prefix, err := normalize(req.CIDR)
	if err != nil {
		return nil, err
	}
	if containsLoopback(prefix) {
		return nil, ErrBlocksLoopback
	}
	if req.Requester != "" {
		if addr, err := netip.ParseAddr(req.Requester); err == nil && prefix.Contains(addr.Unmap()) {
			return nil, ErrBlocksSelf
		}
	}
	if req.Origin == "" {
		req.Origin = model.InspectBlockManual
	}
	var expires *time.Time
	if req.Duration > 0 {
		t := now.Add(req.Duration)
		expires = &t
	}

	q := query.InspectBlock
	found, err := q.WithContext(ctx).Where(q.CIDR.Eq(cidr)).
		Where(q.Where(q.ExpiresAt.IsNull()).Or(q.ExpiresAt.Gt(now))).Limit(1).Find()
	if err != nil {
		return nil, err
	}
	if len(found) > 0 {
		existing := found[0]
		existing.Reason = req.Reason
		if existing.ExpiresAt != nil && (expires == nil || expires.After(*existing.ExpiresAt)) {
			existing.ExpiresAt = expires
		}
		if req.Origin == model.InspectBlockManual {
			existing.Origin = req.Origin
			existing.CreatedBy = req.By
		}
		return existing, q.WithContext(ctx).Save(existing)
	}

	block := &model.InspectBlock{
		CIDR:      cidr,
		Reason:    strings.TrimSpace(req.Reason),
		Rule:      req.Rule,
		Origin:    req.Origin,
		CreatedBy: req.By,
		ExpiresAt: expires,
	}
	return block, q.WithContext(ctx).Create(block)
}

// RemoveBlock deletes a block. It stays in the recycle bin of the table.
func RemoveBlock(ctx context.Context, id uint64) error {
	q := query.InspectBlock
	_, err := q.WithContext(ctx).Where(q.ID.Eq(id)).Delete()
	return err
}

// IsBlocked reports whether an active block covers addr.
func IsBlocked(blocks []*model.InspectBlock, addr string) bool {
	a, err := netip.ParseAddr(addr)
	if err != nil {
		return false
	}
	a = a.Unmap()
	for _, b := range blocks {
		if p, ok := blocklist.ParseEntry(b.CIDR); ok && p.Contains(a) {
			return true
		}
	}
	return false
}

// RefreshSources writes the blocks into the file of every enabled blocklist
// source of the inspection kind now, instead of at its next refresh.
func RefreshSources(ctx context.Context) error {
	q := query.BlocklistSource
	sources, err := q.WithContext(ctx).Where(q.Kind.Eq(BlocklistKind), q.Enabled.Is(true)).Find()
	if err != nil {
		return err
	}
	var errs []error
	for _, source := range sources {
		updated, err := blocklist.Default().Refresh(ctx, source.ID)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if updated.LastStatus == model.RefreshStatusFailed {
			logger.Warnf("inspect: blocklist source %d: %s", source.ID, updated.LastMessage)
			errs = append(errs, errors.New(updated.LastMessage))
		}
	}
	return errors.Join(errs...)
}

var loopbackV4 = netip.MustParsePrefix("127.0.0.0/8")

func containsLoopback(prefix netip.Prefix) bool {
	return prefix.Overlaps(loopbackV4) || prefix.Contains(netip.IPv6Loopback())
}
