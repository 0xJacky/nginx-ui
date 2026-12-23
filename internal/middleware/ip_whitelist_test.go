package middleware

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func whitelistStatus(t *testing.T, trustedProxies, whitelist []string,
	remoteAddr, forwardedFor string,
) int {
	t.Helper()

	originalWhitelist := settings.AuthSettings.IPWhiteList
	t.Cleanup(func() {
		settings.AuthSettings.IPWhiteList = originalWhitelist
	})
	settings.AuthSettings.IPWhiteList = whitelist

	engine := gin.New()
	require.NoError(t, engine.SetTrustedProxies(trustedProxies))
	engine.Use(IPWhiteList())
	engine.GET("/", func(c *gin.Context) {
		c.Status(http.StatusNoContent)
	})

	request := httptest.NewRequest(http.MethodGet, "/", nil)
	request.RemoteAddr = remoteAddr
	if forwardedFor != "" {
		request.Header.Set("X-Forwarded-For", forwardedFor)
	}
	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, request)
	return recorder.Code
}

func TestIPWhiteListUsesValidatedForwardedClientIP(t *testing.T) {
	require.Equal(t, http.StatusForbidden, whitelistStatus(t,
		[]string{"127.0.0.1"}, []string{"203.0.113.20"},
		"127.0.0.1:1234", "198.51.100.20"))

	require.Equal(t, http.StatusNoContent, whitelistStatus(t,
		[]string{"127.0.0.1"}, []string{"198.51.100.20"},
		"127.0.0.1:1234", "198.51.100.20"))
}

func TestIPWhiteListRejectsSpoofedHeaderFromUntrustedPeer(t *testing.T) {
	require.Equal(t, http.StatusForbidden, whitelistStatus(t,
		nil, []string{"203.0.113.20"},
		"198.51.100.20:1234", "203.0.113.20"))
}

func TestIPWhiteListFailsClosedWhenClientIPIsInvalid(t *testing.T) {
	require.Equal(t, http.StatusForbidden, whitelistStatus(t,
		nil, []string{"203.0.113.20"},
		"invalid-remote-address", ""))
}

func TestIPWhiteListKeepsDirectLoopbackCompatibility(t *testing.T) {
	require.Equal(t, http.StatusNoContent, whitelistStatus(t,
		nil, []string{"203.0.113.20"},
		"127.0.0.1:1234", ""))
	require.Equal(t, http.StatusNoContent, whitelistStatus(t,
		nil, []string{"2001:db8::20"},
		"[::1]:1234", ""))
}

func TestIPWhiteListMatchesNetworksAndEquivalentAddresses(t *testing.T) {
	cases := []struct {
		name   string
		list   []string
		client string
		want   int
	}{
		{"inside an IPv4 network", []string{"10.0.0.0/8"}, "10.20.30.40", http.StatusNoContent},
		{"outside an IPv4 network", []string{"10.0.0.0/8"}, "11.0.0.1", http.StatusForbidden},
		{"network written with host bits", []string{"192.0.2.77/24"}, "192.0.2.5", http.StatusNoContent},
		{"inside an IPv6 network", []string{"2001:db8::/32"}, "2001:db8:1::9", http.StatusNoContent},
		{"outside an IPv6 network", []string{"2001:db8::/32"}, "2001:db9::9", http.StatusForbidden},
		{"IPv4 client, IPv6 catch-all", []string{"::/0"}, "192.0.2.5", http.StatusForbidden},
		{"IPv6 address in long form", []string{"2001:0db8:0000:0000:0000:0000:0000:0020"}, "2001:db8::20", http.StatusNoContent},
		{"IPv4-mapped entry", []string{"::ffff:192.0.2.5"}, "192.0.2.5", http.StatusNoContent},
		{"any matching entry is enough", []string{"203.0.113.1", "198.51.100.0/24"}, "198.51.100.9", http.StatusNoContent},
		{"invalid entries match nothing", []string{"10.0.0.0/99", "example.com", ""}, "10.0.0.1", http.StatusForbidden},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			host := tc.client
			if strings.Contains(host, ":") {
				host = "[" + host + "]"
			}
			require.Equal(t, tc.want, whitelistStatus(t, nil, tc.list, host+":1234", ""))
		})
	}
}
