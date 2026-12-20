//go:build unembed

package router

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/cache"
	"github.com/0xJacky/Nginx-UI/internal/testdb"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/uozi-tech/cosy"
	cosyModel "github.com/uozi-tech/cosy/model"
	"gorm.io/driver/sqlite"
)

// TestRecycleBins walks every list page of the frontend that has a recycle bin
// through it: the item is listed with trash=true once it is deleted, and
// permanent=true deletes it for good. cosy ignores both parameters unless the
// handler allows them, and answers as if nothing was wrong.
func TestRecycleBins(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cache.InitInMemoryCache()
	t.Cleanup(cache.Shutdown)

	configDir, cryptoSecret := settings.NginxSettings.ConfigDir, settings.CryptoSettings.Secret
	settings.NginxSettings.ConfigDir = t.TempDir()
	settings.CryptoSettings.Secret = "recycle-bin-test"
	t.Cleanup(func() {
		settings.NginxSettings.ConfigDir, settings.CryptoSettings.Secret = configDir, cryptoSecret
	})

	cosyModel.ClearCollection()
	cosy.RegisterModels(model.GenerateAllModel()...)
	db := cosy.InitDB(sqlite.Open(testdb.DSN(t)))
	model.Use(db)
	query.SetDefault(db)
	t.Cleanup(func() {
		model.Use(nil)
		cosyModel.ClearCollection()
	})

	admin := &model.User{Name: "admin", Status: true}
	require.NoError(t, db.Create(admin).Error)
	engine := gin.New()
	group := engine.Group("/api", func(c *gin.Context) { c.Set("user", admin) })
	for _, register := range ProxiedRouters {
		register(group)
	}

	request := func(t *testing.T, method, path string, want int) []byte {
		t.Helper()
		recorder := httptest.NewRecorder()
		engine.ServeHTTP(recorder, httptest.NewRequest(method, "/api/"+path, nil))
		require.Equal(t, want, recorder.Code, recorder.Body.String())
		return recorder.Body.Bytes()
	}

	for path, item := range map[string]any{
		"acme_users":           &model.AcmeUser{Name: "item"},
		"auto_backup":          &model.AutoBackup{Name: "item"},
		"blocklist_sources":    &model.BlocklistSource{Name: "item"},
		"cert_deploy_targets":  &model.CertDeployTarget{Name: "item"},
		"dns/domains":          &model.DnsDomain{Domain: "example.com"},
		"dns_credentials":      &model.DnsCredential{Name: "item"},
		"namespaces":           &model.Namespace{Name: "item"},
		"nodes":                &model.Node{Name: "item", URL: "https://node.example"},
		"upstream_discoveries": &model.UpstreamDiscovery{UpstreamName: "item"},
		"users":                &model.User{Name: "item"},
	} {
		t.Run(path, func(t *testing.T) {
			require.NoError(t, db.Create(item).Error)
			encoded, err := json.Marshal(item)
			require.NoError(t, err)
			var created struct {
				ID uint64 `json:"id"`
			}
			require.NoError(t, json.Unmarshal(encoded, &created))
			itemPath := fmt.Sprintf("%s/%d", path, created.ID)

			listed := func(query string) bool {
				var list struct {
					Data []struct {
						ID uint64 `json:"id"`
					} `json:"data"`
				}
				require.NoError(t, json.Unmarshal(request(t, http.MethodGet, path+query, http.StatusOK), &list))
				for _, row := range list.Data {
					if row.ID == created.ID {
						return true
					}
				}
				return false
			}
			require.True(t, listed(""))
			require.False(t, listed("?trash=true"))

			request(t, http.MethodDelete, itemPath, http.StatusNoContent)
			require.False(t, listed(""))
			require.True(t, listed("?trash=true"))

			request(t, http.MethodPatch, itemPath, http.StatusNoContent)
			require.True(t, listed(""))

			request(t, http.MethodDelete, itemPath, http.StatusNoContent)
			request(t, http.MethodDelete, itemPath+"?permanent=true", http.StatusNoContent)
			require.False(t, listed("?trash=true"))
			request(t, http.MethodPatch, itemPath, http.StatusNotFound)
		})
	}
}
