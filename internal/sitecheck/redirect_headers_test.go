package sitecheck

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"

	"github.com/0xJacky/Nginx-UI/model"
	"github.com/stretchr/testify/require"
)

// headerRecorder keeps the headers of every request a test server received.
type headerRecorder struct {
	mu   sync.Mutex
	seen []http.Header
}

func (r *headerRecorder) record(req *http.Request) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.seen = append(r.seen, req.Header.Clone())
}

func (r *headerRecorder) requests() []http.Header {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]http.Header(nil), r.seen...)
}

// onLocalhost returns the URL of a test server under the name localhost, a
// different host than the 127.0.0.1 it listens on.
func onLocalhost(t *testing.T, server *httptest.Server) string {
	t.Helper()
	parsed, err := url.Parse(server.URL)
	require.NoError(t, err)
	require.Equal(t, "127.0.0.1", parsed.Hostname())
	return "http://localhost:" + parsed.Port()
}

var operatorHeaders = map[string]string{
	"X-Api-Key":     "operator-secret",
	"authorization": "Bearer operator-token",
	"User-Agent":    "operator-agent",
}

func TestHealthCheckKeepsOperatorHeadersFromAnotherHost(t *testing.T) {
	var other headerRecorder
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		other.record(req)
		w.WriteHeader(http.StatusOK)
	}))
	defer target.Close()

	var origin headerRecorder
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		origin.record(req)
		http.Redirect(w, req, onLocalhost(t, target)+"/collect", http.StatusFound)
	}))
	defer source.Close()

	result, err := NewEnhancedSiteChecker().CheckSiteWithConfig(context.Background(), source.URL, &model.HealthCheckConfig{
		Protocol: "http", Method: "GET", Path: "/", ExpectedStatus: []int{200},
		Headers: operatorHeaders,
	})
	require.NoError(t, err)
	require.Equal(t, StatusOnline, result.Info.Status)

	require.Len(t, origin.requests(), 1)
	require.Equal(t, "operator-secret", origin.requests()[0].Get("X-Api-Key"), "the checked host lost its header")

	require.Len(t, other.requests(), 1)
	received := other.requests()[0]
	require.Empty(t, received.Get("X-Api-Key"), "a configured header followed the redirect to another host")
	require.Empty(t, received.Get("Authorization"))
	require.Equal(t, "Nginx-UI Enhanced Checker/2.0", received.Get("User-Agent"))
}

func TestHealthCheckKeepsOperatorHeadersOnTheSameHost(t *testing.T) {
	var recorder headerRecorder
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		recorder.record(req)
		if req.URL.Path != "/ready" {
			http.Redirect(w, req, "/ready", http.StatusFound)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	result, err := NewEnhancedSiteChecker().CheckSiteWithConfig(context.Background(), server.URL, &model.HealthCheckConfig{
		Protocol: "http", Method: "GET", Path: "/", ExpectedStatus: []int{200},
		Headers: operatorHeaders,
	})
	require.NoError(t, err)
	require.Equal(t, StatusOnline, result.Info.Status)

	require.Len(t, recorder.requests(), 2)
	for _, received := range recorder.requests() {
		require.Equal(t, "operator-secret", received.Get("X-Api-Key"))
		require.Equal(t, "operator-agent", received.Get("User-Agent"))
	}
}

func TestHealthCheckReturnsOperatorHeadersWhenARedirectComesBack(t *testing.T) {
	var origin headerRecorder
	var sourceURL string
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		http.Redirect(w, req, sourceURL+"/back", http.StatusFound)
	}))
	defer target.Close()
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		origin.record(req)
		if req.URL.Path != "/back" {
			http.Redirect(w, req, onLocalhost(t, target)+"/", http.StatusFound)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer source.Close()
	sourceURL = source.URL

	_, err := NewEnhancedSiteChecker().CheckSiteWithConfig(context.Background(), source.URL, &model.HealthCheckConfig{
		Protocol: "http", Method: "GET", Path: "/", ExpectedStatus: []int{200},
		Headers: operatorHeaders,
	})
	require.NoError(t, err)
	require.Len(t, origin.requests(), 2)
	require.Equal(t, "operator-secret", origin.requests()[1].Get("X-Api-Key"))
}

func TestHealthCheckRedirectLimitStillApplies(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		http.Redirect(w, req, req.URL.Path+"x", http.StatusFound)
	}))
	defer server.Close()

	config := &model.HealthCheckConfig{
		Protocol: "http", Method: "GET", Path: "/", ExpectedStatus: []int{200},
		Headers: operatorHeaders,
	}
	_, err := NewEnhancedSiteChecker().CheckSiteWithConfig(context.Background(), server.URL, config)
	require.ErrorContains(t, err, "stopped after 10 redirects")

	_, err = NewEnhancedSiteChecker().CheckSiteWithSiteConfig(context.Background(), server.URL, &model.SiteConfig{
		HealthCheckConfig: config, FollowRedirects: true, MaxRedirects: 2,
	})
	require.ErrorContains(t, err, "stopped after 2 redirects")
}

func TestSharesOperatorHeaders(t *testing.T) {
	cases := []struct {
		origin, target string
		want           bool
	}{
		{"https://example.com/", "https://example.com/health", true},
		{"https://example.com/", "https://example.com:8443/health", true},
		{"https://example.com/", "https://EXAMPLE.com/health", true},
		{"https://example.com/", "https://www.example.com/", true},
		{"http://example.com/", "https://example.com/", true},
		{"https://example.com/", "http://example.com/", false},
		{"https://example.com/", "https://example.org/", false},
		{"https://example.com/", "https://evilexample.com/", false},
		{"https://example.com/", "https://example.com.evil.test/", false},
		{"https://www.example.com/", "https://example.com/", false},
		{"http://1.1.1.1/", "http://1.1.1.1:8080/", true},
		{"http://1.1/", "http://1.1.1.1/", false},
		{"http://10.0.0.1/", "http://10.0.0.2/", false},
		{"http://[::1]/", "http://[::1]:8080/", true},
		{"http://[::1]/", "http://127.0.0.1/", false},
	}
	for _, c := range cases {
		origin, err := url.Parse(c.origin)
		require.NoError(t, err)
		target, err := url.Parse(c.target)
		require.NoError(t, err)
		require.Equal(t, c.want, sharesOperatorHeaders(origin, target), "%s to %s", c.origin, c.target)
	}
	require.False(t, sharesOperatorHeaders(&url.URL{Scheme: "http"}, &url.URL{Scheme: "http"}), "an empty host")
}
