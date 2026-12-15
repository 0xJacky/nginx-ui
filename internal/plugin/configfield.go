package plugin

import (
	"encoding/json"
	"strings"

	"github.com/0xJacky/Nginx-UI/internal/plugin/protocol"
)

// ConfigurationValueMissing reports whether a capability entry form value
// leaves a field unfilled. A blank value is missing whatever the type. A list
// value is a JSON array of strings, and it is missing when it holds no non-blank
// string: "", "[]", null and arrays of blank strings all count as unfilled. A
// value that does not parse as a list is left to the plugin, which owns the
// shape errors of the values it declared.
func ConfigurationValueMissing(fieldType, value string) bool {
	if strings.TrimSpace(value) == "" {
		return true
	}
	if fieldType != protocol.ConfigurationFieldList {
		return false
	}
	var items []any
	if err := json.Unmarshal([]byte(value), &items); err != nil {
		return false
	}
	for _, item := range items {
		if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
			return false
		}
	}
	return true
}
