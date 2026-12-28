package inspect

import (
	"errors"
	"slices"
)

// ErrRequestDetail refuses a read-only caller the paths and user agents of the
// requests. The stored requests and findings need the write scope, and a
// ranking of paths in a narrow time range tells what a client asked for once
// its last request is known.
var ErrRequestDetail = errors.New("inspect: the paths and user agents of requests need the write scope")

// requestFields are the fields that tell what a request asked for and with
// which client software.
var requestFields = map[string]bool{"path": true, "user_agent": true}

// ReadOnlyQuery checks a query under f for a caller without the write scope,
// grouped by dimension, or by none when that is empty: it may use neither
// paths nor user agents. A filter on one is refused as well, since the counts
// of guessed prefixes would add up to the ranking.
func ReadOnlyQuery(f Filter, dimension string) error {
	if requestFields[dimension] || f.Path != "" || f.PathLike != "" || f.UserAgent != "" {
		return ErrRequestDetail
	}
	w, err := parseWhere(f.Where)
	if err != nil {
		return err
	}
	if w == nil {
		return nil
	}
	for _, g := range w.Groups {
		for _, c := range g.Conditions {
			if requestFields[c.Field] {
				return ErrRequestDetail
			}
		}
	}
	return nil
}

// ReadOnlyDimensions lists what a caller without the write scope can group by.
func ReadOnlyDimensions() []string {
	return slices.DeleteFunc(Dimensions(), func(d string) bool { return requestFields[d] })
}
