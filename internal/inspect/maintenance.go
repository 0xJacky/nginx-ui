package inspect

import (
	"context"
	"os"
	"time"
)

// Policy says how long rows live and how big the database may grow.
type Policy struct {
	// EventRetention is how long events are kept.
	EventRetention time.Duration
	// FindingRetention is how long findings and rollups are kept.
	FindingRetention time.Duration
	// MaxBytes is the size budget of the database. Above it the oldest
	// events are removed until the data fits in 80% of it.
	MaxBytes int64
}

// MaintenanceReport tells what the last maintenance did.
type MaintenanceReport struct {
	At              time.Time `json:"at"`
	Took            float64   `json:"took_seconds"`
	ExpiredEvents   int64     `json:"expired_events"`
	ExpiredFindings int64     `json:"expired_findings"`
	ExpiredRollups  int64     `json:"expired_rollups"`
	EvictedEvents   int64     `json:"evicted_events"`
	FreedPages      int64     `json:"freed_pages"`
	Error           string    `json:"error,omitempty"`
}

// deleteChunk bounds the rows one statement deletes, so the writer never
// waits long for the database.
const deleteChunk = 5000

// deleteBefore removes the rows of table older than ts in chunks.
func (s *Store) deleteBefore(ctx context.Context, table, column string, ts int64) (int64, error) {
	var total int64
	for {
		res := s.db.WithContext(ctx).Exec(
			"DELETE FROM "+table+" WHERE rowid IN (SELECT rowid FROM "+table+" WHERE "+column+" < ? LIMIT ?)",
			ts, deleteChunk,
		)
		if res.Error != nil {
			return total, res.Error
		}
		total += res.RowsAffected
		if res.RowsAffected < deleteChunk || ctx.Err() != nil {
			return total, ctx.Err()
		}
	}
}

// Usage is the size of the database.
type Usage struct {
	// FileBytes is the size of the database file and its write-ahead log.
	FileBytes int64 `json:"file_bytes"`
	// UsedBytes is the part of the file that holds data; the rest is free
	// pages waiting to be returned.
	UsedBytes int64 `json:"used_bytes"`
	Events    int64 `json:"events"`
	Findings  int64 `json:"findings"`
	Rollups   int64 `json:"rollups"`
	// OldestEvent is the time of the oldest stored event, Unix milliseconds.
	OldestEvent int64 `json:"oldest_event"`
}

func (s *Store) pragma(ctx context.Context, name string) int64 {
	// Row() returns nil when the statement fails, as it does once ctx is
	// cancelled, so Scan of gorm, which reports the error, is used instead.
	var v int64
	if err := s.db.WithContext(ctx).Raw("PRAGMA " + name).Scan(&v).Error; err != nil {
		return 0
	}
	return v
}

func (s *Store) usedBytes(ctx context.Context) int64 {
	pageSize := s.pragma(ctx, "page_size")
	return (s.pragma(ctx, "page_count") - s.pragma(ctx, "freelist_count")) * pageSize
}

// Usage measures the database.
func (s *Store) Usage(ctx context.Context) Usage {
	u := Usage{UsedBytes: s.usedBytes(ctx)}
	for _, suffix := range []string{"", "-wal"} {
		if info, err := os.Stat(s.path + suffix); err == nil {
			u.FileBytes += info.Size()
		}
	}
	db := s.db.WithContext(ctx)
	db.Model(&EventRow{}).Count(&u.Events)
	db.Model(&FindingRow{}).Count(&u.Findings)
	db.Model(&RollupRow{}).Count(&u.Rollups)
	db.Model(&EventRow{}).Select("COALESCE(MIN(ts), 0)").Scan(&u.OldestEvent)
	return u
}

// evict removes the oldest events while the data exceeds the budget. The
// share to remove is estimated from the size of the events, then checked
// again, since a page is only free once all of its rows are gone.
func (s *Store) evict(ctx context.Context, budget int64) (int64, error) {
	var total int64
	target := budget * 8 / 10
	for range 10 {
		used := s.usedBytes(ctx)
		if used <= budget && total == 0 || used <= target {
			return total, nil
		}
		var count int64
		if err := s.db.WithContext(ctx).Model(&EventRow{}).Count(&count).Error; err != nil || count == 0 {
			return total, err
		}
		remove := max(int64(float64(count)*float64(used-target)/float64(used)), deleteChunk/10)
		var cutoff int64
		err := s.db.WithContext(ctx).Model(&EventRow{}).Select("ts").Order("ts").Offset(int(min(remove, count-1))).Limit(1).Scan(&cutoff).Error
		if err != nil {
			return total, err
		}
		n, err := s.deleteBefore(ctx, "events", "ts", cutoff+1)
		total += n
		if err != nil || n == 0 {
			return total, err
		}
	}
	return total, nil
}

// Maintain expires old rows, keeps the database within its budget and returns
// freed space to the file system: incremental vacuum frees pages without the
// full copy a VACUUM makes, and a checkpoint truncates the write-ahead log.
func (s *Store) Maintain(ctx context.Context, p Policy, now time.Time) MaintenanceReport {
	start := time.Now()
	r := MaintenanceReport{At: now}
	var errs []string
	note := func(err error) {
		if err != nil {
			errs = append(errs, err.Error())
		}
	}
	var err error
	if p.EventRetention > 0 {
		r.ExpiredEvents, err = s.deleteBefore(ctx, "events", "ts", now.Add(-p.EventRetention).UnixMilli())
		note(err)
	}
	if p.FindingRetention > 0 {
		r.ExpiredFindings, err = s.deleteBefore(ctx, "findings", "ts", now.Add(-p.FindingRetention).UnixMilli())
		note(err)
		r.ExpiredRollups, err = s.deleteBefore(ctx, "rollups", "minute", now.Add(-p.FindingRetention).Unix())
		note(err)
	}
	if p.MaxBytes > 0 {
		r.EvictedEvents, err = s.evict(ctx, p.MaxBytes)
		note(err)
	}
	r.FreedPages = s.pragma(ctx, "freelist_count")
	note(s.db.WithContext(ctx).Exec("PRAGMA incremental_vacuum").Error)
	note(s.db.WithContext(ctx).Exec("PRAGMA wal_checkpoint(TRUNCATE)").Error)
	note(s.db.WithContext(ctx).Exec("PRAGMA optimize").Error)
	if len(errs) > 0 {
		r.Error = errs[0]
	}
	r.Took = time.Since(start).Seconds()

	s.mu.Lock()
	s.maintenance = r
	s.mu.Unlock()
	return r
}

// LastMaintenance returns the report of the last maintenance.
func (s *Store) LastMaintenance() MaintenanceReport {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.maintenance
}

// Purge deletes every row and returns the space, for a person who wants to
// start over.
func (s *Store) Purge(ctx context.Context) error {
	for _, table := range []string{"events", "findings", "rollups"} {
		if err := s.db.WithContext(ctx).Exec("DELETE FROM " + table).Error; err != nil {
			return err
		}
	}
	return s.db.WithContext(ctx).Exec("VACUUM").Error
}

// OverBudget reports whether the data exceeds maxBytes, a cheap check that
// reads two pragmas only.
func (s *Store) OverBudget(ctx context.Context, maxBytes int64) bool {
	return maxBytes > 0 && s.usedBytes(ctx) > maxBytes
}
