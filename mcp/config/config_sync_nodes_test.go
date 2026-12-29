package config

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/testdb"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	appsettings "github.com/0xJacky/Nginx-UI/settings"
	mcpgo "github.com/mark3labs/mcp-go/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func setupSyncNodesTest(t *testing.T) (db *gorm.DB, path string) {
	t.Helper()
	previous := *appsettings.NginxSettings
	t.Cleanup(func() { *appsettings.NginxSettings = previous })
	confDir := setupMCPConfigValidationTest(t)
	appsettings.NginxSettings.PIDPath = filepath.Join(confDir, "absent.pid")
	appsettings.NginxSettings.TestConfigCmd = "true"
	appsettings.NginxSettings.ReloadCmd = "true"
	appsettings.NginxSettings.RestartCmd = "true"

	db, err := gorm.Open(sqlite.Open(testdb.DSN(t)), &gorm.Config{})
	require.NoError(t, err)
	// The nodes 3 and 4 do not exist, so nothing is sent anywhere.
	require.NoError(t, db.AutoMigrate(&model.Site{}, &model.Config{}, &model.ConfigBackup{}, &model.LLMSession{}, &model.Node{}, &model.Ingress{}))
	model.Use(db)
	query.SetDefault(db)
	t.Cleanup(func() { model.Use(nil) })

	path = filepath.Join(confDir, "conf.d", "app.conf")
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte("server { listen 80; }\n"), 0o644))
	require.NoError(t, db.Create(&model.Config{
		Name: "app.conf", Filepath: path, SyncNodeIds: []uint64{3, 4}, SyncOverwrite: true,
	}).Error)
	return db, path
}

func TestNginxConfigModifyKeepsSyncSettingsItWasNotGiven(t *testing.T) {
	for name, tt := range map[string]struct {
		args      map[string]any
		nodes     []uint64
		overwrite bool
	}{
		"omitted":          {args: map[string]any{}, nodes: []uint64{3, 4}, overwrite: true},
		"null":             {args: map[string]any{"sync_node_ids": nil, "sync_overwrite": nil}, nodes: []uint64{3, 4}, overwrite: true},
		"cleared":          {args: map[string]any{"sync_node_ids": []any{}}, nodes: []uint64{}, overwrite: true},
		"replaced":         {args: map[string]any{"sync_node_ids": []any{float64(4)}}, nodes: []uint64{4}, overwrite: true},
		"overwrite turned": {args: map[string]any{"sync_overwrite": false}, nodes: []uint64{3, 4}},
	} {
		t.Run(name, func(t *testing.T) {
			db, path := setupSyncNodesTest(t)
			tt.args["relative_path"] = "conf.d/app.conf"
			tt.args["content"] = "server { listen 8080; }\n"

			_, err := handleNginxConfigModify(context.Background(), mcpgo.CallToolRequest{
				Params: mcpgo.CallToolParams{Arguments: tt.args},
			})
			require.NoError(t, err)

			var stored model.Config
			require.NoError(t, db.Where("filepath = ?", path).First(&stored).Error)
			assert.ElementsMatch(t, tt.nodes, stored.SyncNodeIds)
			assert.Equal(t, tt.overwrite, stored.SyncOverwrite)
		})
	}
}

func TestNginxConfigAddKeepsSyncNodesWhenOverwriting(t *testing.T) {
	for name, tt := range map[string]struct {
		nodeIDs any
		want    []uint64
	}{
		"omitted": {want: []uint64{3, 4}},
		"cleared": {nodeIDs: []any{}, want: []uint64{}},
	} {
		t.Run(name, func(t *testing.T) {
			db, path := setupSyncNodesTest(t)
			_, err := handleNginxConfigAdd(context.Background(), mcpgo.CallToolRequest{
				Params: mcpgo.CallToolParams{Arguments: map[string]any{
					"base_dir": "conf.d", "name": "app.conf", "overwrite": true,
					"content": "server { listen 8080; }\n", "sync_node_ids": tt.nodeIDs,
				}},
			})
			require.NoError(t, err)

			var stored []model.Config
			require.NoError(t, db.Where("filepath = ?", path).Find(&stored).Error)
			require.Len(t, stored, 1)
			assert.ElementsMatch(t, tt.want, stored[0].SyncNodeIds)
		})
	}
}
