package inspect

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
)

// Filter narrows every query the same way, so that a value picked in one view
// (a host, a client, a rule, a status) narrows all the others: that is how
// the dashboards drill down. Empty fields do not filter.
type Filter struct {
	From time.Time `json:"from" form:"from" time_format:"unix"`
	To   time.Time `json:"to" form:"to" time_format:"unix"`

	Kind     string `json:"kind,omitempty" form:"kind"`
	Host     string `json:"host,omitempty" form:"host"`
	Client   string `json:"client,omitempty" form:"client"`
	Country  string `json:"country,omitempty" form:"country"`
	Method   string `json:"method,omitempty" form:"method"`
	Path     string `json:"path,omitempty" form:"path"`
	PathLike string `json:"path_like,omitempty" form:"path_like"`
	// Status is an exact status, or a class such as "5xx".
	Status      string `json:"status,omitempty" form:"status"`
	Upstream    string `json:"upstream,omitempty" form:"upstream"`
	SNI         string `json:"sni,omitempty" form:"sni"`
	TLSProtocol string `json:"tls_protocol,omitempty" form:"tls_protocol"`
	UserAgent   string `json:"user_agent,omitempty" form:"user_agent"`
	ServerPort  int    `json:"server_port,omitempty" form:"server_port"`
	Rule        string `json:"rule,omitempty" form:"rule"`
	Category    string `json:"category,omitempty" form:"category"`
	// MinSeverity keeps events and findings at least this severe.
	MinSeverity Severity `json:"min_severity,omitempty" form:"min_severity"`
	// Flagged keeps events with at least one finding.
	Flagged bool `json:"flagged,omitempty" form:"flagged"`
	// MinDurationMs keeps slower events.
	MinDurationMs int64 `json:"min_duration_ms,omitempty" form:"min_duration_ms"`
	// MinBytesReceived keeps larger requests, such as uploads.
	MinBytesReceived int64 `json:"min_bytes_received,omitempty" form:"min_bytes_received"`
	// Where is a condition tree as JSON, see Where: groups of conditions
	// joined by and or or, for what the single fields can not say.
	Where string `json:"where,omitempty" form:"where"`
}

// ErrBadFilter is returned for a filter value that cannot be used.
var ErrBadFilter = errors.New("inspect: invalid filter")

// window returns the time range, the last hour when unset.
func (f Filter) window(now time.Time) (time.Time, time.Time) {
	to := f.To
	if to.IsZero() || to.After(now) {
		to = now
	}
	from := f.From
	if from.IsZero() || !from.Before(to) {
		from = to.Add(-time.Hour)
	}
	if epoch := time.Unix(0, 0); from.Before(epoch) {
		// Nothing is older, and a series walks from here to the end.
		from = epoch
	}
	return from, to
}

// statusRange reads "404" or "4xx".
func statusRange(s string) (int, int, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	if len(s) == 3 && strings.HasSuffix(s, "xx") && s[0] >= '1' && s[0] <= '5' {
		lo := int(s[0]-'0') * 100
		return lo, lo + 99, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 100 || n > 599 {
		return 0, 0, ErrBadFilter
	}
	return n, n, nil
}

// likeEscape escapes the wildcards of a LIKE pattern.
func likeEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// events applies the filter to the events table.
func (f Filter) events(db *gorm.DB, now time.Time) (*gorm.DB, error) {
	from, to := f.window(now)
	q := db.Model(&EventRow{}).Where("ts >= ? AND ts < ?", from.UnixMilli(), to.UnixMilli())
	if f.Kind != "" {
		q = q.Where("kind = ?", f.Kind)
	}
	if f.Host != "" {
		q = q.Where("host = ?", strings.ToLower(f.Host))
	}
	if f.Client != "" {
		q = q.Where("client = ?", f.Client)
	}
	if f.Country != "" {
		q = q.Where("country = ?", strings.ToUpper(f.Country))
	}
	if f.Method != "" {
		q = q.Where("method = ?", strings.ToUpper(f.Method))
	}
	if f.Path != "" {
		q = q.Where("path = ?", f.Path)
	}
	if f.PathLike != "" {
		q = q.Where(`path LIKE ? ESCAPE '\'`, "%"+likeEscape(f.PathLike)+"%")
	}
	if f.Status != "" {
		lo, hi, err := statusRange(f.Status)
		if err != nil {
			return nil, err
		}
		q = q.Where("status BETWEEN ? AND ?", lo, hi)
	}
	if f.Upstream != "" {
		q = q.Where("upstream = ?", f.Upstream)
	}
	if f.SNI != "" {
		q = q.Where("sni = ?", f.SNI)
	}
	if f.TLSProtocol != "" {
		q = q.Where("tls_protocol = ?", f.TLSProtocol)
	}
	if f.UserAgent != "" {
		q = q.Where("user_agent = ?", f.UserAgent)
	}
	if f.ServerPort != 0 {
		q = q.Where("server_port = ?", f.ServerPort)
	}
	if f.Rule != "" {
		// Rules is a comma separated list of rule ids.
		q = q.Where(`(',' || rules || ',') LIKE ? ESCAPE '\'`, "%,"+likeEscape(f.Rule)+",%")
	}
	if f.Category != "" {
		q = q.Where("id IN (SELECT event_id FROM findings WHERE category = ? AND ts >= ? AND ts < ?)", f.Category, from.UnixMilli(), to.UnixMilli())
	}
	if rank := severityRank(f.MinSeverity); rank > 0 {
		q = q.Where("severity >= ?", rank)
	} else if f.Flagged {
		q = q.Where("severity > 0")
	}
	if f.MinBytesReceived > 0 {
		q = q.Where("bytes_received >= ?", f.MinBytesReceived)
	}
	if f.Where != "" {
		w, err := parseWhere(f.Where)
		if err != nil {
			return nil, err
		}
		clause, args, err := w.sql()
		if err != nil {
			return nil, err
		}
		if clause != "" {
			q = q.Where(clause, args...)
		}
	}
	if f.MinDurationMs > 0 {
		q = q.Where("duration_ms >= ?", f.MinDurationMs)
	}
	return q, nil
}

// findings applies the filter to the findings table. Filters on columns
// findings do not have are applied through the event they belong to.
func (f Filter) findings(db *gorm.DB, now time.Time) (*gorm.DB, error) {
	from, to := f.window(now)
	q := db.Model(&FindingRow{}).Where("ts >= ? AND ts < ?", from.UnixMilli(), to.UnixMilli())
	if f.Kind != "" {
		q = q.Where("kind = ?", f.Kind)
	}
	if f.Host != "" {
		q = q.Where("host = ?", strings.ToLower(f.Host))
	}
	if f.Client != "" {
		q = q.Where("client = ?", f.Client)
	}
	if f.Country != "" {
		q = q.Where("country = ?", strings.ToUpper(f.Country))
	}
	if f.Path != "" {
		q = q.Where("path = ?", f.Path)
	}
	if f.PathLike != "" {
		q = q.Where(`path LIKE ? ESCAPE '\'`, "%"+likeEscape(f.PathLike)+"%")
	}
	if f.Rule != "" {
		q = q.Where("rule = ?", f.Rule)
	}
	if f.Category != "" {
		q = q.Where("category = ?", f.Category)
	}
	if rank := severityRank(f.MinSeverity); rank > 0 {
		q = q.Where("severity >= ?", rank)
	}
	if f.Method != "" || f.Status != "" || f.Upstream != "" || f.SNI != "" || f.TLSProtocol != "" || f.UserAgent != "" || f.ServerPort != 0 || f.MinDurationMs > 0 || f.MinBytesReceived > 0 || f.Where != "" {
		sub := f
		sub.Rule, sub.Category, sub.MinSeverity, sub.Flagged = "", "", "", false
		events, err := sub.events(db.Session(&gorm.Session{NewDB: true}), now)
		if err != nil {
			return nil, err
		}
		q = q.Where("event_id IN (?)", events.Select("id"))
	}
	return q, nil
}

// rollupOnly reports whether the filter can be answered from the rollups,
// which only know the time, kind and host.
func (f Filter) rollupOnly() bool {
	g := f
	g.From, g.To, g.Kind, g.Host = time.Time{}, time.Time{}, "", ""
	return g == Filter{}
}

// Page is a page of events, newest first.
type Page struct {
	Events []EventRow `json:"events"`
	// Next is the cursor of the next page, 0 at the end.
	Next uint64 `json:"next"`
	// NextOffset is the offset of the next page of a sorted list, 0 at the
	// end.
	NextOffset int `json:"next_offset,omitempty"`
}

// Events lists events, newest first. before is the cursor of a previous page.
func (s *Store) Events(ctx context.Context, f Filter, before uint64, limit int, now time.Time) (*Page, error) {
	limit = min(max(limit, 1), 500)
	q, err := f.events(s.read.WithContext(ctx), now)
	if err != nil {
		return nil, err
	}
	if before > 0 {
		q = q.Where("id < ?", before)
	}
	page := &Page{Events: []EventRow{}}
	if err := q.Omit("detail").Order("id DESC").Limit(limit + 1).Find(&page.Events).Error; err != nil {
		return nil, err
	}
	if len(page.Events) > limit {
		page.Events = page.Events[:limit]
		page.Next = page.Events[limit-1].ID
	}
	return page, nil
}

// eventSorts are the columns events can be sorted by, by their JSON name.
var eventSorts = map[string]string{
	"ts":             "ts",
	"client":         "client",
	"country":        "country",
	"host":           "host",
	"method":         "method",
	"path":           "path",
	"status":         "status",
	"duration_ms":    "duration_ms",
	"bytes_sent":     "bytes_sent",
	"bytes_received": "bytes_received",
	"score":          "score",
	"severity":       "severity",
}

// SortedEvents lists events ordered by a column, such as the largest
// requests first, a page at a time from offset. Ties keep the newest first.
func (s *Store) SortedEvents(ctx context.Context, f Filter, sortBy string, desc bool, offset, limit int, now time.Time) (*Page, error) {
	column, ok := eventSorts[sortBy]
	if !ok {
		return nil, ErrBadFilter
	}
	limit = min(max(limit, 1), 500)
	offset = max(offset, 0)
	q, err := f.events(s.read.WithContext(ctx), now)
	if err != nil {
		return nil, err
	}
	dir := "ASC"
	if desc {
		dir = "DESC"
	}
	page := &Page{Events: []EventRow{}}
	if err := q.Omit("detail").Order(column + " " + dir).Order("id DESC").
		Offset(offset).Limit(limit + 1).Find(&page.Events).Error; err != nil {
		return nil, err
	}
	if len(page.Events) > limit {
		page.Events = page.Events[:limit]
		page.NextOffset = offset + limit
	}
	return page, nil
}

// FindingPage is a page of findings, newest first.
type FindingPage struct {
	Findings []FindingRow `json:"findings"`
	Next     uint64       `json:"next"`
}

// Findings lists findings, newest first.
func (s *Store) Findings(ctx context.Context, f Filter, before uint64, limit int, now time.Time) (*FindingPage, error) {
	limit = min(max(limit, 1), 500)
	q, err := f.findings(s.read.WithContext(ctx), now)
	if err != nil {
		return nil, err
	}
	if before > 0 {
		q = q.Where("id < ?", before)
	}
	page := &FindingPage{Findings: []FindingRow{}}
	if err := q.Order("id DESC").Limit(limit + 1).Find(&page.Findings).Error; err != nil {
		return nil, err
	}
	if len(page.Findings) > limit {
		page.Findings = page.Findings[:limit]
		page.Next = page.Findings[limit-1].ID
	}
	return page, nil
}

// Overview sums up the traffic a filter selects.
type Overview struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
	// Source is "rollups" when every request counted, "events" when only
	// the stored ones did: then Sampled says the numbers are a sample.
	Source        string  `json:"source"`
	Sampled       bool    `json:"sampled"`
	Requests      int64   `json:"requests"`
	Stored        int64   `json:"stored"`
	Status2xx     int64   `json:"status_2xx"`
	Status3xx     int64   `json:"status_3xx"`
	Status4xx     int64   `json:"status_4xx"`
	Status5xx     int64   `json:"status_5xx"`
	ErrorRate     float64 `json:"error_rate"`
	BytesSent     int64   `json:"bytes_sent"`
	BytesReceived int64   `json:"bytes_received"`
	// CompletedSent and CompletedReceived are the whole size of the requests
	// that ended in the range; BytesSent and BytesReceived count what was
	// transferring in it, so a long download that started before the range
	// counts only its part.
	CompletedSent     int64   `json:"completed_sent"`
	CompletedReceived int64   `json:"completed_received"`
	AvgMs             float64 `json:"avg_ms"`
	P50Ms             float64 `json:"p50_ms"`
	P95Ms             float64 `json:"p95_ms"`
	P99Ms             float64 `json:"p99_ms"`
	MaxMs             int64   `json:"max_ms"`
	Clients           int64   `json:"clients"`
	Findings          int64   `json:"findings"`
	// FindingsBySeverity counts findings by severity name.
	FindingsBySeverity map[Severity]int64 `json:"findings_by_severity"`
}

// rollupTotals sums the rollups of a filter.
func (s *Store) rollupTotals(ctx context.Context, f Filter, from, to time.Time) (RollupRow, error) {
	var r RollupRow
	q := s.read.WithContext(ctx).Model(&RollupRow{}).
		Where("minute >= ? AND minute < ?", from.Unix()/60*60, to.Unix())
	if f.Kind != "" {
		q = q.Where("kind = ?", f.Kind)
	}
	if f.Host != "" {
		q = q.Where("host = ?", strings.ToLower(f.Host))
	}
	err := q.Select(rollupSums).Scan(&r).Error
	return r, err
}

// rollupSums selects the sums of the counters of rollups, named after their
// columns.
var rollupSums = `COALESCE(SUM(requests),0) requests, COALESCE(SUM(stored),0) stored,
		COALESCE(SUM(status_1xx),0) status_1xx, COALESCE(SUM(status_2xx),0) status_2xx,
		COALESCE(SUM(status_3xx),0) status_3xx, COALESCE(SUM(status_4xx),0) status_4xx,
		COALESCE(SUM(status_5xx),0) status_5xx, COALESCE(SUM(bytes_sent),0) bytes_sent,
		COALESCE(SUM(bytes_received),0) bytes_received, COALESCE(SUM(duration_sum_ms),0) duration_sum_ms,
		COALESCE(SUM(completed_sent),0) completed_sent, COALESCE(SUM(completed_received),0) completed_received,
		COALESCE(MAX(duration_max_ms),0) duration_max_ms, COALESCE(SUM(findings),0) findings` + latencySums

// latencySums selects the sum of every histogram column, named after it.
var latencySums = func() string {
	var b strings.Builder
	for i := range len(LatencyBuckets) + 1 {
		fmt.Fprintf(&b, ", COALESCE(SUM(lat%d),0) lat%d", i, i)
	}
	return b.String()
}()

// percentile estimates a percentile from a latency histogram by linear
// interpolation inside its bucket. The last bucket has no upper bound but
// the slowest request, which may be far off, so there the estimate moves on
// a log scale from the bucket's lower bound to that maximum: one download of
// an hour does not drag the percentile up with it.
func percentile(r *RollupRow, p float64) float64 {
	counts := r.latency()
	var total int64
	for _, c := range counts {
		total += *c
	}
	if total == 0 {
		return 0
	}
	rank := p * float64(total)
	var seen int64
	for i, c := range counts {
		if float64(seen+*c) >= rank && *c > 0 {
			lo := int64(0)
			if i > 0 {
				lo = LatencyBuckets[i-1]
			}
			frac := (rank - float64(seen)) / float64(*c)
			if i == len(LatencyBuckets) {
				hi := max(r.DurationMaxMs, lo)
				return float64(lo) * math.Pow(float64(hi)/float64(lo), frac)
			}
			hi := min(LatencyBuckets[i], max(r.DurationMaxMs, lo))
			return float64(lo) + frac*float64(hi-lo)
		}
		seen += *c
	}
	return float64(r.DurationMaxMs)
}

// eventSums selects from the stored events what rollupSums selects from the
// rollups, but the bytes of the requests spreadLong looks at one by one.
var eventSums = func() string {
	var b strings.Builder
	b.WriteString(`COUNT(*) requests, COUNT(*) stored,
		COALESCE(SUM(bytes_sent),0) completed_sent, COALESCE(SUM(bytes_received),0) completed_received,
		COALESCE(SUM(duration_ms),0) duration_sum_ms, COALESCE(MAX(duration_ms),0) duration_max_ms,
		COALESCE(SUM(severity > 0),0) findings`)
	for _, column := range []string{"bytes_sent", "bytes_received"} {
		fmt.Fprintf(&b, ", COALESCE(SUM(CASE WHEN duration_ms < %d THEN %s ELSE 0 END),0) %s", spreadMinMs, column, column)
	}
	for class := 1; class <= 5; class++ {
		upper := fmt.Sprintf(" AND status < %d", (class+1)*100)
		if class == 5 {
			upper = ""
		}
		fmt.Fprintf(&b, ", COALESCE(SUM(status >= %d%s),0) status_%dxx", class*100, upper, class)
	}
	for i := range len(LatencyBuckets) + 1 {
		var bounds []string
		if i > 0 {
			bounds = append(bounds, fmt.Sprintf("duration_ms >= %d", LatencyBuckets[i-1]))
		}
		if i < len(LatencyBuckets) {
			bounds = append(bounds, fmt.Sprintf("duration_ms < %d", LatencyBuckets[i]))
		}
		fmt.Fprintf(&b, ", COALESCE(SUM(%s),0) lat%d", strings.Join(bounds, " AND "), i)
	}
	return b.String()
}()

// eventTotals sums the stored events f selects in groups by the expression
// start, which becomes the minute of the row.
func (s *Store) eventTotals(ctx context.Context, f Filter, now time.Time, start string) ([]RollupRow, error) {
	q, err := f.events(s.read.WithContext(ctx), now)
	if err != nil {
		return nil, err
	}
	var rows []RollupRow
	// The name is no column of the events, so GROUP BY takes the expression.
	err = q.Select(start + " AS minute, " + eventSums).Group("minute").Scan(&rows).Error
	return rows, err
}

// maxLongEvents bounds the events that are spread one by one.
const maxLongEvents = 200_000

// spreadLong shares the bytes of the stored events f selects that lasted a
// second or more among the minutes they ran.
func (s *Store) spreadLong(ctx context.Context, f Filter, now time.Time, add func(minute, sent, received int64)) error {
	q, err := f.events(s.read.WithContext(ctx), now)
	if err != nil {
		return err
	}
	var rows []struct {
		Ts         int64
		DurationMs int64
		BytesSent  int64
		BytesRecv  int64
	}
	err = q.Where("duration_ms >= ?", spreadMinMs).Order("ts DESC").Limit(maxLongEvents).
		Select("ts, duration_ms, bytes_sent, bytes_received AS bytes_recv").Scan(&rows).Error
	if err != nil {
		return err
	}
	for _, row := range rows {
		spreadBytes(time.UnixMilli(row.Ts), time.Duration(row.DurationMs)*time.Millisecond, row.BytesSent, row.BytesRecv, add)
	}
	return nil
}

// Overview sums up the traffic f selects. A filter on time, kind and host
// reads the rollups and counts every request; any other filter reads the
// stored events, which are a sample when traffic exceeded the storage rate.
func (s *Store) Overview(ctx context.Context, f Filter, now time.Time) (*Overview, error) {
	from, to := f.window(now)
	o := &Overview{From: from, To: to, FindingsBySeverity: map[Severity]int64{}}
	var r RollupRow
	if f.rollupOnly() {
		var err error
		if r, err = s.rollupTotals(ctx, f, from, to); err != nil {
			return nil, err
		}
		o.Source = "rollups"
		o.Sampled = r.Stored < r.Requests
	} else {
		rows, err := s.eventTotals(ctx, f, now, "(ts * 0)")
		if err != nil {
			return nil, err
		}
		if len(rows) > 0 {
			r = rows[0]
		}
		// Like the rollups, count only what was transferring in the range;
		// the completed sizes stay whole.
		first, end := from.Unix()/60*60, to.Unix()
		err = s.spreadLong(ctx, f, now, func(minute, sent, received int64) {
			if minute >= first && minute < end {
				r.BytesSent += sent
				r.BytesReceived += received
			}
		})
		if err != nil {
			return nil, err
		}
		o.Source = "events"
		rt, err := s.rollupTotals(ctx, Filter{Kind: f.Kind, Host: f.Host}, from, to)
		if err == nil {
			o.Sampled = rt.Stored < rt.Requests
		}
	}
	o.Requests, o.Stored = r.Requests, r.Stored
	o.Status2xx, o.Status3xx, o.Status4xx, o.Status5xx = r.Status2xx, r.Status3xx, r.Status4xx, r.Status5xx
	o.BytesSent, o.BytesReceived, o.MaxMs = r.BytesSent, r.BytesReceived, r.DurationMaxMs
	o.CompletedSent, o.CompletedReceived = r.CompletedSent, r.CompletedReceived
	if r.Requests > 0 {
		o.ErrorRate = float64(r.Status5xx) / float64(r.Requests)
		o.AvgMs = float64(r.DurationSumMs) / float64(r.Requests)
	}
	o.P50Ms, o.P95Ms, o.P99Ms = percentile(&r, 0.5), percentile(&r, 0.95), percentile(&r, 0.99)

	q, err := f.events(s.read.WithContext(ctx), now)
	if err != nil {
		return nil, err
	}
	if err := q.Distinct("client").Count(&o.Clients).Error; err != nil {
		return nil, err
	}
	fq, err := f.findings(s.read.WithContext(ctx), now)
	if err != nil {
		return nil, err
	}
	var bySeverity []struct {
		Severity int
		N        int64
	}
	if err := fq.Select("severity, COUNT(*) n").Group("severity").Scan(&bySeverity).Error; err != nil {
		return nil, err
	}
	for _, b := range bySeverity {
		o.FindingsBySeverity[SeverityOfRank(b.Severity)] = b.N
		o.Findings += b.N
	}
	return o, nil
}

// Point is one bucket of a time series.
type Point struct {
	Time      int64 `json:"time"` // Unix seconds, start of the bucket
	Requests  int64 `json:"requests"`
	Status2xx int64 `json:"status_2xx"`
	Status3xx int64 `json:"status_3xx"`
	Status4xx int64 `json:"status_4xx"`
	Status5xx int64 `json:"status_5xx"`
	BytesSent int64 `json:"bytes_sent"`
	BytesRecv int64 `json:"bytes_received"`
	// CompletedSent and CompletedRecv are the whole size of the requests that
	// ended in the bucket.
	CompletedSent int64   `json:"completed_sent"`
	CompletedRecv int64   `json:"completed_received"`
	AvgMs         float64 `json:"avg_ms"`
	P95Ms         float64 `json:"p95_ms"`
	Findings      int64   `json:"findings"`
}

// bucketFor picks a bucket size giving at most about 240 points.
func bucketFor(d time.Duration) int64 {
	for _, b := range []int64{60, 300, 900, 1800, 3600, 3 * 3600, 6 * 3600, 86400} {
		if d/time.Duration(b*int64(time.Second)) <= 240 {
			return b
		}
	}
	return 86400
}

// maxPoints bounds the points of a series: the caller names both the range and
// the bucket, and a minute for each of many years would not fit in memory.
const maxPoints = 10_000

// bucketSize returns the bucket to use for a range of d, in whole minutes:
// the one asked for, or one that suits the range when that is too small for
// it or below a minute.
func bucketSize(asked int64, d time.Duration) int64 {
	if asked < 60 || int64(d/time.Second)/asked > maxPoints {
		return max(bucketFor(d), (int64(d/time.Second)/maxPoints/60+1)*60)
	}
	return asked / 60 * 60
}

// Timeseries returns the traffic f selects in time buckets. bucket is in
// seconds; 0 picks one for the range.
func (s *Store) Timeseries(ctx context.Context, f Filter, bucket int64, now time.Time) ([]Point, int64, error) {
	from, to := f.window(now)
	bucket = bucketSize(bucket, to.Sub(from))
	byTime := map[int64]*RollupRow{}
	get := func(t int64) *RollupRow {
		t = t / bucket * bucket
		r := byTime[t]
		if r == nil {
			r = &RollupRow{Minute: t}
			byTime[t] = r
		}
		return r
	}

	if f.rollupOnly() {
		var rows []RollupRow
		// The database adds up the minutes of a bucket: a month of many
		// hosts is millions of rows.
		start := fmt.Sprintf("(minute / %d) * %d", bucket, bucket)
		q := s.read.WithContext(ctx).Model(&RollupRow{}).
			Select(start+" AS minute, "+rollupSums).
			Where("minute >= ? AND minute < ?", from.Unix()/60*60, to.Unix()).
			Group(start)
		if f.Kind != "" {
			q = q.Where("kind = ?", f.Kind)
		}
		if f.Host != "" {
			q = q.Where("host = ?", strings.ToLower(f.Host))
		}
		if err := q.Scan(&rows).Error; err != nil {
			return nil, bucket, err
		}
		for i := range rows {
			src, dst := &rows[i], get(rows[i].Minute)
			dst.Requests += src.Requests
			dst.Status2xx += src.Status2xx
			dst.Status3xx += src.Status3xx
			dst.Status4xx += src.Status4xx
			dst.Status5xx += src.Status5xx
			dst.BytesSent += src.BytesSent
			dst.BytesReceived += src.BytesReceived
			dst.CompletedSent += src.CompletedSent
			dst.CompletedReceived += src.CompletedReceived
			dst.DurationSumMs += src.DurationSumMs
			dst.DurationMaxMs = max(dst.DurationMaxMs, src.DurationMaxMs)
			dst.Findings += src.Findings
			for j, c := range src.latency() {
				*dst.latency()[j] += *c
			}
		}
	} else {
		rows, err := s.eventTotals(ctx, f, now, fmt.Sprintf("(ts / 1000 / %d) * %d", bucket, bucket))
		if err != nil {
			return nil, bucket, err
		}
		for i := range rows {
			*get(rows[i].Minute) = rows[i]
		}
		// The bytes go to the minutes the request was transferring.
		err = s.spreadLong(ctx, f, now, func(minute, sent, received int64) {
			r := get(minute)
			r.BytesSent += sent
			r.BytesReceived += received
		})
		if err != nil {
			return nil, bucket, err
		}
	}

	points := make([]Point, 0, len(byTime))
	for t := from.Unix() / bucket * bucket; t < to.Unix(); t += bucket {
		p := Point{Time: t}
		if r := byTime[t]; r != nil {
			p.Requests, p.Findings, p.BytesSent, p.BytesRecv = r.Requests, r.Findings, r.BytesSent, r.BytesReceived
			p.CompletedSent, p.CompletedRecv = r.CompletedSent, r.CompletedReceived
			p.Status2xx, p.Status3xx, p.Status4xx, p.Status5xx = r.Status2xx, r.Status3xx, r.Status4xx, r.Status5xx
			if r.Requests > 0 {
				p.AvgMs = float64(r.DurationSumMs) / float64(r.Requests)
			}
			p.P95Ms = percentile(r, 0.95)
		}
		points = append(points, p)
	}
	return points, bucket, nil
}

// Dimensions a Top query can group by. Each one is also a Filter field, so a
// row of the result drills down by setting that field to its value.
var dimensions = map[string]struct {
	column   string
	findOnly bool
}{
	"host":         {column: "host"},
	"client":       {column: "client"},
	"country":      {column: "country"},
	"path":         {column: "path"},
	"method":       {column: "method"},
	"status":       {column: "status"},
	"upstream":     {column: "upstream"},
	"sni":          {column: "sni"},
	"tls_protocol": {column: "tls_protocol"},
	"user_agent":   {column: "user_agent"},
	"server_port":  {column: "server_port"},
	"rule":         {column: "rule", findOnly: true},
	"category":     {column: "category", findOnly: true},
}

// Dimensions lists what Top can group by.
func Dimensions() []string {
	out := make([]string, 0, len(dimensions))
	for d := range dimensions {
		out = append(out, d)
	}
	sort.Strings(out)
	return out
}

// FindingsDimension reports whether a dimension ranks findings, such as rule,
// rather than requests.
func FindingsDimension(dimension string) bool {
	return dimensions[dimension].findOnly
}

// TopRow is one value of a dimension and its traffic.
type TopRow struct {
	Value    string `json:"value"`
	Requests int64  `json:"requests"`
	Errors   int64  `json:"errors"`  // 5xx
	Denied   int64  `json:"denied"`  // 4xx
	Flagged  int64  `json:"flagged"` // events with a finding
	Bytes    int64  `json:"bytes"`   // sent
	// BytesReceived is the size of the requests, or of what a stream
	// client sent.
	BytesReceived int64   `json:"bytes_received"`
	AvgMs         float64 `json:"avg_ms"`  // mean duration
	Clients       int64   `json:"clients"` // distinct clients
	MaxScore      float64 `json:"max_score"`
	LastSeen      int64   `json:"last_seen"` // Unix milliseconds
}

// Top groups the stored events, or for rule and category the findings, by a
// dimension and returns the values with the most requests.
func (s *Store) Top(ctx context.Context, f Filter, dimension string, limit int, now time.Time) ([]TopRow, error) {
	return s.TopBy(ctx, f, dimension, "requests", limit, now)
}

// topOrders are what TopBy can rank by.
var topOrders = map[string]string{
	"requests":       "requests DESC",
	"bytes":          "bytes + bytes_received DESC",
	"bytes_sent":     "bytes DESC",
	"bytes_received": "bytes_received DESC",
}

// TopBy is Top ranked by requests, or for the busiest by traffic, by
// "bytes" (both ways), "bytes_sent" or "bytes_received". Rule and category
// only rank by requests.
func (s *Store) TopBy(ctx context.Context, f Filter, dimension, by string, limit int, now time.Time) ([]TopRow, error) {
	d, ok := dimensions[dimension]
	if !ok {
		return nil, ErrBadFilter
	}
	order, ok := topOrders[by]
	if !ok {
		return nil, ErrBadFilter
	}
	limit = min(max(limit, 1), 100)
	rows := []TopRow{}
	if d.findOnly {
		q, err := f.findings(s.read.WithContext(ctx), now)
		if err != nil {
			return nil, err
		}
		err = q.Select(d.column + ` AS value, COUNT(*) requests, COUNT(DISTINCT event_id) flagged,
			COUNT(DISTINCT client) clients, MAX(ts) last_seen`).
			Group(d.column).Order("requests DESC").Limit(limit).Scan(&rows).Error
		return rows, err
	}
	q, err := f.events(s.read.WithContext(ctx), now)
	if err != nil {
		return nil, err
	}
	err = q.Select(`CAST(` + d.column + ` AS TEXT) AS value, COUNT(*) requests,
		SUM(CASE WHEN status >= 500 THEN 1 ELSE 0 END) errors,
		SUM(CASE WHEN status BETWEEN 400 AND 499 THEN 1 ELSE 0 END) denied,
		SUM(CASE WHEN severity > 0 THEN 1 ELSE 0 END) flagged,
		COALESCE(SUM(bytes_sent),0) bytes, COALESCE(SUM(bytes_received),0) bytes_received,
		AVG(duration_ms) avg_ms, COUNT(DISTINCT client) clients, MAX(score) max_score,
		MAX(ts) last_seen`).
		Group(d.column).Order(order).Limit(limit).Scan(&rows).Error
	return rows, err
}

// TopTotal is what the rows of TopBy are a share of: every stored request the
// filter matches, so a chart can show the rest beyond the top values.
type TopTotal struct {
	Requests      int64 `json:"requests"`
	Bytes         int64 `json:"bytes"`
	BytesReceived int64 `json:"bytes_received"`
}

// TopTotals sums the stored requests the filter matches, the same rows TopBy
// ranks for any dimension but a findings one.
func (s *Store) TopTotals(ctx context.Context, f Filter, now time.Time) (TopTotal, error) {
	var total TopTotal
	q, err := f.events(s.read.WithContext(ctx), now)
	if err != nil {
		return total, err
	}
	err = q.Select(`COUNT(*) requests, COALESCE(SUM(bytes_sent),0) bytes,
		COALESCE(SUM(bytes_received),0) bytes_received`).Scan(&total).Error
	return total, err
}

// Series is the traffic of the top values of a dimension over time, such as
// the requests of the busiest sites.
type Series struct {
	Bucket int64 `json:"bucket"`
	// Keys are the values, busiest first. Other, when true, adds one more
	// column to every point for the rest.
	Keys   []string      `json:"keys"`
	Other  bool          `json:"other"`
	Points []SeriesPoint `json:"points"`
}

// SeriesPoint holds one value per key, then the rest when Series.Other.
type SeriesPoint struct {
	Time   int64   `json:"time"` // Unix seconds, start of the bucket
	Values []int64 `json:"values"`
}

// SeriesBy returns the requests, or with metric "bytes" the bytes both ways,
// of the top values of a dimension over time. Hosts come from the rollups,
// which count every request, when the filter allows; anything else comes
// from the stored events.
func (s *Store) SeriesBy(ctx context.Context, f Filter, dimension, metric string, limit int, bucket int64, now time.Time) (*Series, error) {
	d, ok := dimensions[dimension]
	if !ok || d.findOnly {
		return nil, ErrBadFilter
	}
	by := "requests"
	if metric == "bytes" {
		by = "bytes"
	} else if metric != "requests" {
		return nil, ErrBadFilter
	}
	from, to := f.window(now)
	bucket = bucketSize(bucket, to.Sub(from))
	top, err := s.TopBy(ctx, f, dimension, by, min(max(limit, 1), 12), now)
	if err != nil {
		return nil, err
	}
	out := &Series{Bucket: bucket, Keys: make([]string, 0, len(top)), Points: []SeriesPoint{}}
	index := map[string]int{}
	for i, r := range top {
		out.Keys = append(out.Keys, r.Value)
		index[r.Value] = i
	}

	var rows []struct {
		T int64
		V string
		R int64
		B int64
	}
	if dimension == "host" && f.rollupOnly() {
		q := s.read.WithContext(ctx).Model(&RollupRow{}).Where("minute >= ? AND minute < ?", from.Unix()/60*60, to.Unix())
		if f.Kind != "" {
			q = q.Where("kind = ?", f.Kind)
		}
		if f.Host != "" {
			q = q.Where("host = ?", strings.ToLower(f.Host))
		}
		err = q.Select("(minute / ?) * ? AS t, host AS v, SUM(requests) AS r, SUM(bytes_sent + bytes_received) AS b", bucket, bucket).
			Group("t, v").Scan(&rows).Error
	} else {
		q, qErr := f.events(s.read.WithContext(ctx), now)
		if qErr != nil {
			return nil, qErr
		}
		if metric == "bytes" {
			// Requests of a minute or more are read one by one below, to
			// spread their bytes over the time they were transferring.
			q = q.Where("duration_ms < ?", spreadMinMs)
		}
		err = q.Select("(ts / 1000 / ?) * ? AS t, CAST("+d.column+" AS TEXT) AS v, COUNT(*) AS r, COALESCE(SUM(bytes_sent + bytes_received),0) AS b", bucket, bucket).
			Group("t, v").Limit(500_000).Scan(&rows).Error
		if err == nil && metric == "bytes" {
			long, lErr := f.events(s.read.WithContext(ctx), now)
			if lErr != nil {
				return nil, lErr
			}
			var events []struct {
				Ts         int64
				DurationMs int64
				V          string
				B          int64
			}
			err = long.Where("duration_ms >= ?", spreadMinMs).
				Select("ts, duration_ms, CAST(" + d.column + " AS TEXT) AS v, bytes_sent + bytes_received AS b").
				Order("ts DESC").Limit(100_000).Scan(&events).Error
			for _, ev := range events {
				spreadBytes(time.UnixMilli(ev.Ts), time.Duration(ev.DurationMs)*time.Millisecond, ev.B, 0, func(minute, sent, _ int64) {
					rows = append(rows, struct {
						T int64
						V string
						R int64
						B int64
					}{T: minute / bucket * bucket, V: ev.V, B: sent})
				})
			}
		}
	}
	if err != nil {
		return nil, err
	}

	width := len(out.Keys) + 1
	byTime := map[int64][]int64{}
	for _, row := range rows {
		values := byTime[row.T]
		if values == nil {
			values = make([]int64, width)
			byTime[row.T] = values
		}
		n := row.R
		if metric == "bytes" {
			n = row.B
		}
		i, ok := index[row.V]
		if !ok {
			i = len(out.Keys)
			if n > 0 {
				out.Other = true
			}
		}
		values[i] += n
	}
	for t := from.Unix() / bucket * bucket; t < to.Unix(); t += bucket {
		values := byTime[t]
		if values == nil {
			values = make([]int64, width)
		}
		if !out.Other {
			values = values[:len(out.Keys)]
		}
		out.Points = append(out.Points, SeriesPoint{Time: t, Values: values})
	}
	return out, nil
}
