package plugin

// This file holds the rule that binds a stored secret to the settings that
// decide where the plugin sends it (settings_schema.settings[].bound_to).
//
// A settings form only holds the redaction placeholder of a stored secret,
// and the placeholder tells the host to keep the stored value. Without this
// rule a caller could change the destination of a secret, a URL for example,
// while keeping the stored secret, and the plugin would send the secret to
// the new destination.
//
// A test applies the rule to every other setting unless bound_to narrows it,
// so a plugin that declares nothing is safe by default. A save applies it
// only to the settings bound_to lists, so saving is unchanged for every
// plugin that declares nothing.

import (
	"encoding/json"
	"slices"

	"github.com/0xJacky/Nginx-UI/internal/plugin/protocol"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/uozi-tech/cosy"
)

// checkTestSecretBindings refuses a settings test that would use a stored
// secret together with a changed setting the secret is bound to: the
// settings its bound_to lists, or every other setting when the list is
// empty.
func checkTestSecretBindings(schema *protocol.SettingsSchema, submitted, candidate, stored map[string]any) error {
	return checkSecretBindings(schema, submitted, candidate, stored, true)
}

// checkSaveSecretBindings refuses a save that would keep a stored secret
// while one of the settings its bound_to lists changes. A secret without
// bound_to is not checked.
func checkSaveSecretBindings(schema *protocol.SettingsSchema, submitted, candidate, stored map[string]any) error {
	return checkSecretBindings(schema, submitted, candidate, stored, false)
}

// checkSecretBindings is the rule of both checks. submitted is what the
// caller sent, candidate is its normalized form and stored is what the
// database holds. bindAllByDefault binds a secret without bound_to to every
// other setting; otherwise such a secret is not bound at all.
func checkSecretBindings(schema *protocol.SettingsSchema, submitted, candidate, stored map[string]any, bindAllByDefault bool) error {
	fields := schemaFields(schema)
	for _, secret := range fields {
		if secret.Type != settingsTypeSecret || isEmptySetting(stored[secret.Key]) {
			continue
		}
		if len(secret.BoundTo) == 0 && !bindAllByDefault {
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

// settingChanged reports whether the candidate value of a setting differs
// from the saved one.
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
		// Never equal to anything, so the secret is not kept.
		return "\x00unencodable"
	}
	return string(encoded)
}

// isEmptySetting reports whether a value is missing, an empty string or an
// empty list.
func isEmptySetting(value any) bool {
	return value == nil || value == "" || isEmptyList(value)
}
