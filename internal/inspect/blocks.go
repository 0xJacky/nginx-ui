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
	"github.com/uozi-tech/cosy/geoip"
	"github.com/uozi-tech/cosy/logger"
	"gorm.io/gen"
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
	// ErrExcepted refuses a block of a network that an exception covers
	// whole, which would deny nothing.
	ErrExcepted = errors.New("inspect: the network is in the exceptions")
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

// Fetch implements blocklist.Source: the active network blocks, the networks
// of the blocked countries, and the time until the next block ends so that it
// leaves the file on time. The exceptions are cut out of all of them. Without
// the GeoLite database a country cannot be expanded; the fetch then fails and
// the file keeps its last content rather than letting a blocked country in.
func (blockSource) Fetch(ctx context.Context, _ string, _ map[string]string) (blocklist.Result, error) {
	now := time.Now()
	blocks, err := ActiveBlocks(ctx, now)
	if err != nil {
		return blocklist.Result{}, err
	}
	exceptions, err := Exceptions(ctx)
	if err != nil {
		return blocklist.Result{}, err
	}
	result, err := resultOf(blocks, countries, now)
	if err != nil {
		return blocklist.Result{}, err
	}
	result.Entries = exceptEntries(result.Entries, exceptionPrefixes(exceptions))
	return result, nil
}

func resultOf(blocks []*model.InspectBlock, x *countryExpander, now time.Time) (blocklist.Result, error) {
	var result blocklist.Result
	var next time.Time
	var codes []string
	reasons := map[string]string{}
	for _, b := range blocks {
		if b.Country != "" {
			if _, ok := reasons[b.Country]; !ok {
				codes = append(codes, b.Country)
			}
			reasons[b.Country] = b.Reason
		}
		if b.ExpiresAt != nil && (next.IsZero() || b.ExpiresAt.Before(next)) {
			next = *b.ExpiresAt
		}
		if b.CIDR != "" {
			result.Entries = append(result.Entries, blocklist.Entry{CIDR: b.CIDR, Reason: b.Reason})
		}
	}
	if len(codes) > 0 {
		networks, err := x.Networks(codes)
		if err != nil {
			return blocklist.Result{}, err
		}
		for _, code := range codes {
			reason := "country " + code
			if r := reasons[code]; r != "" {
				reason += ": " + r
			}
			for _, prefix := range networks[code] {
				result.Entries = append(result.Entries, blocklist.Entry{CIDR: blocklist.FormatPrefix(prefix), Reason: reason})
			}
		}
	}
	if !next.IsZero() {
		result.TTLSeconds = max(int(next.Sub(now).Seconds())+1, minBlockTTL)
	}
	return result, nil
}

// ActiveBlocks returns the blocks that have not expired.
func ActiveBlocks(ctx context.Context, now time.Time) ([]*model.InspectBlock, error) {
	q := query.InspectBlock
	return q.WithContext(ctx).Where(q.Where(q.ExpiresAt.IsNull()).Or(q.ExpiresAt.Gt(now))).Order(q.ID).Find()
}

// BlockRequest describes a block to add.
type BlockRequest struct {
	// CIDR is an address or network to block, or empty with Country.
	CIDR string
	// Country is a two-letter country code whose networks are blocked.
	Country string
	Reason  string
	Rule    string
	Origin  string
	By      string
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

// AddBlock stores a block of a network or a country. An active block of the
// same network or country is updated instead: its reason, and its end when
// the new one lasts longer.
func AddBlock(ctx context.Context, req BlockRequest, now time.Time) (*model.InspectBlock, error) {
	q := query.InspectBlock
	var cidr, country string
	var same gen.Condition
	if req.Country != "" {
		code, err := checkCountry(req)
		if err != nil {
			return nil, err
		}
		country, same = code, q.Country.Eq(code)
	} else {
		normalized, err := checkNetwork(ctx, req)
		if err != nil {
			return nil, err
		}
		cidr, same = normalized, q.CIDR.Eq(normalized)
	}
	if req.Origin == "" {
		req.Origin = model.InspectBlockManual
	}
	var expires *time.Time
	if req.Duration > 0 {
		t := now.Add(req.Duration)
		expires = &t
	}

	found, err := q.WithContext(ctx).Where(same).
		Where(q.Where(q.ExpiresAt.IsNull()).Or(q.ExpiresAt.Gt(now))).Limit(1).Find()
	if err != nil {
		return nil, err
	}
	if len(found) > 0 {
		existing := found[0]
		existing.Reason = strings.TrimSpace(req.Reason)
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
		Country:   country,
		Reason:    strings.TrimSpace(req.Reason),
		Rule:      req.Rule,
		Origin:    req.Origin,
		CreatedBy: req.By,
		ExpiresAt: expires,
	}
	return block, q.WithContext(ctx).Create(block)
}

// checkNetwork normalizes a network and refuses the loopback network, one
// that contains the requester, and one that an exception covers whole. A
// network that only contains an exception is kept: the exception is cut out
// of it when the blocks are served.
func checkNetwork(ctx context.Context, req BlockRequest) (string, error) {
	cidr, prefix, err := normalize(req.CIDR)
	if err != nil {
		return "", err
	}
	if containsLoopback(prefix) {
		return "", ErrBlocksLoopback
	}
	exceptions, err := Exceptions(ctx)
	if err != nil {
		return "", err
	}
	for _, p := range exceptionPrefixes(exceptions) {
		if p.Bits() <= prefix.Bits() && p.Overlaps(prefix) {
			return "", ErrExcepted
		}
	}
	if req.Requester != "" {
		if addr, err := netip.ParseAddr(req.Requester); err == nil && prefix.Contains(addr.Unmap()) {
			return "", ErrBlocksSelf
		}
	}
	return cidr, nil
}

// checkCountry normalizes a country code, refuses the country of the
// requester, and needs the database that turns a country into networks.
func checkCountry(req BlockRequest) (string, error) {
	if req.CIDR != "" {
		return "", ErrBadNetwork
	}
	code, err := NormalizeCountry(req.Country)
	if err != nil {
		return "", err
	}
	if !countries.Available() {
		return "", ErrNoCountryDB
	}
	if req.Requester != "" && strings.EqualFold(geoip.ParseIP(req.Requester), code) {
		return "", ErrBlocksSelf
	}
	return code, nil
}

// RemoveBlock deletes a block. It stays in the recycle bin of the table.
func RemoveBlock(ctx context.Context, id uint64) error {
	q := query.InspectBlock
	_, err := q.WithContext(ctx).Where(q.ID.Eq(id)).Delete()
	return err
}

// expiredBlockGrace is how long an expired block stays listed, so that the
// blocks page still shows what ended recently.
const expiredBlockGrace = 24 * time.Hour

// PurgeExpiredBlocks deletes the blocks that expired more than a day before
// now. Auto-block adds a row for every client it blocks, which would
// otherwise pile up. It returns how many it deleted.
func PurgeExpiredBlocks(ctx context.Context, now time.Time) (int64, error) {
	if model.UseDB() == nil {
		return 0, nil
	}
	q := query.InspectBlock
	cutoff := now.Add(-expiredBlockGrace)
	info, err := q.WithContext(ctx).Unscoped().
		Where(q.ExpiresAt.Lt(cutoff)).Delete()
	return info.RowsAffected, err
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
