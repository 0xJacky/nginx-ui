// Package redact removes the credentials of a configuration from a text that
// comes from somewhere else, such as the error of a service or of a plugin.
package redact

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"html"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"

	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/settings"
)

const (
	// maxCheckedText is the size of a text that is still searched for
	// credentials.
	maxCheckedText = 256 << 10
	// minReplacedSecret is the shortest secret that is cut out of a text.
	// Cutting out a shorter one would tell where it is, so it hides the text.
	minReplacedSecret = 4
	// minPartSecret is the length from which a part of a configured value, such
	// as the path of a URL, counts as a key of its own. Shorter ones are words
	// like "hooks", unless they have a digit or mixed case.
	minPartSecret = 8
	// minKeyLine is the length from which a line of a private key counts.
	minKeyLine = 16
)

var (
	// templateFields hold the text of a message. Their words are no keys.
	templateFields = []string{"html_template", "message_body"}

	failureURL     = regexp.MustCompile(`[A-Za-z][A-Za-z0-9+.-]*://[^\s"]+`)
	failureHost    = regexp.MustCompile(`^(?:[A-Za-z0-9._-]+|\[[0-9A-Fa-f:.]+\])(?::[0-9]{1,5})?$`)
	base64Text     = regexp.MustCompile(`[A-Za-z0-9+/_-]{8,}`)
	percentEscape  = regexp.MustCompile(`%[0-9A-Fa-f]{2}`)
	hostScheme     = regexp.MustCompile(`^(?i:https?|socks[45]h?|wss?)$`)
	unicodeEscape  = regexp.MustCompile(`(?:\\[uU][0-9A-Fa-f]{4})+`)
	byteEscape     = regexp.MustCompile(`\\x[0-9A-Fa-f]{2}`)
	runeEscape     = regexp.MustCompile(`\\U00[0-9A-Fa-f]{6}`)
	backslashQuote = regexp.MustCompile(`\\([^A-Za-z0-9])`)
	// privateKey matches a private key, also one whose line breaks are escaped
	// or whose end is cut off.
	privateKey = regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----.*?(?:-----END [A-Z0-9 ]*PRIVATE KEY-----|$)`)
)

// Secrets are the parts of a configuration that no text may repeat.
type Secrets struct {
	values []string
	// addresses are shortened instead, since their host tells which service
	// failed.
	addresses []string
}

// Value is one configured value and what is known about it.
type Value struct {
	// Key names the field.
	Key  string
	Text string
	// IsCredential is false for a value that is only searched for keys.
	IsCredential bool
	// IsAddress marks a value that holds an address.
	IsAddress bool
	// ShowsHost keeps the host of an address readable.
	ShowsHost bool
	// IsLoginName marks a value whose email domain is no secret.
	IsLoginName bool
}

// Join returns the secrets of several configurations.
func Join(all ...Secrets) Secrets {
	var joined Secrets
	for _, secrets := range all {
		joined.values = append(joined.values, secrets.values...)
		joined.addresses = append(joined.addresses, secrets.addresses...)
	}
	slices.Sort(joined.values)
	joined.values = slices.Compact(joined.values)
	slices.Sort(joined.addresses)
	joined.addresses = slices.Compact(joined.addresses)
	return joined
}

// Add adds what is secret in a value.
func (s *Secrets) Add(value Value) {
	text := value.Text
	isTemplate := slices.Contains(templateFields, value.Key)
	if value.IsAddress {
		s.values = append(s.values, addressSecrets(text)...)
		if value.ShowsHost {
			s.addresses = append(s.addresses, text)
			if !value.IsCredential {
				hosts := addressHosts(text)
				// A host can be the start of a password. addressSecrets tells.
				s.values = append(s.values, slices.DeleteFunc(partSecrets(text, false), func(part string) bool {
					return slices.Contains(hosts, part)
				})...)
			}
			return
		}
		// The host of a URL like "service://token" is the credential.
		s.values = append(s.values, addressHosts(text)...)
	}
	if !isTemplate {
		s.values = append(s.values, loginSecrets(text)...)
	}
	s.values = append(s.values, text)
	if trimmed := strings.Trim(text, "/"); trimmed != "" {
		s.values = append(s.values, trimmed)
	}
	switch {
	case isTemplate:
	case value.IsCredential:
		parts := partSecrets(text, true)
		if name, domain, ok := strings.Cut(text, "@"); ok && value.IsLoginName && name != "" && domainName.MatchString(domain) {
			// The domain of an email address is often a part of the server name.
			parts = slices.DeleteFunc(parts, func(part string) bool { return part == domain })
		}
		s.values = append(s.values, parts...)
	default:
		// The words of a text are no keys, but it can hold one.
		s.values = append(s.values, partSecrets(text, false)...)
	}
}

// AddLogin adds the forms in which HTTP and SMTP send a user name with its
// password.
func (s *Secrets) AddLogin(username, password string) {
	if password != "" {
		s.values = append(s.values, username+":"+password, "\x00"+username+"\x00"+password)
	}
}

// Field is one field of the form of a configuration.
type Field struct {
	Key    string
	Secret bool
}

// OfConfig returns the secrets of a configuration whose form tells which fields
// are secret. Of any other declared field only the credentials in an address
// count, so that a text can name a bucket or a zone. A value the form does not
// declare can be a credential of an earlier form.
func OfConfig(fields []Field, config map[string]string) Secrets {
	var secrets Secrets
	for key, text := range config {
		if text = strings.TrimSpace(text); text == "" {
			continue
		}
		index := slices.IndexFunc(fields, func(field Field) bool { return field.Key == key })
		isAddress := strings.Contains(text, "://")
		switch {
		case index >= 0 && fields[index].Secret, index < 0:
			var value Secrets
			value.Add(Value{
				Key: key, Text: text, IsCredential: true, IsAddress: isAddress, IsLoginName: key == "username",
			})
			if index < 0 {
				// It can be anything, and a short item of a list hides every text.
				value.values = slices.DeleteFunc(value.values, func(part string) bool { return !IsKeyLike(part) })
			}
			secrets = Join(secrets, value)
		case isAddress:
			// The words of its path are parts of many reasons.
			hosts := addressHosts(text)
			keys := slices.DeleteFunc(partSecrets(text, false), func(part string) bool { return slices.Contains(hosts, part) })
			secrets.values = slices.Concat(secrets.values, loginSecrets(text), keys, queryKeys(text))
			secrets.addresses = append(secrets.addresses, text)
		default:
			secrets.values = append(secrets.values, loginSecrets(text)...)
		}
	}
	secrets.AddLogin(config["username"], config["password"])
	return Join(secrets)
}

// queryKeys returns the values in the query of an address that can be a key.
func queryKeys(address string) []string {
	parsed, err := url.Parse(address)
	if err != nil {
		return nil
	}
	var keys []string
	for _, values := range parsed.Query() {
		for _, value := range values {
			if IsKeyLike(value) {
				keys = append(keys, value)
			}
		}
	}
	return keys
}

// OfPrivateKey returns the secrets of a private key in PEM: the whole, its body
// and every line of it, since a service can repeat a part.
func OfPrivateKey(key string) Secrets {
	var secrets []string
	for block, rest := pem.Decode([]byte(key)); block != nil; block, rest = pem.Decode(rest) {
		// The parameters of a curve can stand in front of the key.
		if strings.HasSuffix(block.Type, "PRIVATE KEY") {
			secrets = append(secrets, base64.StdEncoding.EncodeToString(block.Bytes), hex.EncodeToString(block.Bytes))
		}
	}
	if len(secrets) == 0 {
		return Secrets{}
	}
	secrets = append(secrets, strings.TrimSpace(key))
	for line := range strings.Lines(key) {
		// A short last line tells nothing, and could be a part of any text.
		if line = strings.TrimSpace(line); len(line) >= minKeyLine && !strings.HasPrefix(line, "-----") {
			secrets = append(secrets, line)
		}
	}
	return Secrets{values: secrets}
}

// CutPrivateKeys returns a text without the private keys in PEM.
func CutPrivateKeys(text string) string {
	return privateKey.ReplaceAllLiteralString(text, settings.RedactedSensitiveValue)
}

// minAddressKey is the length from which a part of an address counts as a key in
// OfUnrelated. The names in a path and of a database are shorter.
const minAddressKey = 16

// OfUnrelated returns the secrets of configured values to look for in a text
// that may have nothing to do with them. Only a value or a part of it that looks
// like a token counts, never a word or a host, and of an address only the login
// and long keys. So such a text stays as it is.
func OfUnrelated(values ...string) Secrets {
	var secrets Secrets
	add := func(value string) {
		if value = strings.TrimSpace(value); isTokenLike(value) && !isHostName(strings.ToLower(value)) {
			secrets.values = append(secrets.values, value)
		}
	}
	for _, value := range values {
		isAddress := strings.Contains(value, "://")
		hosts := addressHosts(value)
		isHost := func(part string) bool {
			return slices.ContainsFunc(hosts, func(host string) bool { return strings.EqualFold(host, part) })
		}
		if !isAddress {
			add(value)
		}
		for _, part := range partSecrets(value, true) {
			if !isAddress || len(part) >= minAddressKey && !strings.Contains(part, "://") && !isHost(part) {
				add(part)
			}
		}
		for _, login := range loginSecrets(value) {
			if !isHost(login) {
				add(login)
			}
		}
	}
	return Join(secrets)
}

type secretsContextKey struct{}

// WithSecrets hands the secrets of a call to the one who makes it. Secrets of
// two sources must be cut in one go: one can be the start of another, and the
// rest would not be recognized.
func WithSecrets(ctx context.Context, secrets Secrets) context.Context {
	return context.WithValue(ctx, secretsContextKey{}, secrets)
}

// FromContext returns the secrets WithSecrets recorded.
func FromContext(ctx context.Context) Secrets {
	secrets, _ := ctx.Value(secretsContextKey{}).(Secrets)
	return secrets
}

// Text returns a text without the secrets and with every URL shortened to its
// host. It returns hidden when a secret is left in any encoding, or when
// anything goes wrong. A longer text than limit characters is cut.
func (s Secrets) Text(text, hidden string, limit int) string {
	// The secrets go first and are all looked up in the original text. Any other
	// change could cut one in two, and the rest would not be recognized.
	text, ok := s.cut(text)
	if !ok {
		return hidden
	}
	text = internalmcp.RedactAddressesInText(text)
	text = failureURL.ReplaceAllStringFunc(text, shortenFailureURL)
	text = strings.Join(strings.FieldsFunc(text, func(r rune) bool {
		return unicode.IsSpace(r) || !unicode.IsPrint(r)
	}), " ")
	if text == "" || s.in(text) {
		return hidden
	}
	if runes := []rune(text); len(runes) > limit {
		text = string(runes[:limit]) + "..."
	}
	return text
}

// Cut returns a text without the secrets and leaves the rest as it is. It
// returns hidden when one is left in any encoding.
func (s Secrets) Cut(text, hidden string) string {
	if len(s.values) == 0 && len(s.addresses) == 0 {
		return text
	}
	cut, ok := s.cut(text)
	if !ok || s.in(cut) {
		return hidden
	}
	return cut
}

func (s Secrets) cut(text string) (string, bool) {
	if len(text) > maxCheckedText {
		return "", false
	}
	return cutSecrets(text, s.values, s.addresses)
}

// In reports whether a text holds one of the secrets in any encoding.
func (s Secrets) In(text string) bool { return len(s.values) > 0 && s.in(text) }

func (s Secrets) in(text string) bool {
	views := decodedViews(text)
	return slices.ContainsFunc(s.values, func(secret string) bool { return containsSecret(views, secret) })
}

// IsHost reports whether a text is a host with or without a port.
func IsHost(text string) bool { return failureHost.MatchString(text) }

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

// partSecrets returns the credentials inside a value: the items of a list, the
// texts of a JSON document, and the parts of a value like "id:key" or of one
// or more URLs. In a value that is not marked as a credential, only what looks
// like a token counts.
func partSecrets(value string, isCredential bool) []string {
	isKey := isTokenLike
	if isCredential {
		isKey = IsKeyLike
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

// IsKeyLike reports whether a part of a value can be a key rather than a word.
func IsKeyLike(part string) bool {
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
