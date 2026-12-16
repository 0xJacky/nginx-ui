package deploy

import (
	"encoding/json"
	"maps"
	"sort"

	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
)

// DecodeConfigSecretKeys decodes the metadata a target records of the keys
// whose stored value was secret, or of unknown sensitivity, when Config was
// last saved. An empty raw value means no save recorded the keys, so every
// stored value is unknown. A malformed value or a JSON null fails closed the
// same way rather than exposing a value.
func DecodeConfigSecretKeys(raw string) ([]string, bool) {
	if raw == "" {
		return nil, false
	}
	var keys []string
	if err := json.Unmarshal([]byte(raw), &keys); err != nil {
		return nil, false
	}
	if keys == nil {
		// JSON null unmarshals into a nil slice without an error.
		return nil, false
	}
	return keys, true
}

// EncodeConfigSecretKeys returns the metadata value of a key list. The result
// is always a non-empty JSON array, sorted and deduplicated; "[]" records that
// no stored value is secret.
func EncodeConfigSecretKeys(keys []string) string {
	set := make(map[string]struct{}, len(keys))
	for _, key := range keys {
		set[key] = struct{}{}
	}
	sorted := make([]string, 0, len(set))
	for key := range set {
		sorted = append(sorted, key)
	}
	sort.Strings(sorted)
	if len(sorted) == 0 {
		return "[]"
	}
	encoded, err := json.Marshal(sorted)
	if err != nil {
		return "[]"
	}
	return string(encoded)
}

// ConfigSecretKeysOf returns the keys a save must record as secret: every
// non-empty value whose current served declaration is not non-secret. A key of
// an unserved kind, a key the kind does not declare and a declared secret
// field all stay unknown or hidden, so only a served non-secret declaration
// lets a value read as stored.
func ConfigSecretKeysOf(kind string, config map[string]string) []string {
	offered, served := KindOf(kind)
	declared := make(map[string]KindField, len(offered.Fields))
	for _, field := range offered.Fields {
		declared[field.Key] = field
	}

	keys := make([]string, 0, len(config))
	for key, value := range config {
		if value == "" {
			continue
		}
		field, isDeclared := declared[key]
		if !served || !isDeclared || field.Secret {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	return keys
}

// storedValueMasked reports whether a read must hide a stored value. An empty
// value never hides. Without recorded metadata every non-empty value is
// unknown and hides. A recorded key hides even when the current declaration
// stopped calling it secret, so a value that was a credential at save time
// never becomes readable. An unserved kind, an undeclared key and a currently
// secret field hide too. Only a recorded, served, declared non-secret value
// stays readable.
func storedValueMasked(kind string, secretKeys map[string]struct{}, recorded bool, key, value string) bool {
	if value == "" {
		return false
	}
	if !recorded {
		return true
	}
	if _, ok := secretKeys[key]; ok {
		return true
	}
	offered, served := KindOf(kind)
	if !served {
		return true
	}
	for _, field := range offered.Fields {
		if field.Key == key {
			return field.Secret
		}
	}
	return true
}

// RedactTargetConfig returns the configuration of a target as a read may
// return it. A stored value shows only when a previous save recorded the key
// as non-secret and the current form still declares it non-secret; every other
// non-empty value is the redaction placeholder. Empty values stay empty.
func RedactTargetConfig(target *model.CertDeployTarget) map[string]string {
	if target == nil || target.Config == nil {
		return nil
	}
	secretKeys, recorded := DecodeConfigSecretKeys(target.ConfigSecretKeys)
	return RedactConfig(target.Kind, target.Config, secretKeys, recorded)
}

// RedactConfig returns a copy of a target configuration that a read may
// return. secretKeys and recorded come from the target metadata; see
// storedValueMasked for the rules.
func RedactConfig(kind string, config map[string]string, secretKeys []string, recorded bool) map[string]string {
	if config == nil {
		return nil
	}

	set := make(map[string]struct{}, len(secretKeys))
	for _, key := range secretKeys {
		set[key] = struct{}{}
	}

	redacted := make(map[string]string, len(config))
	for key, value := range config {
		if storedValueMasked(kind, set, recorded, key, value) {
			redacted[key] = settings.RedactedSensitiveValue
			continue
		}
		redacted[key] = value
	}
	return redacted
}

// RedactedConfigField returns the first key, in key order, whose value is the
// redaction placeholder.
func RedactedConfigField(config map[string]string) (string, bool) {
	keys := make([]string, 0, len(config))
	for key, value := range config {
		if value == settings.RedactedSensitiveValue {
			keys = append(keys, key)
		}
	}
	if len(keys) == 0 {
		return "", false
	}
	sort.Strings(keys)
	return keys[0], true
}

// ConfigRestoreConflictReason names the structural problem that keeps a
// submitted configuration from being resolved against a stored target.
type ConfigRestoreConflictReason int

const (
	// RestoreConflictKindChanged reports that the update names another kind,
	// so no submitted placeholder stands for a value of the stored kind.
	RestoreConflictKindChanged ConfigRestoreConflictReason = iota + 1
	// RestoreConflictKindUnavailable reports that no source serves the stored
	// kind right now, so the stored form cannot be checked, and a placeholder
	// cannot stand for a declared secret.
	RestoreConflictKindUnavailable
	// RestoreConflictKeyMismatch reports that the submission omits a stored
	// value a read masked. The result would silently delete the credential
	// instead of resolving its placeholder or clearing it explicitly, so the
	// omission is refused.
	RestoreConflictKeyMismatch
	// RestoreConflictUndeclaredField reports a submitted key the served kind
	// does not declare and the stored configuration does not carry.
	RestoreConflictUndeclaredField
	// RestoreConflictPlaceholderInvalid reports a redaction placeholder the
	// stored configuration cannot resolve: a placeholder on a field the
	// submission adds, or on a field whose stored value is not hidden.
	RestoreConflictPlaceholderInvalid
)

// ConfigRestoreConflict explains why a submitted configuration cannot be
// resolved against a stored target.
type ConfigRestoreConflict struct {
	// Reason is the structural problem.
	Reason ConfigRestoreConflictReason
	// Placeholder is the first placeholder key, in key order. Empty when the
	// submission carries none, which a same-kind submission may do: its
	// presence checks still run.
	Placeholder string
	// Field names the offending key. Empty when the reason names no key.
	Field string
	// Kind names the update kind when it differs from the stored one.
	Kind string
}

// RestoreRedactedConfig resolves a submitted configuration against the stored
// values of a target and returns the configuration to save with the keys the
// save must record as secret.
//
// A placeholder from a redacted read may stand only for a stored value a read
// masked; it resolves to the stored plaintext, which stays recorded as secret.
// A key present with an empty string is an explicit clear: the key is deleted
// but the empty value of a field the form adds is a no-op. Every other
// submitted value is used as typed.
//
// A same-kind submission is always checked key by key, with or without a
// placeholder, so it cannot silently drop a masked stored value or add a key
// the kind does not declare. The result starts from the stored values and
// applies the submission:
//
//   - A key only the submission carries is added when the kind declares it and
//     the value is not a placeholder. A placeholder there has no stored value
//     to resolve, and an undeclared key is rejected.
//   - A key only the stored configuration carries is dropped when its value
//     was readable, empty or undeclared (legacy cleanup). A declared masked
//     non-empty value that the submission omits is rejected instead, because
//     an editor echoes the placeholder for every masked value, so an omission
//     would silently delete a stored credential.
//   - A key both carry follows the overlay rules below.
//
// A kind change without a placeholder is used as sent, because it carries the
// full values of the new kind; with a placeholder it is rejected. An explicit
// clear inside a kind change deletes the key, as it does for a same-kind
// submission, so a cleared field stores no key. A typed
// value for a key the kind does not declare and a placeholder on a value a
// read did not mask are rejected without comparing the submitted value with
// the stored one, so the answer cannot confirm a guess. An echoed placeholder
// for a key the stored configuration carries and the kind does not declare is
// the echo of a redacted read, not a guess: it keeps the stored value.
func RestoreRedactedConfig(originKind, updateKind string, originSecretKeys []string, originRecorded bool, stored, submitted map[string]string) (map[string]string, []string, *ConfigRestoreConflict) {
	placeholder, carries := RedactedConfigField(submitted)

	if updateKind != originKind {
		if !carries {
			// A kind change without a placeholder carries the full values of
			// the new kind, so there is no stored form to resolve against.
			// An explicit clear is a key present with an empty string: it
			// deletes the key instead of storing an empty value.
			cleared := maps.Clone(submitted)
			for key, value := range cleared {
				if value == "" {
					delete(cleared, key)
				}
			}
			return cleared, ConfigSecretKeysOf(updateKind, cleared), nil
		}
		return nil, nil, &ConfigRestoreConflict{
			Reason:      RestoreConflictKindChanged,
			Placeholder: placeholder,
			Kind:        updateKind,
		}
	}

	offered, served := KindOf(originKind)
	if !served {
		return nil, nil, &ConfigRestoreConflict{
			Reason:      RestoreConflictKindUnavailable,
			Placeholder: placeholder,
			Kind:        originKind,
		}
	}

	originSet := make(map[string]struct{}, len(originSecretKeys))
	for _, key := range originSecretKeys {
		originSet[key] = struct{}{}
	}
	declared := make(map[string]KindField, len(offered.Fields))
	for _, field := range offered.Fields {
		declared[field.Key] = field
	}

	restored := maps.Clone(stored)
	if restored == nil {
		restored = make(map[string]string)
	}

	secretKeys := make([]string, 0, len(stored))
	markSecret := func(key string) {
		if restored[key] != "" {
			secretKeys = append(secretKeys, key)
		}
	}

	for _, key := range sortedUnionKeys(stored, submitted) {
		submittedValue, inSubmitted := submitted[key]
		storedValue, inStored := stored[key]
		field, isDeclared := declared[key]

		switch {
		case inSubmitted && submittedValue == "":
			// An explicit clear keeps the key present with an empty string so
			// the host can tell it apart from an untouched echo. It is
			// accepted for any key, declared or not, stored or not.
			delete(restored, key)
		case !inSubmitted:
			// The form left the key out. An undeclared stored key is legacy
			// baggage the form does not render, so an omission drops it. A
			// readable or empty stored value is dropped too: the form cleared
			// it. A declared value a read masked must be echoed or cleared
			// explicitly, since an omission would delete it silently.
			if inStored && isDeclared && storedValueMasked(originKind, originSet, originRecorded, key, storedValue) {
				return nil, nil, &ConfigRestoreConflict{
					Reason:      RestoreConflictKeyMismatch,
					Placeholder: placeholder,
					Field:       key,
				}
			}
			delete(restored, key)
		case !inStored:
			// The form added the key. There is no stored value a placeholder
			// could resolve against, and an undeclared key may not carry a
			// submitted value.
			if !isDeclared {
				return nil, nil, &ConfigRestoreConflict{
					Reason:      RestoreConflictUndeclaredField,
					Placeholder: placeholder,
					Field:       key,
				}
			}
			if submittedValue == settings.RedactedSensitiveValue {
				return nil, nil, &ConfigRestoreConflict{
					Reason:      RestoreConflictPlaceholderInvalid,
					Placeholder: placeholder,
					Field:       key,
				}
			}
			restored[key] = submittedValue
			if field.Secret {
				markSecret(key)
			}
		default:
			// Both carry the key, so the stored value may stand behind a
			// placeholder.
			if submittedValue == settings.RedactedSensitiveValue {
				switch {
				case storedValue == "":
					// A placeholder over an empty stored value is a no-op; an
					// empty value never hides and never records a key.
				case storedValueMasked(originKind, originSet, originRecorded, key, storedValue):
					// Keep the cloned stored plaintext and record it secret:
					// the editor did not replace the credential.
					markSecret(key)
				default:
					// A read returned this value readable, so a placeholder
					// over it is not an echo of the stored form.
					return nil, nil, &ConfigRestoreConflict{
						Reason:      RestoreConflictPlaceholderInvalid,
						Placeholder: placeholder,
						Field:       key,
					}
				}
				continue
			}
			if !isDeclared {
				// Never compare a typed unknown value with the stored one: the
				// difference would tell the caller whether a guess is right.
				return nil, nil, &ConfigRestoreConflict{
					Reason:      RestoreConflictUndeclaredField,
					Placeholder: placeholder,
					Field:       key,
				}
			}
			restored[key] = submittedValue
			if field.Secret {
				markSecret(key)
			}
		}
	}
	if len(secretKeys) == 0 {
		return restored, nil, nil
	}
	return restored, secretKeys, nil
}

func sortedUnionKeys(first, second map[string]string) []string {
	set := make(map[string]struct{}, len(first)+len(second))
	for key := range first {
		set[key] = struct{}{}
	}
	for key := range second {
		set[key] = struct{}{}
	}
	keys := make([]string, 0, len(set))
	for key := range set {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
