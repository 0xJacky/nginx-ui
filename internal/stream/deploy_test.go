package stream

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
	if got := remoteStatus(true); got != config.StatusEnabled {
		t.Fatalf("got %q, want %q", got, config.StatusEnabled)
	}
	if got := remoteStatus(false); got != config.StatusDisabled {
		t.Fatalf("got %q, want %q", got, config.StatusDisabled)
	}
}

func TestRemoteStatusMapOverridesFilesystemStatus(t *testing.T) {
	streams := []*model.Stream{
		{
			Path:          "/etc/nginx/streams-available/remote.conf",
			RemoteEnabled: true,
			Namespace:     &model.Namespace{DeployMode: model.DeployModeRemote},
		},
		{
			Path:          "/etc/nginx/streams-available/local.conf",
			RemoteEnabled: true,
			Namespace:     &model.Namespace{DeployMode: model.DeployModeLocal},
		},
	}

	got := remoteStatusMapBuilder(streams)(nil, nil)

	if got["remote.conf"] != config.StatusEnabled {
		t.Fatalf("remote stream must report its deployment intent, got %q", got["remote.conf"])
	}
	if status, ok := got["local.conf"]; ok {
		t.Fatalf("local stream status must be untouched, got %q", status)
	}
}

// TestGetStreamConfigsFiltersAndSortsByRemoteStatus uses remote streams whose
// local streams-enabled directory says the opposite of the deployment intent.
func TestGetStreamConfigsFiltersAndSortsByRemoteStatus(t *testing.T) {
	env := setupDeleteTest(t)

	namespace := &model.Namespace{Name: "all-node", DeployMode: model.DeployModeRemote}
	if err := env.db.Create(namespace).Error; err != nil {
		t.Fatalf("failed to create namespace: %v", err)
	}

	var streams []*model.Stream
	for name, enabled := range map[string]bool{"a-on": true, "b-off": false, "c-on": true, "d-off": false} {
		streamModel := env.addStream(t, name, namespace.ID, enabled)
		streamModel.Namespace = namespace
		streams = append(streams, streamModel)
		if !enabled {
			if err := os.WriteFile(filepath.Join(env.enabledDir, nginx.GetConfSymlinkPath(name)), nil, 0o644); err != nil {
				t.Fatalf("failed to enable %s locally: %v", name, err)
			}
		}
	}

	on, off := config.StatusEnabled, config.StatusDisabled
	for _, tc := range []struct {
		filter, order string
		want          []config.Status
	}{
		{"", "asc", []config.Status{off, off, on, on}},
		{"", "desc", []config.Status{on, on, off, off}},
		{string(on), "asc", []config.Status{on, on}},
		{string(off), "asc", []config.Status{off, off}},
	} {
		configs, err := GetStreamConfigs(context.Background(), &ListOptions{
			NamespaceID: namespace.ID,
			Status:      tc.filter,
			OrderBy:     "status",
			Sort:        tc.order,
		}, streams)
		if err != nil {
			t.Fatalf("GetStreamConfigs failed: %v", err)
		}
		got := make([]config.Status, 0, len(configs))
		for _, item := range configs {
			got = append(got, item.Status)
			if want := remoteStatus(strings.HasSuffix(item.Name, "-on")); item.Status != want {
				t.Fatalf("%s has status %q, want %q", item.Name, item.Status, want)
			}
		}
		if !slices.Equal(got, tc.want) {
			t.Fatalf("filter %q, order %s: got %v, want %v", tc.filter, tc.order, got, tc.want)
		}
	}
}
