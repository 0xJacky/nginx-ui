package plugin

// This file is the host side of plugin.settings.test (docs/plugin/lifecycle.md).
//
// A settings form only ever holds the redaction placeholder of a stored
// secret, so it cannot test a connection itself. The host does it instead:
// it puts the stored secrets in place of the placeholder and hands the
// result to the test handler the plugin declared, under the authorization
// that saving the settings needs. The candidate values are never stored,
// never pushed with plugin.configure and never returned to the caller.
//
// A stored secret is only merged while every setting it is bound to still has
// its saved value. Without that rule a caller could pair the stored secret
// with a destination of their choice and have the plugin send it there
// without leaving a trace in the stored settings.

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/0xJacky/Nginx-UI/internal/plugin/jsonrpc"
	"github.com/0xJacky/Nginx-UI/internal/plugin/protocol"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/uozi-tech/cosy"
)

const (
	// MaxSettingsTestBytes caps the JSON form of the settings a test carries,
	// in the request and on the way to the plugin. A settings document is a
	// few kilobytes.
	MaxSettingsTestBytes = 256 << 10
	// maxSettingsTestMessageRunes caps the text a test hands to the caller.
	maxSettingsTestMessageRunes = 512
	// scrubbedSecret replaces a secret value found in that text.
	scrubbedSecret = "[redacted]"
)

// SettingsTestOutcome is all a caller learns about a settings test.
type SettingsTestOutcome struct {
	// OK reports whether the plugin accepted the candidate settings.
	OK bool `json:"ok"`
	// Message is the text of the plugin: scrubbed of the secret values, on one
	// line and cut to maxSettingsTestMessageRunes.
	Message string `json:"message"`
	// Field is the key of the setting the plugin rejected, when it named one
	// of the schema.
	Field string `json:"field,omitempty"`
}

// TestSettings asks a plugin to test candidate settings without storing
// them. values has the shape SaveSettings takes: a secret that is the
// redaction placeholder, or missing, stands for the stored one.
//
// The plugin must declare settings_schema.test, and a stored secret is only
// used while the settings it is bound to are unchanged, see
// checkSecretBindings. A plugin failure is an outcome, not an error.
func (m *Manager) TestSettings(ctx context.Context, id string, values map[string]any) (*SettingsTestOutcome, error) {
	if !settings.PluginSettings.Enabled {
		return nil, ErrPluginsDisabled
	}
	item, ok := m.lookup(id)
	if !ok {
		return nil, ErrPluginNotFound
	}

	m.mu.RLock()
	manifest := item.manifest
	hasRow := item.row != nil
	stored := map[string]any{}
	if hasRow {
		for key, value := range item.row.Settings {
			stored[key] = value
		}
	}
	m.mu.RUnlock()

	if manifest == nil || !hasRow {
		return nil, ErrPluginNotFound
	}
	schema := manifest.SettingsSchema
	if schema == nil || schema.Test == nil {
		return nil, ErrSettingsTestUnsupported
	}

	candidate, err := normalizeSettings(schema, values, stored)
	if err != nil {
		return nil, err
	}
	if err = checkSecretBindings(schema, values, candidate, stored); err != nil {
		return nil, err
	}
	merged := layerSettings(manifest, candidate)
	if encoded, encodeErr := json.Marshal(merged); encodeErr != nil || len(encoded) > MaxSettingsTestBytes {
		return nil, ErrSettingsTestTooLarge
	}

	// A test makes the plugin reach out, so one caller cannot pile them up.
	if _, running := m.settingsTests.LoadOrStore(id, struct{}{}); running {
		return nil, ErrSettingsTestBusy
	}
	defer m.settingsTests.Delete(id)

	// The plugin is never told that a call was abandoned, so the slot stays
	// taken until the call returns or times out, even when the caller goes
	// away. Otherwise aborting and retrying would pile tests up.
	callCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), settingsTestTimeout(schema.Test))
	defer cancel()

	caller, release, err := m.Acquire(callCtx, id)
	if release != nil {
		defer release()
	}
	if err != nil {
		return nil, err
	}

	var result protocol.SettingsTestResult
	err = caller.Call(callCtx, protocol.MethodSettingsTest, protocol.SettingsTestParams{Settings: merged}, &result)
	outcome, err := settingsTestOutcome(schema, &result, err)
	if err != nil {
		return nil, err
	}
	outcome.Message = scrubSettingsTestMessage(outcome.Message, secretValues(schema, merged, stored))
	return outcome, nil
}

// settingsTestTimeout is how long the host waits for the answer of a test.
func settingsTestTimeout(test *protocol.SettingsTest) time.Duration {
	seconds := protocol.DefaultSettingsTestTimeoutSeconds
	if test != nil && test.TimeoutSeconds > 0 {
		seconds = min(test.TimeoutSeconds, protocol.MaxSettingsTestTimeoutSeconds)
	}
	return time.Duration(seconds) * time.Second
}

// settingsTestOutcome turns the answer of the plugin into the outcome. Only
// what says nothing about the candidate settings is returned as an error: a
// timeout, a plugin without the method, a process that went away.
func settingsTestOutcome(schema *protocol.SettingsSchema, result *protocol.SettingsTestResult, err error) (*SettingsTestOutcome, error) {
	if err == nil {
		return &SettingsTestOutcome{OK: result.OK, Message: result.Message}, nil
	}
	if errors.Is(err, ErrCallTimeout) || errors.Is(err, context.DeadlineExceeded) {
		return nil, ErrCallTimeout
	}

	perr, ok := jsonrpc.AsProtocolError(err)
	if !ok {
		if errors.Is(err, jsonrpc.ErrClosed) {
			return nil, ErrPluginNotRunning
		}
		return nil, err
	}
	switch perr.Code {
	case protocol.CodeMethodNotFound, protocol.CodeUnsupported:
		// The manifest declares a test the process does not serve.
		return nil, ErrSettingsTestUnsupported
	}

	outcome := &SettingsTestOutcome{Message: perr.Message}
	if field, invalid := invalidConfigFieldOf(err); invalid {
		outcome.Field = schemaKey(schema, field)
	}
	return outcome, nil
}

// schemaKey returns key when the schema has a setting of that name, so a
// plugin cannot pass free text to the caller through the field name.
func schemaKey(schema *protocol.SettingsSchema, key string) string {
	for _, field := range schemaFields(schema) {
		if field.Key == key {
			return key
		}
	}
	return ""
}

// checkSecretBindings refuses a test that would use a stored secret together
// with a changed setting the secret is bound to.
//
// submitted is what the caller sent, candidate is its normalized form and
// stored is what the database holds. A secret is bound to the settings its
// bound_to lists, and to every other setting when the list is empty.
func checkSecretBindings(schema *protocol.SettingsSchema, submitted, candidate, stored map[string]any) error {
	fields := schemaFields(schema)
	for _, secret := range fields {
		if secret.Type != settingsTypeSecret || isEmptySetting(stored[secret.Key]) {
			continue
		}
		if !keepsStoredSecret(submitted, secret.Key) {
			// The caller typed the secret, there is nothing stored to guard.
			continue
		}
		for _, field := range fields {
			if field.Key == secret.Key {
				continue
			}
			if len(secret.BoundTo) > 0 && !slices.Contains(secret.BoundTo, field.Key) {
				continue
			}
			if settingChanged(field, submitted, candidate, stored) {
				return cosy.WrapErrorWithParams(ErrSettingsSecretBound, secret.Key, field.Key)
			}
		}
	}
	return nil
}

// keepsStoredSecret reports whether the caller left a secret to the host: the
// redaction placeholder came back, or the key is missing.
func keepsStoredSecret(submitted map[string]any, key string) bool {
	raw, present := submitted[key]
	if !present {
		return true
	}
	text, ok := raw.(string)
	return ok && text == settings.RedactedSensitiveValue
}

// settingChanged reports whether a test would run with another value of the
// setting than the saved one.
func settingChanged(field protocol.SettingsField, submitted, candidate, stored map[string]any) bool {
	if field.Type == settingsTypeSecret {
		// A typed secret always counts as changed. Comparing it with the
		// stored one would tell a caller whether a guess is right.
		if keepsStoredSecret(submitted, field.Key) {
			return false
		}
		return !isEmptySetting(submitted[field.Key]) || !isEmptySetting(stored[field.Key])
	}
	return comparableSetting(effectiveSetting(field, candidate)) != comparableSetting(effectiveSetting(field, stored))
}

// effectiveSetting is the value the plugin gets for a field: the one of
// values, else the default of the schema.
func effectiveSetting(field protocol.SettingsField, values map[string]any) any {
	if value, ok := values[field.Key]; ok && value != nil {
		return value
	}
	return field.Default
}

// comparableSetting is a form of a setting value two equal values share.
// Every empty value compares equal, as in the settings form.
func comparableSetting(value any) string {
	if isEmptySetting(value) {
		return ""
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		// Never equal to anything, so the secret is not merged.
		return "\x00unencodable"
	}
	return string(encoded)
}

// isEmptySetting reports whether a value is missing, an empty string or an
// empty list.
func isEmptySetting(value any) bool {
	return value == nil || value == "" || isEmptyList(value)
}

// secretValues collects the secret strings of the given settings, without
// duplicates.
func secretValues(schema *protocol.SettingsSchema, sources ...map[string]any) []string {
	seen := map[string]struct{}{}
	var values []string
	for _, field := range schemaFields(schema) {
		if field.Type != settingsTypeSecret {
			continue
		}
		for _, source := range sources {
			text, ok := source[field.Key].(string)
			if !ok || text == "" {
				continue
			}
			if _, dup := seen[text]; dup {
				continue
			}
			seen[text] = struct{}{}
			values = append(values, text)
		}
	}
	return values
}

// scrubSettingsTestMessage makes the text of a plugin safe to hand to the
// caller: every secret value is replaced, as it is and in the forms an error
// message usually carries it in, control characters become spaces and the
// text is cut. It cannot recognise a part or another transformation of a
// secret, so a plugin must still never put one into the message.
func scrubSettingsTestMessage(message string, secrets []string) string {
	message = strings.ToValidUTF8(message, "�")

	if variants := secretVariants(secrets); len(variants) > 0 {
		pairs := make([]string, 0, 2*len(variants))
		for _, variant := range variants {
			pairs = append(pairs, variant, scrubbedSecret)
		}
		// One pass, so the replacement text is never scanned itself.
		message = strings.NewReplacer(pairs...).Replace(message)
	}

	message = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, message)
	message = strings.TrimSpace(message)

	if utf8.RuneCountInString(message) > maxSettingsTestMessageRunes {
		runes := []rune(message)
		message = string(runes[:maxSettingsTestMessageRunes-1]) + "…"
	}
	return message
}

// unquoted drops the surrounding quotes of a quoted string literal.
func unquoted(literal string) string {
	if len(literal) < 2 {
		return ""
	}
	return literal[1 : len(literal)-1]
}

// secretVariants lists the forms of the secrets to look for, longest first so
// that a longer form wins over a shorter one it contains.
func secretVariants(secrets []string) []string {
	seen := map[string]struct{}{}
	add := func(variant string) {
		if variant != "" {
			seen[variant] = struct{}{}
		}
	}
	for _, secret := range secrets {
		for _, base := range []string{secret, strings.TrimSpace(secret)} {
			if base == "" {
				continue
			}
			add(base)
			add(url.QueryEscape(base))
			add(url.PathEscape(base))
			raw := []byte(base)
			add(base64.StdEncoding.EncodeToString(raw))
			add(base64.RawStdEncoding.EncodeToString(raw))
			add(base64.URLEncoding.EncodeToString(raw))
			add(base64.RawURLEncoding.EncodeToString(raw))
			add(unquoted(strconv.Quote(base)))
			if encoded, err := json.Marshal(base); err == nil {
				add(unquoted(string(encoded)))
			}
		}
	}

	variants := make([]string, 0, len(seen))
	for variant := range seen {
		variants = append(variants, variant)
	}
	sort.Slice(variants, func(i, j int) bool {
		if len(variants[i]) != len(variants[j]) {
			return len(variants[i]) > len(variants[j])
		}
		return variants[i] < variants[j]
	})
	return variants
}
