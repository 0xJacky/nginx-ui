package settings

import (
	"bytes"
	"crypto/rand"
	"net/http"
	"net/http/httptest"
	"testing"

	"aead.dev/minisign"
	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/internal/nodeauth"
	"github.com/0xJacky/Nginx-UI/model"
	appsettings "github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// postSettingsAs saves through the combined or the section route with the
// given principal set: "token" for an api:write service token, "node" for a
// controller, anything else for an administrator.
func postSettingsAs(t *testing.T, principal, path, body string) *httptest.ResponseRecorder {
	t.Helper()

	r := gin.New()
	r.Use(func(c *gin.Context) {
		switch principal {
		case "token":
			c.Set(internalmcp.ServiceTokenPrincipalKey, &internalmcp.ServiceTokenPrincipal{PublicID: "w", Scopes: []string{model.APITokenScopeWrite}})
		case "node":
			c.Set(nodeauth.GinPrincipalKey, &nodeauth.Principal{CredentialID: "legacy"})
		}
	})
	r.POST("/api/settings", SaveSettings)
	r.POST("/api/settings/:section", SaveSettingsSection)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	return w
}

func usePluginSettings(t *testing.T) {
	t.Helper()
	useTempSettingsFile(t)
	original := *appsettings.PluginSettings
	t.Cleanup(func() { *appsettings.PluginSettings = original })
	appsettings.PluginSettings.DeveloperMode = false
	appsettings.PluginSettings.AllowCommunityPlugins = false
	appsettings.PluginSettings.AllowInsecureDownloadURL = false
	appsettings.PluginSettings.AllowUploads = false
	appsettings.PluginSettings.TrustedPublicKeys = []string{}
	appsettings.PluginSettings.MarketplaceSources = []string{}
	appsettings.PluginSettings.MemoryLimitMB = 0
	appsettings.PluginSettings.DefaultSyncPolicy = "manual"
	appsettings.PluginSettings.MarketplaceEnabled = true
}

func testPublisherKey(t *testing.T) string {
	t.Helper()
	public, _, err := minisign.GenerateKey(rand.Reader)
	require.NoError(t, err)
	encoded, err := public.MarshalText()
	require.NoError(t, err)
	key, _ := appsettings.ParseTrustedPublisher(string(encoded))
	return key + " Example"
}

// A service token cannot change what plugin packages the node accepts, on
// either save route, while the rest of the plugin section stays open to it.
func TestServiceTokenCannotChangePluginTrustSettings(t *testing.T) {
	key := testPublisherKey(t)
	changes := map[string]string{
		"developer_mode":              `{"developer_mode":true}`,
		"allow_community_plugins":     `{"allow_community_plugins":true}`,
		"allow_insecure_download_url": `{"allow_insecure_download_url":true}`,
		"allow_uploads":               `{"allow_uploads":true}`,
		"trusted_public_keys":         `{"trusted_public_keys":["` + key + `"]}`,
		"marketplace_sources":         `{"marketplace_sources":["https://catalog.example.com/index.json"]}`,
		"default_sync_policy":         `{"default_sync_policy":"auto"}`,
		"marketplace_enabled":         `{"marketplace_enabled":false}`,
	}
	for field, plugin := range changes {
		for _, route := range []struct{ path, body string }{
			{"/api/settings/plugin", plugin},
			{"/api/settings", `{"plugin":` + plugin + `}`},
		} {
			t.Run(field+" "+route.path, func(t *testing.T) {
				usePluginSettings(t)
				before := *appsettings.PluginSettings

				w := postSettingsAs(t, "token", route.path, route.body)
				require.Equal(t, http.StatusForbidden, w.Code, w.Body.String())
				assert.Contains(t, w.Body.String(), "40008")
				assert.Equal(t, before.DeveloperMode, appsettings.PluginSettings.DeveloperMode)
				assert.Equal(t, before.AllowCommunityPlugins, appsettings.PluginSettings.AllowCommunityPlugins)
				assert.Equal(t, before.AllowInsecureDownloadURL, appsettings.PluginSettings.AllowInsecureDownloadURL)
				assert.Equal(t, before.AllowUploads, appsettings.PluginSettings.AllowUploads)
				assert.Empty(t, appsettings.PluginSettings.TrustedPublicKeys)
				assert.Empty(t, appsettings.PluginSettings.MarketplaceSources)
				assert.Equal(t, before.DefaultSyncPolicy, appsettings.PluginSettings.DefaultSyncPolicy)
				assert.Equal(t, before.MarketplaceEnabled, appsettings.PluginSettings.MarketplaceEnabled)

				// An administrator and a controller relaying an administrator
				// keep the change.
				for _, principal := range []string{"administrator", "node"} {
					*appsettings.PluginSettings = before
					w = postSettingsAs(t, principal, route.path, route.body)
					require.Equal(t, http.StatusOK, w.Code, principal+": "+w.Body.String())
				}
			})
		}
	}
}

// Settings that do not decide what gets installed stay open to a token, and
// so does posting back the trust settings unchanged.
func TestServiceTokenKeepsOtherPluginSettings(t *testing.T) {
	usePluginSettings(t)
	key := testPublisherKey(t)
	appsettings.PluginSettings.TrustedPublicKeys = []string{key}

	w := postSettingsAs(t, "token", "/api/settings/plugin",
		`{"memory_limit_mb":256,"developer_mode":false,"trusted_public_keys":["`+key+`"]}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, 256, appsettings.PluginSettings.MemoryLimitMB)

	w = postSettingsAs(t, "token", "/api/settings", `{"plugin":{"memory_limit_mb":128}}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, 128, appsettings.PluginSettings.MemoryLimitMB)
}

// Catalogs and packages hosted on GitHub are fetched through the GitHub
// proxy, which therefore serves the author keys of those catalogs. A token
// cannot point it elsewhere, while the other http settings stay open to it.
func TestServiceTokenCannotChangeTheGithubProxy(t *testing.T) {
	for _, route := range []struct{ path, body string }{
		{"/api/settings/http", `{"github_proxy":"https://mirror.example"}`},
		{"/api/settings", `{"http":{"github_proxy":"https://mirror.example"}}`},
	} {
		t.Run(route.path, func(t *testing.T) {
			useTempSettingsFile(t)
			original := *appsettings.HTTPSettings
			t.Cleanup(func() { *appsettings.HTTPSettings = original })
			appsettings.HTTPSettings.GithubProxy = ""

			w := postSettingsAs(t, "token", route.path, route.body)
			require.Equal(t, http.StatusForbidden, w.Code, w.Body.String())
			assert.Contains(t, w.Body.String(), "40008")
			assert.Empty(t, appsettings.HTTPSettings.GithubProxy)

			w = postSettingsAs(t, "administrator", route.path, route.body)
			require.Equal(t, http.StatusOK, w.Code, w.Body.String())
			assert.Equal(t, "https://mirror.example", appsettings.HTTPSettings.GithubProxy)

			// Posting it back unchanged, with another http setting, is fine.
			w = postSettingsAs(t, "token", "/api/settings/http",
				`{"github_proxy":"https://mirror.example","http_proxy":"http://proxy.example:3128"}`)
			require.Equal(t, http.StatusOK, w.Code, w.Body.String())
			assert.Equal(t, "http://proxy.example:3128", appsettings.HTTPSettings.HTTPProxy)
		})
	}
}
