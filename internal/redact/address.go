package redact

import (
	"encoding/json"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

var (
	anyScheme = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*://`)
	// addressStart matches the scheme of an address at the start of a text or
	// behind a separator.
	addressStart = regexp.MustCompile(`(?:^|[\s,;|"'(<\[{=])([A-Za-z][A-Za-z0-9+.-]*://)`)
	// loginAddress matches an address without a scheme that has a user name and
	// a password, or a token that no email address can start with.
	loginAddress = regexp.MustCompile(`^(?:[^\s:/@]+:\S.*|\S*[/?#@\\]\S*)@[^\s@]+$`)
	// contactScheme matches addresses that look like a login but name a person.
	contactScheme = regexp.MustCompile(`^(?i:mailto|sips?|xmpp|acct):`)
	// domainName matches a host name with a domain. A token that holds a dot
	// rarely looks like one.
	domainName = regexp.MustCompile(`^(?:[a-z0-9_](?:[a-z0-9_-]*[a-z0-9])?\.)+[a-z]{2,}$`)
)

// addressSecrets returns the credentials in the addresses of a value: their
// user information and the parts of their path, query and fragment that can be
// a key. The host counts as well when the scheme is not one of a network
// address.
func addressSecrets(value string) []string {
	var secrets, hosts []string
	whole := []string{strings.TrimSpace(value), strings.TrimSpace(unescapePercent(value))}
	for _, address := range splitAddresses(value) {
		scheme, _, _ := strings.Cut(anyScheme.FindString(address), "://")
		switch host, _ := cutAuthority(address); {
		case scheme == "" && !slices.Contains(whole, address) && !loginAddress.MatchString(address):
			// The text around an address.
			continue
		case scheme == "":
		case hostScheme.MatchString(scheme):
			if name, _, _ := splitHostPort(host); failureHost.MatchString(host) && isHostName(name) {
				hosts = append(hosts, host, name)
				if bare := strings.Trim(name, "[]"); bare != name {
					hosts = append(hosts, bare)
				}
			}
		default:
			secrets = append(secrets, addressHosts(address)...)
			// The start of a token like "S3cret://x" is no scheme.
			if IsKeyLike(scheme) && strings.ContainsFunc(scheme, func(r rune) bool { return unicode.IsDigit(r) || unicode.IsUpper(r) }) {
				secrets = append(secrets, scheme)
			}
		}
		login := userInfoSecrets(address)
		if scheme == "" && !slices.Contains(whole, address) {
			// It can be the end of a password with a space.
			login = withoutShortSecrets(login)
		}
		secrets = append(secrets, login...)

		_, rest := cutAuthority(address)
		addKeys := func(text, separators string) {
			for part := range strings.FieldsFuncSeq(text, func(r rune) bool { return strings.ContainsRune(separators, r) }) {
				if IsKeyLike(part) {
					secrets = append(secrets, writtenForms(part)...)
				}
			}
		}
		addKeys(rest, "/?&=#;")
		// A key in the query can hold a slash.
		if _, query, ok := strings.Cut(rest, "?"); ok {
			addKeys(query, "&=#;")
		}
	}
	// In a list, the host of one address looks like a part of a password in
	// another one.
	return slices.DeleteFunc(secrets, func(secret string) bool { return slices.Contains(hosts, secret) })
}

// loginSecrets returns the credentials of the logins, such as
// "user:password@host", in a value that is not an address as a whole.
func loginSecrets(value string) []string {
	var secrets []string
	for _, address := range splitAddresses(value) {
		if anyScheme.MatchString(address) || loginAddress.MatchString(address) && !contactScheme.MatchString(address) {
			secrets = append(secrets, userInfoSecrets(address)...)
		}
	}
	// Any text can look like a login, and a short secret hides every reason that
	// has the same letters.
	return withoutShortSecrets(secrets)
}

func withoutShortSecrets(secrets []string) []string {
	return slices.DeleteFunc(secrets, func(secret string) bool { return len(secret) < minReplacedSecret })
}

// splitAddresses returns the addresses in a value, which can be a list or a
// JSON document, each also with its percent-encoding decoded. A password can
// hold a separator, so the whole text counts as an address too.
func splitAddresses(value string) []string {
	var addresses []string
	add := func(address string) {
		if address = strings.TrimSpace(address); address == "" {
			return
		}
		addresses = append(addresses, address)
		if decoded := unescapePercent(address); decoded != address {
			addresses = append(addresses, decoded)
		}
	}
	for _, text := range documentTexts(value) {
		add(text)
		starts := addressStart.FindAllStringSubmatchIndex(text, -1)
		for i, start := range starts {
			end := len(text)
			if i+1 < len(starts) {
				end = starts[i+1][0]
			}
			add(text[start[2]:end])
		}
		for item := range strings.FieldsFuncSeq(text, func(r rune) bool {
			return unicode.IsSpace(r) || strings.ContainsRune(",;|", r)
		}) {
			if strings.Contains(item, "@") {
				add(item)
			}
		}
	}
	slices.Sort(addresses)
	return slices.Compact(addresses)
}

// documentTexts returns the texts of a JSON document, or the value itself when
// it is none.
func documentTexts(value string) []string {
	var document any
	if json.Unmarshal([]byte(value), &document) != nil {
		return []string{value}
	}
	var texts []string
	var walk func(node any)
	walk = func(node any) {
		switch node := node.(type) {
		case string:
			texts = append(texts, node)
		case []any:
			for _, child := range node {
				walk(child)
			}
		case map[string]any:
			for key, child := range node {
				texts = append(texts, key)
				walk(child)
			}
		}
	}
	walk(document)
	return texts
}

// cutAuthority returns the part of an address between its scheme and its path,
// and what follows.
func cutAuthority(address string) (authority, rest string) {
	address = address[len(anyScheme.FindString(address)):]
	if i := strings.IndexAny(address, "/?#"); i >= 0 {
		return address[:i], address[i:]
	}
	return address, ""
}

// addressHosts returns the hosts of the addresses in a value that have a
// scheme, with and without their port.
func addressHosts(value string) []string {
	var hosts []string
	for _, address := range splitAddresses(value) {
		if !anyScheme.MatchString(address) {
			continue
		}
		authority, _ := cutAuthority(address)
		host := authority[strings.LastIndex(authority, "@")+1:]
		name, _, _ := splitHostPort(host)
		hosts = append(hosts, host, name)
		if bare := strings.Trim(name, "[]"); bare != name {
			hosts = append(hosts, bare)
		}
	}
	return slices.DeleteFunc(hosts, func(part string) bool { return part == "" })
}

// userInfoSecrets returns the credentials in the user information of an
// address. Unescaped, they can hold a character that ends the user information
// or the password for a parser, and an error then repeats only a piece. So the
// pieces count too.
func userInfoSecrets(address string) []string {
	authority, rest := cutAuthority(address)
	full := authority + rest

	var secrets []string
	if at := strings.LastIndex(authority, "@"); at >= 0 {
		user, password, _ := strings.Cut(authority[:at], ":")
		secrets = credentialSecrets(user, password, true)
	}
	at := strings.LastIndex(full, "@")
	if at < len(authority) {
		return secrets
	}

	// The last "@" is behind the authority. Either the user information holds
	// one of "/?#", or the "@" belongs to the path or the query. In doubt it is
	// user information, but the words of a path do not count then.
	behind := rest[:at-len(authority)]
	name, _, _ := splitHostPort(authority)
	// Behind an "@" in the authority is more of the password, not a host. A name
	// like "gotify" is a host only when a query follows its path.
	isHost := failureHost.MatchString(authority) &&
		(isHostName(name) || strings.HasPrefix(behind, "/") && strings.Contains(behind, "?"))
	var user, password string
	if isHost {
		user, password, _ = splitHostPort(full[:at])
	} else {
		user, password, _ = strings.Cut(full[:at], ":")
	}
	if isHost && len(password) < minReplacedSecret {
		// More likely a part of the query than a password.
		user, password = full[:at], ""
	}
	if isHost && isHostName(name) {
		// The host and the port are no pieces, since they tell what failed.
		return slices.Concat(secrets, writtenForms(full[:at]), writtenForms(password), credentialPieces(behind, false))
	}
	return append(secrets, credentialSecrets(user, password, !isHost)...)
}

// credentialSecrets returns the forms and the pieces of a user name and a
// password. Without a password, the user name is a token. The words in a
// credential count only when it is certain that it is one.
func credentialSecrets(user, password string, isCertain bool) []string {
	if password == "" {
		return append(writtenForms(user), credentialPieces(user, isCertain)...)
	}
	secrets := slices.Concat(
		writtenForms(user+":"+password), writtenForms(password),
		credentialPieces(password, isCertain), credentialPieces(user, false),
	)
	if IsKeyLike(user) {
		secrets = append(secrets, writtenForms(user)...)
	}
	return secrets
}

// credentialPieces returns the parts of a credential between the characters
// that a parser can cut it at. A part that is a word counts only on request, and
// never in a passphrase.
func credentialPieces(credential string, withWords bool) []string {
	withWords = withWords && !strings.ContainsFunc(credential, unicode.IsSpace)
	var pieces []string
	for piece := range strings.FieldsFuncSeq(credential, func(r rune) bool {
		return unicode.IsSpace(r) || strings.ContainsRune(`:/?#@&=;,\`, r)
	}) {
		if IsKeyLike(piece) || withWords && len(piece) >= minReplacedSecret {
			pieces = append(pieces, writtenForms(piece)...)
		}
	}
	return pieces
}

// splitHostPort separates the host name from an optional ":port" suffix,
// keeping bracketed IPv6 literals intact.
func splitHostPort(host string) (name, port string, hasPort bool) {
	if strings.HasPrefix(host, "[") {
		if end := strings.IndexByte(host, ']'); end > 0 {
			rest := host[end+1:]
			if rest == "" {
				return host, "", false
			}
			if strings.HasPrefix(rest, ":") {
				return host[:end+1], rest[1:], true
			}
		}
		return host, "", false
	}
	if strings.Count(host, ":") == 1 {
		return strings.Cut(host, ":")
	}
	return host, "", false
}

// isHostName reports whether a name is one of a host for sure, unlike "gotify",
// which can be a user name as well.
func isHostName(name string) bool {
	_, err := netip.ParseAddr(strings.Trim(name, "[]"))
	return err == nil || name == "localhost" || domainName.MatchString(name)
}

// writtenForms returns a part of an address as it is written and as it is
// meant. A query can write a space as a plus sign.
func writtenForms(part string) []string {
	if part == "" {
		return nil
	}
	forms := []string{part}
	if decoded := unescapePercent(part); decoded != part {
		forms = append(forms, decoded)
	}
	if strings.Contains(part, "+") {
		forms = append(forms, unescapePercent(strings.ReplaceAll(part, "+", " ")))
	}
	return forms
}
