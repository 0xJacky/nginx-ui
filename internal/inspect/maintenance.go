package inspect

import (
	"context"
	"os"
	"strconv"
	"time"
)

// Policy says how long rows live and how big the database may grow.
type Policy struct {
	// EventRetention is how long events are kept.
	EventRetention time.Duration
	// FindingRetention is how long findings and rollups are kept.
	FindingRetention time.Duration
	// MaxBytes is the size budget of the database. Above it the oldest
	// rows are removed until the data fits in 80% of it: rollups and findings
	// beyond 30% each, then the events, the rollups, and the findings last,
	// see evict.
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
	EvictedFindings int64     `json:"evicted_findings"`
	EvictedRollups  int64     `json:"evicted_rollups"`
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
	db := s.read.WithContext(ctx)
	db.Model(&EventRow{}).Count(&u.Events)
	db.Model(&FindingRow{}).Count(&u.Findings)
	db.Model(&RollupRow{}).Count(&u.Rollups)
	db.Model(&EventRow{}).Select("COALESCE(MIN(ts), 0)").Scan(&u.OldestEvent)
	return u
}

// evictOrder is what eviction removes, oldest first: the events, which take
// most of the space, then the rollups, which grow with random Host headers,
// and the findings last. Findings are few and what an administrator looks
// for, so traffic that only adds rollups can not push them out.
var evictOrder = []struct{ table, column string }{
	{"events", "ts"}, {"rollups", "minute"}, {"findings", "ts"},
}

// evict removes the oldest rows while the data exceeds the budget, a table
// at a time in evictOrder, and returns how many it removed of each.
func (s *Store) evict(ctx context.Context, budget int64) ([]int64, error) {
	removed := make([]int64, len(evictOrder))
	if s.usedBytes(ctx) <= budget {
		return removed, nil
	}
	target := budget * 8 / 10
	// The rollups may take their share only: they live for weeks, and once
	// they filled the budget every stored request would have to go for them.
	trimmed, err := s.trim(ctx, rollupShare, budget*3/10)
	if err != nil {
		return removed, err
	}
	removed[1] = trimmed
	// So do the findings: a script without a User-Agent leaves one a request.
	if removed[2], err = s.trim(ctx, findingShare, budget*3/10); err != nil {
		return removed, err
	}
	if s.usedBytes(ctx) <= target {
		return removed, nil
	}
	for i, t := range evictOrder {
		n, err := s.evictTable(ctx, t.table, t.column, target)
		removed[i] += n
		if err != nil || s.usedBytes(ctx) <= target {
			return removed, err
		}
	}
	return removed, nil
}

// tableShare is a table that may take a part of the budget only.
type tableShare struct {
	table string
	// row and index estimate the bytes of a row and of its index entries.
	// Clients choose the host and the path, so a row can take many times what
	// an ordinary one does.
	row, index string
	// order is what goes first.
	order string
}

var (
	rollupShare = tableShare{
		table: "rollups", row: "90 + LENGTH(CAST(host AS BLOB))", order: "minute",
		// Hosts come in no order, which leaves the pages of their index
		// partly empty.
		index: "(30 + LENGTH(CAST(host AS BLOB))) * 3 / 2",
	}
	// The findings of the least severity go first, and of one the oldest.
	findingShare = tableShare{
		table: "findings",
		row: "70 + LENGTH(client) + LENGTH(rule) + LENGTH(title) + LENGTH(CAST(host AS BLOB))" +
			" + LENGTH(CAST(path AS BLOB)) + LENGTH(CAST(evidence AS BLOB))",
		index: "80 + LENGTH(client) + LENGTH(rule)",
		order: "severity, ts",
	}
)

// size is the estimate of a row with its share of the page: a page of 4096 bytes
// holds whole rows, so one of 2100 bytes takes a page of its own.
func (t tableShare) size() string {
	return "4096 / MAX(1, 4050 / (" + t.row + ")) + " + t.index
}

// trim removes rows of a table until it takes at most limit bytes, and returns
// how many.
func (s *Store) trim(ctx context.Context, t tableShare, limit int64) (int64, error) {
	var total int64
	for range 10 {
		var is struct{ Rows, Bytes int64 }
		err := s.db.WithContext(ctx).Raw("SELECT COUNT(*) AS rows, COALESCE(SUM(" + t.size() + "), 0) AS bytes FROM " + t.table).Scan(&is).Error
		if err != nil || is.Bytes <= limit {
			return total, err
		}
		// The share to remove is estimated from the average row, then checked
		// again.
		for left := is.Rows*(is.Bytes-limit)/is.Bytes + 1; left > 0; left -= deleteChunk {
			res := s.db.WithContext(ctx).Exec("DELETE FROM "+t.table+" WHERE rowid IN (SELECT rowid FROM "+t.table+
				" ORDER BY "+t.order+" LIMIT ?)", min(left, deleteChunk))
			if res.Error != nil {
				return total, res.Error
			}
			total += res.RowsAffected
			if res.RowsAffected == 0 {
				return total, nil
			}
		}
	}
	return total, nil
}

// vacuumPages is how many pages one step of returnSpace frees, so the writer
// gets its turn in between.
const vacuumPages = 2000

// returnSpace gives the free pages back to the file system and returns how
// many. SQLite frees one page for each row it is asked for, so the rows have
// to be read to the end.
func (s *Store) returnSpace(ctx context.Context) (int64, error) {
	before := s.pragma(ctx, "freelist_count")
	for left := before; left > 0; {
		rows, err := s.db.WithContext(ctx).Raw("PRAGMA incremental_vacuum(" + strconv.Itoa(vacuumPages) + ")").Rows()
		if err != nil {
			return before - left, err
		}
		for rows.Next() {
			continue
		}
		err = rows.Err()
		_ = rows.Close()
		now := s.pragma(ctx, "freelist_count")
		if err != nil || now >= left {
			return before - now, err
		}
		left = now
	}
	return before, nil
}

// evictTable removes the oldest rows of a table until the data fits in
// target. The share to remove is estimated from the number of rows, then
// checked again, since a page is only free once all of its rows are gone.
func (s *Store) evictTable(ctx context.Context, table, column string, target int64) (int64, error) {
	var total int64
	db := s.db.WithContext(ctx)
	for range 10 {
		used := s.usedBytes(ctx)
		if used <= target {
			return total, nil
		}
		var count int64
		if err := db.Table(table).Count(&count).Error; err != nil || count == 0 {
			return total, err
		}
		remove := max(int64(float64(count)*float64(used-target)/float64(used)), deleteChunk/10)
		var cutoff int64
		err := db.Table(table).Select(column).Order(column).Offset(int(min(remove, count-1))).Limit(1).Scan(&cutoff).Error
		if err != nil {
			return total, err
		}
		n, err := s.deleteBefore(ctx, table, column, cutoff+1)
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
		var removed []int64
		removed, err = s.evict(ctx, p.MaxBytes)
		r.EvictedEvents, r.EvictedRollups, r.EvictedFindings = removed[0], removed[1], removed[2]
		note(err)
	}
	r.FreedPages, err = s.returnSpace(ctx)
	note(err)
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
