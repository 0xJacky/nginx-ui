package settings

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func writeINI(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "app.ini")
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	return path
}

func TestWithoutInstallationCredentials(t *testing.T) {
	path := writeINI(t, `[app]
PageSize = 50
JwtSecret = jwt-value

[server]
Port = 9000
JwtSecret = old-jwt-value
NodeSecret = old-node-value

[cluster]
Node = http://192.0.2.1?node_secret=child-one
Node = http://192.0.2.2?node_secret=child-two

; Secret = crypto-value
[crypto]
Secret = crypto-value

[node]
; Secret = previous-value
Name = a node
Secret = node-value
secret = lower-case-value
`)
	before, err := os.ReadFile(path)
	require.NoError(t, err)

	content, withheld, err := WithoutInstallationCredentials(path)
	require.NoError(t, err)
	assert.Equal(t, []string{"app.JwtSecret", "cluster.Node", "crypto.Secret", "node.Secret"}, withheld)
	for _, value := range []string{"jwt-value", "node-value", "crypto-value", "child-one", "child-two", "lower-case-value", "previous-value"} {
		assert.NotContains(t, string(content), value)
	}
	config, err := loadRestoreConfig(writeINI(t, string(content)))
	require.NoError(t, err)
	assert.Equal(t, "50", config.Section("app").Key("PageSize").String())
	assert.Equal(t, "9000", config.Section("server").Key("Port").String())
	assert.Equal(t, "a node", config.Section("node").Key("Name").String())

	after, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, before, after, "the configuration in use is not changed")

	_, _, err = WithoutInstallationCredentials(filepath.Join(t.TempDir(), "missing.ini"))
	assert.Error(t, err)
}

func TestKeepWithheldSettings(t *testing.T) {
	current := writeINI(t, "[node]\nSecret = current\n[cluster]\nNode = http://192.0.2.1\nNode = http://192.0.2.2\n")
	content, err := KeepWithheldSettings([]byte("[node]\nName = restored\n[crypto]\nSecret = stray\n"), current,
		[]string{"cluster.Node", "crypto.Secret", "node.Secret"})
	require.NoError(t, err)
	config, err := loadRestoreConfig(writeINI(t, string(content)))
	require.NoError(t, err)
	assert.Equal(t, "restored", config.Section("node").Key("Name").String())
	assert.Equal(t, "current", config.Section("node").Key("Secret").String())
	assert.Equal(t, []string{"http://192.0.2.1", "http://192.0.2.2"}, config.Section("cluster").Key("Node").ValueWithShadows())
	assert.False(t, config.Section("crypto").HasKey("Secret"))
}

// Every setting tagged as sensitive is either a credential of the installation
// or belongs to another service, so a new one needs a decision here.
func TestSensitiveSettingsAreClassified(t *testing.T) {
	otherServices := []settingName{{"casdoor", "ClientSecret"}, {"oidc", "ClientSecret"}, {"openai", "Token"}}
	for _, section := range restoreSettingsSections() {
		for field := range reflect.TypeOf(section.prototype).Elem().Fields() {
			if field.Tag.Get("sensitive") != "true" {
				continue
			}
			name := settingName{section.name, iniFieldName(field)}
			assert.True(t, slices.Contains(installationCredentials, name) || slices.Contains(otherServices, name),
				"%s.%s: decide whether a backup made for a service token leaves it out", name.section, name.key)
		}
	}
}
