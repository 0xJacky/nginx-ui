package capability

import (
	"regexp"
	"slices"

	"github.com/0xJacky/Nginx-UI/internal/plugin/jsonrpc"
	"github.com/0xJacky/Nginx-UI/internal/plugin/protocol"
	"github.com/0xJacky/Nginx-UI/internal/redact"
	"github.com/0xJacky/Nginx-UI/settings"
)

const (
	// hiddenMessage replaces a message that cannot be made safe to show.
	hiddenMessage = "the message is hidden because it may contain a credential"
	// maxMessage limits the characters of a message, which can be the whole
	// answer of a service.
	maxMessage = 4000
)

// privateKey matches a private key, also one whose line breaks are escaped or
// whose end is cut off.
var privateKey = regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----.*?(?:-----END [A-Z0-9 ]*PRIVATE KEY-----|$)`)

// redactor removes the secrets a call hands to a plugin from what the plugin
// answers. Its messages are logged, stored and shown to people who cannot read
// the configuration.
type redactor struct {
	fields  []redact.Field
	config  map[string]string
	secrets redact.Secrets
}

func newRedactor(fields []redact.Field, config map[string]string) redactor {
	return redactor{fields: fields, config: config, secrets: redact.OfConfig(fields, config)}
}

// formRedactor is the redactor of a configuration form.
func formRedactor(schema *protocol.ConfigurationSchema, config map[string]string) redactor {
	var fields []redact.Field
	for _, field := range configurationFields(schema) {
		fields = append(fields, redact.Field{Key: field.Key, Secret: field.Secret})
	}
	return newRedactor(fields, config)
}

// credentialRedactor is the redactor of a DNS credential.
func credentialRedactor(form *protocol.DNS01ProviderForm, config map[string]string) redactor {
	var fields []redact.Field
	if form != nil {
		for _, field := range form.Fields {
			fields = append(fields, redact.Field{Key: field.Key, Secret: field.Secret})
		}
		for _, method := range form.Methods {
			// The values the manifest sets are public.
			for key := range method.Values {
				fields = append(fields, redact.Field{Key: key})
			}
		}
	}
	return newRedactor(fields, config)
}

// text returns a message the plugin sent through caller without the secrets.
func (r redactor) text(caller jsonrpc.Caller, message string) string {
	if message == "" {
		return ""
	}
	// The errors of a real plugin went through this already, its results did not.
	if plugin, ok := caller.(interface{ RedactSettings(message string) string }); ok {
		message = plugin.RedactSettings(message)
	}
	message = privateKey.ReplaceAllLiteralString(message, settings.RedactedSensitiveValue)
	return r.secrets.Text(message, hiddenMessage, maxMessage)
}

// error returns an error the plugin answered with a safe message. Its code
// stays, and so does any error of the host.
func (r redactor) error(caller jsonrpc.Caller, err error) error {
	perr, ok := jsonrpc.AsProtocolError(err)
	if !ok {
		return err
	}
	safe := &protocol.Error{Code: perr.Code, Message: r.text(caller, perr.Message)}
	if field, _, invalid := invalidConfigField(perr); invalid && field != "" {
		_, configured := r.config[field]
		if !configured && !slices.ContainsFunc(r.fields, func(declared redact.Field) bool { return declared.Key == field }) {
			// Only the name of a real field is no secret for sure.
			field = r.text(caller, field)
		}
		safe.Data = protocol.InvalidConfigData{Field: field}
	}
	return safe
}
