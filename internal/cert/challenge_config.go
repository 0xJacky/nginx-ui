package cert

import (
	"encoding/json"

	"github.com/0xJacky/Nginx-UI/settings"
)

// MaskChallengeConfig returns a copy of config for a caller that may only
// read. The plugin that implements the challenge picks the names of its
// options, so nothing tells which of them hold a credential. Only the id of the
// chosen DNS credential and booleans keep their value; every other value,
// nested ones included, becomes the shared placeholder. The keys stay.
func MaskChallengeConfig(config map[string]any) map[string]any {
	if config == nil {
		return nil
	}
	masked := maskChallengeObject(config)
	switch id := config[ChallengeConfigCredentialID].(type) {
	case string, float64, json.Number:
		masked[ChallengeConfigCredentialID] = id
	}
	return masked
}

func maskChallengeObject(object map[string]any) map[string]any {
	masked := make(map[string]any, len(object))
	for key, value := range object {
		masked[key] = maskChallengeValue(value)
	}
	return masked
}

func maskChallengeValue(value any) any {
	switch typed := value.(type) {
	case bool:
		return typed
	case map[string]any:
		return maskChallengeObject(typed)
	case []any:
		masked := make([]any, len(typed))
		for i, item := range typed {
			masked[i] = maskChallengeValue(item)
		}
		return masked
	default:
		return settings.RedactedSensitiveValue
	}
}

// ValidateChallengeConfig refuses options that hold the placeholder of
// MaskChallengeConfig. Storing it would replace the real value.
func ValidateChallengeConfig(config map[string]any) error {
	if holdsMaskedValue(config) {
		return ErrChallengeConfigMasked
	}
	return nil
}

func holdsMaskedValue(value any) bool {
	switch typed := value.(type) {
	case string:
		return typed == settings.RedactedSensitiveValue
	case map[string]any:
		for _, item := range typed {
			if holdsMaskedValue(item) {
				return true
			}
		}
	case []any:
		for _, item := range typed {
			if holdsMaskedValue(item) {
				return true
			}
		}
	}
	return false
}
