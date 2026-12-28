package mcp

import (
	"encoding/json"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/0xJacky/Nginx-UI/settings"
)

// An address of the settings, such as a proxy or a plugin catalog, is shown to
// a read-only caller in full only when it has nothing to hide. Otherwise the
// caller gets its scheme, host and port, and when those cannot be told for
// sure, the placeholder. A password can hold any character, unescaped as well,
// so the code below never looks for the secret. It only decides whether it
// knows the rest.

var (
	addressScheme = regexp.MustCompile(`^(?i:https?|socks[45]h?|wss?)://`)
	anyScheme     = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*://`)
	addressHost   = regexp.MustCompile(`^(?:[A-Za-z0-9._-]+|\[[0-9A-Fa-f:.]+\])(?::[0-9]{1,5})?$`)
	// harmlessAt matches the uses of "@" in the path of a package registry: a
	// scope, and a version, a commit or a usual branch. None looks like a host
	// with a domain, so it is not the end of a token that holds a slash.
	harmlessAt = regexp.MustCompile(`/@[^/.:@]+(?:/|$)|@(?:v?[0-9]+(?:\.[0-9]+){0,2}(?:-[0-9A-Za-z-]+(?:\.[0-9]+)?)?|[0-9a-f]{7,40}|latest|main|master)(?:/|$)`)
)

// RedactAddress returns an address of the settings as a read-only caller may
// see it.
func RedactAddress(address string) string {
	if isPlainAddress(address) {
		return address
	}
	if short, ok := shortAddress(address); ok {
		return short
	}
	return settings.RedactedSensitiveValue
}

// isPlainAddress reports whether an address has no user information, no query
// and no fragment, and none in an address in its path. It says no in doubt.
func isPlainAddress(address string) bool {
	if strings.ContainsAny(address, `?#;\`) || strings.ContainsFunc(address, isSpaceOrControl) {
		return false
	}
	scheme := anyScheme.FindString(address)
	authority, path := cutAuthority(address[len(scheme):])
	if scheme != "" {
		if parsed, err := url.Parse(address); err != nil || parsed.Host == "" {
			return false
		}
	} else if strings.Contains(authority, ":") && !addressHost.MatchString(authority) {
		return false
	}
	if strings.ContainsAny(authority, "@%") {
		return false
	}
	if strings.Contains(path, "%") {
		decoded, err := url.PathUnescape(path)
		if err != nil || strings.ContainsAny(decoded, `@:?#%\`) {
			return false
		}
	}
	if !strings.Contains(path, "@") {
		return true
	}
	// A user name and a password that holds a slash look like a host with a port
	// and a path.
	return strings.Contains(authority, ".") && !strings.Contains(authority+path, ":") &&
		!strings.Contains(harmlessAt.ReplaceAllString(path, "/"), "@")
}

// shortAddress returns the scheme, host and port of an address. The user
// information ends at the last "@", so an "@" behind what looks like the host
// means that a password may have ended up in it.
func shortAddress(address string) (string, bool) {
	scheme := addressScheme.FindString(address)
	if scheme == "" || strings.Contains(address, `\`) || strings.ContainsFunc(address, isSpaceOrControl) {
		return "", false
	}
	if _, err := url.Parse(address); err != nil {
		return "", false
	}
	authority, rest := cutAuthority(address[len(scheme):])
	host := authority[strings.LastIndex(authority, "@")+1:]
	if strings.Contains(rest, "@") || !addressHost.MatchString(host) {
		return "", false
	}
	return scheme + host, true
}

func cutAuthority(address string) (authority, rest string) {
	if i := strings.IndexAny(address, "/?#"); i >= 0 {
		return address[:i], address[i:]
	}
	return address, ""
}

func isSpaceOrControl(r rune) bool {
	return unicode.IsSpace(r) || !unicode.IsPrint(r)
}

// invalidAddressText replaces a message about an address that does not parse.
const invalidAddressText = "a configured address is not a valid URL"

var (
	// addressParseError matches the error of url.Parse. It quotes the address,
	// or its part before a "#", and in its reason a piece that can be the start
	// of a password.
	addressParseError = regexp.MustCompile(`\bparse \\*".*": `)
	// caAddress matches the CA address in an error of lego, which quotes it as it
	// is.
	caAddress = regexp.MustCompile(`(?s)get directory at '.*': `)
	// addressWord matches a word and the quote in front of it.
	addressWord = regexp.MustCompile(`"?[^\s"]+`)
)

// RedactAddressesInText applies RedactAddress to the addresses in a message
// about one of the settings, such as the error of a request through a proxy. A
// message that says that an address does not parse is replaced as a whole. The
// addresses the message is about can be passed as known, so that they are found
// whatever characters they contain.
func RedactAddressesInText(text string, known ...string) string {
	if addressParseError.MatchString(text) {
		return invalidAddressText
	}
	text = redactKnownURLs(text, RedactAddress, known)
	text = caAddress.ReplaceAllStringFunc(text, func(match string) string {
		const before, after = "get directory at '", "': "
		return before + RedactAddress(match[len(before):len(match)-len(after)]) + after
	})
	// net/http quotes an address like %q does. A quoted text with an "@" that
	// does not start with a scheme can still be one, with spaces in it.
	text = goQuotedText.ReplaceAllStringFunc(text, func(quoted string) string {
		if !strings.Contains(quoted, "@") {
			return quoted
		}
		if address, err := strconv.Unquote(quoted); err == nil && anyScheme.MatchString(address) {
			return strconv.Quote(RedactAddress(address))
		}
		return strconv.Quote(settings.RedactedSensitiveValue)
	})
	text = redactURLsInText(text, RedactAddress)
	// What is left are addresses without a scheme.
	return addressWord.ReplaceAllStringFunc(text, func(word string) string {
		address := strings.TrimLeft(strings.TrimRight(word, urlPunctuation), `([{<'"`)
		// A quoted "name@host" is an address too. Otherwise it is an email.
		if !strings.Contains(address, "@") || !strings.Contains(address, ":") && !strings.ContainsAny(word[:1], `'"`) {
			return word
		}
		return strings.Replace(word, address, settings.RedactedSensitiveValue, 1)
	})
}

// RedactCertificateLog applies RedactAddressesInText to the log of a
// certificate. An entry is a JSON message on one line, or an error, which can
// span lines.
func RedactCertificateLog(log string) string {
	lines := strings.Split(log, "\n")
	hasInvalidAddress := false
	for i, line := range lines {
		var message map[string]any
		if json.Unmarshal([]byte(line), &message) != nil {
			hasInvalidAddress = hasInvalidAddress || addressParseError.MatchString(line)
			lines[i] = RedactAddressesInText(line)
			continue
		}
		redactStrings(message, "", func(_, value string) string { return RedactAddressesInText(value) })
		encoded, err := json.Marshal(message)
		if err != nil {
			encoded = nil
		}
		lines[i] = string(encoded)
	}
	if hasInvalidAddress {
		// The line of the parse error does not tell which others belong to it.
		for i, line := range lines {
			if !strings.HasPrefix(line, "{") {
				lines[i] = invalidAddressText
			}
		}
		lines = slices.Compact(lines)
	}
	return strings.Join(lines, "\n")
}
