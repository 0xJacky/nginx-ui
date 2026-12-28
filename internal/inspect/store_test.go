package inspect

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	s, err := OpenStore(filepath.Join(t.TempDir(), "inspect.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

// seed writes a minute of traffic: 10 ordinary requests to two hosts, two
// 502s and one SQL injection, of which only some are stored as events.
func seed(t *testing.T, s *Store) {
	t.Helper()
	d := NewDetector(0)
	var b Batch
	add := func(ev *Event, store bool) {
		res := d.Inspect(ev)
		b.Add(Record{Event: ev, Result: res, Store: store || len(res.Findings) > 0 || ev.Status >= 500, StoredBy: "sample"})
	}
	for i := range 10 {
		host := "a.example"
		if i%2 == 1 {
			host = "b.example"
		}
		add(request(func(e *Event) {
			e.Host = host
			e.URI = fmt.Sprintf("/page/%d", i%3)
			e.RemoteAddr = fmt.Sprintf("192.0.2.%d", i)
			e.Time = t0.Add(time.Duration(i) * time.Second)
			e.Duration = float64(i) / 100
			e.BytesSent = 100
		}), i < 4)
	}
	for i := range 2 {
		add(request(func(e *Event) {
			e.Host = "a.example"
			e.URI = "/api"
			e.Status = 502
			e.Time = t0.Add(time.Duration(20+i) * time.Second)
			e.Duration = 2
		}), false)
	}
	add(request(func(e *Event) {
		e.Host = "b.example"
		e.RemoteAddr = "198.51.100.66"
		e.URI = "/search"
		e.Query = "q=1+union+select+password+from+users"
		e.Time = t0.Add(30 * time.Second)
	}), false)
	if err := s.Write(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
}

var span = Filter{From: t0.Add(-time.Minute), To: t0.Add(time.Hour)}

func TestStoreCountsEveryRequestAndKeepsTheSample(t *testing.T) {
	s := openTestStore(t)
	seed(t, s)
	ctx := context.Background()
	now := t0.Add(time.Hour)

	o, err := s.Overview(ctx, span, now)
	if err != nil {
		t.Fatal(err)
	}
	if o.Source != "rollups" || o.Requests != 13 || o.Stored != 7 || !o.Sampled {
		t.Fatalf("overview = %+v", o)
	}
	if o.Status5xx != 2 || o.Findings != 1 || o.FindingsBySeverity[SeverityHigh] != 1 {
		t.Fatalf("overview = %+v", o)
	}
	if o.P95Ms < 1000 || o.MaxMs != 2000 {
		t.Fatalf("latency = p95 %v max %v", o.P95Ms, o.MaxMs)
	}

	page, err := s.Events(ctx, span, 0, 100, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Events) != 7 {
		t.Fatalf("stored events = %d", len(page.Events))
	}
}

func TestStoreDrillsDown(t *testing.T) {
	s := openTestStore(t)
	seed(t, s)
	ctx := context.Background()
	now := t0.Add(time.Hour)

	hosts, err := s.Top(ctx, span, "host", 10, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(hosts) != 2 || hosts[0].Value != "a.example" || hosts[0].Errors != 2 {
		t.Fatalf("hosts = %+v", hosts)
	}

	// Drill into the host with errors, then into its failing path.
	f := span
	f.Host = hosts[0].Value
	paths, err := s.Top(ctx, f, "path", 10, now)
	if err != nil {
		t.Fatal(err)
	}
	var failing string
	for _, p := range paths {
		if p.Errors > 0 {
			failing = p.Value
		}
	}
	if failing != "/api" {
		t.Fatalf("paths = %+v", paths)
	}
	f.Path = failing
	page, err := s.Events(ctx, f, 0, 10, now)
	if err != nil || len(page.Events) != 2 {
		t.Fatalf("events = %+v, %v", page, err)
	}
	o, err := s.Overview(ctx, f, now)
	if err != nil || o.Source != "events" || o.Requests != 2 || o.ErrorRate != 1 {
		t.Fatalf("overview = %+v, %v", o, err)
	}

	// From a rule to the client that triggered it and its request.
	rules, err := s.Top(ctx, span, "rule", 10, now)
	if err != nil || len(rules) != 1 || rules[0].Value != "sqli" {
		t.Fatalf("rules = %+v, %v", rules, err)
	}
	f = span
	f.Rule = "sqli"
	clients, err := s.Top(ctx, f, "client", 10, now)
	if err != nil || len(clients) != 1 || clients[0].Value != "198.51.100.66" || clients[0].Flagged != 1 {
		t.Fatalf("clients = %+v, %v", clients, err)
	}
	page, err = s.Events(ctx, f, 0, 10, now)
	if err != nil || len(page.Events) != 1 {
		t.Fatalf("events = %+v, %v", page, err)
	}
	detail, err := s.Event(ctx, page.Events[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Event.Query != "q=1+union+select+password+from+users" || len(detail.Findings) != 1 || detail.Findings[0].Evidence == "" {
		t.Fatalf("detail = %+v", detail)
	}

	f = span
	f.Status = "5xx"
	page, err = s.Events(ctx, f, 0, 10, now)
	if err != nil || len(page.Events) != 2 {
		t.Fatalf("5xx events = %+v, %v", page, err)
	}
	f.Status = "abc"
	if _, err := s.Events(ctx, f, 0, 10, now); err == nil {
		t.Fatal("a bad status is refused")
	}
}

func TestStorePagesAndSeries(t *testing.T) {
	s := openTestStore(t)
	seed(t, s)
	ctx := context.Background()
	now := t0.Add(time.Hour)

	first, err := s.Events(ctx, span, 0, 4, now)
	if err != nil || len(first.Events) != 4 || first.Next == 0 {
		t.Fatalf("first page = %+v, %v", first, err)
	}
	second, err := s.Events(ctx, span, first.Next, 4, now)
	if err != nil || len(second.Events) != 3 || second.Next != 0 {
		t.Fatalf("second page = %+v, %v", second, err)
	}

	points, bucket, err := s.Timeseries(ctx, Filter{From: t0, To: t0.Add(10 * time.Minute)}, 0, now)
	if err != nil {
		t.Fatal(err)
	}
	if bucket != 60 || len(points) != 10 || points[0].Requests != 13 || points[0].Status5xx != 2 {
		t.Fatalf("bucket %d points %+v", bucket, points)
	}
}

func TestStoreSortedEvents(t *testing.T) {
	s := openTestStore(t)
	seed(t, s)
	ctx := context.Background()
	now := t0.Add(time.Hour)

	first, err := s.SortedEvents(ctx, span, "duration_ms", true, 0, 3, now)
	if err != nil || len(first.Events) != 3 || first.NextOffset != 3 {
		t.Fatalf("first page = %+v, %v", first, err)
	}
	if first.Events[0].DurationMs != 2000 || first.Events[1].DurationMs != 2000 {
		t.Fatalf("slowest first: %+v", first.Events)
	}
	last, err := s.SortedEvents(ctx, span, "duration_ms", true, 6, 3, now)
	if err != nil || len(last.Events) != 1 || last.NextOffset != 0 {
		t.Fatalf("last page = %+v, %v", last, err)
	}
	asc, err := s.SortedEvents(ctx, span, "duration_ms", false, 0, 1, now)
	if err != nil || len(asc.Events) != 1 || asc.Events[0].DurationMs != 0 {
		t.Fatalf("ascending = %+v, %v", asc, err)
	}
	if _, err := s.SortedEvents(ctx, span, "detail", true, 0, 3, now); err == nil {
		t.Fatal("an unknown column is refused")
	}

	big := span
	big.MinBytesReceived = 1 << 30
	page, err := s.Events(ctx, big, 0, 10, now)
	if err != nil || len(page.Events) != 0 {
		t.Fatalf("larger than 1 GiB = %+v, %v", page, err)
	}
}

func TestStoreTopByAndSeries(t *testing.T) {
	s := openTestStore(t)
	seed(t, s)
	ctx := context.Background()
	now := t0.Add(time.Hour)

	if _, err := s.TopBy(ctx, span, "host", "weight", 5, now); err == nil {
		t.Fatal("an unknown ranking is refused")
	}
	byBytes, err := s.TopBy(ctx, span, "path", "bytes_sent", 10, now)
	if err != nil || len(byBytes) == 0 {
		t.Fatalf("by bytes = %+v, %v", byBytes, err)
	}
	for i := 1; i < len(byBytes); i++ {
		if byBytes[i].Bytes > byBytes[i-1].Bytes {
			t.Fatalf("not ranked by bytes: %+v", byBytes)
		}
	}

	// The totals are what every row of a ranking adds up to.
	all, err := s.TopBy(ctx, span, "path", "requests", 100, now)
	if err != nil {
		t.Fatal(err)
	}
	totals, err := s.TopTotals(ctx, span, now)
	if err != nil {
		t.Fatal(err)
	}
	var requests, sent int64
	for _, r := range all {
		requests += r.Requests
		sent += r.Bytes
	}
	if totals.Requests != requests || totals.Bytes != sent || requests == 0 {
		t.Fatalf("totals = %+v, rows add up to %d requests and %d bytes", totals, requests, sent)
	}
	if FindingsDimension("path") || !FindingsDimension("rule") {
		t.Fatal("rule ranks findings, path ranks requests")
	}

	// Hosts come from the rollups, which count all 13 requests.
	window := Filter{From: t0, To: t0.Add(10 * time.Minute)}
	hosts, err := s.SeriesBy(ctx, window, "host", "requests", 5, 0, now)
	if err != nil {
		t.Fatal(err)
	}
	if hosts.Bucket != 60 || len(hosts.Points) != 10 || len(hosts.Keys) != 2 || hosts.Other {
		t.Fatalf("hosts = %+v", hosts)
	}
	var total int64
	for _, v := range hosts.Points[0].Values {
		total += v
	}
	if total != 13 {
		t.Fatalf("first minute counts %d requests, want 13: %+v", total, hosts.Points[0])
	}

	// One path of its own, the rest summed.
	paths, err := s.SeriesBy(ctx, window, "path", "requests", 1, 0, now)
	if err != nil || len(paths.Keys) != 1 || !paths.Other || len(paths.Points[0].Values) != 2 {
		t.Fatalf("paths = %+v, %v", paths, err)
	}
	if _, err := s.SeriesBy(ctx, window, "rule", "requests", 5, 0, now); err == nil {
		t.Fatal("findings dimensions have no series")
	}
}

func TestStoreMaintenance(t *testing.T) {
	s := openTestStore(t)
	seed(t, s)
	ctx := context.Background()

	r := s.Maintain(ctx, Policy{EventRetention: time.Hour, FindingRetention: 24 * time.Hour}, t0.Add(30*time.Minute))
	if r.Error != "" || r.ExpiredEvents != 0 {
		t.Fatalf("report = %+v", r)
	}
	r = s.Maintain(ctx, Policy{EventRetention: time.Hour, FindingRetention: 24 * time.Hour}, t0.Add(2*time.Hour))
	if r.Error != "" || r.ExpiredEvents != 7 || r.ExpiredFindings != 0 {
		t.Fatalf("report = %+v", r)
	}
	u := s.Usage(ctx)
	if u.Events != 0 || u.Findings != 1 || u.Rollups == 0 {
		t.Fatalf("usage = %+v", u)
	}
	r = s.Maintain(ctx, Policy{EventRetention: time.Hour, FindingRetention: 24 * time.Hour}, t0.Add(48*time.Hour))
	if r.ExpiredFindings != 1 || r.ExpiredRollups == 0 {
		t.Fatalf("report = %+v", r)
	}
	if s.LastMaintenance().At != t0.Add(48*time.Hour) {
		t.Fatal("the last report is kept")
	}
}

func TestStoreEvictsOldestOverBudget(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	d := NewDetector(0)
	for batch := range 20 {
		var b Batch
		for i := range 500 {
			ev := request(func(e *Event) {
				e.Time = t0.Add(time.Duration(batch*500+i) * time.Millisecond)
				e.URI = fmt.Sprintf("/item/%d/%d", batch, i)
				e.UserAgent = fmt.Sprintf("agent %d", i)
			})
			b.Add(Record{Event: ev, Result: d.Inspect(ev), Store: true})
		}
		if err := s.Write(ctx, &b); err != nil {
			t.Fatal(err)
		}
	}
	before := s.Usage(ctx)
	budget := before.UsedBytes / 2
	r := s.Maintain(ctx, Policy{MaxBytes: budget}, t0)
	after := s.Usage(ctx)
	if r.EvictedEvents == 0 || after.Events >= before.Events {
		t.Fatalf("nothing evicted: %+v %+v", r, after)
	}
	if after.OldestEvent <= before.OldestEvent {
		t.Fatal("the oldest events go first")
	}
	if after.UsedBytes > budget {
		t.Fatalf("used %d over budget %d", after.UsedBytes, budget)
	}
}

func TestPercentile(t *testing.T) {
	var r RollupRow
	for i := range 100 {
		r.add(&Event{Kind: KindHTTP, Status: 200, Duration: float64(i) / 1000}, true, 0) // 0..99 ms
	}
	if p := percentile(&r, 0.5); p < 40 || p > 60 {
		t.Fatalf("p50 = %v", p)
	}
	if p := percentile(&r, 0.99); p < 90 || p > 100 {
		t.Fatalf("p99 = %v", p)
	}
}

func TestSlowPercentiles(t *testing.T) {
	var r RollupRow
	for range 1000 {
		r.add(&Event{Kind: KindHTTP, Status: 200, Duration: 0.05}, true, 0)
	}
	for range 60 {
		r.add(&Event{Kind: KindHTTP, Status: 200, Duration: 6}, true, 0)
	}
	// One download of 40 minutes must not drag p95 towards it.
	r.add(&Event{Kind: KindHTTP, Status: 200, Duration: 2400}, true, 0)
	if p := percentile(&r, 0.95); p < 5000 || p > 10_000 {
		t.Fatalf("p95 = %v", p)
	}

	// In the open bucket the estimate stays between its bound and the max.
	var slow RollupRow
	for _, d := range []float64{1900, 2000, 2100, 3600} {
		slow.add(&Event{Kind: KindHTTP, Status: 200, Duration: d}, true, 0)
	}
	if p := percentile(&slow, 0.5); p <= 1_800_000 || p >= 3_600_000 {
		t.Fatalf("p50 = %v", p)
	}
	if p := percentile(&slow, 1); p != 3_600_000 {
		t.Fatalf("p100 = %v", p)
	}
}

func TestRandomHostsFoldIntoOther(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	var (
		b     Batch
		hosts hostLimiter
	)
	d := NewDetector(0)
	add := func(host string, at time.Time) {
		ev := request(func(e *Event) { e.Host, e.Time = host, at })
		b.Add(Record{Event: ev, Result: d.Inspect(ev), Store: false, RollupHost: hosts.rollupHost(ev)})
	}
	add("example.com", t0)
	for i := range maxRollupHosts + 100 {
		add(fmt.Sprintf("r%d.invalid", i), t0.Add(time.Second))
	}
	// A host already counted this minute keeps its row, and the next minute
	// starts over.
	add("example.com", t0.Add(2*time.Second))
	add("r999.invalid", t0.Add(time.Minute))
	if err := s.Write(ctx, &b); err != nil {
		t.Fatal(err)
	}
	var rows int64
	s.db.Model(&RollupRow{}).Where("minute = ?", t0.Unix()).Count(&rows)
	if rows != maxRollupHosts+1 {
		t.Fatalf("rows = %d", rows)
	}
	var other, site RollupRow
	s.db.Where("minute = ? AND host = ?", t0.Unix(), OtherHost).First(&other)
	s.db.Where("minute = ? AND host = ?", t0.Unix(), "example.com").First(&site)
	if other.Requests != 101 || site.Requests != 2 {
		t.Fatalf("other %d, example.com %d", other.Requests, site.Requests)
	}
	var next RollupRow
	if err := s.db.Where("minute = ? AND host = ?", t0.Add(time.Minute).Unix(), "r999.invalid").First(&next).Error; err != nil {
		t.Fatal(err)
	}
}

func TestEvictionReachesRollupsAndFindings(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	d := NewDetector(0)
	// Findings older than every rollup.
	var attacks Batch
	for i := range 5 {
		ev := request(func(e *Event) {
			e.URI = "/static/../../etc/passwd"
			e.Time = t0.Add(-time.Minute + time.Duration(i)*time.Second)
		})
		attacks.Add(Record{Event: ev, Result: d.Inspect(ev), Store: true})
	}
	if err := s.Write(ctx, &attacks); err != nil {
		t.Fatal(err)
	}
	s.db.Exec("DELETE FROM events")
	var findings int64
	s.db.Model(&FindingRow{}).Count(&findings)
	if findings == 0 {
		t.Fatal("no findings stored")
	}
	// Rollups only: many hosts over many minutes and no stored events.
	for minute := range 60 {
		var b Batch
		for i := range 200 {
			ev := request(func(e *Event) {
				e.Host = fmt.Sprintf("h%d-%d.invalid", minute, i)
				e.Time = t0.Add(time.Duration(minute) * time.Minute)
			})
			b.Add(Record{Event: ev, Result: d.Inspect(ev)})
		}
		if err := s.Write(ctx, &b); err != nil {
			t.Fatal(err)
		}
	}
	before := s.Usage(ctx)
	budget := before.UsedBytes / 2
	r := s.Maintain(ctx, Policy{MaxBytes: budget}, t0.Add(time.Hour))
	after := s.Usage(ctx)
	if r.EvictedRollups == 0 || after.Rollups >= before.Rollups || after.UsedBytes > budget {
		t.Fatalf("report %+v, before %+v, after %+v", r, before, after)
	}
	var oldest int64
	s.db.Model(&RollupRow{}).Select("MIN(minute)").Scan(&oldest)
	if oldest <= t0.Unix() {
		t.Fatal("the oldest rollups go first")
	}
	if r.EvictedFindings != 0 || after.Findings != findings {
		t.Fatalf("findings evicted while rollups were enough: %+v", r)
	}
}

// Most rule ids hold an underscore, which LIKE reads as a wildcard.
func TestRuleFilterMatchesWholeIDs(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	var b Batch
	for i, rule := range []string{"path_traversal", "pathXtraversal", "sqli"} {
		ev := request(func(e *Event) { e.Time = t0.Add(time.Duration(i) * time.Second) })
		findings := []Finding{{Rule: "xss", Severity: SeverityMedium}, {Rule: rule, Severity: SeverityHigh}}
		b.Add(Record{Event: ev, Result: Result{Findings: findings}, Store: true})
	}
	if err := s.Write(ctx, &b); err != nil {
		t.Fatal(err)
	}
	for rule, want := range map[string]int{"path_traversal": 1, "xss": 3, "sqli": 1, "path": 0} {
		f := span
		f.Rule = rule
		page, err := s.Events(ctx, f, 0, 10, t0.Add(time.Hour))
		if err != nil || len(page.Events) != want {
			t.Errorf("rule %s: %d events, want %d, %v", rule, len(page.Events), want, err)
		}
	}
}

// gorm keeps the configuration it is given and stores the connection pool in
// it, so the query-only pool of the exports must not share the writer's.
func TestExportsHaveTheirOwnPool(t *testing.T) {
	s := openTestStore(t)
	if s.db.Config == s.export.Config || s.db.Config.ConnPool == s.export.Config.ConnPool {
		t.Fatal("the writer and the exports share a connection pool")
	}
	if err := s.db.Exec("DELETE FROM events").Error; err != nil {
		t.Fatalf("the writer can not write: %v", err)
	}
	if err := s.export.Exec("DELETE FROM events").Error; err == nil {
		t.Fatal("the pool of the exports can write")
	}
}

func TestOpenStoreRefusesAnotherFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "inspect.db")
	if err := os.WriteFile(path, []byte(strings.Repeat("not a database ", 1000)), 0o600); err != nil {
		t.Fatal(err)
	}
	if s, err := OpenStore(path); err == nil {
		_ = s.Close()
		t.Fatal("opened a file that is no database")
	}
}

// The caller names the range and the bucket: a minute for every one since
// 1970 would take gigabytes.
func TestSeriesAreBounded(t *testing.T) {
	s := openTestStore(t)
	seed(t, s)
	ctx := context.Background()
	for _, from := range []time.Time{time.Unix(1, 0), time.Unix(-1<<60, 0)} {
		f := Filter{From: from, To: t0.Add(time.Hour)}
		points, bucket, err := s.Timeseries(ctx, f, 60, t0.Add(time.Hour))
		if err != nil || len(points) > maxPoints+2 || bucket <= 60 {
			t.Fatalf("from %v: %d points of %d s, %v", from, len(points), bucket, err)
		}
		var requests int64
		for _, p := range points {
			requests += p.Requests
		}
		if requests != 13 {
			t.Fatalf("from %v: %d requests", from, requests)
		}
		series, err := s.SeriesBy(ctx, f, "host", "requests", 5, 60, t0.Add(time.Hour))
		if err != nil || len(series.Points) > maxPoints+2 {
			t.Fatalf("from %v: series %v", from, err)
		}
	}
	if got := bucketSize(300, 24*time.Hour); got != 300 {
		t.Fatalf("a bucket that suits the range became %d", got)
	}
}

// The minutes of a bucket are added up by the database.
func TestTimeseriesAddsUpMinutes(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	var b Batch
	for minute := range 10 {
		for _, host := range []string{"a.example", "b.example"} {
			ev := request(func(e *Event) {
				e.Host, e.Status = host, 200
				e.Time = t0.Add(time.Duration(minute) * time.Minute)
				e.Duration, e.BytesSent = 0.2, 10
			})
			b.Add(Record{Event: ev})
		}
	}
	if err := s.Write(ctx, &b); err != nil {
		t.Fatal(err)
	}
	f := Filter{From: t0, To: t0.Add(10 * time.Minute)}
	points, bucket, err := s.Timeseries(ctx, f, 300, t0.Add(time.Hour))
	if err != nil || bucket != 300 || len(points) != 2 {
		t.Fatalf("points = %+v, bucket %d, %v", points, bucket, err)
	}
	for _, p := range points {
		if p.Requests != 10 || p.Status2xx != 10 || p.BytesSent != 100 || p.AvgMs != 200 || p.P95Ms <= 0 {
			t.Fatalf("point = %+v", p)
		}
	}
	f.Host = "a.example"
	points, _, err = s.Timeseries(ctx, f, 300, t0.Add(time.Hour))
	if err != nil || len(points) != 2 || points[0].Requests != 5 {
		t.Fatalf("one host = %+v, %v", points, err)
	}
}

// Any filter beyond host and kind reads the events, and must count them all
// the way the rollups do.
func TestFilteredFiguresMatchTheRollups(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	var b Batch
	for i, status := range []int{101, 200, 204, 302, 404, 500, 599} {
		ev := request(func(e *Event) {
			e.Status, e.BytesSent, e.RequestLength = status, 1000, 100
			e.Time = t0.Add(time.Duration(i) * time.Minute)
			e.Duration = []float64{0.001, 0.01, 0.3, 1.5, 90, 4, 0.02}[i]
		})
		b.Add(Record{Event: ev, Store: true})
	}
	if err := s.Write(ctx, &b); err != nil {
		t.Fatal(err)
	}
	now := t0.Add(time.Hour)
	want, err := s.Overview(ctx, span, now)
	if err != nil {
		t.Fatal(err)
	}
	f := span
	f.Client = "203.0.113.9"
	got, err := s.Overview(ctx, f, now)
	if err != nil {
		t.Fatal(err)
	}
	if want.Source != "rollups" || got.Source != "events" {
		t.Fatalf("sources %s and %s", want.Source, got.Source)
	}
	got.Source = want.Source
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("filtered %+v\nwant %+v", got, want)
	}
	wantPoints, _, err := s.Timeseries(ctx, span, 300, now)
	if err != nil {
		t.Fatal(err)
	}
	gotPoints, _, err := s.Timeseries(ctx, f, 300, now)
	if err != nil || !reflect.DeepEqual(gotPoints, wantPoints) {
		t.Fatalf("filtered %+v\nwant %+v, %v", gotPoints, wantPoints, err)
	}
}

func TestMaintenanceShrinksTheFile(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	var b Batch
	for i := range 3000 {
		ev := request(func(e *Event) { e.URI = fmt.Sprintf("/%d/%s", i, strings.Repeat("x", 500)) })
		b.Add(Record{Event: ev, Store: true})
	}
	if err := s.Write(ctx, &b); err != nil {
		t.Fatal(err)
	}
	before := s.pragma(ctx, "page_count")
	r := s.Maintain(ctx, Policy{EventRetention: time.Hour}, t0.Add(48*time.Hour))
	after := s.pragma(ctx, "page_count")
	// PRAGMA optimize can add a page of statistics again.
	if r.Error != "" || r.FreedPages < 100 || before-after < r.FreedPages*9/10 {
		t.Fatalf("%d pages before, %d after, %+v", before, after, r)
	}
}

// Rollups live for weeks: they must not push out every stored request.
func TestRollupsKeepToTheirShare(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	for minute := range 40 {
		var b Batch
		for i := range 300 {
			ev := request(func(e *Event) {
				e.Host = fmt.Sprintf("h%d-%d.invalid", minute, i)
				e.Time = t0.Add(time.Duration(minute) * time.Minute)
			})
			b.Add(Record{Event: ev, Store: i < 10})
		}
		if err := s.Write(ctx, &b); err != nil {
			t.Fatal(err)
		}
	}
	before := s.Usage(ctx)
	r := s.Maintain(ctx, Policy{MaxBytes: before.UsedBytes * 9 / 10}, t0.Add(time.Hour))
	after := s.Usage(ctx)
	if r.EvictedRollups == 0 || after.Events != before.Events {
		t.Fatalf("report %+v, before %+v, after %+v", r, before, after)
	}
}

// A script without a User-Agent leaves a finding a request, which are kept for
// weeks: they must not push out every stored request, nor the attacks.
func TestFindingsKeepToTheirShare(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	d := NewDetector(0)
	for batch := range 20 {
		var b Batch
		for i := range 1000 {
			ev := request(func(e *Event) {
				e.UserAgent = ""
				e.Time = t0.Add(time.Duration(batch*1000+i) * 10 * time.Millisecond)
				if batch == 0 && i < 5 {
					e.URI = "/static/../../etc/passwd"
				}
			})
			b.Add(Record{Event: ev, Result: d.Inspect(ev), Store: true})
		}
		if err := s.Write(ctx, &b); err != nil {
			t.Fatal(err)
		}
	}
	// The events of earlier runs are gone already.
	s.db.Exec("DELETE FROM events WHERE ts < ?", t0.Add(190*time.Second).UnixMilli())
	before := s.Usage(ctx)
	r := s.Maintain(ctx, Policy{MaxBytes: before.UsedBytes * 9 / 10}, t0.Add(time.Hour))
	after := s.Usage(ctx)
	if r.EvictedFindings == 0 || after.Events != before.Events || after.Findings == 0 {
		t.Fatalf("report %+v, before %+v, after %+v", r, before, after)
	}
	var attacks int64
	s.db.Model(&FindingRow{}).Where("rule = ?", "path_traversal").Count(&attacks)
	if attacks != 5 {
		t.Fatalf("%d of 5 attacks left, though older findings of less severity were enough", attacks)
	}
}

// Clients choose the path and the host, so a few long ones take the space of
// many: the shares are measured in bytes.
func TestLongPathsAndHostsKeepToTheirShare(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	long := strings.Repeat("p", 2000)
	d := NewDetector(0)
	for batch := range 10 {
		var b Batch
		for i := range 300 {
			ev := request(func(e *Event) {
				e.UserAgent = ""
				e.URI = fmt.Sprintf("/%d/%d/%s", batch, i, long)
				e.Host = fmt.Sprintf("%d-%d-%s", batch, i, strings.Repeat("h", 230))
				e.Time = t0.Add(time.Duration(batch) * time.Minute)
			})
			b.Add(Record{Event: ev, Result: d.Inspect(ev), Store: true})
		}
		if err := s.Write(ctx, &b); err != nil {
			t.Fatal(err)
		}
	}
	s.db.Exec("DELETE FROM events WHERE id % 10 <> 0")
	before := s.Usage(ctx)
	r := s.Maintain(ctx, Policy{MaxBytes: before.UsedBytes * 9 / 10}, t0.Add(time.Hour))
	after := s.Usage(ctx)
	if after.Events != before.Events || r.EvictedFindings == 0 || after.Findings == 0 || after.Rollups == 0 {
		t.Fatalf("report %+v, before %+v, after %+v", r, before, after)
	}
	// Each table takes no more than its share, give or take the estimate.
	budget := before.UsedBytes * 9 / 10
	for _, table := range []string{"findings", "rollups"} {
		used := s.usedBytes(ctx)
		if err := s.db.Exec("DELETE FROM " + table).Error; err != nil {
			t.Fatal(err)
		}
		if took := used - s.usedBytes(ctx); took > budget*35/100 || table == "findings" && took < budget*20/100 {
			t.Errorf("%s take %d%% of the budget", table, took*100/budget)
		}
	}
}

func TestStatusRange(t *testing.T) {
	for in, want := range map[string][2]int{"404": {404, 404}, "4xx": {400, 499}, " 5XX ": {500, 599}} {
		if lo, hi, err := statusRange(in); err != nil || lo != want[0] || hi != want[1] {
			t.Errorf("%q: %d-%d, %v", in, lo, hi, err)
		}
	}
	for _, in := range []string{"404abc", "4x", "99", "600", "", "40 4"} {
		if _, _, err := statusRange(in); err == nil {
			t.Errorf("%q is accepted", in)
		}
	}
}
