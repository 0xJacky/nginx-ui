package settings

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	cosysettings "github.com/uozi-tech/cosy/settings"
	"gopkg.in/ini.v1"
)

// useIsolatedSettings points the settings at an app.ini in a temp directory
// and puts every settings struct back afterwards.
func useIsolatedSettings(t *testing.T) string {
	t.Helper()

	confPath := filepath.Join(t.TempDir(), "app.ini")
	require.NoError(t, os.WriteFile(confPath, []byte("[app]\n"), 0o600))

	snapshot := snapshotSettings()
	originalPath := cosysettings.ConfPath
	originalConf := cosysettings.Conf
	t.Cleanup(func() {
		snapshot.restore()
		cosysettings.ConfPath = originalPath
		cosysettings.Conf = originalConf
	})

	// Init parses the environment, which must not override the lists.
	for _, list := range listSettings() {
		_, field, _ := settingsField(list.section, list.name)
		envName := toEnvName(field.Name)
		if tag := strings.Split(field.Tag.Get("env"), ",")[0]; tag != "" {
			envName = tag
		}
		for _, prefix := range []string{"", EnvPrefix} {
			unsetEnv(t, prefix+strings.ToUpper(list.section)+"_"+envName)
		}
	}

	cosysettings.ConfPath = confPath
	require.NoError(t, cosysettings.Reload())
	return confPath
}

// unsetEnv removes an environment variable for the rest of the test.
func unsetEnv(t *testing.T, name string) {
	t.Helper()
	if value, ok := os.LookupEnv(name); ok {
		require.NoError(t, os.Unsetenv(name))
		t.Cleanup(func() { _ = os.Setenv(name, value) })
	}
}

// storedListValues returns what app.ini stores for a list setting, read the
// way MapTo reads a key that may repeat.
func storedListValues(t *testing.T, confPath, section, name string) []string {
	t.Helper()

	conf, err := ini.LoadSources(confLoadOptions, confPath)
	require.NoError(t, err)
	require.True(t, conf.Section(section).HasKey(name), "%s.%s is not stored", section, name)
	return conf.Section(section).Key(name).StringsWithShadows(",")
}

type listSettingCase struct {
	section string
	name    string
	field   *[]string
	values  []string
}

func listSettingCases() []listSettingCase {
	return []listSettingCase{
		{"plugin", "MarketplaceSources", &PluginSettings.MarketplaceSources,
			[]string{"https://plugins.example.com/v1/index.json", "https://mirror.example.com/index.json"}},
		{"plugin", "TrustedPublicKeys", &PluginSettings.TrustedPublicKeys,
			[]string{"RWQfirstkeyfirstkeyfirstkeyfirstkeyfirstkeyfirstkeyf First", "RWQsecondkeysecondkeysecondkeysecondkeysecondkeysec"}},
		{"oidc", "AllowedGroups", &OIDCSettings.AllowedGroups,
			[]string{"nginx-admins", "web-team"}},
		{"auth", "TrustedProxies", &AuthSettings.TrustedProxies, []string{"10.0.0.0/8", "192.168.1.1"}},
		{"auth", "IPWhiteList", &AuthSettings.IPWhiteList, []string{"127.0.0.1", "192.168.1.1"}},
		{"nginx", "LogDirWhiteList", &NginxSettings.LogDirWhiteList, []string{"/var/log/nginx", "/srv/logs"}},
		{"cert", "RecursiveNameservers", &CertSettings.RecursiveNameservers, []string{"8.8.8.8:53", "1.1.1.1:53"}},
		{"http", "WebSocketTrustedOrigins", &HTTPSettings.WebSocketTrustedOrigins,
			[]string{"http://localhost:5173", "https://admin.example.com"}},
		{"webauthn", "RPOrigins", &WebAuthnSettings.RPOrigins, []string{"http://localhost:3002", "https://admin.example.com"}},
		{"ingress", "AllowedBackends", &IngressSettings.AllowedBackends, []string{"127.0.0.1/32", "10.0.0.0/8"}},
		{"backup", "GrantedAccessPath", &BackupSettings.GrantedAccessPath, []string{"/var/backups", "/srv/backups"}},
		{"cluster", "Node", &ClusterSettings.Node,
			[]string{"http://10.0.0.1:9000?name=node1&enabled=true", "http://10.0.0.2:9000?name=node2&enabled=false"}},
	}
}

// Saving an empty list clears it, both in the live settings and in app.ini,
// and it stays empty after the next save and after a restart. Before, every
// list but cert.RecursiveNameservers came back with its old elements.
func TestUpdateClearsListSettings(t *testing.T) {
	for _, list := range listSettingCases() {
		for _, empty := range []struct {
			name  string
			value []string
		}{{"empty", []string{}}, {"nil", nil}} {
			t.Run(list.section+"."+list.name+" "+empty.name, func(t *testing.T) {
				confPath := useIsolatedSettings(t)

				require.NoError(t, Update(func() { *list.field = append([]string(nil), list.values...) }))
				assert.Equal(t, list.values, *list.field)
				assert.Equal(t, list.values, storedListValues(t, confPath, list.section, list.name))

				require.NoError(t, Update(func() { *list.field = empty.value }))
				assert.Empty(t, *list.field, "live value after the save")
				assert.Empty(t, storedListValues(t, confPath, list.section, list.name), "stored value after the save")

				// A later save of another setting keeps it empty.
				require.NoError(t, Update(func() { NodeSettings.Name = "node-1" }))
				assert.Empty(t, *list.field, "live value after another save")
				assert.Empty(t, storedListValues(t, confPath, list.section, list.name), "stored value after another save")

				Init(confPath)
				assert.Empty(t, *list.field, "value after a restart")
			})
		}
	}
}

// Lists with elements still round-trip, through a save and a restart.
func TestUpdateKeepsListSettingsWithElements(t *testing.T) {
	for _, list := range listSettingCases() {
		t.Run(list.section+"."+list.name, func(t *testing.T) {
			confPath := useIsolatedSettings(t)

			require.NoError(t, Update(func() { *list.field = append([]string(nil), list.values...) }))
			require.NoError(t, Update(func() { *list.field = list.values[:1] }))
			assert.Equal(t, list.values[:1], *list.field)
			assert.Equal(t, list.values[:1], storedListValues(t, confPath, list.section, list.name))

			*list.field = nil
			Init(confPath)
			assert.Equal(t, list.values[:1], *list.field)
		})
	}
}

// Every list setting, including any added later, can be saved empty.
func TestSaveClearsEveryListSetting(t *testing.T) {
	confPath := useIsolatedSettings(t)

	lists := listSettings()
	require.NotEmpty(t, lists)
	for _, list := range lists {
		require.Equal(t, reflect.String, list.field.Type().Elem().Kind(),
			"%s.%s: give this test values for the element type", list.section, list.name)
		list.field.Set(reflect.ValueOf([]string{"first", "second"}).Convert(list.field.Type()))
	}
	require.NoError(t, Save())
	for _, list := range lists {
		assert.Equal(t, []string{"first", "second"}, storedListValues(t, confPath, list.section, list.name),
			list.section+"."+list.name)
	}

	for _, list := range lists {
		list.field.Set(reflect.Zero(list.field.Type()))
	}
	require.NoError(t, Save())
	for _, list := range lists {
		assert.Empty(t, list.field.Interface(), list.section+"."+list.name)
		assert.Empty(t, storedListValues(t, confPath, list.section, list.name), list.section+"."+list.name)
	}

	// A restart does not bring back the values the lists held before.
	for _, list := range lists {
		list.field.Set(reflect.ValueOf([]string{"stale"}).Convert(list.field.Type()))
	}
	Init(confPath)
	for _, list := range lists {
		assert.Empty(t, list.field.Interface(), list.section+"."+list.name)
	}
}

// A list stored without a value loads as empty even when its default has
// elements, while a list app.ini does not store keeps its default and the
// environment still overrides a stored list.
func TestInitLoadsListStoredEmpty(t *testing.T) {
	defaultBackends := []string{"127.0.0.1/32", "::1/128"}

	t.Run("stored empty", func(t *testing.T) {
		confPath := useIsolatedSettings(t)
		require.NoError(t, os.WriteFile(confPath, []byte("[ingress]\nAllowedBackends =\n"), 0o600))
		IngressSettings.AllowedBackends = defaultBackends

		Init(confPath)
		assert.NotNil(t, IngressSettings.AllowedBackends)
		assert.Empty(t, IngressSettings.AllowedBackends)
	})

	t.Run("not stored", func(t *testing.T) {
		confPath := useIsolatedSettings(t)
		require.NoError(t, os.WriteFile(confPath, []byte("[ingress]\nReconcileIntervalMinutes = 5\n"), 0o600))
		IngressSettings.AllowedBackends = defaultBackends

		Init(confPath)
		assert.Equal(t, defaultBackends, IngressSettings.AllowedBackends)
	})

	t.Run("environment overrides", func(t *testing.T) {
		confPath := useIsolatedSettings(t)
		require.NoError(t, os.WriteFile(confPath, []byte("[ingress]\nAllowedBackends =\n"), 0o600))
		IngressSettings.AllowedBackends = defaultBackends
		t.Setenv("NGINX_UI_INGRESS_ALLOWED_BACKENDS", "10.0.0.0/8")

		Init(confPath)
		assert.Equal(t, []string{"10.0.0.0/8"}, IngressSettings.AllowedBackends)
	})

	t.Run("unprefixed environment overrides", func(t *testing.T) {
		confPath := useIsolatedSettings(t)
		require.NoError(t, os.WriteFile(confPath, []byte("[ingress]\nAllowedBackends =\n"), 0o600))
		IngressSettings.AllowedBackends = defaultBackends
		t.Setenv("INGRESS_ALLOWED_BACKENDS", "10.0.0.0/8")

		Init(confPath)
		assert.Equal(t, []string{"10.0.0.0/8"}, IngressSettings.AllowedBackends)
	})
}

// Clearing a list keeps its key where app.ini has it, unless the list is
// stored as repeated keys.
func TestSaveClearsListKeyInPlace(t *testing.T) {
	confPath := useIsolatedSettings(t)
	require.NoError(t, Update(func() { CertSettings.RecursiveNameservers = []string{"8.8.8.8:53"} }))
	before, err := ini.LoadSources(confLoadOptions, confPath)
	require.NoError(t, err)

	require.NoError(t, Update(func() { CertSettings.RecursiveNameservers = nil }))
	after, err := ini.LoadSources(confLoadOptions, confPath)
	require.NoError(t, err)
	assert.Equal(t, before.Section("cert").KeyStrings(), after.Section("cert").KeyStrings())
	assert.Empty(t, after.Section("cert").Key("RecursiveNameservers").String())
}

// A list stored as repeated keys whose first line has no value still loads
// the values of the other lines.
func TestInitLoadsRepeatedListWithEmptyFirstLine(t *testing.T) {
	confPath := useIsolatedSettings(t)
	require.NoError(t, os.WriteFile(confPath,
		[]byte("[auth]\nIPWhiteList =\nIPWhiteList = 192.168.1.1\n"), 0o600))
	AuthSettings.IPWhiteList = nil

	Init(confPath)
	assert.Equal(t, []string{"192.168.1.1"}, AuthSettings.IPWhiteList)
}
