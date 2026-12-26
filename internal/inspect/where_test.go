package inspect

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

func whereJSON(t *testing.T, w Where) string {
	t.Helper()
	b, err := json.Marshal(w)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestWhereSQL(t *testing.T) {
	w := &Where{Op: "and", Groups: []WhereGroup{
		{Op: "or", Conditions: []WhereCondition{
			{Field: "status", Operator: "eq", Value: "4xx"},
			{Field: "status", Operator: "in", Value: "500, 502"},
		}},
		{Conditions: []WhereCondition{
			{Field: "path", Operator: "contains", Value: "50%_off"},
			{Field: "host", Operator: "ne", Value: "Example.COM"},
		}},
	}}
	clause, args, err := w.sql()
	if err != nil {
		t.Fatal(err)
	}
	want := `((status BETWEEN ? AND ? OR status IN (?,?)) AND (path LIKE ? ESCAPE '\' AND host <> ?))`
	if clause != want {
		t.Fatalf("clause = %s", clause)
	}
	if len(args) != 6 || args[4] != `%50\%\_off%` || args[5] != "example.com" {
		t.Fatalf("args = %#v", args)
	}
}

func TestWhereRefusesWhatItDoesNotKnow(t *testing.T) {
	bad := []WhereCondition{
		// A column name is never taken from the request.
		{Field: "status; DROP TABLE events", Operator: "eq", Value: "1"},
		{Field: "detail", Operator: "eq", Value: "1"},
		{Field: "path", Operator: "gt", Value: "a"},
		{Field: "status", Operator: "contains", Value: "4"},
		{Field: "duration_ms", Operator: "gt", Value: "fast"},
		{Field: "path", Operator: "in", Value: " , "},
	}
	for _, c := range bad {
		w := &Where{Groups: []WhereGroup{{Conditions: []WhereCondition{c}}}}
		if _, _, err := w.sql(); err == nil {
			t.Errorf("%+v was accepted", c)
		}
	}
	if _, _, err := (&Where{Op: "xor"}).sql(); err == nil {
		t.Error("an unknown joiner was accepted")
	}
	if _, err := parseWhere("{not json"); err == nil {
		t.Error("bad JSON was accepted")
	}
	clause, _, err := (&Where{Groups: []WhereGroup{{}}}).sql()
	if err != nil || clause != "" {
		t.Errorf("empty groups give %q, %v", clause, err)
	}
}

func TestWhereFiltersEventsAndFindings(t *testing.T) {
	s := openTestStore(t)
	seed(t, s)
	ctx := context.Background()
	now := t0.Add(time.Hour)

	// The two 502s and the injection on /search.
	f := span
	f.Where = whereJSON(t, Where{Op: "or", Groups: []WhereGroup{
		{Conditions: []WhereCondition{{Field: "status", Operator: "eq", Value: "5xx"}}},
		{Conditions: []WhereCondition{{Field: "path", Operator: "prefix", Value: "/sea"}}},
	}})
	page, err := s.Events(ctx, f, 0, 50, now)
	if err != nil || len(page.Events) != 3 {
		t.Fatalf("events = %+v, %v", page, err)
	}
	findings, err := s.Findings(ctx, f, 0, 50, now)
	if err != nil || len(findings.Findings) == 0 {
		t.Fatalf("findings = %+v, %v", findings, err)
	}
	for _, fr := range findings.Findings {
		if fr.Path != "/search" {
			t.Fatalf("finding outside the conditions: %+v", fr)
		}
	}

	f.Where = `{"groups":[{"conditions":[{"field":"nope","operator":"eq","value":"1"}]}]}`
	if _, err := s.Events(ctx, f, 0, 50, now); err == nil {
		t.Fatal("an unknown field is refused")
	}
}
