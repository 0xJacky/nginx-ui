package middleware

import (
	"io"
	"net/http"
	"slices"
	"strings"

	"github.com/0xJacky/Nginx-UI/internal/sso"
	"golang.org/x/net/http/httpguts"
)

const (
	// OIDCStateCookieName and CasdoorStateCookieName bind a login through an
	// identity provider to the browser that started it. They hold its secret, see
	// sso.Login.
	OIDCStateCookieName    = sso.OIDCCookieName
	CasdoorStateCookieName = sso.CasdoorCookieName
	// webUISecureSessionCookieName is set by the web UI itself, to share the
	// two-factor session between tabs (app/src/pinia/moudule/user.ts).
	webUISecureSessionCookieName = "secure_session_id"
)

// hostCookieNames are the cookies of Nginx UI in the browser.
var hostCookieNames = []string{
	SecureSessionCookieName,
	insecureSecureSessionCookieName,
	OIDCStateCookieName,
	CasdoorStateCookieName,
	webUISecureSessionCookieName,
}

// SetCookieAllowed decides about one Set-Cookie value of a relayed answer.
type SetCookieAllowed func(setCookie string) bool

// NoCookieAllowed is the rule for the answers of a node. The browser is on the
// controller's origin, where a node's cookies carry the same names as the
// controller's own and would replace them. Nothing needs them: the browser's
// cookies are not sent to a node.
func NoCookieAllowed(string) bool { return false }

// PluginCookieAllowed is the rule for the answers of a plugin, which may set
// any cookie but those of Nginx UI. The name is read as a browser reads it. A
// cookie without a valid name is refused too: a browser stores "=name=value"
// without a name and sends it back as "name=value".
func PluginCookieAllowed(setCookie string) bool {
	pair, _, _ := strings.Cut(setCookie, ";")
	name, _, ok := strings.Cut(pair, "=")
	name = strings.Trim(name, " \t\r\n")
	return ok && httpguts.ValidHeaderFieldName(name) && !slices.Contains(hostCookieNames, name)
}

// FilterCookieHeaders removes from the headers or trailers of an answer the
// Set-Cookie values that are not allowed, and Clear-Site-Data, which makes the
// browser delete the cookies and the storage of Nginx UI. The casing of the
// keys does not matter.
func FilterCookieHeaders(header http.Header, allowed SetCookieAllowed) {
	for key, values := range header {
		name := strings.TrimPrefix(key, http.TrailerPrefix)
		if strings.EqualFold(name, "Clear-Site-Data") {
			delete(header, key)
			continue
		}
		if !strings.EqualFold(name, "Set-Cookie") {
			continue
		}
		kept := slices.DeleteFunc(slices.Clone(values), func(value string) bool { return !allowed(value) })
		if len(kept) == 0 {
			delete(header, key)
			continue
		}
		header[key] = kept
	}
}

// cookieFilterTransport filters the cookies of every answer before a
// httputil.ReverseProxy sees it. ModifyResponse would be too early for the
// trailers. Interim 1xx answers are not passed on: gin only records their
// status, and the proxy then clears their headers.
type cookieFilterTransport struct {
	base    http.RoundTripper
	allowed SetCookieAllowed
}

// NewCookieFilterTransport returns a transport for a reverse proxy that applies
// FilterCookieHeaders to every answer.
func NewCookieFilterTransport(base http.RoundTripper, allowed SetCookieAllowed) http.RoundTripper {
	return &cookieFilterTransport{base: base, allowed: allowed}
}

func (t *cookieFilterTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.base.RoundTrip(req)
	if err != nil {
		return resp, err
	}
	FilterCookieHeaders(resp.Header, t.allowed)
	FilterCookieHeaders(resp.Trailer, t.allowed)
	// After a protocol switch the body is the connection, which the proxy
	// needs as it is. It has no trailers.
	if resp.Body != nil && resp.StatusCode != http.StatusSwitchingProtocols {
		resp.Body = &cookieFilterBody{ReadCloser: resp.Body, resp: resp, allowed: t.allowed}
	}
	return resp, nil
}

// cookieFilterBody filters the trailers, which net/http fills in when the
// body ends.
type cookieFilterBody struct {
	io.ReadCloser
	resp    *http.Response
	allowed SetCookieAllowed
}

func (b *cookieFilterBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if err != nil {
		FilterCookieHeaders(b.resp.Trailer, b.allowed)
	}
	return n, err
}
