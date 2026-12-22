package config

import (
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/nodeauth"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/gin-gonic/gin"
)

// Another node replicates a file through the create endpoint, which replaces
// the stored record. The deploy targets this node set for the file are its own
// and must survive that; an ordinary request still replaces them.
func TestAddConfigDeployTargets(t *testing.T) {
	const content = "map $host $pool {\n    default web;\n}\n"
	replicatedHeaders := map[string]string{
		"X-Node-Secret":               "node-secret",
		nodeauth.ReplicatedFromHeader: `"22222222-2222-4222-8222-222222222222"`,
	}

	cases := []struct {
		name          string
		replicated    bool
		body          gin.H
		wantNodes     []uint64
		wantOverwrite bool
	}{
		{
			name: "replicated without targets keeps them", replicated: true,
			body:      gin.H{"name": "pool.conf", "content": content, "overwrite": true},
			wantNodes: []uint64{3, 4},
		},
		{
			name: "replicated with targets replaces them", replicated: true,
			body:          gin.H{"name": "pool.conf", "content": content, "overwrite": true, "sync_node_ids": []uint64{}},
			wantOverwrite: true,
		},
		{
			name:          "ordinary without targets clears them",
			body:          gin.H{"name": "pool.conf", "content": content, "overwrite": true},
			wantOverwrite: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			confDir, auth := setupConfigSecurityTest(t)
			router := newConfigMutationRouter()

			path := filepath.Join(confDir, "pool.conf")
			if err := os.WriteFile(path, []byte("map $host $pool {\n    default old;\n}\n"), 0o644); err != nil {
				t.Fatalf("failed to seed config file: %v", err)
			}
			q := query.Config
			if err := q.Create(&model.Config{
				Name: "pool.conf", Filepath: path, SyncNodeIds: []uint64{3, 4},
			}); err != nil {
				t.Fatalf("failed to seed config record: %v", err)
			}

			headers := map[string]string{"Authorization": auth.plainToken}
			if tc.replicated {
				headers = replicatedHeaders
			}
			recorder := performJSONRequest(t, router, http.MethodPost, "/configs", tc.body, headers)
			if recorder.Code != http.StatusOK {
				t.Fatalf("expected 200, got %d: %s", recorder.Code, recorder.Body.String())
			}

			records, err := q.Where(q.Filepath.Eq(path)).Find()
			if err != nil {
				t.Fatalf("failed to load config record: %v", err)
			}
			if len(records) != 1 {
				t.Fatalf("expected one config record, got %d", len(records))
			}
			if !slices.Equal(records[0].SyncNodeIds, tc.wantNodes) {
				t.Errorf("expected targets %v, got %v", tc.wantNodes, records[0].SyncNodeIds)
			}
			if records[0].SyncOverwrite != tc.wantOverwrite {
				t.Errorf("expected overwrite %v, got %v", tc.wantOverwrite, records[0].SyncOverwrite)
			}
		})
	}
}
