package transport

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/uozi-tech/cosy/logger"
)

// maxACMERetryAfter is the longest Retry-After an ACME request waits for.
//
// lego retries 429 and 5xx responses after the delay the server asks for,
// without an upper bound. Let's Encrypt answers a hit rate limit with the time
// until the limit resets, often hours, and the issuance lock is held during
// that wait, so a single rate limited certificate would block all the others.
// Beyond this limit the request fails at once, and the renewal worker or the
// user tries again later.
const maxACMERetryAfter = 10 * time.Second

// NewACMETransport returns the transport of an ACME client, which reaches the
// CA through proxyURL unless it is empty.
func NewACMETransport(proxyURL string) (http.RoundTripper, error) {
	t, err := NewTransport(WithProxy(proxyURL))
	if err != nil {
		return nil, err
	}
	return &acmeRetryLimiter{next: t}, nil
}

// acmeRetryLimiter keeps lego from waiting longer than maxACMERetryAfter.
type acmeRetryLimiter struct {
	next http.RoundTripper
}

// RoundTrip replaces the status code of a response lego would wait too long
// for with one it does not retry. Only the status code changes: lego builds
// its error from the problem document in the body, which repeats the original
// status, and from the Retry-After header, so the caller still gets the error
// of the CA.
func (l *acmeRetryLimiter) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := l.next.RoundTrip(req)
	if err != nil {
		return resp, err
	}

	final := resp.StatusCode
	switch {
	case resp.StatusCode == http.StatusTooManyRequests:
		final = http.StatusBadRequest
	case resp.StatusCode >= http.StatusInternalServerError:
		final = http.StatusNotImplemented
	default:
		return resp, nil
	}

	delay := parseRetryAfter(resp.Header.Get("Retry-After"), time.Now())
	if delay <= maxACMERetryAfter {
		return resp, nil
	}

	logger.Warnf("ACME server %s answered %d and asks to retry after %s, giving up for now",
		req.URL.Host, resp.StatusCode, delay.Round(time.Second))
	resp.StatusCode = final
	return resp, nil
}

// CloseIdleConnections lets http.Client.CloseIdleConnections reach the
// wrapped transport.
func (l *acmeRetryLimiter) CloseIdleConnections() {
	if closer, ok := l.next.(interface{ CloseIdleConnections() }); ok {
		closer.CloseIdleConnections()
	}
}

// parseRetryAfter returns the delay of a Retry-After header, which holds
// either a number of seconds or an HTTP date. It is zero when the header is
// missing, invalid or in the past.
func parseRetryAfter(value string, now time.Time) time.Duration {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0
	}
	if seconds, err := strconv.ParseInt(value, 10, 32); err == nil {
		return max(0, time.Duration(seconds)*time.Second)
	}
	if at, err := http.ParseTime(value); err == nil {
		return max(0, at.Sub(now))
	}
	return 0
}
