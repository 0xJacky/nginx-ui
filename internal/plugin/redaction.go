package plugin

import (
	"encoding/json"
	"errors"
	"maps"

	"github.com/0xJacky/Nginx-UI/internal/plugin/grpcbridge"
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

func newSettingsRedactor(manifest *protocol.Manifest, settings map[string]any) settingsRedactor {
	var fields []redact.Field
	if manifest != nil {
		for _, field := range schemaFields(manifest.SettingsSchema) {
			fields = append(fields, redact.Field{Key: field.Key, Secret: field.Type == settingsTypeSecret})
		}
	}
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
	return settingsRedactor{secrets: redact.OfConfig(fields, values)}
}

// add covers another version of the settings as well.
func (r settingsRedactor) add(other settingsRedactor) settingsRedactor {
	return settingsRedactor{secrets: redact.Join(r.secrets, other.secrets)}
}

func (r settingsRedactor) text(message string) string {
	return r.secrets.Cut(message, hiddenMessage)
}

// error returns an error of the plugin with a safe message. Its code stays, and
// so does any error of the host. more are the secrets of the call itself.
func (r settingsRedactor) error(err error, more ...redact.Secrets) error {
	perr, ok := jsonrpc.AsProtocolError(err)
	if !ok {
		if errors.Is(err, grpcbridge.ErrUnavailable) {
			// It can quote a status the plugin sent.
			if text := err.Error(); redact.Join(append(more, r.secrets)...).Cut(text, hiddenMessage) != text {
				return grpcbridge.ErrUnavailable
			}
		}
		return err
	}
	safe := *perr
	safe.Message = redact.Join(append(more, r.secrets)...).Cut(perr.Message, hiddenMessage)
	if data, isMap := perr.Data.(map[string]any); isMap {
		// The name of the field stays when it is not in question itself.
		data = maps.Clone(data)
		maps.DeleteFunc(data, func(_ string, value any) bool { return !r.isClean(value) })
		safe.Data = data
	} else if !r.isClean(perr.Data) {
		safe.Data = nil
	}
	return &safe
}

func (r settingsRedactor) isClean(data any) bool {
	encoded, err := json.Marshal(data)
	return err == nil && r.text(string(encoded)) == string(encoded)
}
