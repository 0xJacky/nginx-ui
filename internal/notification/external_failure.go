package notification

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/0xJacky/Nginx-UI/internal/redact"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/uozi-tech/cosy"
)

const (
	// hiddenFailureReason replaces a reason that cannot be made safe to log.
	hiddenFailureReason = "the reason is not logged because it may contain a credential"
	// hiddenTestReason does the same for the error of a test message.
	hiddenTestReason = "the reason is hidden because it may contain a credential"
	// maxFailureReason limits the characters of a logged reason, which can be
	// the whole answer of a service.
	maxFailureReason = 500
)

var (
	// plainNotifierFields lists the fields of the built-in notifiers that hold
	// no credential. Every other field is taken for one.
	plainNotifierFields = map[string][]string{
		"email":      {"host", "port", "from", "to", "ssl", "encryption", "html"},
		"gotify":     {"priority"},
		"mattermost": {"username"},
		"ntfy":       {"priority", "tags"},
		"opush":      {"group"},
		"telegram":   {"chat_id", "message_thread_id"},
	}
	// numericNotifierFields are plain only as a number: something else in them
	// can be a credential that was entered in the wrong field.
	numericNotifierFields = []string{"port", "priority", "chat_id", "message_thread_id"}
	// urlNotifierFields lists the fields of the built-in notifiers that hold an
	// address, which can lack its scheme.
	urlNotifierFields = []string{
		"url", "server_url", "webhook_url", "workflow_webhook_url", "push_url", "http_proxy", "click", "domain",
	}
)

// describeChannel names a record so that two channels of a type can be told
// apart.
func describeChannel(record *model.ExternalNotify) string {
	channel := strconv.Quote(record.Type)
	if description := strings.TrimSpace(record.Description); description != "" {
		channel += " " + strconv.Quote(redactFailure(record, description, "[description hidden]"))
	}
	return fmt.Sprintf("%s (ID %d)", channel, record.ID)
}

// failureReason returns the text of a delivery error without the credentials
// of the record. Errors of HTTP clients quote the URL of the request, and
// services repeat what they were sent. The credentials of the earlier records
// are removed as well.
func failureReason(record *model.ExternalNotify, err error, earlier ...*model.ExternalNotify) (reason string) {
	defer func() {
		// The error comes from any library or plugin, and so does its Error method.
		if recover() != nil {
			reason = hiddenFailureReason
		}
	}()
	if errors.Is(err, ErrNotifierNotFound) {
		// It repeats nothing of the record.
		return err.Error()
	}
	if coded, ok := err.(*cosy.Error); ok && coded.Scope == errorScope && len(coded.Params) == 2 && slices.Contains(fieldHints, coded.Params[1]) {
		// Nor does the name of a field with a fixed text.
		return err.Error()
	}
	return redactFailure(record, err.Error(), hiddenFailureReason, earlier...)
}

// redactedError is an error whose text went through redactFailure. The error it
// was made of is not kept, since a caller could print it.
type redactedError struct {
	text string
	// shown is the error the API answers with instead of the text.
	shown error
}

func (e *redactedError) Error() string { return e.text }
func (e *redactedError) Unwrap() error { return e.shown }

// testFailure returns the error of a test message, or of a configuration that a
// source rejects, without the credentials of the record and of the earlier
// records. It is written to the log and shown to the user. Of an error with a
// code, the API shows the message and the parameters, so these are redacted one
// by one.
func testFailure(record *model.ExternalNotify, err error, earlier ...*model.ExternalNotify) (safe error) {
	defer func() {
		// The error comes from any library or plugin, and so do its methods.
		if recover() != nil {
			safe = &redactedError{text: hiddenTestReason}
		}
	}()
	if err == nil || err == context.Canceled || err == context.DeadlineExceeded {
		return err
	}
	if redacted, ok := err.(*redactedError); ok {
		// The notifier did it, and knows which links of its text to keep.
		return redacted
	}
	coded, ok := errors.AsType[*cosy.Error](err)
	if !ok {
		return &redactedError{text: redactFailure(record, err.Error(), hiddenTestReason, earlier...)}
	}

	shown := *coded
	if shown.Scope != errorScope {
		// The messages of this package are fixed texts.
		shown.Message = redactFailure(record, shown.Message, hiddenTestReason, earlier...)
	}
	shown.Params = slices.Clone(coded.Params)
	for i, param := range shown.Params {
		// The name of a field of the form is no credential, nor is a fixed text.
		if param != "" && !isFieldName(record, param) && !slices.Contains(fieldHints, param) {
			shown.Params[i] = redactFailure(record, param, hiddenTestReason, earlier...)
		}
	}
	if err.Error() == coded.Error() {
		return &shown
	}
	return &redactedError{text: redactFailure(record, err.Error(), hiddenTestReason, earlier...), shown: &shown}
}

// isFieldName reports whether a text is the name of a field of the record or of
// the form its source declares. The configuration lacks a field left empty.
func isFieldName(record *model.ExternalNotify, text string) bool {
	if _, ok := record.Config[text]; ok {
		return true
	}
	return slices.ContainsFunc(sourceFields(record.Type), func(field ExternalNotifierField) bool { return field.Key == text })
}

// redactFailure removes the credentials of a record, and of the earlier records,
// from a text. It returns hidden when one is left in any encoding, or when
// anything goes wrong.
func redactFailure(record *model.ExternalNotify, text, hidden string, earlier ...*model.ExternalNotify) (redacted string) {
	defer func() {
		// A plugin source is asked for its fields.
		if recover() != nil {
			redacted = hidden
		}
	}()
	secrets := []redact.Secrets{notifierSecrets(record)}
	for _, other := range earlier {
		secrets = append(secrets, notifierSecrets(other))
	}
	return redact.Join(secrets...).Text(text, hidden, maxFailureReason)
}

// notifierSecrets returns the configured values of a record that must not be
// logged, and its addresses. An address counts by its parts, since its host
// tells which service failed.
func notifierSecrets(record *model.ExternalNotify) (secrets redact.Secrets) {
	_, builtin := builtinHandler(record.Type)
	var fields []ExternalNotifierField
	if !builtin {
		fields = sourceFields(record.Type)
	}

	for key, value := range record.Config {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}

		// A field a plugin does not list, or that is marked, is a credential. The
		// text of another one is no more than suspicious.
		isAddress, isCredential := slices.Contains(urlNotifierFields, key), true
		if builtin {
			// A user name can be a key, but a word like "me" is not.
			if isPlainField(record.Type, key, value) || key == "username" && !redact.IsKeyLike(value) {
				continue
			}
		} else {
			isAddress = strings.Contains(value, "://")
			if i := slices.IndexFunc(fields, func(field ExternalNotifierField) bool { return field.Key == key }); i >= 0 && !fields[i].Secret {
				isCredential = false
				// A word like "text" is a part of many reasons.
				if !redact.IsKeyLike(value) || isTypedValue(fields[i].Type, value) {
					continue
				}
			}
		}

		if builtin && record.Type == "lark_custom" && key == "domain" {
			// The errors name the service this way when the scheme was left out.
			if service, err := larkServiceURL(value); err == nil {
				value = service
			}
		}
		secrets.Add(redact.Value{
			Key: key, Text: value, IsCredential: isCredential, IsAddress: isAddress, ShowsHost: builtin || !isCredential,
			IsLoginName: key == "username" || builtin && key == "email",
		})
	}
	secrets.AddLogin(record.Config["username"], record.Config["password"])
	return secrets
}

// isTypedValue reports whether a value of a plugin is the number or the switch
// its field asks for.
func isTypedValue(fieldType, value string) bool {
	var err error
	switch fieldType {
	case "number":
		_, err = strconv.ParseFloat(value, 64)
	case "bool":
		_, err = strconv.ParseBool(value)
	default:
		return false
	}
	return err == nil
}

func isPlainField(notifierType, key, value string) bool {
	if !slices.Contains(plainNotifierFields[notifierType], key) {
		return false
	}
	switch {
	case slices.Contains(numericNotifierFields, key):
		_, err := strconv.ParseInt(value, 10, 64)
		return err == nil
	case key == "host":
		ip, err := netip.ParseAddr(value)
		return err == nil && ip.Zone() == "" || redact.IsHost(value)
	}
	return true
}
