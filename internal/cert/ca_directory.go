package cert

import (
	"net"
	"net/url"
	"strings"
)

// SameCADirectory reports whether two ACME directory URLs are certain to name
// the same CA: they are equal, or differ only in the case of the scheme and
// host, a default port that is written out, or an empty path written as "/".
// Anything else counts as another CA, a trailing slash included, since one
// host can serve several CAs under different paths. An empty directory is
// never certain: it stands for the default CA, which may have changed since.
func SameCADirectory(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	if a == b {
		return true
	}
	first, ok := comparableCADirectory(a)
	if !ok {
		return false
	}
	second, ok := comparableCADirectory(b)
	return ok && first == second
}

// comparableCADirectory is a form of an ACME directory URL that two spellings
// of the same URL share, or false for a value it cannot compare.
func comparableCADirectory(raw string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Opaque != "" || u.Hostname() == "" {
		return "", false
	}
	for i := range len(u.Host) {
		// Folding the case of other names is up to IDNA, not to this function.
		if u.Host[i] >= 0x80 {
			return "", false
		}
	}
	// url.Parse lowers the scheme.
	host, port := strings.ToLower(u.Hostname()), u.Port()
	switch {
	case port != "":
	case u.Scheme == "https":
		port = "443"
	case u.Scheme == "http":
		port = "80"
	}
	u.Host = net.JoinHostPort(host, port)
	if u.Path == "" {
		u.Path = "/"
	}
	return u.String(), true
}
