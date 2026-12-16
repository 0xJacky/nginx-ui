package plugin

import (
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/plugin/protocol"
	"github.com/stretchr/testify/assert"
)

func TestConfigurationValueMissing(t *testing.T) {
	tests := []struct {
		name      string
		fieldType string
		value     string
		want      bool
	}{
		{"empty text", protocol.ConfigurationFieldText, "", true},
		{"blank text", protocol.ConfigurationFieldText, " ", true},
		{"text", protocol.ConfigurationFieldText, "a", false},
		{"false text", protocol.ConfigurationFieldText, "false", false},
		{"zero text", protocol.ConfigurationFieldText, "0", false},
		{"braces text", protocol.ConfigurationFieldText, "{}", false},
		{"empty list value", protocol.ConfigurationFieldList, "", true},
		{"blank list value", protocol.ConfigurationFieldList, " ", true},
		{"empty array", protocol.ConfigurationFieldList, "[]", true},
		{"one blank item", protocol.ConfigurationFieldList, `[""]`, true},
		{"space item", protocol.ConfigurationFieldList, `[" "]`, true},
		{"blank item beside text", protocol.ConfigurationFieldList, `["a",""]`, false},
		{"one item", protocol.ConfigurationFieldList, `["a"]`, false},
		{"null", protocol.ConfigurationFieldList, "null", true},
		{"number item", protocol.ConfigurationFieldList, `[1]`, true},
		{"malformed list", protocol.ConfigurationFieldList, "abc", false},
		{"object list", protocol.ConfigurationFieldList, "{}", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, ConfigurationValueMissing(tc.fieldType, tc.value))
		})
	}
}
