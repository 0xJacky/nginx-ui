package sitecheck

import (
	"errors"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
)

// maxDefaultRedirects is the limit net/http applies when a client has no
// redirect policy of its own.
const maxDefaultRedirects = 10

type redirectPolicy func(req *http.Request, via []*http.Request) error

// keepOperatorHeadersOnOrigin wraps a redirect policy so the headers an
// operator configured for a health check reach only the host they were
// configured for. They often carry an API key, and net/http copies every
// header except Authorization and Cookie to wherever a redirect points, so a
// checked site could otherwise send them to a host of its choice.
//
// The headers stay on a redirect to the same host or one of its subdomains,
// the rule net/http applies to Authorization, unless the redirect leaves HTTPS.
// The decision is made per hop against the first request, so they return when
// a later hop comes back. userAgent replaces a configured User-Agent that was
// removed.
func keepOperatorHeadersOnOrigin(headers map[string]string, userAgent string, next redirectPolicy) redirectPolicy {
	return func(req *http.Request, via []*http.Request) error {
		if len(via) > 0 && !sharesOperatorHeaders(via[0].URL, req.URL) {
			for name := range headers {
				req.Header.Del(name)
			}
			if req.Header.Get("User-Agent") == "" {
				req.Header.Set("User-Agent", userAgent)
			}
		}
		if next != nil {
			return next(req, via)
		}
		if len(via) >= maxDefaultRedirects {
			return errors.New("stopped after 10 redirects")
		}
		return nil
	}
}

// sharesOperatorHeaders reports whether a request to target may carry the
// headers configured for origin.
func sharesOperatorHeaders(origin, target *url.URL) bool {
	if origin.Scheme == "https" && target.Scheme != "https" {
		return false
	}
	originHost := strings.ToLower(origin.Hostname())
	targetHost := strings.ToLower(target.Hostname())
	if originHost == "" {
		return false
	}
	if targetHost == originHost {
		return true
	}
	// An address has no subdomains.
	if _, err := netip.ParseAddr(targetHost); err == nil {
		return false
	}
	return strings.HasSuffix(targetHost, "."+originHost)
}
