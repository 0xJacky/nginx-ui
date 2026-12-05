package settings

import (
	"net/http"
	"testing"

	appsettings "github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	cSettings "github.com/uozi-tech/cosy/settings"
	"gopkg.in/ini.v1"
)

// Removing the last trusted publisher key through the settings page leaves no
// key trusted, live or in app.ini.
func TestSaveSettingsClearsTrustedPublicKeys(t *testing.T) {
	for _, route := range []struct{ path, body string }{
		{"/api/settings/plugin", `{"trusted_public_keys":[]}`},
		{"/api/settings", `{"plugin":{"trusted_public_keys":[]}}`},
	} {
		t.Run(route.path, func(t *testing.T) {
			usePluginSettings(t)
			confPath := cSettings.ConfPath
			key := testPublisherKey(t)

			w := postSettingsAs(t, "administrator", "/api/settings/plugin", `{"trusted_public_keys":["`+key+`"]}`)
			require.Equal(t, http.StatusOK, w.Code, w.Body.String())
			require.Equal(t, []string{key}, appsettings.PluginSettings.TrustedPublicKeys)

			w = postSettingsAs(t, "administrator", route.path, route.body)
			require.Equal(t, http.StatusOK, w.Code, w.Body.String())
			assert.Empty(t, appsettings.PluginSettings.TrustedPublicKeys)
			assert.Empty(t, appsettings.PluginSettings.TrustedKeys())

			conf, err := ini.LoadSources(ini.LoadOptions{Loose: true, AllowShadows: true}, confPath)
			require.NoError(t, err)
			assert.Empty(t, conf.Section("plugin").Key("TrustedPublicKeys").ValueWithShadows())
		})
	}
}
