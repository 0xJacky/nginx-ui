package config

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	internalconfig "github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/internal/testdb"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	appsettings "github.com/0xJacky/Nginx-UI/settings"
	mcpgo "github.com/mark3labs/mcp-go/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uozi-tech/cosy"
	cosysettings "github.com/uozi-tech/cosy/settings"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func assertMCPDataDirServeError(t *testing.T, err error) {
	t.Helper()
	require.Error(t, err)
	var cosyErr *cosy.Error
	require.True(t, errors.As(err, &cosyErr), "expected cosy.Error, got %v", err)
	assert.EqualValues(t, 40039, cosyErr.Code)
}

func setupMCPDataFileTestDB(t *testing.T) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(testdb.DSN(t)), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.Config{}, &model.ConfigBackup{}))
	originalDB := model.UseDB()
	model.Use(db)
	query.SetDefault(db)
	t.Cleanup(func() {
		model.Use(originalDB)
		if originalDB != nil {
			query.SetDefault(originalDB)
		}
	})
}

func TestMCPConfigGetWithholdsDataFilesFromAllServiceTokens(t *testing.T) {
	confDir := setupMCPConfigValidationTest(t)
	setupMCPDataFileTestDB(t)

	prevConfPath := cosysettings.ConfPath
	prevNodeSecret := appsettings.NodeSettings.Secret
	t.Cleanup(func() {
		cosysettings.ConfPath = prevConfPath
		appsettings.NodeSettings.Secret = prevNodeSecret
	})
	cosysettings.ConfPath = filepath.Join(t.TempDir(), "app.ini")
	appsettings.NodeSettings.Secret = "synthetic-mcp-node-secret-123456"

	require.NoError(t, os.WriteFile(filepath.Join(confDir, "app.ini"), []byte("[node]\nSecret = synthetic-mcp-node-secret-123456\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(confDir, "normal.conf"), []byte("server { listen 80; }\n"), 0o644))

	readCtx := mcp.WithReadOnlyServiceToken(mcp.WithServiceToken(context.Background()))
	writeCtx := mcp.WithServiceToken(context.Background())
	adminCtx := context.Background()

	reqAppIni := mcpgo.CallToolRequest{
		Params: mcpgo.CallToolParams{Arguments: map[string]any{"relative_path": "app.ini"}},
	}
	reqNormal := mcpgo.CallToolRequest{
		Params: mcpgo.CallToolParams{Arguments: map[string]any{"relative_path": "normal.conf"}},
	}

	_, err := handleNginxConfigGet(readCtx, reqAppIni)
	assert.ErrorIs(t, err, internalconfig.ErrSecretFileHiddenFromReadOnly)

	_, err = handleNginxConfigGet(writeCtx, reqAppIni)
	assert.ErrorIs(t, err, internalconfig.ErrDataFileHiddenFromServiceToken)

	res, err := handleNginxConfigGet(adminCtx, reqAppIni)
	require.NoError(t, err)
	require.NotNil(t, res)

	for _, ctx := range []context.Context{readCtx, writeCtx} {
		res, err := handleNginxConfigGet(ctx, reqNormal)
		require.NoError(t, err)
		require.NotNil(t, res)
	}
}

func TestMCPServiceTokenCannotWriteOrActivateDataDirConfig(t *testing.T) {
	confDir := setupMCPConfigValidationTest(t)

	prevConfPath := cosysettings.ConfPath
	t.Cleanup(func() {
		cosysettings.ConfPath = prevConfPath
	})
	dataDir := filepath.Join(t.TempDir(), "nginx-ui-data")
	require.NoError(t, os.MkdirAll(dataDir, 0o755))
	cosysettings.ConfPath = filepath.Join(dataDir, "app.ini")

	tokenCtx := mcp.WithServiceToken(context.Background())
	dataDirConf := "server {\n    listen 80;\n    root " + dataDir + ";\n}\n"

	t.Run("nginx_config_add refused", func(t *testing.T) {
		_, err := handleNginxConfigAdd(tokenCtx, mcpgo.CallToolRequest{
			Params: mcpgo.CallToolParams{
				Arguments: map[string]any{
					"name":    "serve-data.conf",
					"content": dataDirConf,
				},
			},
		})
		assertMCPDataDirServeError(t, err)
	})

	t.Run("nginx_config_modify refused", func(t *testing.T) {
		existing := filepath.Join(confDir, "editable.conf")
		require.NoError(t, os.WriteFile(existing, []byte("server { listen 80; }\n"), 0o644))
		_, err := handleNginxConfigModify(tokenCtx, mcpgo.CallToolRequest{
			Params: mcpgo.CallToolParams{
				Arguments: map[string]any{
					"relative_path": "editable.conf",
					"content":       dataDirConf,
				},
			},
		})
		assertMCPDataDirServeError(t, err)
	})

	t.Run("nginx_config_enable refused", func(t *testing.T) {
		avail := filepath.Join(confDir, "sites-available", "preexisting.conf")
		require.NoError(t, os.MkdirAll(filepath.Dir(avail), 0o755))
		require.NoError(t, os.WriteFile(avail, []byte(dataDirConf), 0o644))
		_, err := handleNginxConfigEnable(tokenCtx, mcpgo.CallToolRequest{
			Params: mcpgo.CallToolParams{
				Arguments: map[string]any{
					"name": "preexisting.conf",
				},
			},
		})
		assertMCPDataDirServeError(t, err)
	})

	t.Run("nginx_config_rename refused", func(t *testing.T) {
		orig := filepath.Join(confDir, "disabled.bak")
		require.NoError(t, os.WriteFile(orig, []byte(dataDirConf), 0o644))
		_, err := handleNginxConfigRename(tokenCtx, mcpgo.CallToolRequest{
			Params: mcpgo.CallToolParams{
				Arguments: map[string]any{
					"base_path": "",
					"orig_name": "disabled.bak",
					"new_name":  "enabled.conf",
				},
			},
		})
		assertMCPDataDirServeError(t, err)
	})
}
