package inspect

import (
	"context"
	"github.com/0xJacky/Nginx-UI/settings"
	"strings"
	"testing"
	"time"
)

func TestStorePolicy(t *testing.T) {
	var s samplers
	ordinary := request(nil)
	if ok, why := storePolicy(ordinary, Result{}, &s, 1); !ok || why != "sample" {
		t.Fatalf("first ordinary event: %v %q", ok, why)
	}
	if ok, _ := storePolicy(ordinary, Result{}, &s, 1); ok {
		t.Fatal("the second ordinary event of the second is over the rate")
	}
	failed := request(func(e *Event) { e.Status = 503 })
	if ok, why := storePolicy(failed, Result{}, &s, 1); !ok || why != "error" {
		t.Fatalf("server error: %v %q", ok, why)
	}
	attack := Result{Findings: []Finding{{Rule: "sqli", Severity: SeverityHigh}}}
	if ok, why := storePolicy(ordinary, attack, &s, 1); !ok || why != "finding" {
		t.Fatalf("finding: %v %q", ok, why)
	}
	info := Result{Findings: []Finding{{Rule: "slow_request", Severity: SeverityInfo}}}
	if ok, _ := storePolicy(ordinary, info, &s, 1); ok {
		t.Fatal("an info finding alone does not bypass the rate")
	}
	// The flagged limit holds too: an attack cannot grow the database
	// without bound. Two flagged events were stored above.
	stored := 2
	for range 100 {
		if ok, _ := storePolicy(failed, Result{}, &s, 1); ok {
			stored++
		}
	}
	if stored != flaggedFactor {
		t.Fatalf("stored %d flagged events in one second, want %d", stored, flaggedFactor)
	}
	later := request(func(e *Event) { e.Time = t0.Add(time.Second) })
	if ok, _ := storePolicy(later, Result{}, &s, 1); !ok {
		t.Fatal("the rate starts over every second")
	}
}

func TestServiceConsumesRedactsAndPublishes(t *testing.T) {
	svc := &Service{Detector: NewDetector(0), Store: openTestStore(t), subs: map[chan Live]struct{}{}}
	live, cancel := svc.Subscribe()
	defer cancel()

	in := make(chan *Event, 4)
	in <- request(func(e *Event) { e.Query = "id=1+union+select+1&token=secret" })
	in <- request(func(e *Event) { e.Time = t0.Add(time.Millisecond) })
	in <- request(func(e *Event) { e.Time = t0.Add(2 * time.Millisecond) }) // over the rate of 1
	close(in)
	svc.consume(context.Background(), in, func() int { return 1 })

	first := <-live
	if len(first.Findings) == 0 || !first.Stored || strings.Contains(first.Event.Query, "secret") {
		t.Fatalf("live = %+v", first)
	}
	<-live
	if third := <-live; third.Stored {
		t.Fatal("the third event is over the rate")
	}
	if got := svc.Status().Stored; got != 2 {
		t.Fatalf("stored = %d", got)
	}

	ctx := context.Background()
	o, err := svc.Store.Overview(ctx, Filter{From: t0.Add(-time.Minute), To: t0.Add(time.Minute)}, t0.Add(time.Minute))
	if err != nil || o.Requests != 3 || o.Stored != 2 {
		t.Fatalf("overview = %+v, %v", o, err)
	}
	page, err := svc.Store.Events(ctx, Filter{From: t0.Add(-time.Minute), To: t0.Add(time.Minute), Flagged: true}, 0, 10, t0.Add(time.Minute))
	if err != nil || len(page.Events) != 1 {
		t.Fatalf("flagged = %+v, %v", page, err)
	}
	detail, err := svc.Store.Event(ctx, page.Events[0].ID)
	if err != nil || strings.Contains(detail.Event.Query, "secret") {
		t.Fatalf("stored query = %q, %v", detail.Event.Query, err)
	}
}

// An event from the future would hold the minute windows until its time comes.
func TestEventsFromTheFutureAreDatedNow(t *testing.T) {
	now := t0
	for ahead, moved := range map[time.Duration]bool{-time.Hour: false, 0: false, 30 * time.Second: false, 2 * time.Minute: true, 24 * 365 * time.Hour: true} {
		ev := &Event{Time: now.Add(ahead)}
		notAhead(ev, now)
		if got := !ev.Time.Equal(now.Add(ahead)); got != moved {
			t.Errorf("%v ahead: moved=%v", ahead, got)
		}
		if moved && !ev.Time.Equal(now) {
			t.Errorf("%v ahead: dated %v", ahead, ev.Time)
		}
	}
}

// A write that failed is shown until one works again.
func TestStatusForgetsAWriteErrorOnceWritesWork(t *testing.T) {
	store := openTestStore(t)
	svc := &Service{Store: store, Detector: NewDetector(0), subs: map[chan Live]struct{}{}, cfg: &settings.Inspect{}}
	consume := func() {
		in := make(chan *Event, 1)
		in <- request(func(*Event) {})
		close(in)
		svc.consume(context.Background(), in, func() int { return 1 })
	}
	store.db.Exec("ALTER TABLE rollups RENAME TO away")
	consume()
	if svc.Status().Error == "" {
		t.Fatal("a failed write is not shown")
	}
	store.db.Exec("ALTER TABLE away RENAME TO rollups")
	consume()
	if msg := svc.Status().Error; msg != "" {
		t.Fatalf("still shows %q", msg)
	}
}
