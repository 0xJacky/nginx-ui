package nginx_log

import (
	"slices"
	"testing"
)

// TestSortWithIndex sorts by the columns of the log list. a and b share every
// value, and the never indexed d has no time, size or count.
func TestSortWithIndex(t *testing.T) {
	list := func() []*NginxLogWithIndex {
		return []*NginxLogWithIndex{
			{Name: "d", Path: "/d", Type: "error", IndexStatus: IndexStatusNotIndexed},
			{Name: "b", Path: "/b", Type: "access", IndexStatus: IndexStatusIndexed, LastIndexed: 20, LastSize: 200, DocumentCount: 2000},
			{Name: "c", Path: "/c", Type: "error", IndexStatus: IndexStatusIndexing, LastIndexed: 10, LastSize: 100, DocumentCount: 1000},
			{Name: "a", Path: "/a", Type: "access", IndexStatus: IndexStatusIndexed, LastIndexed: 20, LastSize: 200, DocumentCount: 2000},
		}
	}

	for _, tc := range []struct {
		key       string
		asc, desc []string
	}{
		{"name", []string{"/a", "/b", "/c", "/d"}, []string{"/d", "/c", "/b", "/a"}},
		{"type", []string{"/a", "/b", "/c", "/d"}, []string{"/c", "/d", "/a", "/b"}},
		{"index_status", []string{"/d", "/c", "/a", "/b"}, []string{"/a", "/b", "/c", "/d"}},
		{"last_indexed", []string{"/d", "/c", "/a", "/b"}, []string{"/a", "/b", "/c", "/d"}},
		{"last_size", []string{"/d", "/c", "/a", "/b"}, []string{"/a", "/b", "/c", "/d"}},
		{"document_count", []string{"/d", "/c", "/a", "/b"}, []string{"/a", "/b", "/c", "/d"}},
	} {
		for order, want := range map[string][]string{"asc": tc.asc, "desc": tc.desc} {
			if got := paths(SortWithIndex(tc.key, order, list())); !slices.Equal(got, want) {
				t.Errorf("SortWithIndex(%s, %s) = %v, want %v", tc.key, order, got, want)
			}
		}
	}
}

// TestSortWithIndexListsEqualNamesByPath covers logs of the same name in
// different directories.
func TestSortWithIndexListsEqualNamesByPath(t *testing.T) {
	want := []string{"/x/access.log", "/y/access.log", "/z/access.log"}
	for _, order := range []string{"asc", "desc"} {
		got := paths(SortWithIndex("name", order, []*NginxLogWithIndex{
			{Name: "access.log", Path: "/y/access.log"},
			{Name: "access.log", Path: "/z/access.log"},
			{Name: "access.log", Path: "/x/access.log"},
		}))
		if !slices.Equal(got, want) {
			t.Errorf("order %s: got %v, want %v", order, got, want)
		}
	}
}

func paths(logs []*NginxLogWithIndex) []string {
	out := make([]string, len(logs))
	for i, log := range logs {
		out[i] = log.Path
	}
	return out
}
