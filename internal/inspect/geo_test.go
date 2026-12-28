package inspect

import (
	"context"
	"testing"
	"time"
)

func TestCountryCacheRemembersAndIsBounded(t *testing.T) {
	calls := 0
	c := newCountryCache(func(ip string) string {
		calls++
		if ip == "198.51.100.66" {
			return "NL"
		}
		return ""
	})
	for range 3 {
		if got := c.Country("198.51.100.66"); got != "NL" {
			t.Fatalf("country = %q", got)
		}
	}
	if c.Country("") != "" || calls != 1 {
		t.Fatalf("lookups = %d", calls)
	}
	for i := range countryCacheSize + 1 {
		c.Country(string(rune('a'+i%26)) + string(rune(i)))
	}
	if len(c.known) > countryCacheSize {
		t.Fatalf("cache holds %d addresses", len(c.known))
	}
}

func TestCountryDrillDown(t *testing.T) {
	svc := &Service{
		Detector:  NewDetector(0),
		Store:     openTestStore(t),
		subs:      map[chan Live]struct{}{},
		countries: newCountryCache(func(ip string) string { return map[string]string{"198.51.100.66": "NL"}[ip] }),
	}
	in := make(chan *Event, 2)
	in <- request(func(e *Event) { e.RemoteAddr = "198.51.100.66"; e.URI = "/.env" })
	in <- request(func(e *Event) { e.RemoteAddr = "192.0.2.1"; e.Time = t0.Add(time.Millisecond) })
	close(in)
	svc.consume(context.Background(), in, func() int { return 10 })

	ctx, now := context.Background(), t0.Add(time.Minute)
	f := Filter{From: t0.Add(-time.Minute), To: now}
	rows, err := svc.Store.Top(ctx, f, "country", 10, now)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, r := range rows {
		if r.Value == "NL" && r.Flagged == 1 {
			found = true
		}
	}
	if !found {
		t.Fatalf("countries = %+v", rows)
	}
	f.Country = "nl"
	page, err := svc.Store.Events(ctx, f, 0, 10, now)
	if err != nil || len(page.Events) != 1 || page.Events[0].Country != "NL" {
		t.Fatalf("events = %+v, %v", page, err)
	}
	findings, err := svc.Store.Findings(ctx, f, 0, 10, now)
	if err != nil || len(findings.Findings) != 1 || findings.Findings[0].Country != "NL" {
		t.Fatalf("findings = %+v, %v", findings, err)
	}
}

func TestCountryFromEmbeddedDatabase(t *testing.T) {
	c := newCountryCache(nil)
	if got := c.Country("8.8.8.8"); got != "US" {
		t.Fatalf("country of 8.8.8.8 = %q", got)
	}
	if got := c.Country("10.0.0.1"); got != "" {
		t.Fatalf("a private address has no country, got %q", got)
	}
}
