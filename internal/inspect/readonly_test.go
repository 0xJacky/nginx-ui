package inspect

import (
	"errors"
	"slices"
	"testing"
)

func TestReadOnlyQuery(t *testing.T) {
	where := func(field string) string {
		return `{"op":"or","groups":[{"conditions":[{"field":"status","operator":"eq","value":"404"}]},{"conditions":[{"field":"` + field + `","operator":"prefix","value":"/a"}]}]}`
	}
	for _, tc := range []struct {
		f         Filter
		dimension string
		refused   bool
	}{
		{Filter{}, "path", true},
		{Filter{}, "user_agent", true},
		{Filter{Host: "example.com"}, "path", true},
		{Filter{}, "", false},
		{Filter{}, "client", false},
		{Filter{}, "host", false},
		{Filter{Client: "203.0.113.9"}, "rule", false},
		{Filter{Client: "203.0.113.9"}, "country", false},
		{Filter{Client: "203.0.113.9"}, "", false},
		{Filter{Status: "404"}, "client", false},
		// Counting guessed paths adds up to the ranking.
		{Filter{Path: "/login"}, "", true},
		{Filter{PathLike: "admin"}, "", true},
		{Filter{PathLike: "admin"}, "host", true},
		{Filter{UserAgent: "curl/8"}, "client", true},
		{Filter{Where: where("path")}, "", true},
		{Filter{Where: where("user_agent")}, "status", true},
		{Filter{Where: where("host")}, "client", false},
		{Filter{Client: "203.0.113.9", Where: where("path")}, "", true},
	} {
		err := ReadOnlyQuery(tc.f, tc.dimension)
		if refused := errors.Is(err, ErrRequestDetail); refused != tc.refused {
			t.Errorf("%+v by %q: %v", tc.f, tc.dimension, err)
		}
	}
	if err := ReadOnlyQuery(Filter{Where: "{"}, ""); err == nil {
		t.Error("conditions that do not parse are refused")
	}
}

// A dimension or a condition added later that names what was requested has to be
// decided about here.
func TestReadOnlyDimensions(t *testing.T) {
	got := ReadOnlyDimensions()
	want := []string{"category", "client", "country", "host", "method", "rule", "server_port", "sni", "status", "tls_protocol", "upstream"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %q", got)
	}
}
