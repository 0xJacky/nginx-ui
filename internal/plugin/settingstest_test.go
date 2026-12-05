package plugin

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/plugin/protocol"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// pluginModeSettingsTest makes the fake plugin serve plugin.settings.test.
const pluginModeSettingsTest = "settingstest"

// testPluginSettingsTest is the plugin.settings.test handler of the fake
// plugin. The candidate "mode" setting picks the behaviour. reply is false
// when the plugin should never answer.
func testPluginSettingsTest(params json.RawMessage) (result any, err error, reply bool) {
	var decoded protocol.SettingsTestParams
	if err := json.Unmarshal(params, &decoded); err != nil {
		return nil, &protocol.Error{Code: protocol.CodeInvalidParams, Message: err.Error()}, true
	}
	values := decoded.Settings
	token, _ := values["token"].(string)

	switch values["mode"] {
	case "hang":
		return nil, nil, false
	case "echo":
		// A careless plugin that puts the credential into its message.
		return protocol.SettingsTestResult{
			OK: false,
			Message: fmt.Sprintf("rejected %s, header Basic %s, query %s, json \"%s\"\x07\nend",
				token, base64.StdEncoding.EncodeToString([]byte(token)), url.QueryEscape(token), token),
		}, nil, true
	case "invalid":
		return nil, &protocol.Error{Code: protocol.CodeInvalidConfig, Message: "endpoint is unreachable",
			Data: protocol.InvalidConfigData{Field: "endpoint"}}, true
	case "invalid-free-text":
		return nil, &protocol.Error{Code: protocol.CodeInvalidConfig, Message: "bad",
			Data: protocol.InvalidConfigData{Field: "<b>not a setting</b>"}}, true
	case "long":
		return protocol.SettingsTestResult{OK: true, Message: strings.Repeat("x", 4096)}, nil, true
	}
	return protocol.SettingsTestResult{
		OK: true,
		Message: fmt.Sprintf("endpoint=%v retries=%v token=%x",
			values["endpoint"], values["retries"], sha256.Sum256([]byte(token))),
	}, nil, true
}

func tokenDigest(token string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(token)))
}

// settingsTestManifest declares the hook. The token is bound to the endpoint
// only, so the other settings may change while the stored token is kept.
func settingsTestManifest(id string, test *protocol.SettingsTest) *protocol.Manifest {
	manifest := pluginManifest(id)
	manifest.SettingsSchema = &protocol.SettingsSchema{
		Settings: []protocol.SettingsField{
			{Key: "endpoint", Type: "text", DisplayName: "Endpoint", Default: "https://example.com"},
			{Key: "token", Type: "secret", DisplayName: "Token", BoundTo: []string{"endpoint"}},
			{Key: "retries", Type: "number", DisplayName: "Retries"},
			{Key: "mode", Type: "text", DisplayName: "Mode"},
		},
		Test: test,
	}
	return manifest
}

func installSettingsTestPlugin(t *testing.T, m *Manager, manifest *protocol.Manifest) {
	t.Helper()
	ctx := context.Background()
	_, err := m.Install(ctx, buildTestPackage(t, manifest, nil), InstallOptions{Enable: true})
	require.NoError(t, err)
	require.NoError(t, m.SaveSettings(ctx, manifest.ID, map[string]any{
		"endpoint": "https://plugin.example",
		"token":    "s3cret-Tok/en+",
		"retries":  float64(1),
	}))
}

func storedPluginSettings(t *testing.T, id string) map[string]any {
	t.Helper()
	row, err := query.Plugin.WithContext(context.Background()).Where(query.Plugin.PluginID.Eq(id)).First()
	require.NoError(t, err)
	return row.Settings
}

func TestManagerTestSettings(t *testing.T) {
	usePluginProcesses(t, pluginModeSettingsTest)
	m := newTestManager(t)
	ctx := context.Background()
	m.Start(ctx)

	const id = "official.alpha"
	installSettingsTestPlugin(t, m, settingsTestManifest(id, &protocol.SettingsTest{}))
	before := storedPluginSettings(t, id)

	t.Run("the stored secret replaces the placeholder", func(t *testing.T) {
		outcome, err := m.TestSettings(ctx, id, map[string]any{
			"endpoint": "https://plugin.example",
			"token":    settings.RedactedSensitiveValue,
			"retries":  float64(5),
		})
		require.NoError(t, err)
		assert.True(t, outcome.OK)
		// The non-secret fields are the candidate ones, untouched by the merge.
		assert.Equal(t, "endpoint=https://plugin.example retries=5 token="+tokenDigest("s3cret-Tok/en+"), outcome.Message)
	})

	t.Run("a missing secret stands for the stored one", func(t *testing.T) {
		outcome, err := m.TestSettings(ctx, id, map[string]any{"endpoint": "https://plugin.example"})
		require.NoError(t, err)
		assert.Contains(t, outcome.Message, "token="+tokenDigest("s3cret-Tok/en+"))
	})

	t.Run("a changed bound field needs the secret again", func(t *testing.T) {
		_, err := m.TestSettings(ctx, id, map[string]any{
			"endpoint": "https://attacker.example",
			"token":    settings.RedactedSensitiveValue,
		})
		assertPluginError(t, err, ErrSettingsSecretBound)

		// Falling back to the schema default is a change as well.
		_, err = m.TestSettings(ctx, id, map[string]any{"endpoint": "", "token": settings.RedactedSensitiveValue})
		assertPluginError(t, err, ErrSettingsSecretBound)
	})

	t.Run("a typed secret may go with a changed bound field", func(t *testing.T) {
		outcome, err := m.TestSettings(ctx, id, map[string]any{
			"endpoint": "https://other.example",
			"token":    "typed-token",
		})
		require.NoError(t, err)
		// A key left out keeps its stored value, as on save.
		assert.Equal(t, "endpoint=https://other.example retries=1 token="+tokenDigest("typed-token"), outcome.Message)
	})

	t.Run("the answer is scrubbed of the secret", func(t *testing.T) {
		outcome, err := m.TestSettings(ctx, id, map[string]any{
			"token": settings.RedactedSensitiveValue,
			"mode":  "echo",
		})
		require.NoError(t, err)
		assert.False(t, outcome.OK)
		for _, leaked := range []string{
			"s3cret-Tok/en+",
			base64.StdEncoding.EncodeToString([]byte("s3cret-Tok/en+")),
			url.QueryEscape("s3cret-Tok/en+"),
		} {
			assert.NotContains(t, outcome.Message, leaked)
		}
		assert.NotContains(t, outcome.Message, "\n")
		assert.NotContains(t, outcome.Message, "\x07")
		assert.Contains(t, outcome.Message, "rejected "+scrubbedSecret)

		// A typed secret is scrubbed as well.
		outcome, err = m.TestSettings(ctx, id, map[string]any{"token": "typed-token", "mode": "echo"})
		require.NoError(t, err)
		assert.NotContains(t, outcome.Message, "typed-token")
	})

	t.Run("an invalid config error becomes a failed outcome", func(t *testing.T) {
		outcome, err := m.TestSettings(ctx, id, map[string]any{"mode": "invalid"})
		require.NoError(t, err)
		assert.False(t, outcome.OK)
		assert.Equal(t, "endpoint is unreachable", outcome.Message)
		assert.Equal(t, "endpoint", outcome.Field)

		// A field that is not a setting is dropped.
		outcome, err = m.TestSettings(ctx, id, map[string]any{"mode": "invalid-free-text"})
		require.NoError(t, err)
		assert.Empty(t, outcome.Field)
	})

	t.Run("the message is cut", func(t *testing.T) {
		outcome, err := m.TestSettings(ctx, id, map[string]any{"mode": "long"})
		require.NoError(t, err)
		assert.Equal(t, maxSettingsTestMessageRunes, len([]rune(outcome.Message)))
	})

	t.Run("a wrong type is refused before the plugin is called", func(t *testing.T) {
		_, err := m.TestSettings(ctx, id, map[string]any{"retries": "many"})
		assertPluginError(t, err, ErrSettingsInvalid)
	})

	t.Run("oversized settings are refused", func(t *testing.T) {
		_, err := m.TestSettings(ctx, id, map[string]any{"mode": strings.Repeat("a", MaxSettingsTestBytes)})
		assertPluginError(t, err, ErrSettingsTestTooLarge)
	})

	// Nothing of the tests was stored.
	assert.Equal(t, before, storedPluginSettings(t, id))
}

func TestManagerTestSettingsTimeoutAndBusy(t *testing.T) {
	usePluginProcesses(t, pluginModeSettingsTest)
	m := newTestManager(t)
	ctx := context.Background()
	m.Start(ctx)

	const id = "official.alpha"
	installSettingsTestPlugin(t, m, settingsTestManifest(id, &protocol.SettingsTest{TimeoutSeconds: 1}))

	callerCtx, abandon := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() {
		_, err := m.TestSettings(callerCtx, id, map[string]any{"mode": "hang"})
		done <- err
	}()
	require.Eventually(t, func() bool {
		_, running := m.settingsTests.Load(id)
		return running
	}, 10*time.Second, 10*time.Millisecond)

	// A caller that goes away does not free the slot: the plugin may still be
	// running the test.
	abandon()
	_, err := m.TestSettings(ctx, id, map[string]any{})
	assertPluginError(t, err, ErrSettingsTestBusy)

	select {
	case err = <-done:
		assertPluginError(t, err, ErrCallTimeout)
	case <-time.After(30 * time.Second):
		t.Fatal("the settings test never timed out")
	}

	// The slot is free again and the plugin still answers.
	outcome, err := m.TestSettings(ctx, id, map[string]any{})
	require.NoError(t, err)
	assert.True(t, outcome.OK)
}

func TestManagerTestSettingsNeedsTheHook(t *testing.T) {
	usePluginProcesses(t, pluginModeNormal)
	m := newTestManager(t)
	ctx := context.Background()
	m.Start(ctx)

	// No test declared: the plugin is never called.
	installSettingsTestPlugin(t, m, settingsTestManifest("official.alpha", nil))
	_, err := m.TestSettings(ctx, "official.alpha", map[string]any{})
	assertPluginError(t, err, ErrSettingsTestUnsupported)

	// Declared, but the process does not serve the method.
	installSettingsTestPlugin(t, m, settingsTestManifest("official.beta", &protocol.SettingsTest{}))
	_, err = m.TestSettings(ctx, "official.beta", map[string]any{})
	assertPluginError(t, err, ErrSettingsTestUnsupported)

	_, err = m.TestSettings(ctx, "official.missing", map[string]any{})
	assertPluginError(t, err, ErrPluginNotFound)
}

func TestCheckSecretBindings(t *testing.T) {
	schema := &protocol.SettingsSchema{Settings: []protocol.SettingsField{
		{Key: "url", Type: "text", Default: "https://default.example"},
		{Key: "timeout", Type: "number"},
		{Key: "key", Type: "secret"},
		{Key: "narrow", Type: "secret", BoundTo: []string{"url"}},
	}}
	stored := map[string]any{"url": "https://saved.example", "timeout": float64(5), "key": "k", "narrow": "n"}
	placeholder := settings.RedactedSensitiveValue

	check := func(submitted map[string]any) error {
		candidate, err := normalizeSettings(schema, submitted, stored)
		require.NoError(t, err)
		return checkTestSecretBindings(schema, submitted, candidate, stored)
	}

	// Unchanged settings keep both secrets.
	require.NoError(t, check(map[string]any{"url": "https://saved.example", "timeout": float64(5), "key": placeholder, "narrow": placeholder}))
	// key is bound to every other setting, so a changed timeout needs it typed.
	assertPluginError(t, check(map[string]any{"timeout": float64(9), "key": placeholder, "narrow": placeholder}), ErrSettingsSecretBound)
	require.NoError(t, check(map[string]any{"timeout": float64(9), "key": "typed", "narrow": placeholder}))
	// narrow is bound to url only.
	assertPluginError(t, check(map[string]any{"url": "https://other.example", "key": "typed", "narrow": placeholder}), ErrSettingsSecretBound)
	require.NoError(t, check(map[string]any{"url": "https://other.example", "key": "typed", "narrow": "typed"}))
	// A typed secret counts as a change of a bound secret, whatever its value:
	// the stored one is never compared with a guess.
	assertPluginError(t, check(map[string]any{"key": placeholder, "narrow": "n"}), ErrSettingsSecretBound)
	// A bound field falling back to its default is a change too.
	assertPluginError(t, check(map[string]any{"url": "", "key": "typed", "narrow": placeholder}), ErrSettingsSecretBound)

	// Nothing stored, nothing to guard.
	empty := map[string]any{}
	candidate, err := normalizeSettings(schema, map[string]any{"url": "https://x.example"}, empty)
	require.NoError(t, err)
	require.NoError(t, checkTestSecretBindings(schema, map[string]any{"url": "https://x.example"}, candidate, empty))
}

func TestCheckSecretBindingsOfOtherFieldTypes(t *testing.T) {
	schema := &protocol.SettingsSchema{Settings: []protocol.SettingsField{
		{Key: "tls", Type: "bool", Default: true},
		{Key: "region", Type: "select", Options: []protocol.SettingsOption{{Value: "eu", Label: "EU"}, {Value: "us", Label: "US"}}},
		{Key: "servers", Type: "list"},
		{Key: "key", Type: "secret"},
	}}
	stored := map[string]any{"tls": true, "region": "eu", "servers": []any{"a:53"}, "key": "k"}
	placeholder := settings.RedactedSensitiveValue

	check := func(submitted map[string]any) error {
		candidate, err := normalizeSettings(schema, submitted, stored)
		require.NoError(t, err)
		return checkTestSecretBindings(schema, submitted, candidate, stored)
	}

	require.NoError(t, check(map[string]any{"tls": true, "region": "eu", "servers": []any{"a:53"}, "key": placeholder}))
	assertPluginError(t, check(map[string]any{"tls": false, "key": placeholder}), ErrSettingsSecretBound)
	assertPluginError(t, check(map[string]any{"region": "us", "key": placeholder}), ErrSettingsSecretBound)
	assertPluginError(t, check(map[string]any{"servers": []any{"evil:53"}, "key": placeholder}), ErrSettingsSecretBound)
}

func TestScrubSettingsTestMessage(t *testing.T) {
	secret := " pa ss/wörd\"+ "
	message := strings.Join([]string{
		secret,
		strings.TrimSpace(secret),
		url.QueryEscape(strings.TrimSpace(secret)),
		url.PathEscape(strings.TrimSpace(secret)),
		base64.StdEncoding.EncodeToString([]byte(strings.TrimSpace(secret))),
		base64.RawURLEncoding.EncodeToString([]byte(strings.TrimSpace(secret))),
		`pa ss/wörd\"+`,
	}, " | ")
	scrubbed := scrubSettingsTestMessage(message+"\r\n\ttail", []string{secret})
	assert.NotContains(t, scrubbed, "wörd")
	assert.NotContains(t, scrubbed, "w%C3%B6rd")
	assert.NotContains(t, scrubbed, base64.StdEncoding.EncodeToString([]byte(strings.TrimSpace(secret))))
	assert.NotContains(t, scrubbed, "\n")
	assert.True(t, strings.HasSuffix(scrubbed, "tail"))

	// No secrets: only the control characters and the length change.
	assert.Equal(t, "a b", scrubSettingsTestMessage("a\x00b", nil))
	cut := scrubSettingsTestMessage(strings.Repeat("é", 1000), nil)
	assert.Equal(t, maxSettingsTestMessageRunes, len([]rune(cut)))
	assert.True(t, strings.HasSuffix(cut, "…"))
}

func TestSettingsTestManifestValidation(t *testing.T) {
	valid := settingsTestManifest("official.alpha", &protocol.SettingsTest{TimeoutSeconds: 30})
	require.Empty(t, settingsTestProblems(valid))
	require.NoError(t, ValidateManifest(valid))

	for name, mutate := range map[string]func(m *protocol.Manifest){
		"test without a server": func(m *protocol.Manifest) {
			m.Server = nil
			m.Capabilities = nil
			m.DNS01 = nil
		},
		"timeout too long":     func(m *protocol.Manifest) { m.SettingsSchema.Test.TimeoutSeconds = 61 },
		"negative timeout":     func(m *protocol.Manifest) { m.SettingsSchema.Test.TimeoutSeconds = -1 },
		"bound_to on a text":   func(m *protocol.Manifest) { m.SettingsSchema.Settings[0].BoundTo = []string{"retries"} },
		"bound to itself":      func(m *protocol.Manifest) { m.SettingsSchema.Settings[1].BoundTo = []string{"token"} },
		"bound to an unknown":  func(m *protocol.Manifest) { m.SettingsSchema.Settings[1].BoundTo = []string{"nope"} },
		"bound twice to a key": func(m *protocol.Manifest) { m.SettingsSchema.Settings[1].BoundTo = []string{"endpoint", "endpoint"} },
	} {
		t.Run(name, func(t *testing.T) {
			manifest := settingsTestManifest("official.alpha", &protocol.SettingsTest{})
			mutate(manifest)
			assert.NotEmpty(t, settingsTestProblems(manifest))
			assertPluginError(t, ValidateManifest(manifest), ErrManifestInvalid)
		})
	}
}

func TestSettingsTestTimeout(t *testing.T) {
	assert.Equal(t, 15*time.Second, settingsTestTimeout(nil))
	assert.Equal(t, 15*time.Second, settingsTestTimeout(&protocol.SettingsTest{}))
	assert.Equal(t, 3*time.Second, settingsTestTimeout(&protocol.SettingsTest{TimeoutSeconds: 3}))
	assert.Equal(t, 60*time.Second, settingsTestTimeout(&protocol.SettingsTest{TimeoutSeconds: 600}))
}
