package upstream

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/internal/testdb"
	internalUpstream "github.com/0xJacky/Nginx-UI/internal/upstream"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestSocketProbeSettings(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(testdb.DSN(t)), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.UpstreamConfig{}))
	originalDB, originalQuery := model.UseDB(), query.UpstreamConfig
	model.Use(db)
	query.UpstreamConfig = &query.Use(db).UpstreamConfig
	t.Cleanup(func() {
		model.Use(originalDB)
		query.UpstreamConfig = originalQuery
		internalUpstream.GetUpstreamService().InvalidateDisabledSocketsCache()
	})

	isToken := false
	r := gin.New()
	r.Use(func(c *gin.Context) {
		if isToken {
			c.Set(internalmcp.ServiceTokenPrincipalKey, &internalmcp.ServiceTokenPrincipal{PublicID: "t"})
		}
	})
	r.GET("/socket/:socket", GetSocketConfig)
	r.PUT("/socket/:socket", UpdateSocketConfig)
	send := func(method, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		request := httptest.NewRequest(method, "/socket/10.0.0.1:5432", strings.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, request)
		return w
	}

	// A socket without a stored configuration has the defaults.
	assert.Contains(t, send(http.MethodGet, "").Body.String(), `"enabled":true`)

	saved := send(http.MethodPut, `{"enabled":true,"probe":{"kind":"plugin:pg","config":{"password":"pg-secret"},"interval":60}}`)
	require.Equal(t, http.StatusOK, saved.Code, saved.Body.String())
	assert.Contains(t, send(http.MethodGet, "").Body.String(), "pg-secret")
	var raw string
	require.NoError(t, db.Raw("SELECT probe_config FROM upstream_configs").Scan(&raw).Error)
	assert.NotContains(t, raw, "pg-secret", "the values are encrypted at rest")

	isToken = true
	redacted := send(http.MethodGet, "").Body.String()
	assert.NotContains(t, redacted, "pg-secret")
	assert.Contains(t, redacted, `"password"`)
	isToken = false

	// A client that only switches the check on and off keeps the probe.
	require.Equal(t, http.StatusOK, send(http.MethodPut, `{"enabled":false}`).Code)
	var stored model.UpstreamConfig
	require.NoError(t, db.First(&stored).Error)
	assert.False(t, stored.Enabled)
	assert.Equal(t, "plugin:pg", stored.ProbeKind)
	assert.Equal(t, "pg-secret", stored.ProbeConfig["password"])

	assert.NotEqual(t, http.StatusOK, send(http.MethodPut, `{"enabled":true,"probe":{"kind":"plugin:pg","interval":1}}`).Code)
	var rows int64
	require.NoError(t, db.Model(&model.UpstreamConfig{}).Count(&rows).Error)
	assert.Equal(t, int64(1), rows)
}
