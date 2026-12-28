package inspect

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"io"
	"regexp"
	"strconv"
	"strings"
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

// exportHead describes a JSON export: it comes before the records, so a file
// tells what it holds.
type exportHead struct {
	ExportedAt string         `json:"exported_at"`
	Table      string         `json:"table"`
	Filters    map[string]any `json:"filters"`
	Sort       *exportSort    `json:"sort,omitempty"`
	Limit      int            `json:"limit"`
}

type exportSort struct {
	Column string `json:"column"`
	Order  string `json:"order"`
}

// filterSummary is the filter as an export shows it: the fields that are
// set, the time window as it was applied, and the condition tree as JSON.
func filterSummary(f Filter, now time.Time) map[string]any {
	from, to := f.window(now)
	summary := map[string]any{}
	if raw, err := json.Marshal(f); err == nil {
		_ = json.Unmarshal(raw, &summary)
	}
	summary["from"] = from.UTC().Format(time.RFC3339)
	summary["to"] = to.UTC().Format(time.RFC3339)
	if f.Where != "" {
		var tree any
		if json.Unmarshal([]byte(f.Where), &tree) == nil {
			summary["where"] = tree
		}
	}
	return summary
}

var hiddenFormula = regexp.MustCompile(`;([=+\-@])`)

// spreadsheetSafe keeps a spreadsheet from reading a text cell as a formula.
// Clients choose their user agent, path and headers, so a value such as
// =HYPERLINK(...) could run when a CSV export is opened. A text that starts
// like a formula gets a leading quote, as OWASP advises; numbers stay as
// they are.
func spreadsheetSafe(v string) string {
	// Where the list separator is a semicolon, one inside a cell starts another.
	v = hiddenFormula.ReplaceAllString(v, ";'$1")
	if v == "" || !strings.ContainsRune("=+-@\t\r", rune(v[0])) {
		return v
	}
	if _, err := strconv.ParseFloat(v, 64); err == nil {
		return v
	}
	return "'" + v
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

// newExportWriter starts an export. A JSON export is an object: the head,
// then the records, then their count. An NDJSON export starts with a line
// that holds the head under "export".
func newExportWriter[T any](out io.Writer, format string, columns []exportColumn[T], head exportHead) (*exportWriter[T], error) {
	w := &exportWriter[T]{format: format, columns: columns, out: out}
	switch format {
	case "csv", "tsv":
		// Excel reads a CSV file as UTF-8 only when it starts with a byte
		// order mark; without one, non-ASCII paths and user agents turn into
		// mojibake.
		if format == "csv" {
			if _, err := io.WriteString(out, "\ufeff"); err != nil {
				return nil, err
			}
		}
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
		raw, err := json.Marshal(head)
		if err != nil {
			return nil, err
		}
		// The head without its closing brace, then the records.
		_, err = io.WriteString(out, string(raw[:len(raw)-1])+",\"records\":[\n")
		return w, err
	case "ndjson":
		// The first line holds the head under "export", the records follow.
		w.json = json.NewEncoder(out)
		return w, w.json.Encode(map[string]exportHead{"export": head})
	}
	return nil, ErrBadFilter
}

func (w *exportWriter[T]) write(row *T) error {
	defer func() { w.rows++ }()
	switch w.format {
	case "csv", "tsv":
		record := make([]string, len(w.columns))
		for i, c := range w.columns {
			record[i] = spreadsheetSafe(c.value(row))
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
		_, err := io.WriteString(w.out, "],\"count\":"+strconv.Itoa(w.rows)+"}\n")
		return err
	}
	return nil
}

func newHead(table string, f Filter, limit int, now time.Time) exportHead {
	return exportHead{
		ExportedAt: now.UTC().Format(time.RFC3339),
		Table:      table,
		Filters:    filterSummary(f, now),
		Limit:      exportLimit(limit),
	}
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
	q, err := f.events(s.export.WithContext(ctx), now)
	if err != nil {
		return 0, err
	}
	head := newHead("requests", f, limit, now)
	if sortBy != "" {
		head.Sort = &exportSort{Column: sortBy, Order: strings.ToLower(dir)}
	}
	w, err := newExportWriter(out, format, eventColumns, head)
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
		if err := s.export.ScanRows(rows, &row); err != nil {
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
	q, err := f.findings(s.export.WithContext(ctx), now)
	if err != nil {
		return 0, err
	}
	w, err := newExportWriter(out, format, findingColumns, newHead("findings", f, limit, now))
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
		if err := s.export.ScanRows(rows, &row); err != nil {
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
