package settings

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/plugin"
	appsettings "github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	cSettings "github.com/uozi-tech/cosy/settings"
	"gopkg.in/ini.v1"
)

// useMarketplaceConsent starts a test from one state of the marketplace
// switch and the answer to the marketplace disclosure. The catalog it points
// the node at fails the test for every request that reaches it, and so does
// the background work an accepted answer would start.
func useMarketplaceConsent(t *testing.T, enabled bool, consent string) {
	t.Helper()
	usePluginSettings(t)

	catalog := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("a marketplace request left the node: %s %s", r.Method, r.URL.Path)
		http.NotFound(w, r)
	}))
	t.Cleanup(catalog.Close)
	t.Cleanup(plugin.SetOfficialSourceForTesting(catalog.URL + "/index.json"))
	t.Cleanup(plugin.SetStartAfterConsentForTesting(func(*plugin.Manager) {
		t.Error("a settings save started the marketplace work of an accepted answer")
	}))
	t.Cleanup(plugin.GetManager().Marketplace().ClearCache)

	appsettings.PluginSettings.AllowInsecureDownloadURL = true
	appsettings.PluginSettings.MarketplaceEnabled = enabled
	appsettings.PluginSettings.MarketplaceConsent = consent
}

// storedMarketplaceAnswer reads the switch and the answer back from app.ini.
func storedMarketplaceAnswer(t *testing.T) (enabled, consent string) {
	t.Helper()
	conf, err := ini.LoadSources(ini.LoadOptions{Loose: true, AllowShadows: true}, cSettings.ConfPath)
	require.NoError(t, err)
	section := conf.Section("plugin")
	return section.Key("MarketplaceEnabled").String(), section.Key("MarketplaceConsent").String()
}

// assertNoMarketplaceRequest checks that the node still refuses to read the
// catalog; the catalog itself fails the test if a request reaches it.
func assertNoMarketplaceRequest(t *testing.T) {
	t.Helper()
	_, err := plugin.GetManager().Marketplace().Search(context.Background(), plugin.CatalogFilter{Refresh: true})
	require.Error(t, err)
	assert.True(t, errors.Is(err, plugin.ErrMarketplaceDisabled) || errors.Is(err, plugin.ErrMarketplaceConsentRequired),
		"the gate refuses: %v", err)
}

// The answer to the marketplace disclosure is recorded only through the
// consent endpoint. A settings save that says the marketplace is on records
// nothing and sends nothing, on an installation that declined and on one
// nobody has answered for, whoever sends it and on either save route.
func TestSettingsSaveCannotAllowTheMarketplace(t *testing.T) {
	for _, tc := range []struct {
		name    string
		enabled bool
		consent string
	}{
		{"declined", false, appsettings.MarketplaceConsentDeclined},
		{"not answered", true, appsettings.MarketplaceConsentPending},
		{"not answered, switch off", false, appsettings.MarketplaceConsentPending},
		{"not classified", true, ""},
		{"declined, switch on in app.ini", true, appsettings.MarketplaceConsentDeclined},
	} {
		for _, body := range []string{
			`{"marketplace_enabled":true}`,
			`{"marketplace_enabled":true,"marketplace_consent":"accepted"}`,
			`{"marketplace_enabled":true,"auto_update":true}`,
		} {
			for _, route := range []struct{ path, body string }{
				{"/api/settings/plugin", body},
				{"/api/settings", `{"plugin":` + body + `}`},
			} {
				for _, principal := range []string{"administrator", "node"} {
					t.Run(tc.name+" "+principal+" "+route.path+" "+body, func(t *testing.T) {
						useMarketplaceConsent(t, tc.enabled, tc.consent)

						w := postSettingsAs(t, principal, route.path, route.body)
						require.Equal(t, http.StatusOK, w.Code, w.Body.String())

						assert.Equal(t, tc.enabled, appsettings.PluginSettings.MarketplaceEnabled, "the switch is not a settings field to save")
						assert.Equal(t, tc.consent, appsettings.PluginSettings.MarketplaceConsent)
						assert.False(t, appsettings.PluginSettings.MarketplaceAllowed())
						_, consent := storedMarketplaceAnswer(t)
						assert.Equal(t, tc.consent, consent, "app.ini holds no new answer")
						assertNoMarketplaceRequest(t)
					})
				}
			}
		}
	}
}

// A save cannot take an answer back either: turning the marketplace off is
// the consent endpoint's "decline", not a field of the plugin section.
func TestSettingsSaveCannotWithdrawTheMarketplaceAnswer(t *testing.T) {
	for _, consent := range []string{
		appsettings.MarketplaceConsentAccepted,
		appsettings.MarketplaceConsentImplied,
		appsettings.MarketplaceConsentAcknowledged,
	} {
		for _, route := range []struct{ path, body string }{
			{"/api/settings/plugin", `{"marketplace_enabled":false,"marketplace_consent":"declined"}`},
			{"/api/settings", `{"plugin":{"marketplace_enabled":false,"marketplace_consent":"declined"}}`},
		} {
			t.Run(consent+" "+route.path, func(t *testing.T) {
				useMarketplaceConsent(t, true, consent)

				w := postSettingsAs(t, "administrator", route.path, route.body)
				require.Equal(t, http.StatusOK, w.Code, w.Body.String())

				assert.True(t, appsettings.PluginSettings.MarketplaceEnabled)
				assert.Equal(t, consent, appsettings.PluginSettings.MarketplaceConsent)
				assert.True(t, appsettings.PluginSettings.MarketplaceAllowed(), "an upgraded installation keeps what it relies on")
			})
		}
	}
}

// The rest of the plugin section still saves next to an ignored switch.
func TestSettingsSaveKeepsOtherPluginSettingsNextToTheSwitch(t *testing.T) {
	useMarketplaceConsent(t, false, appsettings.MarketplaceConsentDeclined)

	w := postSettingsAs(t, "administrator", "/api/settings/plugin", `{"marketplace_enabled":true,"auto_update":true}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())

	assert.True(t, appsettings.PluginSettings.AutoUpdate)
	assert.False(t, appsettings.PluginSettings.MarketplaceEnabled)
	// The answer the page gets back is the stored one, so it can show it.
	assert.Contains(t, w.Body.String(), `"marketplace_enabled":false`)
	assert.Contains(t, w.Body.String(), `"marketplace_consent":"declined"`)
}

// A service token is refused when it names another switch value, as before.
func TestServiceTokenCannotChangeTheMarketplaceSwitch(t *testing.T) {
	for _, tc := range []struct {
		enabled bool
		consent string
		body    string
	}{
		{false, appsettings.MarketplaceConsentDeclined, `{"marketplace_enabled":true}`},
		{true, appsettings.MarketplaceConsentPending, `{"marketplace_enabled":false}`},
		{true, appsettings.MarketplaceConsentAccepted, `{"marketplace_enabled":false}`},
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

// A page that loaded the settings before the answer changed still holds the
// old switch. The request binds that value before it takes the settings
// lock, which is the window a consent call can land in. Whichever answer the
// consent call records in that window is the one that stays.
func TestStaleSettingsSaveDoesNotFlipTheMarketplaceAnswer(t *testing.T) {
	for _, tc := range []struct {
		name        string
		enabled     bool
		consent     string
		decision    string
		wantEnabled bool
		wantConsent string
	}{
		{
			name: "declined while a page with the switch on is saving", enabled: true,
			consent: appsettings.MarketplaceConsentAccepted, decision: plugin.ConsentDecisionDecline,
			wantEnabled: false, wantConsent: appsettings.MarketplaceConsentDeclined,
		},
		{
			name: "accepted while a page with the switch off is saving", enabled: false,
			consent: appsettings.MarketplaceConsentDeclined, decision: plugin.ConsentDecisionAccept,
			wantEnabled: true, wantConsent: appsettings.MarketplaceConsentAccepted,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			useMarketplaceConsent(t, tc.enabled, tc.consent)
			// The consent endpoint is the one path that may start the work.
			started := 0
			t.Cleanup(plugin.SetStartAfterConsentForTesting(func(*plugin.Manager) { started++ }))

			// The save is bound with what the page loaded...
			payload := prefillSettingsPayload(appsettings.PluginSettings)
			payload.AutoUpdate = true
			save := pluginSection.bind(&payload)

			// ...the administrator answers in another tab...
			status, err := plugin.GetManager().RecordConsent(tc.decision)
			require.NoError(t, err)
			require.Equal(t, tc.wantConsent, status.State)

			// ...and the stale save is written afterwards.
			recorder := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(recorder)
			c.Request = httptest.NewRequest(http.MethodPost, "/api/settings/plugin", nil)
			require.True(t, persistSections(c, save))

			assert.True(t, appsettings.PluginSettings.AutoUpdate, "the rest of the save is kept")
			assert.Equal(t, tc.wantEnabled, appsettings.PluginSettings.MarketplaceEnabled)
			assert.Equal(t, tc.wantConsent, appsettings.PluginSettings.MarketplaceConsent)
			enabled, consent := storedMarketplaceAnswer(t)
			assert.Equal(t, tc.wantConsent, consent)
			assert.Equal(t, map[bool]string{true: "true", false: "false"}[tc.wantEnabled], enabled)
			if tc.decision == plugin.ConsentDecisionAccept {
				assert.Equal(t, 1, started, "only the consent call started the marketplace work")
			} else {
				assert.Zero(t, started)
			}
		})
	}
}

// GET /settings shows the answer so the preference page can render it.
func TestPluginSettingsResponseCarriesTheConsent(t *testing.T) {
	useMarketplaceConsent(t, true, appsettings.MarketplaceConsentImplied)

	response := buildPluginSettingsResponse()
	assert.Equal(t, appsettings.MarketplaceConsentImplied, response["marketplace_consent"])
	assert.Equal(t, true, response["marketplace_enabled"])
}
