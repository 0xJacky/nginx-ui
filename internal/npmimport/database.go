package npmimport

import (
	"database/sql"
	"encoding/json"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/spf13/cast"
	"github.com/uozi-tech/cosy"

	_ "github.com/mattn/go-sqlite3"
)

// row is one record. Columns came and went between the versions of Nginx Proxy
// Manager, so rows are read by name and a missing column is the zero value.
type row map[string]any

func (r row) string(column string) string {
	if raw, ok := r[column].([]byte); ok {
		return string(raw)
	}
	return cast.ToString(r[column])
}

func (r row) int(column string) int64 {
	n, _ := strconv.ParseInt(strings.TrimSpace(r.string(column)), 10, 64)
	return n
}

// bool reads a flag, which is a number in the database and may be a JSON
// boolean inside the locations.
func (r row) bool(column string) bool {
	switch r.string(column) {
	case "", "0", "false":
		return false
	}
	return true
}

func (r row) strings(column string) []string {
	var values []string
	_ = json.Unmarshal([]byte(r.string(column)), &values)
	return values
}

func (r row) objects(column string) []row {
	var values []row
	_ = json.Unmarshal([]byte(r.string(column)), &values)
	return values
}

// Read lists what the SQLite database at path holds. The file is not changed.
func Read(path string) ([]*Item, error) {
	dsn := url.URL{Scheme: "file", Path: filepath.ToSlash(path), RawQuery: "mode=ro&immutable=1"}
	db, err := sql.Open("sqlite3", dsn.String())
	if err != nil {
		return nil, cosy.WrapErrorWithParams(ErrNotNPMDatabase, err.Error())
	}
	defer db.Close()

	hosts, err := query(db, "proxy_host")
	if err != nil {
		return nil, cosy.WrapErrorWithParams(ErrNotNPMDatabase, err.Error())
	}
	b := &builder{lists: map[int64]*accessList{}}
	if err = b.readAccessLists(db); err != nil {
		return nil, cosy.WrapErrorWithParams(ErrNotNPMDatabase, err.Error())
	}

	items := make([]*Item, 0, len(hosts))
	for _, r := range hosts {
		items = append(items, b.proxyHost(r))
	}
	for _, source := range []struct {
		table string
		build func(row) *Item
	}{
		{"redirection_host", b.redirectionHost},
		{"dead_host", b.deadHost},
		{"stream", b.stream},
	} {
		rows, err := query(db, source.table)
		if err != nil {
			return nil, cosy.WrapErrorWithParams(ErrNotNPMDatabase, err.Error())
		}
		for _, r := range rows {
			items = append(items, source.build(r))
		}
	}
	return items, nil
}

func (b *builder) readAccessLists(db *sql.DB) error {
	lists, err := query(db, "access_list")
	if err != nil {
		return err
	}
	for _, r := range lists {
		b.lists[r.int("id")] = &accessList{
			id: r.int("id"), name: r.string("name"), satisfyAny: r.bool("satisfy_any"), passAuth: r.bool("pass_auth"),
		}
	}
	users, err := query(db, "access_list_auth")
	if err != nil {
		return err
	}
	for _, r := range users {
		if list := b.lists[r.int("access_list_id")]; list != nil {
			list.users = append(list.users, accessUser{r.string("username"), r.string("password")})
		}
	}
	clients, err := query(db, "access_list_client")
	if err != nil {
		return err
	}
	for _, r := range clients {
		if list := b.lists[r.int("access_list_id")]; list != nil {
			list.clientRules = append(list.clientRules, r.string("directive")+" "+r.string("address"))
		}
	}
	return nil
}

// query reads the records of a table that are not deleted. The names come from
// this package only.
func query(db *sql.DB, table string) ([]row, error) {
	records, err := db.Query(`SELECT * FROM "` + table + `" ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer records.Close()
	columns, err := records.Columns()
	if err != nil {
		return nil, err
	}

	var rows []row
	for records.Next() {
		values, pointers := make([]any, len(columns)), make([]any, len(columns))
		for i := range values {
			pointers[i] = &values[i]
		}
		if err = records.Scan(pointers...); err != nil {
			return nil, err
		}
		r := make(row, len(columns))
		for i, column := range columns {
			r[column] = values[i]
		}
		if !r.bool("is_deleted") {
			rows = append(rows, r)
		}
	}
	return rows, records.Err()
}
