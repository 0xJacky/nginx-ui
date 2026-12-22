package site

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/model"
)

func TestRemoteStatusMapsDeploymentIntent(t *testing.T) {
	if got := remoteStatus(true); got != StatusEnabled {
		t.Fatalf("got %q, want %q", got, StatusEnabled)
	}
	if got := remoteStatus(false); got != StatusDisabled {
		t.Fatalf("got %q, want %q", got, StatusDisabled)
	}
}

func TestRemoteStatusMapOverridesFilesystemStatus(t *testing.T) {
	sites := []*model.Site{
		{
			Path:          "/etc/nginx/sites-available/remote.conf",
			RemoteEnabled: true,
			Namespace:     &model.Namespace{DeployMode: model.DeployModeRemote},
		},
		{
			Path:          "/etc/nginx/sites-available/local.conf",
			RemoteEnabled: true,
			Namespace:     &model.Namespace{DeployMode: model.DeployModeLocal},
		},
		{Path: "/etc/nginx/sites-available/plain.conf", RemoteEnabled: true},
	}

	got := remoteStatusMapBuilder(sites)(nil, nil)

	if got["remote.conf"] != config.StatusEnabled {
		t.Fatalf("remote site must report its deployment intent, got %q", got["remote.conf"])
	}
	for _, name := range []string{"local.conf", "plain.conf"} {
		if status, ok := got[name]; ok {
			t.Fatalf("status of %s must be untouched, got %q", name, status)
		}
	}
}

// TestGetSiteConfigsFiltersAndSortsByRemoteStatus uses remote sites whose
// local sites-enabled directory says the opposite of the deployment intent.
func TestGetSiteConfigsFiltersAndSortsByRemoteStatus(t *testing.T) {
	env := setupDeleteTest(t)

	namespace := &model.Namespace{Name: "all-node", DeployMode: model.DeployModeRemote}
	if err := env.db.Create(namespace).Error; err != nil {
		t.Fatalf("failed to create namespace: %v", err)
	}

	var sites []*model.Site
	for _, name := range []string{"a-on", "b-off", "c-on", "d-off", "e-off"} {
		enabled := strings.HasSuffix(name, "-on")
		siteModel := env.addSite(t, name, namespace.ID, enabled)
		siteModel.Namespace = namespace
		sites = append(sites, siteModel)

		// e-off is in maintenance locally, the other -off sites are enabled.
		link := name
		if name == "e-off" {
			link += MaintenanceSuffix
		}
		if !enabled {
			if err := os.WriteFile(filepath.Join(env.enabledDir, nginx.GetConfSymlinkPath(link)), nil, 0o644); err != nil {
				t.Fatalf("failed to enable %s locally: %v", name, err)
			}
		}
	}

	for _, tc := range []struct {
		filter config.Status
		order  string
		want   []string
	}{
		{"", "asc", []string{"b-off", "d-off", "e-off", "a-on", "c-on"}},
		{"", "desc", []string{"a-on", "c-on", "b-off", "d-off", "e-off"}},
		{config.StatusEnabled, "asc", []string{"a-on", "c-on"}},
		{config.StatusDisabled, "asc", []string{"b-off", "d-off", "e-off"}},
		{config.StatusMaintenance, "asc", []string{}},
	} {
		configs, err := GetSiteConfigs(context.Background(), &ListOptions{
			NamespaceID: namespace.ID,
			Status:      string(tc.filter),
			OrderBy:     "status",
			Sort:        tc.order,
		}, sites)
		if err != nil {
			t.Fatalf("GetSiteConfigs failed: %v", err)
		}
		if configs == nil {
			t.Fatal("an empty list must be [], not null")
		}
		got := make([]string, 0, len(configs))
		for _, item := range configs {
			got = append(got, item.Name)
			if want := config.Status(remoteStatus(strings.HasSuffix(item.Name, "-on"))); item.Status != want {
				t.Fatalf("%s has status %q, want %q", item.Name, item.Status, want)
			}
		}
		if !slices.Equal(got, tc.want) {
			t.Fatalf("filter %q, order %s: got %v, want %v", tc.filter, tc.order, got, tc.want)
		}
	}
}
