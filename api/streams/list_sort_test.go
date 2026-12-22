package streams

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/gin-gonic/gin"
)

func listStreams(t *testing.T, params url.Values) []config.Config {
	t.Helper()

	router := gin.New()
	router.GET("/api/streams", GetStreams)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/streams?"+params.Encode(), nil))
	if response.Code != http.StatusOK {
		t.Fatalf("list returned %d: %s", response.Code, response.Body.String())
	}

	var body struct {
		Data []config.Config `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("failed to decode list: %v", err)
	}
	return body.Data
}

// TestGetStreamsSortsByTableColumns sorts by every sortable column of
// app/src/views/stream/columns.tsx with the query the list table sends.
func TestGetStreamsSortsByTableColumns(t *testing.T) {
	db := setupStreamBatchUpdateTest(t)

	for _, dir := range []string{"streams-available", "streams-enabled"} {
		if err := os.MkdirAll(nginx.GetConfPath(dir), 0o755); err != nil {
			t.Fatalf("failed to create %s: %v", dir, err)
		}
	}
	namespaces := []*model.Namespace{{Name: "one"}, {Name: "two"}}
	if err := db.Create(namespaces).Error; err != nil {
		t.Fatalf("failed to create namespaces: %v", err)
	}

	// The values of each column order the streams differently.
	const count = 20
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := range count {
		name := fmt.Sprintf("s%02d", i)
		path := streamPath(t, name)
		if err := os.WriteFile(path, []byte("server {}\n"), 0o644); err != nil {
			t.Fatalf("failed to write %s: %v", name, err)
		}
		modified := base.Add(time.Duration(i*7%count) * time.Hour)
		if err := os.Chtimes(path, modified, modified); err != nil {
			t.Fatalf("failed to set the time of %s: %v", name, err)
		}
		if err := db.Create(&model.Stream{Path: path, NamespaceID: namespaces[i%2].ID}).Error; err != nil {
			t.Fatalf("failed to create %s: %v", name, err)
		}
		if i%3 == 0 {
			enabled := filepath.Join(nginx.GetConfPath("streams-enabled"), nginx.GetConfSymlinkPath(name))
			if err := os.WriteFile(enabled, nil, 0o644); err != nil {
				t.Fatalf("failed to enable %s: %v", name, err)
			}
		}
	}

	columns := map[string]func(config.Config) string{
		"name":         func(c config.Config) string { return c.Name },
		"namespace_id": func(c config.Config) string { return fmt.Sprintf("%020d", c.NamespaceID) },
		"modified_at":  func(c config.Config) string { return c.ModifiedAt.UTC().Format(time.RFC3339) },
		"status":       func(c config.Config) string { return string(c.Status) },
	}
	filters := map[string]struct {
		params url.Values
		want   int
	}{
		"no filter": {url.Values{"namespace_id": {"0"}}, count},
		"status":    {url.Values{"namespace_id": {"0"}, "status": {"disabled"}}, 13},
		"name":      {url.Values{"namespace_id": {"0"}, "name": {"s1"}}, 10},
		"namespace": {url.Values{"namespace_id": {fmt.Sprint(namespaces[0].ID)}}, count / 2},
	}
	// The second pair is the former spelling, kept for API clients.
	for _, names := range [][2]string{{"sort_by", "order"}, {"order_by", "sort"}} {
		for column, value := range columns {
			for _, order := range []string{"asc", "desc"} {
				for filterName, filter := range filters {
					t.Run(fmt.Sprintf("%s=%s/%s/%s", names[0], column, order, filterName), func(t *testing.T) {
						params := url.Values{"page": {"1"}, "page_size": {"10"}, names[0]: {column}, names[1]: {order}}
						for key, values := range filter.params {
							params[key] = values
						}

						listed := listStreams(t, params)
						if len(listed) != filter.want {
							t.Fatalf("listed %d streams, want %d", len(listed), filter.want)
						}
						got := make([]string, 0, len(listed))
						for _, item := range listed {
							got = append(got, value(item))
						}
						want := slices.Clone(got)
						slices.Sort(want)
						if order == "desc" {
							slices.Reverse(want)
						}
						if !slices.Equal(got, want) {
							t.Fatalf("got %v, want %v", got, want)
						}
					})
				}
			}
		}
	}
}

// TestGetStreamsPrefersTableSortParameters covers requests with both spellings,
// and the empty list.
func TestGetStreamsPrefersTableSortParameters(t *testing.T) {
	setupStreamBatchUpdateTest(t)

	for _, dir := range []string{"streams-available", "streams-enabled"} {
		if err := os.MkdirAll(nginx.GetConfPath(dir), 0o755); err != nil {
			t.Fatalf("failed to create %s: %v", dir, err)
		}
	}
	for _, name := range []string{"a", "b"} {
		if err := os.WriteFile(streamPath(t, name), []byte("server {}\n"), 0o644); err != nil {
			t.Fatalf("failed to write %s: %v", name, err)
		}
	}

	for name, params := range map[string]url.Values{
		"both":        {"sort_by": {"name"}, "order": {"desc"}, "order_by": {"name"}, "sort": {"asc"}},
		"empty table": {"sort_by": {""}, "order": {""}, "order_by": {"name"}, "sort": {"desc"}},
	} {
		listed := listStreams(t, params)
		if len(listed) != 2 || listed[0].Name != "b" || listed[1].Name != "a" {
			t.Fatalf("%s: got %+v, want b before a", name, listed)
		}
	}

	if listed := listStreams(t, url.Values{"name": {"missing"}}); listed == nil {
		t.Fatal("an empty list must be [], not null")
	}
}
