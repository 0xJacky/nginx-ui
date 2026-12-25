package inspect

import (
	"context"
	"net/netip"
	"strings"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/security/blocklist"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
)

// Exceptions returns the addresses and networks that are never blocked.
func Exceptions(ctx context.Context) ([]*model.InspectException, error) {
	q := query.InspectException
	return q.WithContext(ctx).Order(q.ID).Find()
}

// ExceptionRequest describes an exception to add.
type ExceptionRequest struct {
	CIDR   string
	Reason string
	By     string
}

// AddException stores an exception, or updates the reason of the one with
// the same network. The active network blocks inside it, which would deny
// nothing any more, are removed; removed counts them.
func AddException(ctx context.Context, req ExceptionRequest, now time.Time) (exception *model.InspectException, removed int, err error) {
	cidr, prefix, err := normalize(req.CIDR)
	if err != nil {
		return nil, 0, err
	}
	q := query.InspectException
	found, err := q.WithContext(ctx).Where(q.CIDR.Eq(cidr)).Limit(1).Find()
	if err != nil {
		return nil, 0, err
	}
	if len(found) > 0 {
		exception = found[0]
		exception.Reason = strings.TrimSpace(req.Reason)
		exception.CreatedBy = req.By
		err = q.WithContext(ctx).Save(exception)
	} else {
		exception = &model.InspectException{CIDR: cidr, Reason: strings.TrimSpace(req.Reason), CreatedBy: req.By}
		err = q.WithContext(ctx).Create(exception)
	}
	if err != nil {
		return nil, 0, err
	}

	blocks, err := ActiveBlocks(ctx, now)
	if err != nil {
		return exception, 0, err
	}
	var inside []uint64
	for _, b := range blocks {
		if p, ok := blocklist.ParseEntry(b.CIDR); ok && prefix.Bits() <= p.Bits() && prefix.Overlaps(p) {
			inside = append(inside, b.ID)
		}
	}
	if len(inside) > 0 {
		qb := query.InspectBlock
		if _, err := qb.WithContext(ctx).Where(qb.ID.In(inside...)).Delete(); err != nil {
			return exception, 0, err
		}
	}
	return exception, len(inside), nil
}

// RemoveException deletes an exception.
func RemoveException(ctx context.Context, id uint64) error {
	q := query.InspectException
	_, err := q.WithContext(ctx).Where(q.ID.Eq(id)).Delete()
	return err
}

func exceptionPrefixes(exceptions []*model.InspectException) []netip.Prefix {
	prefixes := make([]netip.Prefix, 0, len(exceptions))
	for _, e := range exceptions {
		if p, ok := blocklist.ParseEntry(e.CIDR); ok {
			prefixes = append(prefixes, p)
		}
	}
	return prefixes
}

// exceptEntries cuts the exceptions out of the entries: an entry inside an
// exception goes, and one that contains an exception is split into the
// networks around it, which keep its reason.
func exceptEntries(entries []blocklist.Entry, exceptions []netip.Prefix) []blocklist.Entry {
	if len(exceptions) == 0 {
		return entries
	}
	out := make([]blocklist.Entry, 0, len(entries))
	for _, entry := range entries {
		prefix, ok := blocklist.ParseEntry(entry.CIDR)
		if !ok {
			// Render drops it and counts it.
			out = append(out, entry)
			continue
		}
		for _, p := range subtract(prefix, exceptions) {
			out = append(out, blocklist.Entry{CIDR: blocklist.FormatPrefix(p), Reason: entry.Reason})
		}
	}
	return out
}

// subtract returns the networks that cover prefix without the holes. A hole
// inside the prefix splits it in halves until the hole is a half of its own,
// so one address cut out of a /8 leaves 24 networks.
func subtract(prefix netip.Prefix, holes []netip.Prefix) []netip.Prefix {
	for _, hole := range holes {
		if !hole.Overlaps(prefix) {
			continue
		}
		if hole.Bits() <= prefix.Bits() {
			return nil
		}
		low, high := halves(prefix)
		return append(subtract(low, holes), subtract(high, holes)...)
	}
	return []netip.Prefix{prefix}
}

// halves splits a network into its two halves.
func halves(prefix netip.Prefix) (netip.Prefix, netip.Prefix) {
	bits := prefix.Bits()
	raw := prefix.Addr().AsSlice()
	raw[bits/8] |= 0x80 >> (bits % 8)
	high, _ := netip.AddrFromSlice(raw)
	return netip.PrefixFrom(prefix.Addr(), bits+1), netip.PrefixFrom(high, bits+1)
}
