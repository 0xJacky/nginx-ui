package inspect

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"io"
	"strconv"
	"time"
)

// Export limits: a download holds at most ExportMaxRows rows, and
// ExportDefaultRows when the request names no limit. The rows stream from the
// database to the response, so the cap bounds the time a download takes and
// the size of the file, not the memory of the server.
const (
	ExportDefaultRows = 10000
	ExportMaxRows     = 100000
)

// ExportFormats are the formats an export can be written in.
var ExportFormats = []string{"csv", "tsv", "json", "ndjson"}

// exportColumn is one column of a CSV or TSV export.
type exportColumn[T any] struct {
	name  string
	value func(*T) string
}

func i64(n int64) string { return strconv.FormatInt(n, 10) }

func isoTime(ms int64) string { return time.UnixMilli(ms).UTC().Format(time.RFC3339Nano) }

var eventColumns = []exportColumn[EventRow]{
	{"id", func(r *EventRow) string { return strconv.FormatUint(r.ID, 10) }},
	{"time", func(r *EventRow) string { return isoTime(r.Ts) }},
	{"kind", func(r *EventRow) string { return r.Kind }},
	{"client", func(r *EventRow) string { return r.Client }},
	{"country", func(r *EventRow) string { return r.Country }},
	{"host", func(r *EventRow) string { return r.Host }},
	{"server_port", func(r *EventRow) string { return strconv.Itoa(r.ServerPort) }},
	{"method", func(r *EventRow) string { return r.Method }},
	{"path", func(r *EventRow) string { return r.Path }},
	{"status", func(r *EventRow) string { return strconv.Itoa(r.Status) }},
	{"duration_ms", func(r *EventRow) string { return i64(r.DurationMs) }},
	{"bytes_sent", func(r *EventRow) string { return i64(r.BytesSent) }},
	{"bytes_received", func(r *EventRow) string { return i64(r.BytesReceived) }},
	{"upstream", func(r *EventRow) string { return r.Upstream }},
	{"upstream_status", func(r *EventRow) string { return r.UpstreamStatus }},
	{"tls_protocol", func(r *EventRow) string { return r.TLSProtocol }},
	{"sni", func(r *EventRow) string { return r.SNI }},
	{"user_agent", func(r *EventRow) string { return r.UserAgent }},
	{"score", func(r *EventRow) string { return strconv.FormatFloat(r.Score, 'f', -1, 64) }},
	{"severity", func(r *EventRow) string { return strconv.Itoa(r.Severity) }},
	{"rules", func(r *EventRow) string { return r.Rules }},
}

var findingColumns = []exportColumn[FindingRow]{
	{"id", func(r *FindingRow) string { return strconv.FormatUint(r.ID, 10) }},
	{"time", func(r *FindingRow) string { return isoTime(r.Ts) }},
	{"event_id", func(r *FindingRow) string { return strconv.FormatUint(r.EventID, 10) }},
	{"kind", func(r *FindingRow) string { return r.Kind }},
	{"client", func(r *FindingRow) string { return r.Client }},
	{"country", func(r *FindingRow) string { return r.Country }},
	{"host", func(r *FindingRow) string { return r.Host }},
	{"path", func(r *FindingRow) string { return r.Path }},
	{"rule", func(r *FindingRow) string { return r.Rule }},
	{"category", func(r *FindingRow) string { return r.Category }},
	{"severity", func(r *FindingRow) string { return strconv.Itoa(r.Severity) }},
	{"title", func(r *FindingRow) string { return r.Title }},
}

// exportWriter writes rows in one format as they come.
type exportWriter[T any] struct {
	format  string
	columns []exportColumn[T]
	out     io.Writer
	csv     *csv.Writer
	json    *json.Encoder
	rows    int
}

func newExportWriter[T any](out io.Writer, format string, columns []exportColumn[T]) (*exportWriter[T], error) {
	w := &exportWriter[T]{format: format, columns: columns, out: out}
	switch format {
	case "csv", "tsv":
		w.csv = csv.NewWriter(out)
		if format == "tsv" {
			w.csv.Comma = '\t'
		}
		header := make([]string, len(columns))
		for i, c := range columns {
			header[i] = c.name
		}
		return w, w.csv.Write(header)
	case "json":
		w.json = json.NewEncoder(out)
		_, err := io.WriteString(out, "[\n")
		return w, err
	case "ndjson":
		w.json = json.NewEncoder(out)
		return w, nil
	}
	return nil, ErrBadFilter
}

func (w *exportWriter[T]) write(row *T) error {
	defer func() { w.rows++ }()
	switch w.format {
	case "csv", "tsv":
		record := make([]string, len(w.columns))
		for i, c := range w.columns {
			record[i] = c.value(row)
		}
		return w.csv.Write(record)
	case "json":
		if w.rows > 0 {
			if _, err := io.WriteString(w.out, ","); err != nil {
				return err
			}
		}
	}
	// The encoder ends every value with a newline.
	return w.json.Encode(row)
}

func (w *exportWriter[T]) close() error {
	switch w.format {
	case "csv", "tsv":
		w.csv.Flush()
		return w.csv.Error()
	case "json":
		_, err := io.WriteString(w.out, "]\n")
		return err
	}
	return nil
}

// exportLimit keeps a requested row count within the export limits.
func exportLimit(limit int) int {
	if limit <= 0 {
		return ExportDefaultRows
	}
	return min(limit, ExportMaxRows)
}

// ExportEvents writes the stored requests a filter matches, in the order of
// a sort column like SortedEvents, newest first when sortBy is empty, up to
// limit rows. It returns how many rows it wrote.
func (s *Store) ExportEvents(ctx context.Context, out io.Writer, format string, f Filter, sortBy string, desc bool, limit int, now time.Time) (int, error) {
	column := "ts"
	if sortBy != "" {
		c, ok := eventSorts[sortBy]
		if !ok {
			return 0, ErrBadFilter
		}
		column = c
	} else {
		desc = true
	}
	dir := "ASC"
	if desc {
		dir = "DESC"
	}
	q, err := f.events(s.db.WithContext(ctx), now)
	if err != nil {
		return 0, err
	}
	w, err := newExportWriter(out, format, eventColumns)
	if err != nil {
		return 0, err
	}
	rows, err := q.Model(&EventRow{}).Omit("detail").Order(column + " " + dir).Order("id DESC").
		Limit(exportLimit(limit)).Rows()
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	for rows.Next() {
		var row EventRow
		if err := s.db.ScanRows(rows, &row); err != nil {
			return w.rows, err
		}
		if err := w.write(&row); err != nil {
			return w.rows, err
		}
	}
	if err := rows.Err(); err != nil {
		return w.rows, err
	}
	return w.rows, w.close()
}

// ExportFindings writes the findings a filter matches, newest first, up to
// limit rows. It returns how many rows it wrote.
func (s *Store) ExportFindings(ctx context.Context, out io.Writer, format string, f Filter, limit int, now time.Time) (int, error) {
	q, err := f.findings(s.db.WithContext(ctx), now)
	if err != nil {
		return 0, err
	}
	w, err := newExportWriter(out, format, findingColumns)
	if err != nil {
		return 0, err
	}
	rows, err := q.Model(&FindingRow{}).Order("id DESC").Limit(exportLimit(limit)).Rows()
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	for rows.Next() {
		var row FindingRow
		if err := s.db.ScanRows(rows, &row); err != nil {
			return w.rows, err
		}
		if err := w.write(&row); err != nil {
			return w.rows, err
		}
	}
	if err := rows.Err(); err != nil {
		return w.rows, err
	}
	return w.rows, w.close()
}

// EventSortable reports whether requests can be sorted by a column, by its
// JSON name.
func EventSortable(column string) bool {
	_, ok := eventSorts[column]
	return ok
}
