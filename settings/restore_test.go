package settings

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uozi-tech/cosy/logger"
	"gopkg.in/ini.v1"
)

func writeRestoreConfigFixture(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	return path
}

func TestBuildRestoreConfigPreservesEveryProtectedField(t *testing.T) {
	currentPath := writeRestoreConfigFixture(t, "current.ini", `[app]
JwtSecret = destination-jwt
[auth]
IPWhiteList = 192.0.2.1
IPWhiteList = 192.0.2.2
TrustedProxies = 127.0.0.1
TrustedProxies = 10.0.0.0/8
[crypto]
Secret = destination-crypto
[cluster]
Node = https://destination.example?name=destination&node_secret=destination-secret
[node]
Secret = destination-node
InstanceID = destination-instance
SkipInstallation = true
Demo = true
[nginx]
ConfigDir = /destination/nginx
[server]
Port = 9000
`)
	backupPath := writeRestoreConfigFixture(t, "backup.ini", `[app]
JwtSecret = source-jwt
[auth]
IPWhiteList = 198.51.100.1
TrustedProxies = 0.0.0.0/0
[crypto]
Secret = source-crypto
[cluster]
Node = https://source.example?name=source&node_secret=source-secret
[node]
Secret = source-node
InstanceID = source-instance
SkipInstallation = false
Demo = false
[nginx]
ConfigDir = /source/nginx
[server]
Port = 9443
TrustedProxies = 0.0.0.0/0
`)

	merged, skipped, err := BuildRestoreConfig(backupPath, currentPath, true)
	require.NoError(t, err)

	config, err := ini.LoadSources(ini.LoadOptions{AllowShadows: true}, merged)
	require.NoError(t, err)
	assert.Equal(t, "destination-jwt", config.Section("app").Key("JwtSecret").String())
	assert.Equal(t, []string{"192.0.2.1", "192.0.2.2"}, config.Section("auth").Key("IPWhiteList").ValueWithShadows())
	assert.Equal(t, []string{"127.0.0.1", "10.0.0.0/8"}, config.Section("auth").Key("TrustedProxies").ValueWithShadows())
	assert.Equal(t, "destination-crypto", config.Section("crypto").Key("Secret").String())
	assert.Contains(t, config.Section("cluster").Key("Node").String(), "destination-secret")
	assert.Equal(t, "destination-node", config.Section("node").Key("Secret").String())
	assert.Equal(t, "destination-instance", config.Section("node").Key("InstanceID").String())
	assert.Equal(t, "true", config.Section("node").Key("SkipInstallation").String())
	assert.Equal(t, "true", config.Section("node").Key("Demo").String())
	assert.Equal(t, "/destination/nginx", config.Section("nginx").Key("ConfigDir").String())
	assert.Equal(t, "9443", config.Section("server").Key("Port").String())
	assert.Contains(t, skipped, "app.JwtSecret")
	assert.Contains(t, skipped, "auth.TrustedProxies")
	assert.False(t, config.Section("server").HasKey("TrustedProxies"))
	assert.Contains(t, skipped, "server.TrustedProxies")
	assert.Contains(t, skipped, "crypto.Secret")
	assert.Contains(t, skipped, "cluster.Node")
	assert.Contains(t, skipped, "node.Secret")
	assert.Contains(t, skipped, "node.InstanceID")
	assert.Contains(t, skipped, "nginx.ConfigDir")
}

func TestBuildRestoreConfigAllowsFullTrustedRestore(t *testing.T) {
	currentPath := writeRestoreConfigFixture(t, "current.ini", "[app]\nJwtSecret=destination\n")
	backupPath := writeRestoreConfigFixture(t, "backup.ini", "[app]\nJwtSecret=source\n[server]\nPort=9443\n")

	merged, skipped, err := BuildRestoreConfig(backupPath, currentPath, false)
	require.NoError(t, err)
	assert.Empty(t, skipped)

	config, err := ini.Load(merged)
	require.NoError(t, err)
	assert.Equal(t, "source", config.Section("app").Key("JwtSecret").String())
}

func TestBuildRestoreConfigDoesNotImportProtectedValueMissingFromCurrentConfig(t *testing.T) {
	currentPath := writeRestoreConfigFixture(t, "current.ini", "[server]\nPort=9000\n")
	backupPath := writeRestoreConfigFixture(t, "backup.ini", "[node]\nInstanceID=source-instance\n[server]\nPort=9443\n")

	merged, skipped, err := BuildRestoreConfig(backupPath, currentPath, true)
	require.NoError(t, err)

	config, err := ini.Load(merged)
	require.NoError(t, err)
	assert.False(t, config.Section("node").HasKey("InstanceID"))
	assert.Equal(t, "9443", config.Section("server").Key("Port").String())
	assert.Contains(t, skipped, "node.InstanceID")
}

func TestBuildRestoreConfigRejectsInvalidTypedValue(t *testing.T) {
	currentPath := writeRestoreConfigFixture(t, "current.ini", "[app]\nJwtSecret=destination\n")
	backupPath := writeRestoreConfigFixture(t, "backup.ini", "[server]\nPort=not-a-number\n")

	_, _, err := BuildRestoreConfig(backupPath, currentPath, false)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "server")
}

func TestBuildRestoreConfigPreservesAIAssistantEndpointOnPortableRestore(t *testing.T) {
	currentPath := writeRestoreConfigFixture(t, "current.ini", `[openai]
BaseUrl = https://destination.example/v1
Token = destination-token
Proxy = http://destination-proxy.example:3128
Model = destination-model
[http]
GithubProxy = https://destination-mirror.example
HTTPProxy = http://destination-http-proxy.example:3128
`)
	backupPath := writeRestoreConfigFixture(t, "backup.ini", `[openai]
BaseUrl = https://source.example/v1
Token = source-token
Proxy = http://source-proxy.example:3128
Model = source-model
[http]
GithubProxy = https://source-mirror.example
HTTPProxy = http://source-http-proxy.example:3128
`)

	merged, skipped, err := BuildRestoreConfig(backupPath, currentPath, true)
	require.NoError(t, err)

	config, err := ini.Load(merged)
	require.NoError(t, err)
	assert.Equal(t, "https://destination.example/v1", config.Section("openai").Key("BaseUrl").String())
	assert.Equal(t, "destination-token", config.Section("openai").Key("Token").String())
	assert.Equal(t, "http://destination-proxy.example:3128", config.Section("openai").Key("Proxy").String())
	assert.Equal(t, "https://destination-mirror.example", config.Section("http").Key("GithubProxy").String())
	assert.Contains(t, skipped, "openai.BaseUrl")
	assert.Contains(t, skipped, "openai.Token")
	assert.Contains(t, skipped, "openai.Proxy")
	assert.Contains(t, skipped, "http.GithubProxy")

	// Fields outside the list are still restored from the backup.
	assert.Equal(t, "source-model", config.Section("openai").Key("Model").String())
	assert.Equal(t, "http://source-http-proxy.example:3128", config.Section("http").Key("HTTPProxy").String())
	assert.NotContains(t, skipped, "openai.Model")
	assert.NotContains(t, skipped, "http.HTTPProxy")
}

func TestBuildRestoreConfigRestoresAIAssistantEndpointOnTrustedRestore(t *testing.T) {
	currentPath := writeRestoreConfigFixture(t, "current.ini", `[openai]
BaseUrl = https://destination.example/v1
Token = destination-token
Proxy = http://destination-proxy.example:3128
[http]
GithubProxy = https://destination-mirror.example
`)
	backupPath := writeRestoreConfigFixture(t, "backup.ini", `[openai]
BaseUrl = https://source.example/v1
Token = source-token
Proxy = http://source-proxy.example:3128
[http]
GithubProxy = https://source-mirror.example
`)

	merged, skipped, err := BuildRestoreConfig(backupPath, currentPath, false)
	require.NoError(t, err)
	assert.Empty(t, skipped)

	config, err := ini.Load(merged)
	require.NoError(t, err)
	assert.Equal(t, "https://source.example/v1", config.Section("openai").Key("BaseUrl").String())
	assert.Equal(t, "source-token", config.Section("openai").Key("Token").String())
	assert.Equal(t, "http://source-proxy.example:3128", config.Section("openai").Key("Proxy").String())
	assert.Equal(t, "https://source-mirror.example", config.Section("http").Key("GithubProxy").String())
}

func TestBuildRestoreConfigDropsLegacyServerKeysOnPortableRestore(t *testing.T) {
	logger.Init("debug")
	currentPath := writeRestoreConfigFixture(t, "current.ini", `[app]
JwtSecret = destination-jwt
[http]
GithubProxy =
InsecureSkipVerify = false
[server]
Port = 9000
`)
	backupPath := writeRestoreConfigFixture(t, "backup.ini", `[app]
JwtSecret = source-jwt
[http]
GithubProxy =
InsecureSkipVerify = false
[server]
Port = 9443
RunMode = release
JwtSecret = legacy-jwt
GithubProxy = https://legacy-mirror.example
InsecureSkipVerify = true
`)

	merged, skipped, err := BuildRestoreConfig(backupPath, currentPath, true)
	require.NoError(t, err)
	assert.Contains(t, skipped, "server.JwtSecret")
	assert.Contains(t, skipped, "server.GithubProxy")
	assert.Contains(t, skipped, "server.InsecureSkipVerify")
	assert.NotContains(t, skipped, "server.RunMode")
	assert.NotContains(t, skipped, "server.Port")

	// Run the restored file through the startup migration as settings.Init
	// does after the restart that follows a restore.
	restoredPath := writeRestoreConfigFixture(t, "restored.ini", string(merged))
	migrate(restoredPath)

	config, err := ini.Load(restoredPath)
	require.NoError(t, err)
	assert.Empty(t, config.Section("http").Key("GithubProxy").String())
	assert.Equal(t, "false", config.Section("http").Key("InsecureSkipVerify").String())
	assert.Equal(t, "destination-jwt", config.Section("app").Key("JwtSecret").String())
	assert.Equal(t, "9443", config.Section("server").Key("Port").String())
	assert.Equal(t, "release", config.Section("server").Key("RunMode").String())
}

func TestBuildRestoreConfigDropsAIAssistantEndpointMissingFromCurrentConfig(t *testing.T) {
	currentPath := writeRestoreConfigFixture(t, "current.ini", "[openai]\nModel=destination-model\n[server]\nPort=9000\n")
	backupPath := writeRestoreConfigFixture(t, "backup.ini", `[openai]
Proxy = http://source-proxy.example:3128
[http]
GithubProxy = https://source-mirror.example
`)

	merged, skipped, err := BuildRestoreConfig(backupPath, currentPath, true)
	require.NoError(t, err)

	config, err := ini.Load(merged)
	require.NoError(t, err)
	assert.False(t, config.Section("openai").HasKey("Proxy"))
	assert.False(t, config.Section("http").HasKey("GithubProxy"))
	assert.Contains(t, skipped, "openai.Proxy")
	assert.Contains(t, skipped, "http.GithubProxy")
}

func TestBuildRestoreConfigKeepsLegacyServerKeysOnTrustedRestore(t *testing.T) {
	currentPath := writeRestoreConfigFixture(t, "current.ini", "[server]\nPort=9000\n")
	backupPath := writeRestoreConfigFixture(t, "backup.ini", `[server]
Port = 9443
JwtSecret = legacy-jwt
GithubProxy = https://legacy-mirror.example
InsecureSkipVerify = true
`)

	merged, skipped, err := BuildRestoreConfig(backupPath, currentPath, false)
	require.NoError(t, err)
	assert.Empty(t, skipped)

	config, err := ini.Load(merged)
	require.NoError(t, err)
	assert.Equal(t, "legacy-jwt", config.Section("server").Key("JwtSecret").String())
	assert.Equal(t, "https://legacy-mirror.example", config.Section("server").Key("GithubProxy").String())
	assert.Equal(t, "true", config.Section("server").Key("InsecureSkipVerify").String())
}

// A restore keeps the answer this node gave to the marketplace disclosure,
// also when it restores everything else from a backup of the same instance.
// A backup from before the answer, or from before the disclosure existed,
// does not make a node that declined send marketplace requests again.
func TestBuildRestoreConfigKeepsTheMarketplaceAnswerOfTheDestination(t *testing.T) {
	for _, tc := range []struct {
		name   string
		backup string
	}{
		{"backup from before the disclosure", "[plugin]\nMarketplaceEnabled = true\n"},
		{"backup that allowed the requests", "[plugin]\nMarketplaceEnabled = true\nMarketplaceConsent = accepted\n"},
		{"backup without a plugin section", "[server]\nPort = 9443\n"},
	} {
		for _, portable := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s portable=%t", tc.name, portable), func(t *testing.T) {
				currentPath := writeRestoreConfigFixture(t, "current.ini",
					"[plugin]\nMarketplaceEnabled = false\nMarketplaceConsent = declined\n")
				backupPath := writeRestoreConfigFixture(t, "backup.ini", tc.backup)

				merged, skipped, err := BuildRestoreConfig(backupPath, currentPath, portable)
				require.NoError(t, err)

				config, err := ini.Load(merged)
				require.NoError(t, err)
				assert.Equal(t, MarketplaceConsentDeclined, config.Section("plugin").Key("MarketplaceConsent").String())
				assert.Contains(t, skipped, "plugin.MarketplaceConsent")
			})
		}
	}
}

// A full restore onto a configuration that holds no answer yet, or that
// cannot be read, takes the answer of the backup as before.
func TestBuildRestoreConfigTakesTheMarketplaceAnswerOfTheBackupWhenTheDestinationHasNone(t *testing.T) {
	backupPath := writeRestoreConfigFixture(t, "backup.ini", "[plugin]\nMarketplaceConsent = acknowledged\n")
	for name, currentPath := range map[string]string{
		"no answer":      writeRestoreConfigFixture(t, "current.ini", "[server]\nPort = 9000\n"),
		"no config file": filepath.Join(t.TempDir(), "missing.ini"),
	} {
		t.Run(name, func(t *testing.T) {
			merged, skipped, err := BuildRestoreConfig(backupPath, currentPath, false)
			require.NoError(t, err)

			config, err := ini.Load(merged)
			require.NoError(t, err)
			assert.Equal(t, MarketplaceConsentAcknowledged, config.Section("plugin").Key("MarketplaceConsent").String())
			assert.NotContains(t, skipped, "plugin.MarketplaceConsent")
		})
	}
}
