package managed

import (
	"regexp"
	"strings"

	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/uozi-tech/cosy"
)

// Values of the SameSite attribute of the session cookie.
const (
	SameSiteStrict = "strict"
	SameSiteLax    = "lax"
	SameSiteNone   = "none"
)

// Sticky keeps a client on the server its first request went to, with a cookie
// nginx sets (`sticky cookie`). The other methods, `sticky route` and
// `sticky learn`, have no form fields and stay in the additional directives.
type Sticky struct {
	Cookie string `json:"cookie"`
	// Expires is an nginx time or "max"; empty ends the cookie with the
	// browser session.
	Expires  string `json:"expires,omitempty"`
	Domain   string `json:"domain,omitempty"`
	Path     string `json:"path,omitempty"`
	HTTPOnly bool   `json:"httponly"`
	Secure   bool   `json:"secure"`
	SameSite string `json:"samesite,omitempty"`
}

var (
	reCookieName    = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)
	reStickyExpires = regexp.MustCompile(`^(max|(\d+(ms|s|m|h|d|w|M|y))+|\d+)$`)
	reStickyAny     = regexp.MustCompile(`(?m)^\s*sticky(\s|;|$)`)
)

// stickySince is the first nginx version whose open source build has the
// sticky directive and the drain parameter.
const stickySince = "1.29.6"

// supportsSticky reports whether the target nginx has session persistence and
// drain mode. NGINX Plus has them with any core version, and an unknown version
// counts as supported: `nginx -t` decides then. It is a variable so tests do
// not depend on the installed nginx.
var supportsSticky = func() bool {
	supported := func() bool {
		atLeast, ok := nginx.CoreVersionAtLeast(1, 29, 6)
		return !ok || atLeast || nginx.IsPlus()
	}
	// The version is remembered, so look again before refusing: nginx may have
	// been upgraded since.
	return supported() || nginx.RefreshVersion() && supported()
}

// SupportsSticky reports whether the target nginx has session persistence and
// drain mode, as far as its version tells.
func SupportsSticky() bool { return supportsSticky() }

func (s *Sticky) normalize() {
	s.Cookie = strings.TrimSpace(s.Cookie)
	s.Expires = strings.TrimSpace(s.Expires)
	s.Domain = strings.TrimSpace(s.Domain)
	s.Path = strings.TrimSpace(s.Path)
	s.SameSite = strings.ToLower(strings.TrimSpace(s.SameSite))
}

func (s *Sticky) validate() error {
	if !reCookieName.MatchString(s.Cookie) {
		return cosy.WrapErrorWithParams(ErrInvalidStickyCookie, s.Cookie)
	}
	// A lifetime of zero expires the cookie at once.
	if s.Expires != "" && (!reStickyExpires.MatchString(s.Expires) || strings.Trim(s.Expires, "0smhdwMy") == "") {
		return cosy.WrapErrorWithParams(ErrInvalidStickyExpires, s.Expires)
	}
	if s.Domain != "" && !isSafeToken(s.Domain) {
		return cosy.WrapErrorWithParams(ErrInvalidStickyDomain, s.Domain)
	}
	if s.Path != "" && (!isSafeToken(s.Path) || !strings.HasPrefix(s.Path, "/")) {
		return cosy.WrapErrorWithParams(ErrInvalidStickyPath, s.Path)
	}
	switch s.SameSite {
	case "", SameSiteStrict, SameSiteLax:
	case SameSiteNone:
		// Browsers drop a SameSite=None cookie that is not Secure.
		if !s.Secure {
			return ErrStickySameSiteNone
		}
	default:
		return cosy.WrapErrorWithParams(ErrInvalidStickySameSite, s.SameSite)
	}
	return nil
}

// render returns the directive without its semicolon.
func (s *Sticky) render() string {
	parts := []string{"sticky", "cookie", s.Cookie}
	for _, p := range []struct{ key, value string }{
		{"expires", s.Expires},
		{"domain", s.Domain},
	} {
		if p.value != "" {
			parts = append(parts, p.key+"="+p.value)
		}
	}
	if s.HTTPOnly {
		parts = append(parts, "httponly")
	}
	if s.SameSite != "" {
		parts = append(parts, "samesite="+s.SameSite)
	}
	if s.Secure {
		parts = append(parts, "secure")
	}
	if s.Path != "" {
		parts = append(parts, "path="+s.Path)
	}
	return strings.Join(parts, " ")
}

// parseSticky maps the parameters of a sticky directive onto the form. ok is
// false for another method and for anything the form cannot hold, such as a
// variable as samesite, so the directive is kept as written.
func parseSticky(params string) (s *Sticky, ok bool) {
	fields := strings.Fields(params)
	if len(fields) < 2 || fields[0] != "cookie" {
		return nil, false
	}
	s = &Sticky{Cookie: fields[1]}
	seen := make(map[string]bool, len(fields))
	for _, field := range fields[2:] {
		key, value, hasValue := strings.Cut(field, "=")
		if seen[key] || hasValue && value == "" {
			return nil, false
		}
		seen[key] = true
		switch {
		case key == "expires" && hasValue:
			s.Expires = value
		case key == "domain" && hasValue:
			s.Domain = value
		case key == "path" && hasValue:
			s.Path = value
		case key == "samesite" && hasValue:
			s.SameSite = strings.ToLower(value)
		case field == "httponly":
			s.HTTPOnly = true
		case field == "secure":
			s.Secure = true
		default:
			return nil, false
		}
	}
	return s, s.validate() == nil
}

// validateSessions checks the session cookie.
func (u *Upstream) validateSessions() error {
	if u.Sticky == nil {
		return nil
	}
	// nginx rejects a second sticky directive in the same upstream block.
	if reStickyAny.MatchString(u.ExtraDirectives) {
		return ErrStickyInExtraDirectives
	}
	return u.Sticky.validate()
}

// CheckSubmitted checks what only a person editing the group can answer for:
// that nginx has session persistence and drain mode, and that a new client
// still has a server to go to. Switching one server off or converting a block
// does not run it, so a group that works is never locked by it.
func (u *Upstream) CheckSubmitted() error {
	var draining, open bool
	for _, s := range u.Servers {
		draining = draining || s.Drain && !s.Down
		open = open || !s.Drain && !s.Down
	}
	if (u.Sticky != nil || draining) && !supportsSticky() {
		return cosy.WrapErrorWithParams(ErrStickyUnsupported, stickySince)
	}
	if u.Resolve && !supportsResolve() {
		return cosy.WrapErrorWithParams(ErrResolveUnsupported, resolveSince)
	}
	if draining && !open {
		return ErrAllServersDraining
	}
	return nil
}
