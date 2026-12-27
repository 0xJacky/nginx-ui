package transport

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestACMERetryLimiterStatus(t *testing.T) {
	date := time.Now().Add(2 * time.Hour).UTC().Format(http.TimeFormat)
	tests := []struct {
		name       string
		status     int
		retryAfter string
		want       int
	}{
		{"rate limit resets in hours", http.StatusTooManyRequests, "120960", http.StatusBadRequest},
		{"rate limit with a date", http.StatusTooManyRequests, date, http.StatusBadRequest},
		{"short rate limit", http.StatusTooManyRequests, "3", http.StatusTooManyRequests},
		{"rate limit without a delay", http.StatusTooManyRequests, "", http.StatusTooManyRequests},
		{"invalid delay", http.StatusTooManyRequests, "soon", http.StatusTooManyRequests},
		{"server error with a long delay", http.StatusInternalServerError, "60", http.StatusNotImplemented},
		{"server error without a delay", http.StatusBadGateway, "", http.StatusBadGateway},
		{"order polling hint", http.StatusOK, "21600", http.StatusOK},
		{"certificate not found", http.StatusNotFound, "60", http.StatusNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			limiter := &acmeRetryLimiter{next: roundTripperFunc(func(*http.Request) (*http.Response, error) {
				header := http.Header{}
				if tt.retryAfter != "" {
					header.Set("Retry-After", tt.retryAfter)
				}
				return &http.Response{
					StatusCode: tt.status,
					Header:     header,
					Body:       io.NopCloser(strings.NewReader("problem")),
				}, nil
			})}

			req, err := http.NewRequest(http.MethodPost, "https://ca.example.com/order", nil)
			require.NoError(t, err)
			resp, err := limiter.RoundTrip(req)
			require.NoError(t, err)
			defer resp.Body.Close()

			assert.Equal(t, tt.want, resp.StatusCode)
			assert.Equal(t, tt.retryAfter, resp.Header.Get("Retry-After"))
			body, err := io.ReadAll(resp.Body)
			require.NoError(t, err)
			assert.Equal(t, "problem", string(body))
		})
	}
}

func TestNewACMETransportRejectsAnInvalidProxy(t *testing.T) {
	for _, proxy := range []string{"https://[::1]:namedport", "http://user:pass/word@proxy.example:3128", "user_1:pass@proxy.example:3128"} {
		_, err := NewACMETransport(proxy)
		require.Error(t, err)
		// The error is stored with the certificate.
		assert.NotContains(t, err.Error(), "pass")
		assert.Contains(t, ProxyErrorDetail(fmt.Errorf("request: %w", err)), proxy)
	}
}
