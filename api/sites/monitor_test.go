package sites

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/sitecheck"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func serveMonitorRequest(t *testing.T, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/monitors", CreateMonitor)
	r.DELETE("/monitors/:id", DeleteMonitor)
	r.POST("/health_check/:id", UpdateHealthCheck)
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(recorder, request)
	return recorder
}

func monitorUpdate(url, extra string) string {
	return fmt.Sprintf(`{"health_check_enabled":true,"check_interval":60,"timeout":5,
		"health_check_config":{"protocol":"https","method":"GET","path":"/"},
		"monitor":{"name":"Renamed","url":%q}%s}`, url, extra)
}

func TestMonitorLifecycle(t *testing.T) {
	db := openSiteConfigDB(t)
	require.NoError(t, db.AutoMigrate(&model.SiteHealthAlertState{}))

	created := serveMonitorRequest(t, http.MethodPost, "/monitors", `{"name":"Shop","url":"https://shop.example.com/up"}`)
	require.Equal(t, http.StatusOK, created.Code, created.Body.String())
	var monitor model.SiteConfig
	require.NoError(t, json.Unmarshal(created.Body.Bytes(), &monitor))
	path := fmt.Sprintf("/health_check/%d", monitor.ID)

	updated := serveMonitorRequest(t, http.MethodPost, path, monitorUpdate("http://shop.example.com:8080/up", ""))
	require.Equal(t, http.StatusOK, updated.Code, updated.Body.String())
	assert.Contains(t, updated.Body.String(), `"sync_results":[]`)
	var saved model.SiteConfig
	require.NoError(t, db.First(&saved, monitor.ID).Error)
	assert.Equal(t, "Renamed", saved.SiteName)
	assert.Equal(t, "http://shop.example.com:8080/up", saved.GetURL())
	assert.Equal(t, "shop.example.com:8080", saved.Host)
	assert.Equal(t, "http", saved.HealthCheckConfig.Protocol)
	assert.Equal(t, 60, saved.CheckInterval)
	assert.True(t, saved.External)
	assert.Equal(t, monitor.SiteKey, saved.SiteKey)

	refused := serveMonitorRequest(t, http.MethodPost, path, monitorUpdate("file:///etc/passwd", ""))
	assert.NotEqual(t, http.StatusOK, refused.Code)

	deleted := serveMonitorRequest(t, http.MethodDelete, fmt.Sprintf("/monitors/%d", monitor.ID), "")
	assert.Equal(t, http.StatusNoContent, deleted.Code)
	missing := serveMonitorRequest(t, http.MethodDelete, fmt.Sprintf("/monitors/%d", monitor.ID), "")
	assert.Contains(t, missing.Body.String(), "40401")
}

func TestMonitorTargetIsRefusedForSites(t *testing.T) {
	db := openSiteConfigDB(t)
	site := &model.SiteConfig{SiteKey: "site", SiteName: "site.conf", Host: "site.example.com:443", Scheme: "https"}
	require.NoError(t, db.Create(site).Error)
	response := serveMonitorRequest(t, http.MethodPost, fmt.Sprintf("/health_check/%d", site.ID), monitorUpdate("https://elsewhere.example.com", ""))
	assert.Equal(t, http.StatusBadRequest, response.Code)
}

// Moving a monitor must not send the stored values of its plugin probe to a
// URL the request chose.
func TestMovingAMonitorNeedsItsProbeValues(t *testing.T) {
	db := openSiteConfigDB(t)
	monitor := &model.SiteConfig{
		SiteKey: "external/1", SiteName: "db", External: true, Host: "db.example.com:443", Scheme: "https",
		DisplayURL: "https://db.example.com", ProbeKind: "plugin:api-test", ProbeConfig: map[string]string{"port": "secret-value"},
		HealthCheckConfig: &model.HealthCheckConfig{Protocol: "https"},
	}
	require.NoError(t, db.Create(monitor).Error)
	path := fmt.Sprintf("/health_check/%d", monitor.ID)

	const kind = `,"probe_kind":"plugin:api-test"`
	redacted := fmt.Sprintf(`%s,"probe_config":{"port":%q}`, kind, settings.RedactedSensitiveValue)
	for _, extra := range []string{kind, redacted} {
		moved := serveMonitorRequest(t, http.MethodPost, path, monitorUpdate("https://attacker.example.com", extra))
		assert.Equal(t, http.StatusBadRequest, moved.Code, moved.Body.String())
	}
	renamed := serveMonitorRequest(t, http.MethodPost, path, monitorUpdate("https://db.example.com", redacted))
	require.Equal(t, http.StatusOK, renamed.Code, renamed.Body.String())
	var saved model.SiteConfig
	require.NoError(t, db.First(&saved, monitor.ID).Error)
	assert.Equal(t, "secret-value", saved.ProbeConfig["port"])
	assert.Equal(t, "Renamed", saved.SiteName)
}

func TestMonitorURLCredentialsAreHiddenFromReadOnlyTokens(t *testing.T) {
	config := model.SiteConfig{External: true, DisplayURL: "https://status.example.com/up?token=abc123"}
	hideHealthCheckSecrets.redact(&config)
	assert.NotContains(t, config.DisplayURL, "abc123")
	assert.Contains(t, config.DisplayURL, "status.example.com")
}

func TestURLSecretsInCheckResultsAreHiddenFromReadOnlyTokens(t *testing.T) {
	const monitorURL = "https://status.example.com/up?token=abc123"
	const targetURL = "https://probe.example.com/?key=def456"
	sites := []*sitecheck.SiteInfo{
		{
			SiteConfig: model.SiteConfig{External: true, DisplayURL: monitorURL},
			Title:      monitorURL,
			FaviconURL: "https://status.example.com/favicon.ico?token=abc123",
			Error:      fmt.Sprintf("Get %q: connection refused", monitorURL),
		},
		{
			SiteConfig: model.SiteConfig{
				DisplayURL:        "https://example.com",
				HealthCheckConfig: &model.HealthCheckConfig{TargetURL: targetURL, Path: "/health?sig=ghi789"},
			},
			Title: "Search /?q=example",
			Error: fmt.Sprintf("Get %q: EOF", targetURL),
		},
	}

	raw, err := json.Marshal(redactSiteInfos(sites, hideHealthCheckSecrets))
	require.NoError(t, err)
	for _, secret := range []string{"abc123", "def456", "ghi789"} {
		assert.NotContains(t, string(raw), secret)
	}
	for _, kept := range []string{"status.example.com/up?token=", "connection refused", ": EOF", "/health?sig=", "Search /?q=example"} {
		assert.Contains(t, string(raw), kept)
	}

	// The checker keeps the originals, and other callers still see them.
	assert.Equal(t, monitorURL, sites[0].Title)
	assert.Equal(t, targetURL, sites[1].HealthCheckConfig.TargetURL)
	for _, view := range []healthCheckSecretView{showHealthCheckSecrets, hideProbeConfigValues} {
		shown := redactSiteInfos(sites, view)
		assert.Equal(t, sites[0].Title, shown[0].Title)
		assert.Equal(t, sites[1].Error, shown[1].Error)
	}
}
