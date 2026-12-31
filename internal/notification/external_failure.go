package notification

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"

	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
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
	// maxCheckedReason is the size of a text that is still searched for
	// credentials.
	maxCheckedReason = 256 << 10
	// minReplacedSecret is the shortest secret that is cut out of a reason.
	// Cutting out a shorter one would tell where it is, so it hides the reason.
	minReplacedSecret = 4
	// minPartSecret is the length from which a part of a configured value, such
	// as the path of a URL, counts as a key of its own. Shorter ones are words
	// like "hooks", unless they have a digit or mixed case.
	minPartSecret = 8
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

	// templateNotifierFields hold the text of a message. Their words are no keys.
	templateNotifierFields = []string{"html_template", "message_body"}

	failureURL     = regexp.MustCompile(`[A-Za-z][A-Za-z0-9+.-]*://[^\s"]+`)
	failureHost    = regexp.MustCompile(`^(?:[A-Za-z0-9._-]+|\[[0-9A-Fa-f:.]+\])(?::[0-9]{1,5})?$`)
	base64Text     = regexp.MustCompile(`[A-Za-z0-9+/_-]{8,}`)
	percentEscape  = regexp.MustCompile(`%[0-9A-Fa-f]{2}`)
	hostScheme     = regexp.MustCompile(`^(?i:https?|socks[45]h?|wss?)$`)
	unicodeEscape  = regexp.MustCompile(`(?:\\[uU][0-9A-Fa-f]{4})+`)
	byteEscape     = regexp.MustCompile(`\\x[0-9A-Fa-f]{2}`)
	runeEscape     = regexp.MustCompile(`\\U00[0-9A-Fa-f]{6}`)
	backslashQuote = regexp.MustCompile(`\\([^A-Za-z0-9])`)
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
	if len(text) > maxCheckedReason {
		return hidden
	}
	secrets, addresses := notifierSecrets(record)
	for _, other := range earlier {
		otherSecrets, otherAddresses := notifierSecrets(other)
		secrets = append(secrets, otherSecrets...)
		addresses = append(addresses, otherAddresses...)
	}

	// The secrets go first and are all looked up in the original text. Any other
	// change could cut one in two, and the rest would not be recognized.
	text, ok := cutSecrets(text, secrets, addresses)
	if !ok {
		return hidden
	}
	text = internalmcp.RedactAddressesInText(text)
	text = failureURL.ReplaceAllStringFunc(text, shortenFailureURL)
	text = strings.Join(strings.FieldsFunc(text, func(r rune) bool {
		return unicode.IsSpace(r) || !unicode.IsPrint(r)
	}), " ")

	views := decodedViews(text)
	if text == "" || slices.ContainsFunc(secrets, func(secret string) bool { return containsSecret(views, secret) }) {
		return hidden
	}
	if runes := []rune(text); len(runes) > maxFailureReason {
		text = string(runes[:maxFailureReason]) + "..."
	}
	return text
}

// shortenFailureURL keeps the scheme and the host of a URL. The path and the
// query of a webhook are its credential.
func shortenFailureURL(match string) string {
	address := strings.TrimRight(match, `.,:;)]}>'\`)
	parsed, err := url.Parse(address)
	if err != nil || parsed.User != nil || !failureHost.MatchString(parsed.Host) {
		return settings.RedactedSensitiveValue
	}
	return parsed.Scheme + "://" + parsed.Host + match[len(address):]
}

// shortenFailureAddress returns the part of a configured address that may be
// logged. The path is the credential of a webhook. A slash at the end stays,
// because a notifier appends the path of its API right behind it.
func shortenFailureAddress(address string) string {
	short := internalmcp.RedactAddress(address)
	if short == address {
		short = shortenFailureURL(address)
	}
	if strings.HasSuffix(address, "/") && !strings.HasSuffix(short, "/") {
		short += "/"
	}
	return short
}

// notifierSecrets returns the configured values of a record that must not be
// logged, and its addresses. An address counts by its parts, since its host
// tells which service failed.
func notifierSecrets(record *model.ExternalNotify) (secrets, addresses []string) {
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
			if isPlainField(record.Type, key, value) || key == "username" && !isKeyLike(value) {
				continue
			}
		} else {
			isAddress = strings.Contains(value, "://")
			if i := slices.IndexFunc(fields, func(field ExternalNotifierField) bool { return field.Key == key }); i >= 0 && !fields[i].Secret {
				isCredential = false
				// A word like "text" is a part of many reasons.
				if !isKeyLike(value) || isTypedValue(fields[i].Type, value) {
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
		if isAddress {
			secrets = append(secrets, addressSecrets(value)...)
			if builtin || !isCredential {
				addresses = append(addresses, value)
				if !builtin {
					hosts := addressHosts(value)
					// A host can be the start of a password. addressSecrets tells.
					secrets = append(secrets, slices.DeleteFunc(partSecrets(value, false), func(part string) bool {
						return slices.Contains(hosts, part)
					})...)
				}
				continue
			}
			// The host of a URL like "service://token" is the credential.
			secrets = append(secrets, addressHosts(value)...)
		}
		if !slices.Contains(templateNotifierFields, key) {
			secrets = append(secrets, loginSecrets(value)...)
		}
		secrets = append(secrets, value)
		if trimmed := strings.Trim(value, "/"); trimmed != "" {
			secrets = append(secrets, trimmed)
		}
		switch {
		case slices.Contains(templateNotifierFields, key):
		case isCredential:
			parts := partSecrets(value, true)
			if name, domain, ok := strings.Cut(value, "@"); ok && (key == "username" || builtin && key == "email") && name != "" && domainName.MatchString(domain) {
				// The domain of an email address is often a part of the server name.
				parts = slices.DeleteFunc(parts, func(part string) bool { return part == domain })
			}
			secrets = append(secrets, parts...)
		default:
			// The words of a text are no keys, but it can hold one.
			secrets = append(secrets, partSecrets(value, false)...)
		}
	}

	// The forms in which HTTP and SMTP send a user name with its password.
	if username, password := record.Config["username"], record.Config["password"]; password != "" {
		secrets = append(secrets, username+":"+password, "\x00"+username+"\x00"+password)
	}
	slices.Sort(secrets)
	return slices.Compact(secrets), addresses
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

// partSecrets returns the credentials inside a value: the items of a list, the
// texts of a JSON document, and the parts of a value like "id:key" or of one
// or more URLs. In a value that is not marked as a credential, only what looks
// like a token counts.
func partSecrets(value string, isCredential bool) []string {
	isKey := isTokenLike
	if isCredential {
		isKey = isKeyLike
	}
	var secrets []string
	split := func(text string) {
		for item := range strings.FieldsFuncSeq(text, func(r rune) bool {
			return unicode.IsSpace(r) || strings.ContainsRune(",;", r)
		}) {
			parts := strings.FieldsFunc(item, func(r rune) bool { return strings.ContainsRune(`:/\?&=#@"'()[]{}`, r) })
			if isCredential || !strings.Contains(item, "://") {
				// The host of any other URL tells which service failed.
				parts = append(parts, item)
			}
			for _, part := range parts {
				if !isKey(part) {
					continue
				}
				secrets = append(secrets, part)
				if decoded := unescapePercent(part); decoded != part {
					secrets = append(secrets, decoded)
				}
			}
		}
	}

	var walk func(node any, inList bool)
	walk = func(node any, inList bool) {
		switch node := node.(type) {
		case string:
			if node = strings.TrimSpace(node); inList && node != "" && (isCredential || isKey(node)) {
				secrets = append(secrets, node)
			}
			split(node)
			split(unescapePercent(node))
		case []any:
			for _, child := range node {
				walk(child, inList)
			}
		case map[string]any:
			for key, child := range node {
				// The words of an ntfy action, which are parts of many reasons.
				if key != "action" && key != "method" && key != "label" {
					walk(child, false)
				}
			}
		}
	}
	var document any
	if json.Unmarshal([]byte(value), &document) == nil {
		_, isText := document.(string)
		walk(document, !isText)
		return secrets
	}
	split(value)
	split(unescapePercent(value))
	return secrets
}

// isKeyLike reports whether a part of a value can be a key rather than a word.
func isKeyLike(part string) bool {
	if len(part) >= minPartSecret {
		return true
	}
	return len(part) >= minReplacedSecret && (strings.ContainsFunc(part, unicode.IsDigit) ||
		strings.ContainsFunc(part, unicode.IsLower) && strings.ContainsFunc(part[1:], unicode.IsUpper))
}

// isTokenLike reports whether a part of a value that is not marked as a
// credential looks like one.
func isTokenLike(part string) bool {
	return len(part) >= minPartSecret && strings.ContainsFunc(part, unicode.IsDigit) && strings.ContainsFunc(part, unicode.IsLetter)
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
		return err == nil && ip.Zone() == "" || failureHost.MatchString(value)
	}
	return true
}

// secretForms returns the forms a message can quote a secret in.
func secretForms(secret string) []string {
	quoted := strconv.Quote(secret)
	return []string{
		secret,
		quoted[1 : len(quoted)-1],
		url.PathEscape(secret),
		url.QueryEscape(secret),
		html.EscapeString(secret),
		base64.StdEncoding.EncodeToString([]byte(secret)),
		base64.RawStdEncoding.EncodeToString([]byte(secret)),
		base64.URLEncoding.EncodeToString([]byte(secret)),
		base64.RawURLEncoding.EncodeToString([]byte(secret)),
	}
}

// textSpan is a part of a text to replace.
type textSpan struct {
	start, end  int
	replacement string
}

// cutSecrets replaces the secrets in a text, and shortens the addresses. It
// looks for each of them on its own, because one can be a part of another, and
// reports false when the text has a secret in a form it cannot replace.
func cutSecrets(text string, secrets, addresses []string) (string, bool) {
	find := func(spans []textSpan, form, replacement string) []textSpan {
		for from := 0; form != ""; {
			i := strings.Index(text[from:], form)
			if i < 0 {
				break
			}
			spans = append(spans, textSpan{from + i, from + i + len(form), replacement})
			// The next one can overlap this one.
			from += i + 1
		}
		return spans
	}

	found := make([][]textSpan, len(secrets))
	for i, secret := range secrets {
		if len(secret) < minReplacedSecret {
			continue
		}
		for _, form := range secretForms(secret) {
			found[i] = find(found[i], form, settings.RedactedSensitiveValue)
		}
	}
	// Most secrets are not in the text, and all of these see the same one.
	views := make(map[string][]string)
	for _, secret := range secrets {
		// A longer secret that holds this one covers it. A shorter one must not
		// count, since it can cut this one in two.
		var covered []textSpan
		for i, other := range secrets {
			if strings.Contains(other, secret) {
				covered = append(covered, found[i]...)
			}
		}
		rest := replaceSpans(text, covered)
		if views[rest] == nil {
			views[rest] = decodedViews(rest)
		}
		if containsSecret(views[rest], secret) {
			return "", false
		}
	}

	spans := slices.Concat(found...)
	for _, address := range addresses {
		short := shortenFailureAddress(address)
		quoted := strconv.Quote(address)
		spans = find(spans, address, short)
		spans = find(spans, quoted[1:len(quoted)-1], short)
	}
	return replaceSpans(text, spans), true
}

// replaceSpans replaces parts of a text. Of parts that overlap, the one that
// covers the others decides, and the placeholder does when none covers all.
func replaceSpans(text string, spans []textSpan) string {
	slices.SortStableFunc(spans, func(a, b textSpan) int {
		if a.start != b.start {
			return a.start - b.start
		}
		return b.end - a.end
	})
	var result strings.Builder
	position := 0
	for i := 0; i < len(spans); {
		merged := spans[i]
		for i++; i < len(spans) && spans[i].start < merged.end; i++ {
			if spans[i].end > merged.end {
				merged.end, merged.replacement = spans[i].end, settings.RedactedSensitiveValue
			}
		}
		result.WriteString(text[position:merged.start])
		result.WriteString(merged.replacement)
		position = merged.end
	}
	result.WriteString(text[position:])
	return result.String()
}

// containsSecret reports whether one of the views of a text holds a secret.
func containsSecret(views []string, secret string) bool {
	unescaped := strings.ToLower(unescapePercent(secret))
	secret = strings.ToLower(secret)
	return slices.ContainsFunc(views, func(view string) bool {
		return strings.Contains(view, secret) || strings.Contains(view, unescaped)
	})
}

// decodedViews returns a text in lower case the way it is, and the way it reads
// after its escapes are decoded, however often it was escaped.
func decodedViews(text string) []string {
	// The placeholder must not count as a short secret like "RED".
	text = strings.ReplaceAll(text, settings.RedactedSensitiveValue, "\x00")
	var views []string
	for range 4 {
		lower := strings.ToLower(text)
		views = append(views, lower)
		if strings.Contains(lower, "+") {
			views = append(views, strings.ReplaceAll(lower, "+", " "))
		}
		// Basic authentication encodes a secret together with a user name.
		if decoded := decodeBase64Words(text); decoded != "" {
			views = append(views, strings.ToLower(decoded))
		}
		next := unescapePercent(unescapeBackslash(text))
		// HTML decoding also changes a secret like "a&regb".
		views = append(views, strings.ToLower(next))
		if next = html.UnescapeString(next); next == text {
			break
		}
		text = next
	}
	return views
}

// decodeBase64Words decodes the words of a text that can be base64. Another
// letter can stand right in front of one, so every alignment is tried.
func decodeBase64Words(text string) string {
	var decoded strings.Builder
	for _, word := range base64Text.FindAllString(text, -1) {
		word = strings.NewReplacer("-", "+", "_", "/").Replace(word)
		for start := range 4 {
			aligned := word[start:]
			// The last group can be short, and one letter alone is no group.
			if len(aligned)%4 == 1 {
				aligned = aligned[:len(aligned)-1]
			}
			if value, err := base64.RawStdEncoding.DecodeString(aligned); err == nil {
				decoded.Write(value)
				decoded.WriteByte(0)
			}
		}
	}
	return decoded.String()
}

// unescapePercent decodes the percent-encoded bytes of a text and leaves
// everything else alone, unlike url.PathUnescape, which refuses a stray "%".
func unescapePercent(text string) string {
	return percentEscape.ReplaceAllStringFunc(text, func(escape string) string {
		value, _ := strconv.ParseUint(escape[1:], 16, 8)
		return string([]byte{byte(value)})
	})
}

func unescapeBackslash(text string) string {
	text = byteEscape.ReplaceAllStringFunc(text, func(escape string) string {
		value, _ := strconv.ParseUint(escape[2:], 16, 8)
		return string([]byte{byte(value)})
	})
	text = runeEscape.ReplaceAllStringFunc(text, func(escape string) string {
		value, _ := strconv.ParseInt(escape[2:], 16, 32)
		return string(rune(value))
	})
	text = unicodeEscape.ReplaceAllStringFunc(text, func(escape string) string {
		// A character outside the basic plane is written as two escapes.
		var units []uint16
		for ; escape != ""; escape = escape[6:] {
			unit, _ := strconv.ParseUint(escape[2:6], 16, 16)
			units = append(units, uint16(unit))
		}
		return string(utf16.Decode(units))
	})
	return backslashQuote.ReplaceAllString(text, "$1")
}
