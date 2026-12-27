package inspect

import "errors"

// ErrClientDetail refuses a read-only caller a grouping that would show what
// single clients requested. The stored requests and findings need the write
// scope; grouping the paths of one client would return the same.
var ErrClientDetail = errors.New("inspect: what single clients requested needs the write scope")

// requestFields are the fields that tell what a request asked for and with
// which client software.
var requestFields = map[string]bool{"path": true, "user_agent": true}

// ReadOnlyTop checks a grouping by dimension under f for a caller without
// the write scope: the dashboards may rank paths, user agents and clients,
// but not the paths or user agents of chosen clients, nor the clients of
// chosen paths or user agents.
func ReadOnlyTop(f Filter, dimension string) error {
	byClient, byRequest := f.Client != "", f.Path != "" || f.PathLike != "" || f.UserAgent != ""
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
	if requestFields[dimension] && byClient || dimension == "client" && byRequest {
		return ErrClientDetail
	}
	return nil
}
