package upstream

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/internal/testdb"
	internalUpstream "github.com/0xJacky/Nginx-UI/internal/upstream"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestManagedUpstreamRoutesAreRegistered(t *testing.T) {
	router := gin.New()
	group := router.Group("/", func(c *gin.Context) {
		c.AbortWithStatus(http.StatusNoContent)
	})
	InitHTTPRouter(group)

	for _, route := range []struct{ method, target string }{
		{http.MethodGet, "/upstreams"},
		{http.MethodGet, "/upstreams/backend_pool"},
		{http.MethodPost, "/upstreams"},
		{http.MethodPost, "/upstreams/backend_pool"},
		{http.MethodDelete, "/upstreams/backend_pool"},
		{http.MethodPost, "/upstream/preview"},
	} {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(route.method, route.target, nil))
		assert.Equal(t, http.StatusNoContent, w.Code, route.method+" "+route.target)
	}
}

// managedAPI serves the managed upstream handlers against an isolated nginx
// configuration tree whose test and reload commands always succeed.
func managedAPI(t *testing.T) (*gin.Engine, string) {
	t.Helper()

	confDir := t.TempDir()
	for _, dir := range []string{"conf.d", "sites-available"} {
		require.NoError(t, os.MkdirAll(filepath.Join(confDir, dir), 0o755))
	}
	original := *settings.NginxSettings
	settings.NginxSettings.ConfigDir = confDir
	settings.NginxSettings.PIDPath = filepath.Join(confDir, "nginx.pid")
	settings.NginxSettings.ReloadCmd = "true"
	settings.NginxSettings.TestConfigCmd = "true"
	require.NoError(t, os.WriteFile(settings.NginxSettings.PIDPath, []byte(strconv.Itoa(os.Getpid())), 0o644))
	t.Cleanup(func() { *settings.NginxSettings = original })

	db, err := gorm.Open(sqlite.Open(testdb.DSN(t)), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.Config{}, &model.ConfigBackup{}, &model.Node{}, &model.LLMSession{}))
	model.Use(db)
	query.Use(db)
	query.SetDefault(db)

	internalUpstream.GetUpstreamService().ClearTargets()
	t.Cleanup(internalUpstream.GetUpstreamService().ClearTargets)

	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set("user", &model.User{Name: "admin"})
	})
	router.GET("/upstreams", ListManagedUpstreams)
	router.GET("/upstreams/:name", GetManagedUpstream)
	router.POST("/upstreams", CreateManagedUpstream)
	router.POST("/upstreams/:name", UpdateManagedUpstream)
	router.DELETE("/upstreams/:name", DeleteManagedUpstream)
	router.POST("/upstream/preview", PreviewManagedUpstream)
	return router, confDir
}

func doJSON(t *testing.T, router *gin.Engine, method, target, body string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	var resp map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp), w.Body.String())
	return w.Code, resp
}

func requireCosyError(t *testing.T, resp map[string]any, code float64) {
	t.Helper()
	assert.Equal(t, "upstream", resp["scope"], resp)
	assert.Equal(t, code, resp["code"], resp)
}

func TestPreviewManagedUpstream(t *testing.T) {
	router, _ := managedAPI(t)

	status, resp := doJSON(t, router, http.MethodPost, "/upstream/preview",
		`{"name":"backend_pool","method":"least_conn","servers":[{"address":"127.0.0.1:8081"},{"address":"127.0.0.1:8082","weight":2}]}`)
	require.Equal(t, http.StatusOK, status, resp)
	assert.Equal(t, "upstream-backend_pool.conf", resp["file_name"])
	assert.Contains(t, resp["content"], "server 127.0.0.1:8082 weight=2;")

	status, resp = doJSON(t, router, http.MethodPost, "/upstream/preview",
		`{"name":"bad name","servers":[{"address":"127.0.0.1:8081"}]}`)
	assert.Equal(t, http.StatusInternalServerError, status)
	requireCosyError(t, resp, 40001)
}

// The editor may not drain the last server that takes new clients. Whether
// nginx itself is recent enough depends on the machine, which only changes the
// reason.
func TestDrainingEveryServerIsRefusedOverHTTP(t *testing.T) {
	router, confDir := managedAPI(t)
	body := `{"name":"pool","servers":[{"address":"127.0.0.1:8081","drain":true}]}`

	for _, target := range []string{"/upstream/preview", "/upstreams"} {
		status, resp := doJSON(t, router, http.MethodPost, target, body)
		assert.Equal(t, http.StatusInternalServerError, status, target)
		assert.Contains(t, []any{float64(40040), float64(40048)}, resp["code"], target)
	}
	assert.NoFileExists(t, filepath.Join(confDir, "conf.d", "upstream-pool.conf"))

	status, resp := doJSON(t, router, http.MethodPost, "/upstreams", `{"name":"pool","servers":[{"address":"127.0.0.1:8081"}]}`)
	require.Equal(t, http.StatusOK, status, resp)
	status, _ = doJSON(t, router, http.MethodPost, "/upstreams/pool", body)
	assert.Equal(t, http.StatusInternalServerError, status)
}

func TestManagedUpstreamLifecycleOverHTTP(t *testing.T) {
	router, confDir := managedAPI(t)

	status, resp := doJSON(t, router, http.MethodPost, "/upstreams",
		`{"name":"backend_pool","method":"least_conn","servers":[{"address":"127.0.0.1:8081"},{"address":"127.0.0.1:8082"}]}`)
	require.Equal(t, http.StatusOK, status, resp)
	assert.Equal(t, filepath.Join(confDir, "conf.d", "upstream-backend_pool.conf"), resp["path"])

	// A second create with the same name is refused.
	status, resp = doJSON(t, router, http.MethodPost, "/upstreams",
		`{"name":"backend_pool","servers":[{"address":"127.0.0.1:9000"}]}`)
	assert.Equal(t, http.StatusInternalServerError, status)
	requireCosyError(t, resp, 40901)

	// The name in the path wins; the body cannot rename the group.
	status, resp = doJSON(t, router, http.MethodPost, "/upstreams/backend_pool",
		`{"name":"renamed","method":"ip_hash","servers":[{"address":"127.0.0.1:8081"}]}`)
	require.Equal(t, http.StatusOK, status, resp)
	assert.Equal(t, "backend_pool", resp["name"])
	assert.Equal(t, "ip_hash", resp["method"])
	_, err := os.Stat(filepath.Join(confDir, "conf.d", "upstream-renamed.conf"))
	assert.True(t, os.IsNotExist(err))

	// A site starts using the group: it is reported and deletion is blocked.
	require.NoError(t, os.WriteFile(filepath.Join(confDir, "sites-available", "a.example.com"),
		[]byte("server { location / { proxy_pass http://backend_pool/; } }\n"), 0o644))

	status, resp = doJSON(t, router, http.MethodGet, "/upstreams/backend_pool", "")
	require.Equal(t, http.StatusOK, status, resp)
	refs := resp["references"].([]any)
	require.Len(t, refs, 1)
	assert.Equal(t, "a.example.com", refs[0].(map[string]any)["name"])

	status, resp = doJSON(t, router, http.MethodDelete, "/upstreams/backend_pool", "")
	assert.Equal(t, http.StatusInternalServerError, status)
	requireCosyError(t, resp, 40903)
	assert.Equal(t, []any{"a.example.com"}, resp["params"])

	status, resp = doJSON(t, router, http.MethodGet, "/upstreams", "")
	require.Equal(t, http.StatusOK, status, resp)
	require.Len(t, resp["data"].([]any), 1)

	require.NoError(t, os.Remove(filepath.Join(confDir, "sites-available", "a.example.com")))
	status, resp = doJSON(t, router, http.MethodDelete, "/upstreams/backend_pool", "")
	require.Equal(t, http.StatusOK, status, resp)

	status, resp = doJSON(t, router, http.MethodGet, "/upstreams/backend_pool", "")
	assert.Equal(t, http.StatusInternalServerError, status)
	requireCosyError(t, resp, 40401)
}

func TestListManagedUpstreamsReportsExternalBlocks(t *testing.T) {
	router, confDir := managedAPI(t)

	sitePath := filepath.Join(confDir, "sites-available", "legacy")
	internalUpstream.GetUpstreamService().UpdateUpstreamDefinition("legacy_pool",
		[]internalUpstream.ProxyTarget{{Host: "10.0.0.1", Port: "80", Type: "upstream"}}, sitePath)

	status, resp := doJSON(t, router, http.MethodGet, "/upstreams", "")
	require.Equal(t, http.StatusOK, status, resp)
	assert.Empty(t, resp["data"])
	external := resp["external"].([]any)
	require.Len(t, external, 1)
	assert.Equal(t, "legacy_pool", external[0].(map[string]any)["name"])
	assert.Equal(t, sitePath, external[0].(map[string]any)["config_path"])
}

// nginx runs in another container here, so the DNS servers of nginx-ui say
// nothing about it, and the list is still served.
func TestListManagedUpstreamsLeavesUnknownDNSServersEmpty(t *testing.T) {
	router, _ := managedAPI(t)
	settings.NginxSettings.ContainerName = "nginx"

	status, resp := doJSON(t, router, http.MethodGet, "/upstreams", "")
	require.Equal(t, http.StatusOK, status, resp)
	assert.Equal(t, "", resp["system_resolver"])

	status, resp = doJSON(t, router, http.MethodPost, "/upstream/preview",
		`{"name":"app","resolve":true,"resolver":"","servers":[{"address":"backend:80"}]}`)
	assert.Equal(t, http.StatusInternalServerError, status)
	requireCosyError(t, resp, 40051)
}

func TestCreateManagedUpstreamDefaultsToSharedZone(t *testing.T) {
	router, confDir := managedAPI(t)

	status, resp := doJSON(t, router, http.MethodPost, "/upstreams",
		`{"name":"zoned","servers":[{"address":"127.0.0.1:8081"}]}`)
	require.Equal(t, http.StatusOK, status, resp)
	assert.Equal(t, true, resp["zone"])
	assert.Equal(t, "64k", resp["zone_size"])
	content, err := os.ReadFile(filepath.Join(confDir, "conf.d", "upstream-zoned.conf"))
	require.NoError(t, err)
	assert.Contains(t, string(content), "zone zoned 64k;")

	status, resp = doJSON(t, router, http.MethodPost, "/upstreams",
		`{"name":"plain","zone":false,"servers":[{"address":"127.0.0.1:8081"}]}`)
	require.Equal(t, http.StatusOK, status, resp)
	assert.Equal(t, false, resp["zone"])
	content, err = os.ReadFile(filepath.Join(confDir, "conf.d", "upstream-plain.conf"))
	require.NoError(t, err)
	assert.NotContains(t, string(content), "zone")

	// Updates do not force a zone onto a group that has none.
	status, resp = doJSON(t, router, http.MethodPost, "/upstreams/plain",
		`{"method":"least_conn","servers":[{"address":"127.0.0.1:8081"}]}`)
	require.Equal(t, http.StatusOK, status, resp)
	assert.Equal(t, false, resp["zone"])
}

// Upstreams generated by an ingress are rewritten by its next apply, so the
// upstream API refuses to change them unless forced, and the ig- prefix is
// reserved for them.
func TestManagedUpstreamAPIGuardsIngressUpstreams(t *testing.T) {
	router, confDir := managedAPI(t)
	require.NoError(t, model.UseDB().AutoMigrate(&model.Ingress{}, &model.Site{}))
	require.NoError(t, model.UseDB().Create(&model.Ingress{
		Name: "web", Owner: "ctl", Generation: 1,
		Spec: model.IngressSpec{Backends: []model.IngressBackend{{Name: "app"}}},
	}).Error)
	content := "upstream ig-web-app {\n    zone ig-web-app 64k;\n    server 127.0.0.1:24001;\n}\n"
	path := filepath.Join(confDir, "conf.d", "upstream-ig-web-app.conf")
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
	router.POST("/upstream/server_state", SetUpstreamServerState)
	plain := "upstream app {\n    server 127.0.0.1:24002;\n}\n"
	require.NoError(t, os.WriteFile(filepath.Join(confDir, "conf.d", "upstream-app.conf"), []byte(plain), 0o644))

	// The list and the detail name the owning ingress, so the page can lock
	// the group before the API refuses a change; other groups carry nothing.
	status, resp := doJSON(t, router, http.MethodGet, "/upstreams", "")
	require.Equal(t, http.StatusOK, status, resp)
	owners := map[string]any{}
	for _, item := range resp["data"].([]any) {
		detail := item.(map[string]any)
		owners[detail["name"].(string)] = detail["managed_by"]
	}
	assert.Equal(t, map[string]any{"app": nil, "ig-web-app": "ingress:web"}, owners)
	status, resp = doJSON(t, router, http.MethodGet, "/upstreams/ig-web-app", "")
	require.Equal(t, http.StatusOK, status, resp)
	assert.Equal(t, "ingress:web", resp["managed_by"])
	status, resp = doJSON(t, router, http.MethodGet, "/upstreams/app", "")
	require.Equal(t, http.StatusOK, status, resp)
	assert.NotContains(t, resp, "managed_by")

	status, resp = doJSON(t, router, http.MethodPost, "/upstreams",
		`{"name":"ig-mine","servers":[{"address":"127.0.0.1:8081"}]}`)
	assert.Equal(t, http.StatusInternalServerError, status)
	requireCosyError(t, resp, 40023)

	status, resp = doJSON(t, router, http.MethodPost, "/upstreams/ig-web-app",
		`{"servers":[{"address":"127.0.0.1:9000"}]}`)
	assert.Equal(t, http.StatusConflict, status)
	requireCosyError(t, resp, 40908)
	assert.Equal(t, []any{"ig-web-app", "web"}, resp["params"])

	status, resp = doJSON(t, router, http.MethodDelete, "/upstreams/ig-web-app", "")
	assert.Equal(t, http.StatusConflict, status)
	requireCosyError(t, resp, 40908)

	status, resp = doJSON(t, router, http.MethodPost, "/upstream/server_state",
		`{"upstream":"ig-web-app","config_path":"`+path+`","address":"127.0.0.1:24001","enabled":false}`)
	assert.Equal(t, http.StatusConflict, status)
	requireCosyError(t, resp, 40908)

	got, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, content, string(got))

	// Forced, the change goes through; the ingress overwrites it later, so
	// the saved group still names its owner.
	status, resp = doJSON(t, router, http.MethodPost, "/upstreams/ig-web-app?force=1",
		`{"zone":true,"servers":[{"address":"127.0.0.1:9000"}]}`)
	require.Equal(t, http.StatusOK, status, resp)
	assert.Equal(t, "ingress:web", resp["managed_by"])

	status, resp = doJSON(t, router, http.MethodDelete, "/upstreams/ig-web-app?force=1", "")
	require.Equal(t, http.StatusOK, status, resp)
	_, err = os.Stat(path)
	assert.True(t, os.IsNotExist(err))
}

// The upstream page chooses the nodes a group syncs to. No node with these ids
// exists, so nothing is sent.
func TestManagedUpstreamSyncTargetsOverHTTP(t *testing.T) {
	router, confDir := managedAPI(t)
	require.NoError(t, config.SaveDirectorySyncTargets(filepath.Join(confDir, "conf.d"), []uint64{5}, true))

	status, resp := doJSON(t, router, http.MethodGet, "/upstreams", "")
	require.Equal(t, http.StatusOK, status, resp)
	assert.Equal(t, []any{5.0}, resp["inherited_sync_node_ids"])

	status, resp = doJSON(t, router, http.MethodPost, "/upstreams",
		`{"name":"app","servers":[{"address":"127.0.0.1:8081"}],"sync_node_ids":[7,8],"sync_overwrite":true}`)
	require.Equal(t, http.StatusOK, status, resp)
	assert.Equal(t, []any{7.0, 8.0}, resp["sync_node_ids"])
	assert.Equal(t, true, resp["sync_overwrite"])
	assert.Equal(t, []any{5.0}, resp["inherited_sync_node_ids"])

	// A client that does not send the targets leaves them alone.
	status, resp = doJSON(t, router, http.MethodPost, "/upstreams/app",
		`{"servers":[{"address":"127.0.0.1:8082"}]}`)
	require.Equal(t, http.StatusOK, status, resp)
	assert.Equal(t, []any{7.0, 8.0}, resp["sync_node_ids"])

	status, resp = doJSON(t, router, http.MethodPost, "/upstreams/app",
		`{"servers":[{"address":"127.0.0.1:8082"}],"sync_node_ids":[]}`)
	require.Equal(t, http.StatusOK, status, resp)
	assert.Equal(t, []any{}, resp["sync_node_ids"])
	assert.Equal(t, []any{5.0}, resp["inherited_sync_node_ids"])

	status, resp = doJSON(t, router, http.MethodGet, "/upstreams/app", "")
	require.Equal(t, http.StatusOK, status, resp)
	assert.Equal(t, []any{}, resp["sync_node_ids"])
	assert.Equal(t, false, resp["sync_overwrite"])
}
