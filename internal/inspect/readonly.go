package inspect

import "errors"

// ErrClientDetail refuses a read-only caller a query that would show what
// single clients requested. The stored requests and findings need the write
// scope; grouping the paths of one client, or counting its requests for one
// path, would tell the same.
var ErrClientDetail = errors.New("inspect: what single clients requested needs the write scope")

// requestFields are the fields that tell what a request asked for and with
// which client software.
var requestFields = map[string]bool{"path": true, "user_agent": true}

// ReadOnlyTop checks a query under f for a caller without the write scope,
// grouped by dimension, or by none when that is empty: the dashboards may rank
// and count paths, user agents and clients, but not relate them. A filter on a
// client together with one on a path or a user agent is refused whatever is
// asked for, since the count alone tells whether the client requested it.
func ReadOnlyTop(f Filter, dimension string) error {
	byClient := dimension == "client" || f.Client != ""
	byRequest := requestFields[dimension] || f.Path != "" || f.PathLike != "" || f.UserAgent != ""
	w, err := parseWhere(f.Where)
	if err != nil {
		return err
	}
	if w != nil {
		for _, g := range w.Groups {
			for _, c := range g.Conditions {
				byClient = byClient || c.Field == "client"
				byRequest = byRequest || requestFields[c.Field]
			}
		}
	}
	if byClient && byRequest {
		return ErrClientDetail
	}
	return nil
}
