// Package dns is the registry of DNS providers the certificate pages offer.
//
// The core ships no vendor code. Provider schemas and the DNS-01 challenge
// implementation behind them come from registered sources: a builtin source
// describing the vendors the DNS record management supports, and one source
// per plugin that implements the dns01 capability.
package dns

import "maps"

// Configuration is the credential form of one provider. Keys are the
// environment variable names lego reads, values are what the user filled in.
type Configuration struct {
	Credentials map[string]string `json:"credentials"`
	Additional  map[string]string `json:"additional"`
	// PluginID and OwnerRecorded repeat the owner of the Config for the
	// source that solves the challenge.
	PluginID      string `json:"-"`
	OwnerRecorded bool   `json:"-"`
}

// KeepDeclared removes every value the form of a provider does not name. What
// the built-in form of the same code names stays as well, because the built-in
// record management reads the same credential. Without a form it removes the values previous held, which belong to the
// provider the credential was saved for before.
func (c *Configuration) KeepDeclared(provider ProviderInfo, previous *Configuration) {
	if c == nil {
		return
	}
	builtin := builtinForm(provider.Code)
	isForeign := func(key, _ string) bool {
		return !provider.Form.declares(key) && !builtin.declares(key)
	}
	if provider.Form == nil {
		isForeign = func(key, _ string) bool { return previous.has(key) }
	}
	maps.DeleteFunc(c.Credentials, isForeign)
	maps.DeleteFunc(c.Additional, isForeign)
}

func (c *Configuration) has(key string) bool {
	if c == nil {
		return false
	}
	_, isCredential := c.Credentials[key]
	_, isAdditional := c.Additional[key]
	return isCredential || isAdditional
}

// Links points at the vendor documentation.
type Links struct {
	API      string `json:"api"`
	GoClient string `json:"go_client"`
}

// Config is the value a DNS credential row stores. It is persisted as
// AES encrypted JSON and read back by the record management, so the field
// names and the JSON tags must stay stable.
type Config struct {
	Name string `json:"name"`
	Code string `json:"code"`
	// PluginID is the plugin that may use the values. It is empty for the
	// built-in provider.
	PluginID string `json:"plugin_id,omitempty"`
	// OwnerRecorded is true once PluginID was decided, also when it is empty.
	// Rows saved by versions that recorded no owner lack it: any plugin that
	// solves DNS-01 for the code may use them, so their certificates keep
	// renewing after an upgrade.
	OwnerRecorded bool           `json:"owner_recorded,omitempty"`
	Configuration *Configuration `json:"configuration,omitempty"`
	Links         *Links         `json:"links,omitempty"`
}

// RecordOwner stores the plugin that may use the values from now on, none for
// the built-in provider.
func (c *Config) RecordOwner(pluginID string) {
	c.PluginID = pluginID
	c.OwnerRecorded = true
}

// OwnedConfiguration returns the configuration together with its owner, the
// way a Source expects it.
func (c *Config) OwnedConfiguration() Configuration {
	configuration := *c.Configuration
	configuration.PluginID = c.PluginID
	configuration.OwnerRecorded = c.OwnerRecorded
	return configuration
}
