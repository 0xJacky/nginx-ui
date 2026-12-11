package site

import (
	"testing"

	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func setListenAddresses(t *testing.T, ipv4, ipv6 string) {
	t.Helper()
	originalIPv4 := settings.NginxSettings.ListenIPv4
	originalIPv6 := settings.NginxSettings.ListenIPv6
	settings.NginxSettings.ListenIPv4 = ipv4
	settings.NginxSettings.ListenIPv6 = ipv6
	t.Cleanup(func() {
		settings.NginxSettings.ListenIPv4 = originalIPv4
		settings.NginxSettings.ListenIPv6 = originalIPv6
	})
}

const plainHTTPAppConfig = `
server {
    listen 80;
    listen [::]:80;
    server_name example.com;
    location / {
        proxy_pass http://127.0.0.1:9000;
    }
}
`

const tlsOnlyConfig = `
server {
    listen 443 ssl;
    server_name example.com;
    ssl_certificate /etc/nginx/ssl/old/fullchain.cer;
    ssl_certificate_key /etc/nginx/ssl/old/private.key;
    location / {
        proxy_pass http://127.0.0.1:9000;
    }
}
`

// The TLS server the plan generates for a plain HTTP site follows the listen
// address settings, while the listens of the existing server stay as written.
func TestPlanHTTPSGeneratedTLSServerListen(t *testing.T) {
	tests := []struct {
		name      string
		ipv4      string
		ipv6      string
		wantHTTPS []string
	}{
		{name: "all interfaces", wantHTTPS: []string{"443 ssl", "[::]:443 ssl"}},
		{name: "ipv4 address", ipv4: "203.0.113.10", wantHTTPS: []string{"203.0.113.10:443 ssl", "[::]:443 ssl"}},
		{name: "both addresses", ipv4: "203.0.113.10", ipv6: "2001:db8::1", wantHTTPS: []string{"203.0.113.10:443 ssl", "[2001:db8::1]:443 ssl"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setListenAddresses(t, tt.ipv4, tt.ipv6)

			cfg := mustParseNgxConfig(t, plainHTTPAppConfig)
			plan, err := PlanHTTPS(cfg, HTTPSPlanRequest{
				Domains:             []string{"example.com"},
				ChallengeMethod:     HTTPSChallengeHTTP01,
				ChallengeLocation:   testChallengeLocation,
				RedirectHTTPToHTTPS: true,
				SiteDisabled:        true,
			})
			require.NoError(t, err)

			finalCfg, err := plan.BuildFinal(testCertPath, testKeyPath)
			require.NoError(t, err)
			_, final := rebuild(t, finalCfg)

			tls := tlsServers(final)
			require.Len(t, tls, 1)
			assert.Equal(t, tt.wantHTTPS, directiveValues(tls[0], "listen"))
			assert.Equal(t, []string{testCertPath}, directiveValues(tls[0], "ssl_certificate"))

			plain := plainServers(final)
			require.Len(t, plain, 1)
			assert.Equal(t, []string{"80", "[::]:80"}, directiveValues(plain[0], "listen"),
				"the listens of the existing server are not rewritten")
			assertCanonicalRedirect(t, plain[0])

			// The generated server is recognized as TLS by the site helpers.
			isTLS, _ := serverListenKinds(tls[0])
			assert.True(t, isTLS)
		})
	}
}

// The port-80 server the plan adds for a TLS-only site follows the listen
// address settings.
func TestPlanHTTPSAddedHTTPServerListen(t *testing.T) {
	tests := []struct {
		name     string
		ipv4     string
		ipv6     string
		wantHTTP []string
	}{
		{name: "all interfaces", wantHTTP: []string{"80", "[::]:80"}},
		{name: "ipv4 address", ipv4: "203.0.113.10", wantHTTP: []string{"203.0.113.10:80", "[::]:80"}},
		{name: "both addresses", ipv4: "203.0.113.10", ipv6: "2001:db8::1", wantHTTP: []string{"203.0.113.10:80", "[2001:db8::1]:80"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setListenAddresses(t, tt.ipv4, tt.ipv6)

			cfg := mustParseNgxConfig(t, tlsOnlyConfig)
			plan, err := PlanHTTPS(cfg, HTTPSPlanRequest{
				Domains:             []string{"example.com"},
				ChallengeMethod:     HTTPSChallengeHTTP01,
				ChallengeLocation:   testChallengeLocation,
				RedirectHTTPToHTTPS: true,
				SiteDisabled:        true,
			})
			require.NoError(t, err)

			_, staged := rebuild(t, plan.Staged)
			plain := plainServers(staged)
			require.Len(t, plain, 1)
			assert.Equal(t, tt.wantHTTP, directiveValues(plain[0], "listen"))

			finalCfg, err := plan.BuildFinal(testCertPath, testKeyPath)
			require.NoError(t, err)
			_, final := rebuild(t, finalCfg)
			tls := tlsServers(final)
			require.Len(t, tls, 1)
			assert.Equal(t, []string{"443 ssl"}, directiveValues(tls[0], "listen"),
				"the listens of the existing TLS server are not rewritten")
		})
	}
}
