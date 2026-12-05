package plugin

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	plugin "github.com/0xJacky/Nginx-UI/internal/plugin"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	cosysettings "github.com/uozi-tech/cosy/settings"
	"gopkg.in/ini.v1"
)

// useTempSettingsFile points the settings at an app.ini in a temp directory,
// so a handler that saves them writes there.
func useTempSettingsFile(t *testing.T) string {
	t.Helper()

	confPath := filepath.Join(t.TempDir(), "app.ini")
	require.NoError(t, os.WriteFile(confPath, []byte("[app]\n"), 0o600))

	originalPath := cosysettings.ConfPath
	originalConf := cosysettings.Conf
	original := *settings.PluginSettings
	t.Cleanup(func() {
		cosysettings.ConfPath = originalPath
		cosysettings.Conf = originalConf
		*settings.PluginSettings = original
	})

	cosysettings.ConfPath = confPath
	require.NoError(t, cosysettings.Reload())
	return confPath
}

func saveMarketplaceSources(t *testing.T, body string) marketplaceSourcesResponse {
	t.Helper()

	c, recorder := newContext(http.MethodPost, "/api/plugins/marketplace/sources", strings.NewReader(body), nil)
	SaveMarketplaceSources(c)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())

	var response marketplaceSourcesResponse
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &response))
	return response
}

// Saving an empty source list removes every custom catalog, in the live
// settings and in app.ini, leaving only the official one.
func TestSaveMarketplaceSourcesClearsTheList(t *testing.T) {
	setupManager(t)
	confPath := useTempSettingsFile(t)
	const official = "https://official.example.com/v1/index.json"
	t.Cleanup(plugin.SetOfficialSourceForTesting(official))
	t.Cleanup(plugin.GetManager().Marketplace().ClearCache)

	response := saveMarketplaceSources(t, `{"sources":["https://catalog.example.com/index.json"]}`)
	require.Len(t, response.Sources, 2)
	assert.Equal(t, []string{"https://catalog.example.com/index.json"}, settings.PluginSettings.MarketplaceSources)

	response = saveMarketplaceSources(t, `{"sources":[]}`)
	require.Len(t, response.Sources, 1)
	assert.Equal(t, official, response.Sources[0].URL)
	assert.Empty(t, settings.PluginSettings.MarketplaceSources)

	conf, err := ini.LoadSources(ini.LoadOptions{Loose: true, AllowShadows: true}, confPath)
	require.NoError(t, err)
	assert.Empty(t, conf.Section("plugin").Key("MarketplaceSources").ValueWithShadows())
}

// A body without a sources list is refused with 400 and changes nothing, so
// a client that leaves the list out cannot remove every custom catalog. Only
// an explicit [] clears it.
func TestSaveMarketplaceSourcesRefusesBodyWithoutList(t *testing.T) {
	setupManager(t)
	confPath := useTempSettingsFile(t)
	const official = "https://official.example.com/v1/index.json"
	const custom = "https://catalog.example.com/index.json"
	t.Cleanup(plugin.SetOfficialSourceForTesting(official))
	t.Cleanup(plugin.GetManager().Marketplace().ClearCache)

	saveMarketplaceSources(t, `{"sources":["`+custom+`"]}`)

	for name, body := range map[string]string{
		"empty object": `{}`,
		"null list":    `{"sources":null}`,
		"null body":    `null`,
		"empty body":   ``,
		"other field":  `{"source":["https://other.example.com/index.json"]}`,
	} {
		t.Run(name, func(t *testing.T) {
			c, recorder := newContext(http.MethodPost, "/api/plugins/marketplace/sources", strings.NewReader(body), nil)
			SaveMarketplaceSources(c)
			require.Equal(t, http.StatusBadRequest, recorder.Code, recorder.Body.String())

			var response struct {
				Scope string `json:"scope"`
				Code  int32  `json:"code"`
			}
			require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &response))
			assert.Equal(t, "plugin", response.Scope)
			assert.Equal(t, int32(55116), response.Code)

			assert.Equal(t, []string{custom}, settings.PluginSettings.MarketplaceSources)
			conf, err := ini.LoadSources(ini.LoadOptions{Loose: true, AllowShadows: true}, confPath)
			require.NoError(t, err)
			assert.Equal(t, []string{custom}, conf.Section("plugin").Key("MarketplaceSources").ValueWithShadows())
		})
	}

	response := saveMarketplaceSources(t, `{"sources":[]}`)
	require.Len(t, response.Sources, 1)
	assert.Empty(t, settings.PluginSettings.MarketplaceSources)
}
