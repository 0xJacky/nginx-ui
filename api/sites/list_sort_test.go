package sites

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

	"github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/gin-gonic/gin"
)

// TestGetSiteListUsesRemoteStatus filters and sorts the tab of a remote-deploy
// namespace by status, with the query the list table sends. The local
// sites-enabled directory says the opposite of the status shown.
func TestGetSiteListUsesRemoteStatus(t *testing.T) {
	db := setupSiteBatchUpdateTest(t)

	for _, dir := range []string{"sites-available", "sites-enabled"} {
		if err := os.MkdirAll(nginx.GetConfPath(dir), 0o755); err != nil {
			t.Fatalf("failed to create %s: %v", dir, err)
		}
	}
	namespace := &model.Namespace{Name: "remote", DeployMode: model.DeployModeRemote}
	if err := db.Create(namespace).Error; err != nil {
		t.Fatalf("failed to create namespace: %v", err)
	}

	const count = 20
	var on, off []string
	for i := range count {
		name := fmt.Sprintf("s%02d", i)
		enabled := i%3 == 0
		path := sitePath(t, name)
		if err := os.WriteFile(path, []byte("server {}\n"), 0o644); err != nil {
			t.Fatalf("failed to write %s: %v", name, err)
		}
		if err := db.Create(&model.Site{Path: path, NamespaceID: namespace.ID, RemoteEnabled: enabled}).Error; err != nil {
			t.Fatalf("failed to create %s: %v", name, err)
		}
		if enabled {
			on = append(on, name)
			continue
		}
		off = append(off, name)
		link := filepath.Join(nginx.GetConfPath("sites-enabled"), nginx.GetConfSymlinkPath(name))
		if err := os.WriteFile(link, nil, 0o644); err != nil {
			t.Fatalf("failed to enable %s: %v", name, err)
		}
	}

	router := gin.New()
	router.GET("/api/sites", GetSiteList)
	list := func(params url.Values) []string {
		t.Helper()
		params.Set("namespace_id", fmt.Sprint(namespace.ID))
		params.Set("page", "1")
		params.Set("page_size", "20")
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/sites?"+params.Encode(), nil))
		if response.Code != http.StatusOK {
			t.Fatalf("list returned %d: %s", response.Code, response.Body.String())
		}
		var body struct {
			Data []config.Config `json:"data"`
		}
		if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
			t.Fatalf("failed to decode list: %v", err)
		}
		if body.Data == nil {
			t.Fatal("an empty list must be [], not null")
		}
		names := make([]string, 0, len(body.Data))
		for _, item := range body.Data {
			names = append(names, item.Name)
		}
		return names
	}

	for name, tc := range map[string]struct {
		params url.Values
		want   []string
	}{
		"asc":         {url.Values{"sort_by": {"status"}, "order": {"asc"}}, slices.Concat(off, on)},
		"desc":        {url.Values{"sort_by": {"status"}, "order": {"desc"}}, slices.Concat(on, off)},
		"enabled":     {url.Values{"status": {"enabled"}}, on},
		"disabled":    {url.Values{"status": {"disabled"}}, off},
		"maintenance": {url.Values{"status": {"maintenance"}}, []string{}},
	} {
		if got := list(tc.params); !slices.Equal(got, tc.want) {
			t.Errorf("%s: got %v, want %v", name, got, tc.want)
		}
	}
}
