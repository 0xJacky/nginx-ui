package plugin

import (
	"encoding/json"

	"github.com/0xJacky/Nginx-UI/internal/plugin/jsonrpc"
	"github.com/0xJacky/Nginx-UI/internal/plugin/protocol"
	"github.com/0xJacky/Nginx-UI/internal/redact"
)

// hiddenMessage replaces a message that cannot be made safe to show.
const hiddenMessage = "the message is hidden because it may contain a credential"

// settingsRedactor removes the secrets in the settings of a plugin from what
// the plugin says. Its messages are logged, stored and shown to people who
// cannot read the settings.
type settingsRedactor struct {
	secrets redact.Secrets
}

// newSettingsRedactor covers every given version of the settings.
func newSettingsRedactor(manifest *protocol.Manifest, versions ...map[string]any) settingsRedactor {
	var fields []redact.Field
	if manifest != nil {
		for _, field := range schemaFields(manifest.SettingsSchema) {
			fields = append(fields, redact.Field{Key: field.Key, Secret: field.Type == settingsTypeSecret})
		}
	}
	var secrets redact.Secrets
	for _, settings := range versions {
		values := make(map[string]string, len(settings))
		for key, value := range settings {
			switch value := value.(type) {
			case string:
				values[key] = value
			case []any, []string, map[string]any:
				if encoded, err := json.Marshal(value); err == nil {
					values[key] = string(encoded)
				}
			}
		}
		secrets = redact.Join(secrets, redact.OfConfig(fields, values))
	}
	return settingsRedactor{secrets: secrets}
}

func (r settingsRedactor) text(message string) string {
	return r.secrets.Cut(message, hiddenMessage)
}

// error returns an error of the plugin with a safe message. Its code stays, and
// so does any error of the host.
func (r settingsRedactor) error(err error) error {
	perr, ok := jsonrpc.AsProtocolError(err)
	if !ok {
		return err
	}
	safe := *perr
	safe.Message = r.text(perr.Message)
	if encoded, encodeErr := json.Marshal(perr.Data); encodeErr != nil || r.text(string(encoded)) != string(encoded) {
		safe.Data = nil
	}
	return &safe
}
