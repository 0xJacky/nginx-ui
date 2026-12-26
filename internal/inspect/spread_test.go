package inspect

import (
	"context"
	"testing"
	"time"
)

type share struct{ minute, sent, received int64 }

func spreadOf(end time.Time, d time.Duration, sent, received int64) []share {
	var out []share
	spreadBytes(end, d, sent, received, func(minute, s, r int64) { out = append(out, share{minute, s, r}) })
	return out
}

func sums(shares []share) (int64, int64) {
	var s, r int64
	for _, x := range shares {
		s += x.sent
		r += x.received
	}
	return s, r
}

func TestSpreadBytes(t *testing.T) {
	end := t0.Add(30 * time.Second) // 12:00:30

	// Within one minute, or without a duration, the end minute keeps all.
	for _, d := range []time.Duration{0, 20 * time.Second} {
		got := spreadOf(end, d, 1000, 10)
		if len(got) != 1 || got[0] != (share{t0.Unix(), 1000, 10}) {
			t.Fatalf("%v: %v", d, got)
		}
	}

	// A download of 3.8 GB over 40 minutes, from 11:20:30 to 12:00:30:
	// half a minute, 39 whole minutes, half a minute.
	const size = int64(3_800_000_000)
	got := spreadOf(end, 40*time.Minute, size, 4096)
	if len(got) != 41 {
		t.Fatalf("%d minutes", len(got))
	}
	if got[0].minute != t0.Add(-40*time.Minute).Unix() || got[40].minute != t0.Unix() {
		t.Fatalf("minutes %d..%d", got[0].minute, got[40].minute)
	}
	if s, r := sums(got); s != size || r != 4096 {
		t.Fatalf("sums %d, %d", s, r)
	}
	perMinute := size / 40
	for i, x := range got {
		want := perMinute
		if i == 0 || i == 40 {
			want = perMinute / 2
		}
		if diff := x.sent - want; diff < -1 || diff > 1 {
			t.Fatalf("minute %d: %d, want about %d", i, x.sent, want)
		}
	}

	// A session longer than a day counts over its last day.
	got = spreadOf(end, 72*time.Hour, size, 0)
	if len(got) != maxSpreadMinutes {
		t.Fatalf("%d minutes", len(got))
	}
	if s, _ := sums(got); s != size {
		t.Fatalf("sum %d", s)
	}
}

func TestLongDownloadCountsWhileItRuns(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	d := NewDetector(0)
	var b Batch
	// Ten minutes of download that ended at 12:10:00, and a short request.
	download := request(func(e *Event) {
		e.Time, e.Duration, e.BytesSent, e.RequestLength = t0.Add(10*time.Minute), 600, 6_000_000_000, 600
	})
	short := request(func(e *Event) { e.Time, e.Duration, e.BytesSent = t0.Add(10*time.Minute), 0.2, 1000 })
	for _, ev := range []*Event{download, short} {
		b.Add(Record{Event: ev, Result: d.Inspect(ev), Store: true})
	}
	if err := s.Write(ctx, &b); err != nil {
		t.Fatal(err)
	}
	now := t0.Add(20 * time.Minute)
	window := Filter{From: t0, To: now}

	// Every minute of the download carries its share of the bytes, but the
	// requests count where they ended.
	for _, f := range []Filter{window, {From: t0, To: now, Method: "GET"}} {
		points, bucket, err := s.Timeseries(ctx, f, 60, now)
		if err != nil || bucket != 60 {
			t.Fatal(err, bucket)
		}
		var requests, sent, received int64
		for _, p := range points {
			requests += p.Requests
			sent += p.BytesSent
			received += p.BytesRecv
			minute := (p.Time - t0.Unix()) / 60
			switch {
			case minute < 10 && p.BytesSent != 600_000_000:
				t.Fatalf("%+v: minute %d sent %d", f, minute, p.BytesSent)
			case minute < 10 && p.Requests != 0:
				t.Fatalf("minute %d has requests", minute)
			case minute == 10 && (p.Requests != 2 || p.BytesSent != 1000):
				t.Fatalf("%+v: end minute %+v", f, p)
			}
		}
		if requests != 2 || sent != 6_000_001_000 || received != 600 {
			t.Fatalf("%+v: totals %d, %d, %d", f, requests, sent, received)
		}
	}

	// The totals stay exact.
	o, err := s.Overview(ctx, window, now)
	if err != nil || o.Requests != 2 || o.BytesSent != 6_000_001_000 {
		t.Fatalf("overview %+v, %v", o, err)
	}

	// The traffic of a site over time is spread too, from the rollups and
	// from the stored events.
	for _, f := range []Filter{window, {From: t0, To: now, Method: "GET"}} {
		series, err := s.SeriesBy(ctx, f, "host", "bytes", 5, 60, now)
		if err != nil {
			t.Fatal(err)
		}
		if v := series.Points[3].Values[0]; v < 600_000_000 {
			t.Fatalf("%+v: minute 3 = %d", f, v)
		}
	}

	// The client counts the bytes both ways.
	p, ok := d.Client(download.RemoteAddr, now)
	if !ok || p.BytesSent != 6_000_001_000 || p.BytesReceived != 600+short.RequestLength {
		t.Fatalf("client %+v", p)
	}
}

func TestCompletedTransfersKeepTheirWholeSize(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	d := NewDetector(0)
	var b Batch
	// A 6 GB download from 12:00 to 12:10.
	download := request(func(e *Event) {
		e.Time, e.Duration, e.BytesSent = t0.Add(10*time.Minute), 600, 6_000_000_000
	})
	b.Add(Record{Event: download, Result: d.Inspect(download), Store: true})
	if err := s.Write(ctx, &b); err != nil {
		t.Fatal(err)
	}
	now := t0.Add(20 * time.Minute)

	// The last five minutes saw half of it transfer, and all of it complete,
	// from the rollups and from the stored events alike.
	for _, f := range []Filter{{From: t0.Add(5 * time.Minute), To: now}, {From: t0.Add(5 * time.Minute), To: now, Method: "GET"}} {
		o, err := s.Overview(ctx, f, now)
		if err != nil || o.BytesSent != 3_000_000_000 || o.CompletedSent != 6_000_000_000 {
			t.Fatalf("%s: overview %+v, %v", o.Source, o, err)
		}
		points, _, err := s.Timeseries(ctx, f, 60, now)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range points {
			want := int64(0)
			if p.Time == t0.Add(10*time.Minute).Unix() {
				want = 6_000_000_000
			}
			if p.CompletedSent != want {
				t.Fatalf("%+v", p)
			}
		}
	}
}

func TestRollupsGainCompletedSizes(t *testing.T) {
	path := t.TempDir() + "/inspect.db"
	s, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	// A rollup row from before the completed columns.
	if err := s.db.Exec("ALTER TABLE rollups DROP COLUMN completed_sent").Error; err != nil {
		t.Fatal(err)
	}
	if err := s.db.Exec("ALTER TABLE rollups DROP COLUMN completed_received").Error; err != nil {
		t.Fatal(err)
	}
	if err := s.db.Exec("INSERT INTO rollups (minute, kind, host, requests, bytes_sent, bytes_received) VALUES (?, 'http', 'a.example', 1, 500, 40)", t0.Unix()).Error; err != nil {
		t.Fatal(err)
	}
	_ = s.Close()

	s, err = OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var row RollupRow
	if err := s.db.First(&row).Error; err != nil || row.CompletedSent != 500 || row.CompletedReceived != 40 {
		t.Fatalf("%+v, %v", row, err)
	}
}
