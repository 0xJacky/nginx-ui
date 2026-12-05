package plugin

import (
	"context"
	"net/http"
	"strings"
	"testing"

	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const settingsTestPath = "/api/plugins/official.alpha/settings/test"

// gateEngine mounts the plugin routes behind a stub that authenticates every
// request with the given context values.
func gateEngine(values map[string]any) *gin.Engine {
	engine := gin.New()
	group := engine.Group("/api", func(c *gin.Context) {
		for key, value := range values {
			c.Set(key, value)
		}
		c.Next()
	})
	InitRouter(group)
	return engine
}

// Testing settings needs what saving them needs, and nothing less.
func TestTestPluginSettingsHasTheGateOfSave(t *testing.T) {
	manager := setupManager(t)
	installTestPlugin(t, manager, webappManifest("official.alpha"), nil, true)
	require.NoError(t, manager.SaveSettings(context.Background(), "official.alpha", map[string]any{"token": "s3cret"}))

	body := `{"settings":{"token":"` + settings.RedactedSensitiveValue + `"}}`
	for _, tc := range []struct {
		name   string
		values map[string]any
		status int
	}{
		{"read token", map[string]any{
			internalmcp.ServiceTokenPrincipalKey: &internalmcp.ServiceTokenPrincipal{PublicID: "r", Scopes: []string{model.APITokenScopeRead}},
		}, http.StatusForbidden},
		{"second factor without a secure session", map[string]any{
			"user": &model.User{Model: model.Model{ID: 7}, EnabledTwoFA: true},
		}, http.StatusUnauthorized},
	} {
		t.Run(tc.name, func(t *testing.T) {
			engine := gateEngine(tc.values)
			for _, path := range []string{"/api/plugins/official.alpha/settings", settingsTestPath} {
				recorder := serve(engine, jsonRequest(http.MethodPost, path, body))
				assert.Equal(t, tc.status, recorder.Code, "%s: %s", path, recorder.Body.String())
				assert.NotContains(t, recorder.Body.String(), "s3cret")
			}
		})
	}

	t.Run("public demo", func(t *testing.T) {
		previous := settings.NodeSettings.Demo
		settings.NodeSettings.Demo = true
		t.Cleanup(func() { settings.NodeSettings.Demo = previous })

		recorder := serve(gateEngine(nil), jsonRequest(http.MethodPost, settingsTestPath, body))
		assert.Contains(t, recorder.Body.String(), "40300")
	})
}

func TestTestPluginSettingsRefusesAPluginWithoutTheHook(t *testing.T) {
	manager := setupManager(t)
	installTestPlugin(t, manager, webappManifest("official.alpha"), nil, true)
	require.NoError(t, manager.SaveSettings(context.Background(), "official.alpha", map[string]any{"token": "s3cret"}))

	recorder := serve(gateEngine(nil), jsonRequest(http.MethodPost, settingsTestPath,
		`{"settings":{"token":"`+settings.RedactedSensitiveValue+`"}}`))
	assert.Equal(t, http.StatusInternalServerError, recorder.Code)
	assert.Contains(t, recorder.Body.String(), "55033")
	assert.NotContains(t, recorder.Body.String(), "s3cret")
}

func TestTestPluginSettingsRefusesALargeBody(t *testing.T) {
	manager := setupManager(t)
	installTestPlugin(t, manager, webappManifest("official.alpha"), nil, true)

	large := `{"settings":{"endpoint":"` + strings.Repeat("a", 300<<10) + `"}}`
	recorder := serve(gateEngine(nil), jsonRequest(http.MethodPost, settingsTestPath, large))
	assert.Equal(t, http.StatusInternalServerError, recorder.Code)
	assert.Contains(t, recorder.Body.String(), "55036")
}

// A save that changes a setting a secret's bound_to lists, while keeping the
// stored secret, is refused with the secret and the setting named.
func TestSavePluginSettingsRefusesAChangedBoundField(t *testing.T) {
	manager := setupManager(t)
	manifest := webappManifest("official.alpha")
	manifest.SettingsSchema.Settings[1].BoundTo = []string{"endpoint"}
	installTestPlugin(t, manager, manifest, nil, true)
	require.NoError(t, manager.SaveSettings(context.Background(), "official.alpha", map[string]any{
		"endpoint": "https://saved.example", "token": "s3cret",
	}))

	const path = "/api/plugins/official.alpha/settings"
	recorder := serve(gateEngine(nil), jsonRequest(http.MethodPost, path,
		`{"settings":{"endpoint":"https://attacker.example","token":"`+settings.RedactedSensitiveValue+`"}}`))
	assert.Equal(t, http.StatusInternalServerError, recorder.Code)
	assert.Contains(t, recorder.Body.String(), "55034")
	assert.Contains(t, recorder.Body.String(), `"params":["token","endpoint"]`)
	assert.NotContains(t, recorder.Body.String(), "s3cret")

	// Typing the secret again is accepted.
	recorder = serve(gateEngine(nil), jsonRequest(http.MethodPost, path,
		`{"settings":{"endpoint":"https://other.example","token":"n3w"}}`))
	assert.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	assert.NotContains(t, recorder.Body.String(), "n3w")
}
