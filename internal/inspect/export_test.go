package inspect

import (
	"bufio"
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"testing"
	"time"
)

func TestStoreExport(t *testing.T) {
	s := openTestStore(t)
	seed(t, s)
	ctx := context.Background()
	now := t0.Add(time.Hour)

	page, err := s.Events(ctx, span, 0, 500, now)
	if err != nil || len(page.Events) == 0 {
		t.Fatalf("events = %v, %v", page, err)
	}
	stored := len(page.Events)

	// CSV: a header, then one record per stored request.
	var out bytes.Buffer
	n, err := s.ExportEvents(ctx, &out, "csv", span, "", false, 0, now)
	if err != nil || n != stored {
		t.Fatalf("csv wrote %d of %d rows, %v", n, stored, err)
	}
	records, err := csv.NewReader(&out).ReadAll()
	if err != nil || len(records) != stored+1 || records[0][0] != "id" || records[0][1] != "time" {
		t.Fatalf("csv = %v, %v", records, err)
	}

	// JSON: an array, cut to the limit, in the sort order.
	out.Reset()
	if n, err = s.ExportEvents(ctx, &out, "json", span, "bytes_sent", true, 2, now); err != nil || n != 2 {
		t.Fatalf("json wrote %d rows, %v", n, err)
	}
	var rows []EventRow
	if err := json.Unmarshal(out.Bytes(), &rows); err != nil || len(rows) != 2 || rows[0].BytesSent < rows[1].BytesSent {
		t.Fatalf("json = %s, %v", out.String(), err)
	}

	// NDJSON: one object a line.
	out.Reset()
	if _, err = s.ExportFindings(ctx, &out, "ndjson", span, 0, now); err != nil {
		t.Fatal(err)
	}
	lines := 0
	for sc := bufio.NewScanner(&out); sc.Scan(); lines++ {
		var f FindingRow
		if err := json.Unmarshal(sc.Bytes(), &f); err != nil || f.Rule == "" {
			t.Fatalf("line %d: %s, %v", lines, sc.Text(), err)
		}
	}
	if lines == 0 {
		t.Fatal("no findings exported")
	}

	// An empty export is still a valid document.
	out.Reset()
	empty := Filter{From: t0.Add(-48 * time.Hour), To: t0.Add(-47 * time.Hour)}
	if _, err = s.ExportEvents(ctx, &out, "json", empty, "", false, 0, now); err != nil || !json.Valid(out.Bytes()) {
		t.Fatalf("empty json = %q, %v", out.String(), err)
	}

	if _, err := s.ExportEvents(ctx, &out, "xml", span, "", false, 0, now); err == nil {
		t.Fatal("an unknown format is refused")
	}
	if _, err := s.ExportEvents(ctx, &out, "csv", span, "detail", false, 0, now); err == nil || EventSortable("detail") {
		t.Fatal("an unknown sort column is refused")
	}
	if exportLimit(0) != ExportDefaultRows || exportLimit(ExportMaxRows*10) != ExportMaxRows {
		t.Fatal("limits are not applied")
	}
}
