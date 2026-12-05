package plugin

import (
	"context"
	"errors"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/plugin/protocol"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uozi-tech/cosy"
)

// assertSecretBound checks that err refuses keeping secret with a changed
// field, and names both.
func assertSecretBound(t *testing.T, err error, secret, field string) {
	t.Helper()
	assertPluginError(t, err, ErrSettingsSecretBound)
	var actual *cosy.Error
	require.True(t, errors.As(err, &actual))
	assert.Equal(t, []string{secret, field}, actual.Params)
}

func TestCheckSaveSecretBindings(t *testing.T) {
	schema := &protocol.SettingsSchema{Settings: []protocol.SettingsField{
		{Key: "url", Type: "text", Default: "https://default.example"},
		{Key: "timeout", Type: "number"},
		{Key: "key", Type: "secret"},
		{Key: "narrow", Type: "secret", BoundTo: []string{"url"}},
		{Key: "pair", Type: "secret", BoundTo: []string{"key"}},
	}}
	stored := map[string]any{
		"url": "https://saved.example", "timeout": float64(5),
		"key": "k", "narrow": "n", "pair": "p",
	}
	placeholder := settings.RedactedSensitiveValue

	check := func(submitted map[string]any) error {
		candidate, err := normalizeSettings(schema, submitted, stored)
		require.NoError(t, err)
		return checkSaveSecretBindings(schema, submitted, candidate, stored)
	}

	// Unchanged settings keep every secret.
	require.NoError(t, check(map[string]any{
		"url": "https://saved.example", "timeout": float64(5),
		"key": placeholder, "narrow": placeholder, "pair": placeholder,
	}))
	// A secret without bound_to is not bound on save, unlike in a test.
	require.NoError(t, check(map[string]any{"timeout": float64(9), "key": placeholder, "narrow": placeholder, "pair": placeholder}))

	// narrow is bound to url: the placeholder and a missing key both keep the
	// stored secret, so both are refused with a changed url.
	assertSecretBound(t, check(map[string]any{"url": "https://other.example", "narrow": placeholder}), "narrow", "url")
	assertSecretBound(t, check(map[string]any{"url": "https://other.example"}), "narrow", "url")
	// Clearing the bound field is a change as well: "" is what the plugin
	// would get, not the default.
	assertSecretBound(t, check(map[string]any{"url": "", "narrow": placeholder}), "narrow", "url")

	// A typed secret is always accepted, even one equal to the stored value:
	// the stored one is never compared with what the caller typed.
	require.NoError(t, check(map[string]any{"url": "https://other.example", "narrow": "typed"}))
	require.NoError(t, check(map[string]any{"url": "https://other.example", "narrow": "n"}))
	// Clearing the secret is typing it too.
	require.NoError(t, check(map[string]any{"url": "https://other.example", "narrow": ""}))

	// A bound secret counts as changed once it is typed, whatever the value.
	assertSecretBound(t, check(map[string]any{"key": "k", "pair": placeholder}), "pair", "key")
	require.NoError(t, check(map[string]any{"key": placeholder, "pair": placeholder}))
	require.NoError(t, check(map[string]any{"key": "typed", "pair": "typed"}))

	// Nothing stored, nothing to guard.
	empty := map[string]any{}
	submitted := map[string]any{"url": "https://x.example", "narrow": placeholder}
	candidate, err := normalizeSettings(schema, submitted, empty)
	require.NoError(t, err)
	require.NoError(t, checkSaveSecretBindings(schema, submitted, candidate, empty))

	// A bound field without a stored value counts as its schema default, the
	// value the settings form shows and sends back.
	defaulted := map[string]any{"timeout": float64(5), "narrow": "n"}
	checkDefaulted := func(submitted map[string]any) error {
		candidate, err := normalizeSettings(schema, submitted, defaulted)
		require.NoError(t, err)
		return checkSaveSecretBindings(schema, submitted, candidate, defaulted)
	}
	require.NoError(t, checkDefaulted(map[string]any{"url": "https://default.example", "narrow": placeholder}))
	require.NoError(t, checkDefaulted(map[string]any{"narrow": placeholder}))
	assertSecretBound(t, checkDefaulted(map[string]any{"url": "https://other.example", "narrow": placeholder}), "narrow", "url")
	assertSecretBound(t, checkDefaulted(map[string]any{"url": "", "narrow": placeholder}), "narrow", "url")

	// Without a schema there is nothing to bind.
	require.NoError(t, checkSaveSecretBindings(nil, map[string]any{"url": "x"}, map[string]any{"url": "x"}, stored))
}

func TestCheckSaveSecretBindingsOfOtherFieldTypes(t *testing.T) {
	schema := &protocol.SettingsSchema{Settings: []protocol.SettingsField{
		{Key: "tls", Type: "bool", Default: true},
		{Key: "region", Type: "select", Options: []protocol.SettingsOption{{Value: "eu", Label: "EU"}, {Value: "us", Label: "US"}}},
		{Key: "servers", Type: "list"},
		{Key: "note", Type: "text"},
		{Key: "key", Type: "secret", BoundTo: []string{"tls", "region", "servers"}},
	}}
	stored := map[string]any{"tls": true, "region": "eu", "servers": []any{"a:53"}, "note": "x", "key": "k"}
	placeholder := settings.RedactedSensitiveValue

	check := func(submitted map[string]any) error {
		candidate, err := normalizeSettings(schema, submitted, stored)
		require.NoError(t, err)
		return checkSaveSecretBindings(schema, submitted, candidate, stored)
	}

	require.NoError(t, check(map[string]any{"tls": true, "region": "eu", "servers": []any{" a:53 "}, "key": placeholder}))
	require.NoError(t, check(map[string]any{"note": "changed", "key": placeholder}))
	assertSecretBound(t, check(map[string]any{"tls": false, "key": placeholder}), "key", "tls")
	assertSecretBound(t, check(map[string]any{"region": "us", "key": placeholder}), "key", "region")
	assertSecretBound(t, check(map[string]any{"servers": []any{"evil:53"}, "key": placeholder}), "key", "servers")
}

// The binding rule is the same for both checks; only a secret without
// bound_to differs.
func TestSecretBindingDefaultsOfTestAndSave(t *testing.T) {
	schema := &protocol.SettingsSchema{Settings: []protocol.SettingsField{
		{Key: "url", Type: "text"},
		{Key: "key", Type: "secret"},
	}}
	stored := map[string]any{"url": "https://saved.example", "key": "k"}
	submitted := map[string]any{"url": "https://other.example", "key": settings.RedactedSensitiveValue}
	candidate, err := normalizeSettings(schema, submitted, stored)
	require.NoError(t, err)

	assertSecretBound(t, checkTestSecretBindings(schema, submitted, candidate, stored), "key", "url")
	require.NoError(t, checkSaveSecretBindings(schema, submitted, candidate, stored))
}

func TestManagerSaveSettingsSecretBinding(t *testing.T) {
	usePluginProcesses(t, pluginModeNormal)
	m := newTestManager(t)
	ctx := context.Background()
	m.Start(ctx)

	// The token of this manifest is bound to the endpoint.
	const id = "official.alpha"
	installSettingsTestPlugin(t, m, settingsTestManifest(id, nil))
	placeholder := settings.RedactedSensitiveValue

	t.Run("a changed bound field keeps no stored secret", func(t *testing.T) {
		before := storedPluginSettings(t, id)
		err := m.SaveSettings(ctx, id, map[string]any{
			"endpoint": "https://attacker.example",
			"token":    placeholder,
			"retries":  float64(3),
		})
		assertSecretBound(t, err, "token", "endpoint")
		// Nothing of the refused save was stored.
		assert.Equal(t, before, storedPluginSettings(t, id))

		err = m.SaveSettings(ctx, id, map[string]any{"endpoint": "https://attacker.example"})
		assertSecretBound(t, err, "token", "endpoint")
		assert.Equal(t, before, storedPluginSettings(t, id))
	})

	t.Run("an unbound field may change with the stored secret", func(t *testing.T) {
		require.NoError(t, m.SaveSettings(ctx, id, map[string]any{
			"endpoint": "https://plugin.example",
			"token":    placeholder,
			"retries":  float64(7),
		}))
		stored := storedPluginSettings(t, id)
		assert.Equal(t, "s3cret-Tok/en+", stored["token"])
		assert.Equal(t, float64(7), stored["retries"])
	})

	t.Run("a typed secret may go with a changed bound field", func(t *testing.T) {
		require.NoError(t, m.SaveSettings(ctx, id, map[string]any{
			"endpoint": "https://other.example",
			"token":    "typed-token",
		}))
		stored := storedPluginSettings(t, id)
		assert.Equal(t, "https://other.example", stored["endpoint"])
		assert.Equal(t, "typed-token", stored["token"])
	})

	t.Run("a bound field without a stored value counts as its default", func(t *testing.T) {
		const defaulted = "official.gamma"
		ctx := context.Background()
		_, err := m.Install(ctx, buildTestPackage(t, settingsTestManifest(defaulted, nil), nil), InstallOptions{Enable: true})
		require.NoError(t, err)
		// Only the token is stored; the endpoint is the schema default.
		require.NoError(t, m.SaveSettings(ctx, defaulted, map[string]any{"token": "s3cret-Tok/en+"}))
		require.NotContains(t, storedPluginSettings(t, defaulted), "endpoint")

		// The form shows the default and sends it back.
		require.NoError(t, m.SaveSettings(ctx, defaulted, map[string]any{
			"endpoint": "https://example.com",
			"token":    placeholder,
			"retries":  float64(2),
		}))
		err = m.SaveSettings(ctx, defaulted, map[string]any{"endpoint": "https://attacker.example", "token": placeholder})
		assertSecretBound(t, err, "token", "endpoint")
	})

	t.Run("a secret without bound_to saves as before", func(t *testing.T) {
		const unbound = "official.beta"
		manifest := settingsTestManifest(unbound, nil)
		for i := range manifest.SettingsSchema.Settings {
			manifest.SettingsSchema.Settings[i].BoundTo = nil
		}
		installSettingsTestPlugin(t, m, manifest)

		require.NoError(t, m.SaveSettings(ctx, unbound, map[string]any{
			"endpoint": "https://elsewhere.example",
			"token":    placeholder,
		}))
		stored := storedPluginSettings(t, unbound)
		assert.Equal(t, "https://elsewhere.example", stored["endpoint"])
		assert.Equal(t, "s3cret-Tok/en+", stored["token"])
	})
}
