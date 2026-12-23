package nginx_log

import (
	"slices"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/nginx_log/indexer"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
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

// TestSortWithIndexByPath uses names whose order is the reverse of the paths.
func TestSortWithIndexByPath(t *testing.T) {
	want := []string{"/a/z.log", "/b/y.log", "/c/x.log"}
	for _, order := range []string{"asc", "desc"} {
		got := paths(SortWithIndex("path", order, []*NginxLogWithIndex{
			{Name: "y.log", Path: "/b/y.log"},
			{Name: "x.log", Path: "/c/x.log"},
			{Name: "z.log", Path: "/a/z.log"},
		}))
		if order == "desc" {
			slices.Reverse(got)
		}
		if !slices.Equal(got, want) {
			t.Errorf("order %s: got %v, want %v", order, got, want)
		}
	}
}

// TestSortWithIndexStatusOrder has two logs of every status, with names that
// interleave the statuses, and one log with an unknown status.
func TestSortWithIndexStatusOrder(t *testing.T) {
	list := func() []*NginxLogWithIndex {
		var logs []*NginxLogWithIndex
		for _, prefix := range []string{"2", "1"} {
			for _, status := range []string{"queued", "indexed", "error", "indexing", "not_indexed"} {
				path := "/" + prefix + "-" + status
				logs = append(logs, &NginxLogWithIndex{Name: path, Path: path, IndexStatus: status})
			}
		}
		return append(logs, &NginxLogWithIndex{Name: "/unknown", Path: "/unknown", IndexStatus: "other"})
	}

	asc := []string{
		"/unknown",
		"/1-error", "/2-error",
		"/1-not_indexed", "/2-not_indexed",
		"/1-queued", "/2-queued",
		"/1-indexing", "/2-indexing",
		"/1-indexed", "/2-indexed",
	}
	desc := []string{
		"/1-indexed", "/2-indexed",
		"/1-indexing", "/2-indexing",
		"/1-queued", "/2-queued",
		"/1-not_indexed", "/2-not_indexed",
		"/1-error", "/2-error",
		"/unknown",
	}
	require.Equal(t, asc, paths(SortWithIndex("index_status", "asc", list())))
	require.Equal(t, desc, paths(SortWithIndex("index_status", "desc", list())))
}

// TestGetLogGroupsByIndexStatus filters the list of a real log file
// manager. The rotated file of the indexed log failed, which the list does not
// show, so the group must not appear under "error".
func TestGetLogGroupsByIndexStatus(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:log-list-filter?mode=memory&cache=shared"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.NginxLogIndex{}))

	previousDB, previousQueryDB := model.UseDB(), query.Q.UnderlyingDB()
	model.Use(db)
	query.SetDefault(db)
	manager := indexer.NewLogFileManager()
	servicesMutex.Lock()
	previousManager, previousInitialized := globalLogFileManager, servicesInitialized
	globalLogFileManager, servicesInitialized = manager, true
	servicesMutex.Unlock()
	t.Cleanup(func() {
		servicesMutex.Lock()
		globalLogFileManager, servicesInitialized = previousManager, previousInitialized
		servicesMutex.Unlock()
		if previousDB != nil {
			model.Use(previousDB)
		}
		if previousQueryDB != nil {
			query.SetDefault(previousQueryDB)
		}
	})

	for _, status := range []string{"not_indexed", "queued", "indexing", "indexed", "error"} {
		path := "/var/log/nginx/" + status + ".log"
		manager.AddLogPath(path, "access", status+".log", "/etc/nginx/nginx.conf")
		require.NoError(t, manager.GetPersistence().SetIndexStatus(path, status, 0, ""))
	}
	require.NoError(t, manager.GetPersistence().SetIndexStatus("/var/log/nginx/indexed.log.1", "error", 0, "failed"))

	for _, status := range []string{"not_indexed", "queued", "indexing", "indexed", "error"} {
		got := paths(GetLogGroupsByIndexStatus(status))
		require.Equal(t, []string{"/var/log/nginx/" + status + ".log"}, got, "status %s", status)
	}
	require.Empty(t, GetLogGroupsByIndexStatus("other"))
	require.Len(t, GetLogGroupsByIndexStatus(""), 5)
}

func paths(logs []*NginxLogWithIndex) []string {
	out := make([]string, len(logs))
	for i, log := range logs {
		out[i] = log.Path
	}
	return out
}
