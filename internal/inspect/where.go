package inspect

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
)

// Where is a condition tree of the filter: groups of conditions, each group
// joined by its own operator, and the groups joined by Op. It is how a
// person asks for "(status is 404 or 403) and (path contains admin or path
// starts with /wp-)".
type Where struct {
	Op     string       `json:"op"` // "and" or "or"
	Groups []WhereGroup `json:"groups"`
}

// WhereGroup is one group of conditions.
type WhereGroup struct {
	Op         string           `json:"op"` // "and" or "or"
	Conditions []WhereCondition `json:"conditions"`
}

// WhereCondition compares one field to a value.
type WhereCondition struct {
	Field    string `json:"field"`
	Operator string `json:"operator"`
	Value    string `json:"value"`
}

// Limits of a condition tree, which comes from a URL.
const (
	maxWhereGroups     = 10
	maxWhereConditions = 20
	maxWhereValue      = 512
)

// whereFields are the event columns a condition can test, by field name.
// numeric ones compare as numbers.
var whereFields = map[string]struct {
	column  string
	numeric bool
}{
	"host":           {column: "host"},
	"client":         {column: "client"},
	"country":        {column: "country"},
	"method":         {column: "method"},
	"path":           {column: "path"},
	"upstream":       {column: "upstream"},
	"sni":            {column: "sni"},
	"tls_protocol":   {column: "tls_protocol"},
	"user_agent":     {column: "user_agent"},
	"kind":           {column: "kind"},
	"rules":          {column: "rules"},
	"status":         {column: "status", numeric: true},
	"server_port":    {column: "server_port", numeric: true},
	"duration_ms":    {column: "duration_ms", numeric: true},
	"bytes_sent":     {column: "bytes_sent", numeric: true},
	"bytes_received": {column: "bytes_received", numeric: true},
	"score":          {column: "score", numeric: true},
	"severity":       {column: "severity", numeric: true},
}

// textOperators and numericOperators are what each kind of field accepts.
var (
	textOperators    = []string{"eq", "ne", "contains", "not_contains", "prefix", "suffix", "in", "not_in"}
	numericOperators = []string{"eq", "ne", "gt", "gte", "lt", "lte", "in", "not_in"}
)

// parseWhere reads the JSON of a condition tree. An empty string is no
// condition.
func parseWhere(raw string) (*Where, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	var w Where
	if err := json.Unmarshal([]byte(raw), &w); err != nil {
		return nil, ErrBadFilter
	}
	if len(w.Groups) > maxWhereGroups {
		return nil, ErrBadFilter
	}
	return &w, nil
}

func joiner(op string) (string, bool) {
	switch strings.ToLower(op) {
	case "", "and":
		return " AND ", true
	case "or":
		return " OR ", true
	}
	return "", false
}

// sql turns the tree into a WHERE clause over the events table and its
// arguments. Columns and operators come only from the tables above; every
// value is an argument. An empty tree gives "".
func (w *Where) sql() (string, []any, error) {
	if w == nil {
		return "", nil, nil
	}
	outer, ok := joiner(w.Op)
	if !ok {
		return "", nil, ErrBadFilter
	}
	var groups []string
	var args []any
	for _, g := range w.Groups {
		inner, ok := joiner(g.Op)
		if !ok || len(g.Conditions) > maxWhereConditions {
			return "", nil, ErrBadFilter
		}
		var parts []string
		for _, c := range g.Conditions {
			part, a, err := c.sql()
			if err != nil {
				return "", nil, err
			}
			parts = append(parts, part)
			args = append(args, a...)
		}
		if len(parts) > 0 {
			groups = append(groups, "("+strings.Join(parts, inner)+")")
		}
	}
	if len(groups) == 0 {
		return "", nil, nil
	}
	return "(" + strings.Join(groups, outer) + ")", args, nil
}

func (c WhereCondition) sql() (string, []any, error) {
	f, ok := whereFields[c.Field]
	if !ok || len(c.Value) > maxWhereValue {
		return "", nil, ErrBadFilter
	}
	allowed := textOperators
	if f.numeric {
		allowed = numericOperators
	}
	if !slices.Contains(allowed, c.Operator) {
		return "", nil, ErrBadFilter
	}
	col := f.column

	// A status class such as "4xx" is a range.
	if c.Field == "status" && (c.Operator == "eq" || c.Operator == "ne") && strings.HasSuffix(strings.ToLower(c.Value), "xx") {
		lo, hi, err := statusRange(c.Value)
		if err != nil {
			return "", nil, err
		}
		if c.Operator == "ne" {
			return col + " NOT BETWEEN ? AND ?", []any{lo, hi}, nil
		}
		return col + " BETWEEN ? AND ?", []any{lo, hi}, nil
	}

	value := func(s string) (any, error) {
		s = strings.TrimSpace(s)
		if !f.numeric {
			if c.Field == "host" || c.Field == "sni" {
				return strings.ToLower(s), nil
			}
			if c.Field == "country" || c.Field == "method" {
				return strings.ToUpper(s), nil
			}
			return s, nil
		}
		n, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return nil, ErrBadFilter
		}
		return n, nil
	}

	switch c.Operator {
	case "in", "not_in":
		var args []any
		for _, part := range strings.Split(c.Value, ",") {
			if strings.TrimSpace(part) == "" {
				continue
			}
			v, err := value(part)
			if err != nil {
				return "", nil, err
			}
			args = append(args, v)
		}
		if len(args) == 0 || len(args) > maxWhereConditions*5 {
			return "", nil, ErrBadFilter
		}
		marks := strings.TrimSuffix(strings.Repeat("?,", len(args)), ",")
		if c.Operator == "not_in" {
			return col + " NOT IN (" + marks + ")", args, nil
		}
		return col + " IN (" + marks + ")", args, nil
	case "contains", "not_contains", "prefix", "suffix":
		v, err := value(c.Value)
		if err != nil {
			return "", nil, err
		}
		s := likeEscape(v.(string))
		switch c.Operator {
		case "contains":
			return col + ` LIKE ? ESCAPE '\'`, []any{"%" + s + "%"}, nil
		case "not_contains":
			return col + ` NOT LIKE ? ESCAPE '\'`, []any{"%" + s + "%"}, nil
		case "prefix":
			return col + ` LIKE ? ESCAPE '\'`, []any{s + "%"}, nil
		default:
			return col + ` LIKE ? ESCAPE '\'`, []any{"%" + s}, nil
		}
	}

	v, err := value(c.Value)
	if err != nil {
		return "", nil, err
	}
	ops := map[string]string{"eq": "=", "ne": "<>", "gt": ">", "gte": ">=", "lt": "<", "lte": "<="}
	return col + " " + ops[c.Operator] + " ?", []any{v}, nil
}
