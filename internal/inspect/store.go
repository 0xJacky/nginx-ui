package inspect

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/helper"
	"github.com/klauspost/compress/zstd"
	"github.com/uozi-tech/cosy/logger"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	gormlogger "gorm.io/gorm/logger"
)

// The database keeps three kinds of rows, each with its own lifetime:
//
//   - events, single requests and sessions with every detail, for hours to
//     days and within the size budget;
//   - findings, what a rule noticed, kept for weeks even after the event
//     they point at is gone;
//   - rollups, one row per minute, kind and host with counters and a
//     latency histogram, kept as long as the findings. Dashboards over long
//     ranges read only these.

// EventRow is the stored form of an event. The columns a query filters or
// groups by are kept apart; the full event is compressed into Detail.
type EventRow struct {
	ID uint64 `gorm:"primaryKey" json:"id"`
	// Ts is in Unix milliseconds. Besides its own index it closes the
	// indexes by client and by host, and a partial index holds the events
	// with a finding only.
	Ts             int64   `gorm:"not null;index:idx_events_ts;index:idx_events_client,priority:2;index:idx_events_host,priority:2;index:idx_events_flagged,where:severity > 0" json:"ts"`
	Kind           string  `gorm:"size:8;not null" json:"kind"`
	Client         string  `gorm:"size:64;index:idx_events_client,priority:1" json:"client"`
	Country        string  `gorm:"size:8" json:"country"`
	Host           string  `gorm:"size:255;index:idx_events_host,priority:1" json:"host"`
	ServerPort     int     `json:"server_port"`
	Method         string  `gorm:"size:16" json:"method"`
	Path           string  `gorm:"size:2048" json:"path"`
	HasQuery       bool    `json:"has_query"`
	Status         int     `json:"status"`
	DurationMs     int64   `json:"duration_ms"`
	BytesSent      int64   `json:"bytes_sent"`
	BytesReceived  int64   `json:"bytes_received"`
	Upstream       string  `gorm:"size:255" json:"upstream"`
	UpstreamStatus string  `gorm:"size:64" json:"upstream_status"`
	TLSProtocol    string  `gorm:"size:16" json:"tls_protocol"`
	SNI            string  `gorm:"size:255" json:"sni"`
	UserAgent      string  `gorm:"size:512" json:"user_agent"`
	Score          float64 `json:"score"`
	Severity       int     `json:"severity"` // highest finding, see severityRank
	Rules          string  `gorm:"size:255" json:"rules"`
	// StoredBy says why the event was kept: "sample", "finding" or "error".
	StoredBy string `gorm:"size:16" json:"stored_by"`
	// Detail is the whole event as zstd compressed JSON.
	Detail []byte `json:"-"`
}

// TableName keeps the table name short and stable.
func (EventRow) TableName() string { return "events" }

// FindingRow is a stored finding.
type FindingRow struct {
	ID       uint64 `gorm:"primaryKey" json:"id"`
	Ts       int64  `gorm:"not null;index" json:"ts"`
	EventID  uint64 `gorm:"index" json:"event_id"`
	Kind     string `gorm:"size:8" json:"kind"`
	Client   string `gorm:"size:64;index" json:"client"`
	Country  string `gorm:"size:8" json:"country"`
	Host     string `gorm:"size:255" json:"host"`
	Path     string `gorm:"size:2048" json:"path"`
	Rule     string `gorm:"size:64;index" json:"rule"`
	Category string `gorm:"size:32" json:"category"`
	Severity int    `json:"severity"`
	Title    string `gorm:"size:128" json:"title"`
	Field    string `gorm:"size:32" json:"field"`
	Evidence string `gorm:"size:256" json:"evidence"`
}

// TableName keeps the table name short and stable.
func (FindingRow) TableName() string { return "findings" }

// LatencyBuckets are the upper bounds of the histogram of a rollup, in
// milliseconds; the last bucket holds everything slower. The slow end goes
// up to half an hour so that long downloads and streams do not share one
// bucket with requests that took a few seconds.
var LatencyBuckets = [...]int64{10, 25, 50, 100, 250, 500, 1000, 2500, 5000, 10_000, 30_000, 60_000, 300_000, 1_800_000}

// RollupRow sums up one minute of one kind and host.
type RollupRow struct {
	Minute        int64  `gorm:"primaryKey;autoIncrement:false" json:"minute"` // Unix seconds
	Kind          string `gorm:"primaryKey;size:8" json:"kind"`
	Host          string `gorm:"primaryKey;size:255" json:"host"`
	Requests      int64  `json:"requests"`
	Stored        int64  `json:"stored"`
	Status1xx     int64  `gorm:"column:status_1xx" json:"status_1xx"`
	Status2xx     int64  `gorm:"column:status_2xx" json:"status_2xx"`
	Status3xx     int64  `gorm:"column:status_3xx" json:"status_3xx"`
	Status4xx     int64  `gorm:"column:status_4xx" json:"status_4xx"`
	Status5xx     int64  `gorm:"column:status_5xx" json:"status_5xx"`
	BytesSent     int64  `json:"bytes_sent"`
	BytesReceived int64  `json:"bytes_received"`
	// CompletedSent and CompletedReceived are the whole size of the requests
	// that ended in the minute, where BytesSent and BytesReceived hold what
	// was transferring in it.
	CompletedSent     int64 `json:"completed_sent"`
	CompletedReceived int64 `json:"completed_received"`
	DurationSumMs     int64 `json:"duration_sum_ms"`
	DurationMaxMs     int64 `json:"duration_max_ms"`
	Findings          int64 `json:"findings"`
	Lat0              int64 `json:"-"`
	Lat1              int64 `json:"-"`
	Lat2              int64 `json:"-"`
	Lat3              int64 `json:"-"`
	Lat4              int64 `json:"-"`
	Lat5              int64 `json:"-"`
	Lat6              int64 `json:"-"`
	Lat7              int64 `json:"-"`
	Lat8              int64 `json:"-"`
	Lat9              int64 `json:"-"`
	Lat10             int64 `json:"-"`
	Lat11             int64 `json:"-"`
	Lat12             int64 `json:"-"`
	Lat13             int64 `json:"-"`
	Lat14             int64 `json:"-"`
}

// TableName keeps the table name short and stable.
func (RollupRow) TableName() string { return "rollups" }

func (r *RollupRow) latency() []*int64 {
	return []*int64{&r.Lat0, &r.Lat1, &r.Lat2, &r.Lat3, &r.Lat4, &r.Lat5, &r.Lat6, &r.Lat7, &r.Lat8, &r.Lat9,
		&r.Lat10, &r.Lat11, &r.Lat12, &r.Lat13, &r.Lat14}
}

func (r *RollupRow) add(ev *Event, stored bool, findings int) {
	r.Requests++
	if stored {
		r.Stored++
	}
	switch {
	case ev.Status >= 500:
		r.Status5xx++
	case ev.Status >= 400:
		r.Status4xx++
	case ev.Status >= 300:
		r.Status3xx++
	case ev.Status >= 200:
		r.Status2xx++
	case ev.Status >= 100:
		r.Status1xx++
	}
	r.BytesSent += ev.BytesSent
	r.BytesReceived += receivedOf(ev)
	r.CompletedSent += ev.BytesSent
	r.CompletedReceived += receivedOf(ev)
	ms := int64(ev.Duration * 1000)
	r.DurationSumMs += ms
	r.DurationMaxMs = max(r.DurationMaxMs, ms)
	bucket := len(LatencyBuckets)
	for i, bound := range LatencyBuckets {
		if ms < bound {
			bucket = i
			break
		}
	}
	*r.latency()[bucket]++
	r.Findings += int64(findings)
}

// severityRank orders severities for storage; 0 means no finding.
func severityRank(s Severity) int {
	switch s {
	case SeverityInfo:
		return 1
	case SeverityLow:
		return 2
	case SeverityMedium:
		return 3
	case SeverityHigh:
		return 4
	case SeverityCritical:
		return 5
	}
	return 0
}

// SeverityOfRank is the inverse of severityRank.
func SeverityOfRank(rank int) Severity {
	switch rank {
	case 1:
		return SeverityInfo
	case 2:
		return SeverityLow
	case 3:
		return SeverityMedium
	case 4:
		return SeverityHigh
	case 5:
		return SeverityCritical
	}
	return ""
}

// Store is the inspection database.
type Store struct {
	db *gorm.DB
	// export reads for the downloads. A download lasts as long as the
	// client takes to receive it; on the one connection of db it would hold
	// up the writer, whose batches would time out and be lost. A reader of
	// a database in WAL mode does not block the writer.
	export *gorm.DB
	// read answers the dashboards, which send many queries at once: on the
	// connection of db they would hold up the writer in the same way.
	read *gorm.DB
	path string

	enc *zstd.Encoder
	dec *zstd.Decoder

	mu          sync.Mutex
	maintenance MaintenanceReport
}

// OpenStore opens or creates the database at path. A new database uses
// incremental auto vacuum, so freed pages can be returned to the file system
// a few at a time instead of by a full VACUUM.
func OpenStore(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, err
	}
	helper.EnsurePrivateSQLiteFile(path)
	dsn := path + "?_journal_mode=WAL&_busy_timeout=5000&_synchronous=NORMAL&_auto_vacuum=incremental&_foreign_keys=0"
	if strings.HasPrefix(path, "file:") {
		dsn = path
	}
	db, sqlDB, err := openPool(dsn)
	if err != nil {
		return nil, err
	}
	helper.RestrictSQLiteDatabaseAccess(path)
	s := &Store{db: db, export: db, read: db, path: path}
	opened := false
	defer func() {
		if !opened {
			_ = s.Close()
		}
	}()
	// SQLite writes one at a time; one connection avoids lock contention
	// between the writer and maintenance.
	sqlDB.SetMaxOpenConns(1)

	// A file created by another program, or before the pragma applied,
	// gets incremental vacuum by one full VACUUM.
	var autoVacuum int
	if err := db.Raw("PRAGMA auto_vacuum").Scan(&autoVacuum).Error; err != nil {
		return nil, err
	}
	if autoVacuum != 2 {
		// Without it the database works, but only returns space when it is
		// purged, so a failure does not keep inspection from starting.
		err := db.Exec("PRAGMA auto_vacuum = INCREMENTAL").Error
		if err == nil {
			err = db.Exec("VACUUM").Error
		}
		if err != nil {
			logger.Warn("inspect: turn on incremental vacuum:", err)
		}
	}
	if err := db.AutoMigrate(&EventRow{}, &FindingRow{}, &RollupRow{}); err != nil {
		return nil, err
	}
	s.enc, err = zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.SpeedDefault), zstd.WithEncoderConcurrency(1))
	if err != nil {
		return nil, err
	}
	s.dec, err = zstd.NewReader(nil, zstd.WithDecoderConcurrency(1))
	if err != nil {
		return nil, err
	}
	// A name of the "file:" form may be a database in memory, which a
	// second connection would not see: the downloads share db then.
	if !strings.HasPrefix(path, "file:") {
		export, exportDB, err := openPool(dsn + "&_query_only=1")
		if err != nil {
			return nil, err
		}
		exportDB.SetMaxOpenConns(maxExports)
		s.export = export
		read, readDB, err := openPool(dsn + "&_query_only=1")
		if err != nil {
			return nil, err
		}
		readDB.SetMaxOpenConns(maxReads)
		s.read = read
	}
	opened = true
	return s, nil
}

// openPool opens a connection pool. Every pool gets a configuration of its
// own: gorm keeps the pointer and stores the connection pool in it, so two
// that shared one would both end up on the pool opened last.
func openPool(dsn string) (*gorm.DB, *sql.DB, error) {
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger:                 gormlogger.Discard,
		SkipDefaultTransaction: true,
		PrepareStmt:            true,
	})
	if err != nil {
		return nil, nil, err
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, nil, err
	}
	return db, sqlDB, nil
}

// maxExports bounds the downloads that read at the same time; more wait for
// one of them to finish.
const maxExports = 2

// maxReads bounds the queries that run at the same time.
const maxReads = 4

// Close closes the database.
func (s *Store) Close() error {
	if s.dec != nil {
		s.dec.Close()
	}
	for _, pool := range []*gorm.DB{s.export, s.read} {
		if pool == s.db {
			continue
		}
		if poolDB, err := pool.DB(); err == nil {
			_ = poolDB.Close()
		}
	}
	sqlDB, err := s.db.DB()
	if err != nil {
		return err
	}
	return sqlDB.Close()
}

// Path is the database file.
func (s *Store) Path() string { return s.path }

// Record is an event and what the detector made of it, on its way to the
// database.
type Record struct {
	Event    *Event
	Result   Result
	Store    bool
	StoredBy string
	// RollupHost replaces the host the request counts under in the rollups,
	// when the hosts of a minute are over their limit.
	RollupHost string
}

// Batch is what the writer flushes in one transaction.
type Batch struct {
	Records []Record
	rollups map[rollupKey]*RollupRow
}

type rollupKey struct {
	minute int64
	kind   Kind
	host   string
}

func hostOf(ev *Event) string {
	if ev.Kind == KindStream {
		if ev.PrereadSNI != "" {
			return ev.PrereadSNI
		}
		return ev.ServerAddr + ":" + itoa(ev.ServerPort)
	}
	return strings.ToLower(ev.Host)
}

// Add counts r in the rollups and keeps it for writing when it is stored.
func (b *Batch) Add(r Record) {
	if b.rollups == nil {
		b.rollups = map[rollupKey]*RollupRow{}
	}
	host := r.RollupHost
	if host == "" {
		host = hostOf(r.Event)
	}
	key := rollupKey{minute: r.Event.Time.Unix() / 60 * 60, kind: r.Event.Kind, host: host}
	row := b.rollups[key]
	if row == nil {
		row = &RollupRow{Minute: key.minute, Kind: string(key.kind), Host: key.host}
		b.rollups[key] = row
	}
	row.add(r.Event, r.Store, len(r.Result.Findings))
	b.spread(r.Event, key, row)
	if r.Store {
		b.Records = append(b.Records, r)
	}
}

// spread moves the bytes of a request that lasted over a minute from the
// minute it ended to the minutes it was transferring. The request itself,
// its status and its latency stay counted in the minute it ended.
func (b *Batch) spread(ev *Event, key rollupKey, row *RollupRow) {
	sent, received := ev.BytesSent, receivedOf(ev)
	if ev.Duration*1000 < spreadMinMs || (sent == 0 && received == 0) {
		return
	}
	row.BytesSent -= sent
	row.BytesReceived -= received
	spreadBytes(ev.Time, time.Duration(ev.Duration*float64(time.Second)), sent, received, func(minute, s, r int64) {
		k := rollupKey{minute: minute, kind: key.kind, host: key.host}
		dst := b.rollups[k]
		if dst == nil {
			dst = &RollupRow{Minute: minute, Kind: string(k.kind), Host: k.host}
			b.rollups[k] = dst
		}
		dst.BytesSent += s
		dst.BytesReceived += r
	})
}

// Len is the number of records waiting.
func (b *Batch) Len() int { return len(b.Records) + len(b.rollups) }

func (s *Store) row(r Record) (*EventRow, error) {
	ev := r.Event
	detail, err := json.Marshal(ev)
	if err != nil {
		return nil, err
	}
	ts := ev.Time.UnixMilli()
	row := &EventRow{
		Ts:             ts,
		Kind:           string(ev.Kind),
		Client:         ev.RemoteAddr,
		Country:        ev.Country,
		Host:           hostOf(ev),
		ServerPort:     ev.ServerPort,
		Method:         ev.Method,
		Path:           truncateUTF8(ev.URI, 2048),
		HasQuery:       ev.Query != "",
		Status:         ev.Status,
		DurationMs:     int64(ev.Duration * 1000),
		BytesSent:      ev.BytesSent,
		BytesReceived:  ev.BytesReceived,
		Upstream:       truncateUTF8(ev.UpstreamAddr, 255),
		UpstreamStatus: truncateUTF8(ev.UpstreamStatus, 64),
		TLSProtocol:    ev.TLSProtocol,
		SNI:            truncateUTF8(firstNonEmpty(ev.TLSServerName, ev.PrereadSNI), 255),
		UserAgent:      truncateUTF8(ev.UserAgent, 512),
		Score:          r.Result.Score,
		Detail:         s.enc.EncodeAll(detail, nil),
		StoredBy:       r.StoredBy,
	}
	if ev.Kind == KindHTTP {
		row.BytesReceived = ev.RequestLength
	}
	var ids []string
	for _, f := range r.Result.Findings {
		row.Severity = max(row.Severity, severityRank(f.Severity))
		ids = append(ids, f.Rule)
	}
	row.Rules = truncateUTF8(strings.Join(ids, ","), 255)
	return row, nil
}

// Write stores a batch in one transaction: the stored events, their
// findings and the rollups, which are added to the rows of their minute.
// Only stored events keep their findings; the rollups count the others.
func (s *Store) Write(ctx context.Context, b *Batch) error {
	if b.Len() == 0 {
		return nil
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, r := range b.Records {
			var eventID uint64
			if r.Store {
				row, err := s.row(r)
				if err != nil {
					return err
				}
				if err := tx.Create(row).Error; err != nil {
					return err
				}
				eventID = row.ID
			}
			for _, f := range r.Result.Findings {
				fr := &FindingRow{
					Ts:       r.Event.Time.UnixMilli(),
					EventID:  eventID,
					Kind:     string(r.Event.Kind),
					Client:   r.Event.RemoteAddr,
					Country:  r.Event.Country,
					Host:     hostOf(r.Event),
					Path:     truncateUTF8(r.Event.URI, 2048),
					Rule:     f.Rule,
					Category: f.Category,
					Severity: severityRank(f.Severity),
					Title:    f.Title,
					Field:    f.Field,
					Evidence: truncateUTF8(f.Evidence, 256),
				}
				if err := tx.Create(fr).Error; err != nil {
					return err
				}
			}
		}
		for _, row := range b.rollups {
			err := tx.Clauses(clause.OnConflict{
				Columns: []clause.Column{{Name: "minute"}, {Name: "kind"}, {Name: "host"}},
				DoUpdates: clause.Assignments(map[string]any{
					"requests":           gorm.Expr("requests + ?", row.Requests),
					"stored":             gorm.Expr("stored + ?", row.Stored),
					"status_1xx":         gorm.Expr("status_1xx + ?", row.Status1xx),
					"status_2xx":         gorm.Expr("status_2xx + ?", row.Status2xx),
					"status_3xx":         gorm.Expr("status_3xx + ?", row.Status3xx),
					"status_4xx":         gorm.Expr("status_4xx + ?", row.Status4xx),
					"status_5xx":         gorm.Expr("status_5xx + ?", row.Status5xx),
					"bytes_sent":         gorm.Expr("bytes_sent + ?", row.BytesSent),
					"bytes_received":     gorm.Expr("bytes_received + ?", row.BytesReceived),
					"completed_sent":     gorm.Expr("completed_sent + ?", row.CompletedSent),
					"completed_received": gorm.Expr("completed_received + ?", row.CompletedReceived),
					"duration_sum_ms":    gorm.Expr("duration_sum_ms + ?", row.DurationSumMs),
					"duration_max_ms":    gorm.Expr("MAX(duration_max_ms, ?)", row.DurationMaxMs),
					"findings":           gorm.Expr("findings + ?", row.Findings),
					"lat0":               gorm.Expr("lat0 + ?", row.Lat0),
					"lat1":               gorm.Expr("lat1 + ?", row.Lat1),
					"lat2":               gorm.Expr("lat2 + ?", row.Lat2),
					"lat3":               gorm.Expr("lat3 + ?", row.Lat3),
					"lat4":               gorm.Expr("lat4 + ?", row.Lat4),
					"lat5":               gorm.Expr("lat5 + ?", row.Lat5),
					"lat6":               gorm.Expr("lat6 + ?", row.Lat6),
					"lat7":               gorm.Expr("lat7 + ?", row.Lat7),
					"lat8":               gorm.Expr("lat8 + ?", row.Lat8),
					"lat9":               gorm.Expr("lat9 + ?", row.Lat9),
					"lat10":              gorm.Expr("lat10 + ?", row.Lat10),
					"lat11":              gorm.Expr("lat11 + ?", row.Lat11),
					"lat12":              gorm.Expr("lat12 + ?", row.Lat12),
					"lat13":              gorm.Expr("lat13 + ?", row.Lat13),
					"lat14":              gorm.Expr("lat14 + ?", row.Lat14),
				}),
			}).Create(row).Error
			if err != nil {
				return err
			}
		}
		return nil
	})
}

// ErrNotFound is returned for an event that is not, or no longer, stored.
var ErrNotFound = errors.New("inspect: event not found")

// EventDetail is a stored event with all it carried and its findings.
type EventDetail struct {
	Row      EventRow     `json:"row"`
	Event    *Event       `json:"event"`
	Findings []FindingRow `json:"findings"`
}

// Event returns the stored event id.
func (s *Store) Event(ctx context.Context, id uint64) (*EventDetail, error) {
	var row EventRow
	err := s.read.WithContext(ctx).First(&row, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	raw, err := s.dec.DecodeAll(row.Detail, nil)
	if err != nil {
		return nil, err
	}
	ev := &Event{}
	if err := json.Unmarshal(raw, ev); err != nil {
		return nil, err
	}
	detail := &EventDetail{Row: row, Event: ev, Findings: []FindingRow{}}
	err = s.read.WithContext(ctx).Where("event_id = ?", id).Order("severity DESC").Find(&detail.Findings).Error
	return detail, err
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func itoa(n int) string { return strconv.Itoa(n) }
