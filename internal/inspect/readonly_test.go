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
		{Filter{Client: "203.0.113.9"}, "path", true},
		{Filter{Client: "203.0.113.9"}, "user_agent", true},
		{Filter{Path: "/login"}, "client", true},
		{Filter{PathLike: "admin"}, "client", true},
		{Filter{UserAgent: "curl/8"}, "client", true},
		{Filter{Where: `{"groups":[{"conditions":[{"field":"client","operator":"eq","value":"203.0.113.9"}]}]}`}, "path", true},
		{Filter{Where: `{"groups":[{"conditions":[{"field":"path","operator":"contains","value":"admin"}]}]}`}, "client", true},
		{Filter{Where: `{"groups":[{"conditions":[{"field":"status","operator":"eq","value":"404"}]}]}`}, "path", false},
	} {
		err := ReadOnlyTop(tc.f, tc.dimension)
		if refused := errors.Is(err, ErrClientDetail); refused != tc.refused {
			t.Errorf("%+v by %s: %v", tc.f, tc.dimension, err)
		}
	}
}
