package plugin

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	plugin "github.com/0xJacky/Nginx-UI/internal/plugin"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/ini.v1"
)

// useConsent puts the node in one state of the marketplace switch and the
// consent, with settings writes going to a scratch app.ini. It returns the
// app.ini path.
func useConsent(t *testing.T, enabled bool, consent string) string {
	t.Helper()

	setupManager(t)
	confPath := useTempSettingsFile(t)
	previous := *settings.PluginSettings
	t.Cleanup(func() { *settings.PluginSettings = previous })
	// The background work an accepted consent starts would outlive the test.
	t.Cleanup(plugin.SetStartAfterConsentForTesting(func(*plugin.Manager) {}))
	t.Cleanup(plugin.GetManager().Marketplace().ClearCache)

	settings.PluginSettings.MarketplaceEnabled = enabled
	settings.PluginSettings.MarketplaceConsent = consent
	return confPath
}

func decodeConsent(t *testing.T, recorder *httptest.ResponseRecorder) plugin.ConsentStatus {
	t.Helper()
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	var status plugin.ConsentStatus
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &status))
	return status
}

// storedConsent reads the switch and the consent back from app.ini.
func storedConsent(t *testing.T, confPath string) (enabled, consent string) {
	t.Helper()
	conf, err := ini.LoadSources(ini.LoadOptions{Loose: true, AllowShadows: true}, confPath)
	require.NoError(t, err)
	section := conf.Section("plugin")
	return section.Key("MarketplaceEnabled").String(), section.Key("MarketplaceConsent").String()
}

func TestGetMarketplaceConsentReportsTheState(t *testing.T) {
	for _, tc := range []struct {
		name                    string
		enabled                 bool
		consent, state          string
		allowed, prompt, notice bool
	}{
		{"new installation", true, settings.MarketplaceConsentPending, settings.MarketplaceConsentPending, false, true, false},
		{"not classified yet", true, "", settings.MarketplaceConsentPending, false, true, false},
		{"accepted", true, settings.MarketplaceConsentAccepted, settings.MarketplaceConsentAccepted, true, false, false},
		{"declined", false, settings.MarketplaceConsentDeclined, settings.MarketplaceConsentDeclined, false, false, false},
		{"upgraded", true, settings.MarketplaceConsentImplied, settings.MarketplaceConsentImplied, true, false, true},
		{"upgraded, notice dismissed", true, settings.MarketplaceConsentAcknowledged, settings.MarketplaceConsentAcknowledged, true, false, false},
		{"turned off after an upgrade", false, settings.MarketplaceConsentImplied, settings.MarketplaceConsentImplied, false, false, false},
		// A switch turned back on outside the UI, by hand or by a restored
		// app.ini, does not undo the answer: the administrator is asked.
		{"declined, switch on in app.ini", true, settings.MarketplaceConsentDeclined, settings.MarketplaceConsentDeclined, false, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			useConsent(t, tc.enabled, tc.consent)

			// Reading the state is open to every authenticated caller.
			for _, caller := range []string{callerAdmin, callerRead, callerWrite, callerNode} {
				status := decodeConsent(t, serve(principalEngine(caller),
					httptest.NewRequest(http.MethodGet, "/api/plugins/marketplace/consent", nil)))
				assert.Equal(t, tc.state, status.State, caller)
				assert.Equal(t, tc.enabled, status.Enabled, caller)
				assert.Equal(t, tc.allowed, status.Allowed, caller)
				assert.Equal(t, tc.prompt, status.Prompt, caller)
				assert.Equal(t, tc.notice, status.Notice, caller)
			}
		})
	}
}

// An administrator, and the controller relaying one, records the answer; it
// is saved to app.ini so the prompt appears once.
func TestAdministratorRecordsMarketplaceConsent(t *testing.T) {
	for _, caller := range []string{callerAdmin, callerNode} {
		t.Run(caller, func(t *testing.T) {
			confPath := useConsent(t, true, settings.MarketplaceConsentPending)
			engine := principalEngine(caller)

			status := decodeConsent(t, serve(engine,
				jsonRequest(http.MethodPost, "/api/plugins/marketplace/consent", `{"decision":"accept"}`)))
			assert.Equal(t, settings.MarketplaceConsentAccepted, status.State)
			assert.True(t, status.Allowed)
			assert.False(t, status.Prompt)
			enabled, consent := storedConsent(t, confPath)
			assert.Equal(t, "true", enabled)
			assert.Equal(t, settings.MarketplaceConsentAccepted, consent)

			status = decodeConsent(t, serve(engine,
				jsonRequest(http.MethodPost, "/api/plugins/marketplace/consent", `{"decision":"decline"}`)))
			assert.Equal(t, settings.MarketplaceConsentDeclined, status.State)
			assert.False(t, status.Enabled)
			assert.False(t, status.Allowed)
			assert.False(t, status.Prompt)
			enabled, consent = storedConsent(t, confPath)
			assert.Equal(t, "false", enabled, "declining is the existing opt-out")
			assert.Equal(t, settings.MarketplaceConsentDeclined, consent)
		})
	}
}

// A service token never answers the disclosure or hides the notice, whatever
// its scope, and its attempt changes nothing.
func TestServiceTokenCannotRecordMarketplaceConsent(t *testing.T) {
	for _, caller := range []string{callerWrite, callerMCP, callerRead} {
		for _, route := range []struct{ path, body string }{
			{"/api/plugins/marketplace/consent", `{"decision":"accept"}`},
			{"/api/plugins/marketplace/consent", `{"decision":"decline"}`},
			{"/api/plugins/marketplace/consent/acknowledge", ``},
		} {
			t.Run(caller+" "+route.path+" "+route.body, func(t *testing.T) {
				confPath := useConsent(t, true, settings.MarketplaceConsentPending)
				before, _ := storedConsent(t, confPath)

				recorder := serve(principalEngine(caller), jsonRequest(http.MethodPost, route.path, route.body))
				assert.Equal(t, http.StatusForbidden, recorder.Code, recorder.Body.String())

				assert.Equal(t, settings.MarketplaceConsentPending, settings.PluginSettings.MarketplaceConsent)
				assert.True(t, settings.PluginSettings.MarketplaceEnabled)
				after, consent := storedConsent(t, confPath)
				assert.Equal(t, before, after)
				assert.Empty(t, consent, "nothing is written to app.ini")
			})
		}
	}
}

// The notice of an upgraded node cannot be hidden by a service token either.
func TestServiceTokenCannotDismissTheMarketplaceNotice(t *testing.T) {
	for _, caller := range []string{callerWrite, callerMCP, callerRead} {
		t.Run(caller, func(t *testing.T) {
			useConsent(t, true, settings.MarketplaceConsentImplied)

			recorder := serve(principalEngine(caller),
				jsonRequest(http.MethodPost, "/api/plugins/marketplace/consent/acknowledge", ``))
			assert.Equal(t, http.StatusForbidden, recorder.Code, recorder.Body.String())
			assert.Equal(t, settings.MarketplaceConsentImplied, settings.PluginSettings.MarketplaceConsent)
		})
	}
}

// An administrator dismisses the notice once and it stays dismissed.
func TestAdministratorDismissesTheMarketplaceNotice(t *testing.T) {
	confPath := useConsent(t, true, settings.MarketplaceConsentImplied)
	engine := principalEngine(callerAdmin)

	for range 2 {
		status := decodeConsent(t, serve(engine,
			jsonRequest(http.MethodPost, "/api/plugins/marketplace/consent/acknowledge", ``)))
		assert.Equal(t, settings.MarketplaceConsentAcknowledged, status.State)
		assert.False(t, status.Notice)
		assert.True(t, status.Allowed, "dismissing the notice stops nothing")
	}
	_, consent := storedConsent(t, confPath)
	assert.Equal(t, settings.MarketplaceConsentAcknowledged, consent)
}

// Anything but accept or decline is refused and changes nothing. Dismissing
// the notice has its own route, so it cannot be sent here to skip the prompt.
func TestSaveMarketplaceConsentRefusesUnknownDecisions(t *testing.T) {
	for name, body := range map[string]string{
		"empty object": `{}`,
		"unknown":      `{"decision":"maybe"}`,
		"acknowledge":  `{"decision":"acknowledge"}`,
		"state name":   `{"decision":"accepted"}`,
		"wrong type":   `{"decision":true}`,
		"empty body":   ``,
	} {
		t.Run(name, func(t *testing.T) {
			useConsent(t, true, settings.MarketplaceConsentPending)

			c, recorder := newContext(http.MethodPost, "/api/plugins/marketplace/consent", strings.NewReader(body), nil)
			SaveMarketplaceConsent(c)

			assert.NotEqual(t, http.StatusOK, recorder.Code, recorder.Body.String())
			assert.Equal(t, settings.MarketplaceConsentPending, settings.PluginSettings.MarketplaceConsent)
			assert.True(t, settings.PluginSettings.MarketplaceEnabled)
		})
	}
}

// Until an administrator answers, the marketplace endpoints the UI and API
// clients call reach no catalog and say why.
func TestMarketplaceEndpointsWaitForConsent(t *testing.T) {
	setupManager(t)
	fixture := newMarketplaceFixture(t)
	fixture.publish(t, marketplaceTestManifest("com.example.alpha", "1.0.0"), nil)
	// Any request that reaches the catalog fails the test.
	inner := fixture.server.Config.Handler
	fixture.server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("a marketplace request left the node: %s %s", r.Method, r.URL.Path)
		inner.ServeHTTP(w, r)
	})
	settings.PluginSettings.MarketplaceConsent = settings.MarketplaceConsentPending
	plugin.GetManager().Marketplace().ClearCache()

	for _, tc := range []struct {
		name    string
		handler func() *httptest.ResponseRecorder
	}{
		{"list", func() *httptest.ResponseRecorder {
			c, recorder := newContext(http.MethodGet, "/api/plugins/marketplace?refresh=true", nil, nil)
			GetMarketplaceList(c)
			return recorder
		}},
		{"updates", func() *httptest.ResponseRecorder {
			c, recorder := newContext(http.MethodGet, "/api/plugins/updates", nil, nil)
			GetPluginUpdates(c)
			return recorder
		}},
		{"install", func() *httptest.ResponseRecorder {
			c, recorder := newContext(http.MethodPost, "/api/plugins/marketplace/install",
				strings.NewReader(`{"id":"com.example.alpha"}`), nil)
			InstallFromMarketplace(c)
			return recorder
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			recorder := tc.handler()
			assert.NotEqual(t, http.StatusOK, recorder.Code)
			assert.Contains(t, recorder.Body.String(), "55117")
		})
	}
}
