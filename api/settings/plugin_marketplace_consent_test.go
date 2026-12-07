package settings

import (
	"net/http"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/plugin"
	appsettings "github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	cSettings "github.com/uozi-tech/cosy/settings"
	"gopkg.in/ini.v1"
)

// useMarketplaceConsent starts a test from one state of the marketplace
// switch and the consent.
func useMarketplaceConsent(t *testing.T, enabled bool, consent string) {
	t.Helper()
	usePluginSettings(t)
	// The background work an accepted consent starts would outlive the test.
	t.Cleanup(plugin.SetStartAfterConsentForTesting(func(*plugin.Manager) {}))
	appsettings.PluginSettings.MarketplaceEnabled = enabled
	appsettings.PluginSettings.MarketplaceConsent = consent
}

// The marketplace switch is how an administrator changes the answer to the
// marketplace disclosure later, on either save route.
func TestMarketplaceSwitchRecordsTheConsent(t *testing.T) {
	for _, tc := range []struct {
		name            string
		enabled         bool
		consent, body   string
		wantEnabled     bool
		wantConsent     string
		wantAllowed     bool
		wantStartedWork bool
	}{
		{"declined, turned on", false, appsettings.MarketplaceConsentDeclined,
			`{"marketplace_enabled":true}`, true, appsettings.MarketplaceConsentAccepted, true, true},
		{"accepted, turned off", true, appsettings.MarketplaceConsentAccepted,
			`{"marketplace_enabled":false}`, false, appsettings.MarketplaceConsentDeclined, false, false},
		{"upgraded, turned off", true, appsettings.MarketplaceConsentImplied,
			`{"marketplace_enabled":false}`, false, appsettings.MarketplaceConsentDeclined, false, false},
		{"not answered, turned off", true, appsettings.MarketplaceConsentPending,
			`{"marketplace_enabled":false}`, false, appsettings.MarketplaceConsentDeclined, false, false},
	} {
		for _, route := range []struct{ path, body string }{
			{"/api/settings/plugin", tc.body},
			{"/api/settings", `{"plugin":` + tc.body + `}`},
		} {
			t.Run(tc.name+" "+route.path, func(t *testing.T) {
				useMarketplaceConsent(t, tc.enabled, tc.consent)
				started := false
				t.Cleanup(plugin.SetStartAfterConsentForTesting(func(*plugin.Manager) { started = true }))

				w := postSettingsAs(t, "administrator", route.path, route.body)
				require.Equal(t, http.StatusOK, w.Code, w.Body.String())

				assert.Equal(t, tc.wantEnabled, appsettings.PluginSettings.MarketplaceEnabled)
				assert.Equal(t, tc.wantConsent, appsettings.PluginSettings.MarketplaceConsent)
				assert.Equal(t, tc.wantAllowed, appsettings.PluginSettings.MarketplaceAllowed())
				assert.Equal(t, tc.wantStartedWork, started)
			})
		}
	}
}

// Saving the settings without touching the switch answers nothing: a new
// installation stays unanswered and an upgraded one keeps its notice, even
// though the page posts the switch back as it is.
func TestSavingOtherSettingsDoesNotAnswerTheDisclosure(t *testing.T) {
	for _, consent := range []string{
		appsettings.MarketplaceConsentPending,
		appsettings.MarketplaceConsentImplied,
		"",
	} {
		for _, body := range []string{
			`{"auto_update":true}`,
			`{"marketplace_enabled":true,"auto_update":true}`,
		} {
			t.Run(consent+" "+body, func(t *testing.T) {
				useMarketplaceConsent(t, true, consent)

				w := postSettingsAs(t, "administrator", "/api/settings/plugin", body)
				require.Equal(t, http.StatusOK, w.Code, w.Body.String())

				assert.True(t, appsettings.PluginSettings.AutoUpdate)
				assert.Equal(t, consent, appsettings.PluginSettings.MarketplaceConsent)
			})
		}
	}
}

// The consent itself is not a settings field a save can write: only the
// consent endpoint and the switch change it.
func TestSettingsSaveCannotWriteTheConsent(t *testing.T) {
	for _, principal := range []string{"administrator", "token", "node"} {
		for _, route := range []struct{ path, body string }{
			{"/api/settings/plugin", `{"marketplace_consent":"accepted"}`},
			{"/api/settings", `{"plugin":{"marketplace_consent":"accepted"}}`},
		} {
			t.Run(principal+" "+route.path, func(t *testing.T) {
				useMarketplaceConsent(t, true, appsettings.MarketplaceConsentPending)
				confPath := cSettings.ConfPath

				w := postSettingsAs(t, principal, route.path, route.body)
				require.Equal(t, http.StatusOK, w.Code, w.Body.String())

				assert.Equal(t, appsettings.MarketplaceConsentPending, appsettings.PluginSettings.MarketplaceConsent)
				assert.False(t, appsettings.PluginSettings.MarketplaceAllowed())
				conf, err := ini.LoadSources(ini.LoadOptions{Loose: true, AllowShadows: true}, confPath)
				require.NoError(t, err)
				assert.Equal(t, appsettings.MarketplaceConsentPending, conf.Section("plugin").Key("MarketplaceConsent").String())
			})
		}
	}
}

// A service token cannot answer through the switch either.
func TestServiceTokenCannotAnswerThroughTheMarketplaceSwitch(t *testing.T) {
	for _, tc := range []struct {
		enabled bool
		consent string
		body    string
	}{
		{false, appsettings.MarketplaceConsentDeclined, `{"marketplace_enabled":true}`},
		{true, appsettings.MarketplaceConsentPending, `{"marketplace_enabled":false}`},
	} {
		for _, route := range []struct{ path, body string }{
			{"/api/settings/plugin", tc.body},
			{"/api/settings", `{"plugin":` + tc.body + `}`},
		} {
			t.Run(tc.consent+" "+route.path, func(t *testing.T) {
				useMarketplaceConsent(t, tc.enabled, tc.consent)

				w := postSettingsAs(t, "token", route.path, route.body)
				require.Equal(t, http.StatusForbidden, w.Code, w.Body.String())

				assert.Equal(t, tc.enabled, appsettings.PluginSettings.MarketplaceEnabled)
				assert.Equal(t, tc.consent, appsettings.PluginSettings.MarketplaceConsent)
			})
		}
	}
}

// GET /settings shows the answer so the preference page can render it.
func TestPluginSettingsResponseCarriesTheConsent(t *testing.T) {
	useMarketplaceConsent(t, true, appsettings.MarketplaceConsentImplied)

	response := buildPluginSettingsResponse()
	assert.Equal(t, appsettings.MarketplaceConsentImplied, response["marketplace_consent"])
}
