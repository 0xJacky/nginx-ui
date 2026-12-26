package inspect

import (
	"context"
	"fmt"
	"path/filepath"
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

func TestRollupsSplitTheirSlowBucket(t *testing.T) {
	path := t.TempDir() + "/inspect.db"
	s, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	// Rows from before the slow buckets, when lat9 held everything from 5 s.
	for i := 10; i <= 14; i++ {
		if err := s.db.Exec(fmt.Sprintf("ALTER TABLE rollups DROP COLUMN lat%d", i)).Error; err != nil {
			t.Fatal(err)
		}
	}
	rows := []struct {
		host        string
		lat9, maxMs int64
	}{
		{"one.example", 1, 2_400_000}, // one download of 40 minutes
		{"some.example", 3, 45_000},   // the slowest took 45 s
		{"short.example", 2, 7000},    // all under 10 s
	}
	for _, row := range rows {
		if err := s.db.Exec("INSERT INTO rollups (minute, kind, host, requests, lat9, duration_max_ms) VALUES (?, 'http', ?, ?, ?, ?)",
			t0.Unix(), row.host, row.lat9, row.lat9, row.maxMs).Error; err != nil {
			t.Fatal(err)
		}
	}
	_ = s.Close()

	s, err = OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	got := func(host string) RollupRow {
		var r RollupRow
		if err := s.db.Where("host = ?", host).First(&r).Error; err != nil {
			t.Fatal(err)
		}
		return r
	}
	if r := got("one.example"); r.Lat9 != 0 || r.Lat14 != 1 {
		t.Fatalf("one: %+v", r)
	}
	if r := got("some.example"); r.Lat9 != 2 || r.Lat11 != 1 {
		t.Fatalf("some: %+v", r)
	}
	if r := got("short.example"); r.Lat9 != 2 || r.Lat10 != 0 {
		t.Fatalf("short: %+v", r)
	}

	// New requests still add up in a carried-over row.
	var b Batch
	ev := request(func(e *Event) { e.Host, e.Duration = "short.example", 20 })
	b.Add(Record{Event: ev, Result: NewDetector(0).Inspect(ev), Store: true})
	if err := s.Write(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	if r := got("short.example"); r.Lat10 != 1 || r.Requests != 3 {
		t.Fatalf("after write: %+v", r)
	}
}
