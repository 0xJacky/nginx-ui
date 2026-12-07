package settings

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseTrustedPublisher(t *testing.T) {
	for entry, want := range map[string][2]string{
		"RWkey":                  {"RWkey", ""},
		"  RWkey  ":              {"RWkey", ""},
		"RWkey Example Labs":     {"RWkey", "Example Labs"},
		"RWkey\tExample  Labs  ": {"RWkey", "Example  Labs"},
		"":                       {"", ""},
		"untrusted comment: minisign public key 1234\nRWkey\n": {"RWkey", ""},
	} {
		key, name := ParseTrustedPublisher(entry)
		assert.Equal(t, want, [2]string{key, name}, entry)
	}
}

func TestTrustedKeysDropNamesAndBlankEntries(t *testing.T) {
	p := &Plugin{TrustedPublicKeys: []string{"RWa Example", "", "RWb"}}
	assert.Equal(t, []string{"RWa", "RWb"}, p.TrustedKeys())
}

// Marketplace requests need the switch on and an answer that allows them. An
// installation the boot has not classified, or a value this version does not
// know, sends nothing.
func TestMarketplaceAllowedNeedsTheSwitchAndTheConsent(t *testing.T) {
	for consent, given := range map[string]bool{
		"":                             false,
		MarketplaceConsentPending:      false,
		MarketplaceConsentDeclined:     false,
		"yes":                          false,
		"Accepted":                     false,
		MarketplaceConsentAccepted:     true,
		MarketplaceConsentImplied:      true,
		MarketplaceConsentAcknowledged: true,
	} {
		on := &Plugin{MarketplaceEnabled: true, MarketplaceConsent: consent}
		assert.Equal(t, given, on.MarketplaceConsentGiven(), consent)
		assert.Equal(t, given, on.MarketplaceAllowed(), consent)

		off := &Plugin{MarketplaceEnabled: false, MarketplaceConsent: consent}
		assert.False(t, off.MarketplaceAllowed(), "the switch wins over the consent %q", consent)
	}
	assert.Empty(t, PluginSettings.MarketplaceConsent, "the package default is not an answer")
}

// The variable the boot log and the documentation name has to be the one the
// parser reads, and the consent has an environment variable like every
// setting, which is how an unattended deployment answers.
func TestMarketplaceEnvMatchesParsedSettings(t *testing.T) {
	confPath := filepath.Join(t.TempDir(), "app.ini")
	require.NoError(t, os.WriteFile(confPath, []byte("[app]\n[server]\nPort = 9000\n"), 0o600))
	previous := *PluginSettings
	t.Cleanup(func() { *PluginSettings = previous })

	assert.Equal(t, "NGINX_UI_PLUGIN_MARKETPLACE_ENABLED", MarketplaceEnabledEnv)

	t.Setenv(MarketplaceEnabledEnv, "")
	Init(confPath)
	assert.False(t, MarketplaceEnabledSetByEnv(), "an empty variable decides nothing")
	assert.True(t, PluginSettings.MarketplaceEnabled)
	assert.Empty(t, PluginSettings.MarketplaceConsent, "an app.ini without the key is not an answer")

	t.Setenv(MarketplaceEnabledEnv, "false")
	Init(confPath)
	assert.True(t, MarketplaceEnabledSetByEnv())
	assert.False(t, PluginSettings.MarketplaceEnabled)

	t.Setenv(MarketplaceEnabledEnv, "true")
	t.Setenv("NGINX_UI_PLUGIN_MARKETPLACE_CONSENT", MarketplaceConsentAccepted)
	Init(confPath)
	assert.True(t, MarketplaceEnabledSetByEnv())
	assert.True(t, PluginSettings.MarketplaceAllowed())
}
