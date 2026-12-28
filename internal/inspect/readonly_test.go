package inspect

import (
	"errors"
	"testing"
)

func TestReadOnlyTop(t *testing.T) {
	for _, tc := range []struct {
		f         Filter
		dimension string
		refused   bool
	}{
		{Filter{}, "path", false},
		{Filter{}, "user_agent", false},
		{Filter{}, "client", false},
		{Filter{Host: "example.com"}, "path", false},
		{Filter{Client: "203.0.113.9"}, "rule", false},
		{Filter{Client: "203.0.113.9"}, "country", false},
		{Filter{Client: "203.0.113.9"}, "", false},
		{Filter{PathLike: "admin"}, "", false},
		{Filter{Client: "203.0.113.9"}, "path", true},
		{Filter{Client: "203.0.113.9"}, "user_agent", true},
		{Filter{Path: "/login"}, "client", true},
		{Filter{PathLike: "admin"}, "client", true},
		{Filter{UserAgent: "curl/8"}, "client", true},
		{Filter{Where: `{"groups":[{"conditions":[{"field":"client","operator":"eq","value":"203.0.113.9"}]}]}`}, "path", true},
		{Filter{Where: `{"groups":[{"conditions":[{"field":"path","operator":"contains","value":"admin"}]}]}`}, "client", true},
		{Filter{Where: `{"groups":[{"conditions":[{"field":"status","operator":"eq","value":"404"}]}]}`}, "path", false},
		// The count alone tells whether the client asked for the path, by
		// another dimension or by none.
		{Filter{Client: "203.0.113.9", Path: "/admin"}, "", true},
		{Filter{Client: "203.0.113.9", PathLike: "admin"}, "host", true},
		{Filter{Client: "203.0.113.9", UserAgent: "curl/8"}, "status", true},
		{Filter{Client: "203.0.113.9", Where: `{"groups":[{"conditions":[{"field":"path","operator":"prefix","value":"/a"}]}]}`}, "", true},
		{Filter{Where: `{"op":"and","groups":[{"conditions":[{"field":"client","operator":"in","value":"203.0.113.9"}]},{"conditions":[{"field":"user_agent","operator":"contains","value":"curl"}]}]}`}, "", true},
	} {
		err := ReadOnlyTop(tc.f, tc.dimension)
		if refused := errors.Is(err, ErrClientDetail); refused != tc.refused {
			t.Errorf("%+v by %s: %v", tc.f, tc.dimension, err)
		}
	}
}
