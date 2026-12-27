package inspect

import (
	"bufio"
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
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
	// Excel needs the byte order mark to read UTF-8.
	bom := []byte("\ufeff")
	if !bytes.HasPrefix(out.Bytes(), bom) {
		t.Fatal("csv without a byte order mark")
	}
	records, err := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(out.Bytes(), bom))).ReadAll()
	if err != nil || len(records) != stored+1 || records[0][0] != "id" || records[0][1] != "time" {
		t.Fatalf("csv = %v, %v", records, err)
	}

	// JSON: the filters and the sort, then the records, cut to the limit, in
	// the sort order, then their count.
	out.Reset()
	filtered := span
	filtered.Method = "GET"
	filtered.Where = `{"op":"and","groups":[{"op":"and","conditions":[{"field":"status","operator":"eq","value":"200"}]}]}`
	if n, err = s.ExportEvents(ctx, &out, "json", filtered, "bytes_sent", true, 2, now); err != nil || n == 0 {
		t.Fatalf("json wrote %d rows, %v", n, err)
	}
	var doc struct {
		Table   string         `json:"table"`
		Filters map[string]any `json:"filters"`
		Sort    exportSort     `json:"sort"`
		Limit   int            `json:"limit"`
		Records []EventRow     `json:"records"`
		Count   int            `json:"count"`
	}
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatalf("json = %s, %v", out.String(), err)
	}
	if doc.Table != "requests" || doc.Limit != 2 || doc.Sort != (exportSort{Column: "bytes_sent", Order: "desc"}) ||
		doc.Count != n || len(doc.Records) != n || doc.Filters["method"] != "GET" ||
		doc.Filters["from"] != span.From.UTC().Format(time.RFC3339) {
		t.Fatalf("json head = %s", out.String())
	}
	if _, ok := doc.Filters["where"].(map[string]any); !ok {
		t.Fatalf("where is not an object: %v", doc.Filters["where"])
	}
	if _, ok := doc.Filters["kind"]; ok {
		t.Fatalf("an unset filter is listed: %v", doc.Filters)
	}
	for i, r := range doc.Records {
		if r.Method != "GET" || r.Status != 200 || (i > 0 && doc.Records[i-1].BytesSent < r.BytesSent) {
			t.Fatalf("record %d = %+v", i, r)
		}
	}

	// The sort column is ignored without a sort and the limit applies.
	out.Reset()
	if n, err = s.ExportEvents(ctx, &out, "json", span, "", false, 2, now); err != nil || n != 2 {
		t.Fatalf("json wrote %d rows, %v", n, err)
	}

	// NDJSON: the head on the first line, then one object a line.
	out.Reset()
	if _, err = s.ExportFindings(ctx, &out, "ndjson", span, 0, now); err != nil {
		t.Fatal(err)
	}
	sc := bufio.NewScanner(&out)
	var first struct {
		Export exportHead `json:"export"`
	}
	if !sc.Scan() || json.Unmarshal(sc.Bytes(), &first) != nil || first.Export.Table != "findings" || first.Export.Filters["from"] == nil {
		t.Fatalf("ndjson head = %s", sc.Text())
	}
	lines := 0
	for ; sc.Scan(); lines++ {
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

func TestExportKeepsFormulasOut(t *testing.T) {
	for in, want := range map[string]string{
		`=HYPERLINK("http://x","y")`: `'=HYPERLINK("http://x","y")`,
		"+cmd|' /C calc'!A0":         "'+cmd|' /C calc'!A0",
		"-2+3":                       "'-2+3",
		"@SUM(1)":                    "'@SUM(1)",
		"\t=1":                       "'\t=1",
		"-12.5":                      "-12.5",
		"+1":                         "+1",
		"Mozilla/5.0":                "Mozilla/5.0",
		"":                           "",
	} {
		if got := spreadsheetSafe(in); got != want {
			t.Errorf("spreadsheetSafe(%q) = %q, want %q", in, got, want)
		}
	}

	s := openTestStore(t)
	ctx := context.Background()
	var b Batch
	ev := request(func(e *Event) { e.UserAgent = `=HYPERLINK("http://evil","x")` })
	b.Add(Record{Event: ev, Result: NewDetector(0).Inspect(ev), Store: true})
	if err := s.Write(ctx, &b); err != nil {
		t.Fatal(err)
	}
	for _, format := range []string{"csv", "tsv"} {
		var out bytes.Buffer
		if _, err := s.ExportEvents(ctx, &out, format, span, "", false, 0, t0.Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
		r := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(out.Bytes(), []byte("\ufeff"))))
		if format == "tsv" {
			r.Comma = '\t'
		}
		records, err := r.ReadAll()
		if err != nil || len(records) != 2 {
			t.Fatalf("%s = %v, %v", format, records, err)
		}
		for i, name := range records[0] {
			if name == "user_agent" && records[1][i] != `'=HYPERLINK("http://evil","x")` {
				t.Fatalf("%s user agent = %q", format, records[1][i])
			}
		}
	}
}

// A download as slow as its client must not hold up the writer: its batches
// would time out and be lost.
func TestSlowExportDoesNotBlockWrites(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	var b Batch
	for i := range 2000 {
		ev := request(func(e *Event) {
			e.URI = fmt.Sprintf("/page/%d", i)
			e.Time = t0.Add(time.Duration(i) * time.Millisecond)
		})
		b.Add(Record{Event: ev, Store: true})
	}
	if err := s.Write(ctx, &b); err != nil {
		t.Fatal(err)
	}

	// Nobody reads the pipe yet: the export stops on its first full buffer
	// with its rows still open.
	r, w := io.Pipe()
	done := make(chan error, 1)
	go func() {
		_, err := s.ExportEvents(ctx, w, "csv", Filter{From: t0.Add(-time.Hour), To: t0.Add(time.Hour)}, "", false, ExportMaxRows, t0.Add(time.Minute))
		_ = w.CloseWithError(err)
		done <- err
	}()
	first := make([]byte, 1)
	if _, err := io.ReadFull(r, first); err != nil {
		t.Fatal(err)
	}

	writeCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var next Batch
	next.Add(Record{Event: request(func(e *Event) { e.Time = t0.Add(time.Minute) }), Store: true})
	if err := s.Write(writeCtx, &next); err != nil {
		t.Fatalf("write during a download: %v", err)
	}

	if _, err := io.Copy(io.Discard, r); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
