package site

import (
	"strings"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/access_list"
	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	accessInclude = "    include nginx-ui/access/lan.conf;\n"

	accessHTTPServer = `server {
    listen 80;
    server_name example.com;
ACCESS    location / {
        proxy_pass http://127.0.0.1:9000;
    }
}
`
	accessPendingTLSServer = `server {
    listen 443 ssl;
    server_name example.com;
ACCESS    location / {
        proxy_pass http://127.0.0.1:9000;
    }
}
`
	accessCertifiedTLSServer = `server {
    listen 443 ssl;
    server_name example.com;
    ssl_certificate /etc/nginx/ssl/old.cer;
    ssl_certificate_key /etc/nginx/ssl/old.key;
ACCESS    location / {
        proxy_pass http://127.0.0.1:9000;
    }
}
`
	accessRedirectServer = `server {
    listen 80;
    server_name example.com;
ACCESS    location / {
        return 301 https://$host$request_uri;
    }
}
`
	accessPendingMixedServer = `server {
    listen 80;
    listen 443 ssl;
    server_name example.com;
ACCESS    location / {
        proxy_pass http://127.0.0.1:9000;
    }
}
`
	accessCertifiedMixedServer = `server {
    listen 80;
    listen 443 ssl;
    server_name example.com;
    ssl_certificate /etc/nginx/ssl/old.cer;
    ssl_certificate_key /etc/nginx/ssl/old.key;
ACCESS    location / {
        proxy_pass http://127.0.0.1:9000;
    }
}
`
	accessOtherServer = `server {
    listen 80;
    server_name other.test;
ACCESS    location ~ /.well-known/acme-challenge {
        proxy_pass http://127.0.0.1:9180;
    }
}
`
)

// accessShapes reach every place where the flow installs a challenge location.
// A pending TLS server has no certificate yet. The flow refuses it when it has
// an include, so it never uses a list itself.
var accessShapes = []struct {
	name     string
	config   string
	redirect bool
	pending  bool
}{
	{name: "HTTP server", config: accessHTTPServer},
	{name: "HTTP server with redirect", config: accessHTTPServer, redirect: true},
	{name: "pending TLS server only", config: accessPendingTLSServer, pending: true},
	{name: "pending TLS server only with redirect", config: accessPendingTLSServer, redirect: true, pending: true},
	{name: "certified TLS server only", config: accessCertifiedTLSServer, redirect: true},
	{name: "redirect and pending TLS server", config: accessRedirectServer + accessPendingTLSServer, redirect: true, pending: true},
	{name: "redirect and certified TLS server", config: accessRedirectServer + accessCertifiedTLSServer, redirect: true},
	{name: "pending combined server", config: accessPendingMixedServer, pending: true},
	{name: "pending combined server with redirect", config: accessPendingMixedServer, redirect: true, pending: true},
	{name: "certified combined server", config: accessCertifiedMixedServer, redirect: true},
}

func accessConfig(config, access string) string {
	return strings.ReplaceAll(config, "ACCESS", access)
}

// requireChallengeAccess checks that exactly the challenge locations of the
// servers that use a list carry the exception.
func requireChallengeAccess(t *testing.T, content string) (restricted int) {
	t.Helper()
	states, err := access_list.State(content)
	require.NoError(t, err, content)
	for _, server := range states {
		want := access_list.ModeInherit
		if server.Mode == access_list.ModeList {
			restricted++
			want = access_list.ModeACME
		}
		challenges := 0
		for _, location := range server.Locations {
			if !location.ACME {
				assert.Equal(t, access_list.ModeInherit, location.Mode, "location %s must stay restricted:\n%s", location.Path, content)
				continue
			}
			challenges++
			assert.Equal(t, want, location.Mode, "server %d:\n%s", server.Index, content)
		}
		assert.Equal(t, 1, challenges, content)
	}
	assert.Equal(t, restricted, strings.Count(content, access_list.ACMEMarker), content)
	assert.Equal(t, restricted, strings.Count(content, "allow all;"), content)
	return restricted
}

func TestPlanHTTPSKeepsChallengeReachableOnRestrictedSite(t *testing.T) {
	for _, shape := range accessShapes {
		if shape.pending {
			continue
		}
		t.Run(shape.name, func(t *testing.T) {
			req := HTTPSPlanRequest{
				Domains:             []string{"example.com"},
				RedirectHTTPToHTTPS: shape.redirect,
			}
			// The list is applied the way the site editor does it.
			config := accessConfig(shape.config, "")
			var changes []access_list.Change
			for i := range mustParseNgxConfig(t, config).Servers {
				changes = append(changes, access_list.Change{Server: i, Mode: access_list.ModeList, Slug: "lan"})
			}
			restrictedConfig, err := access_list.Apply(config, changes)
			require.NoError(t, err)

			_, _, _, stagedText, finalText := planFor(t, restrictedConfig, req)
			assert.Positive(t, requireChallengeAccess(t, stagedText))
			assert.Positive(t, requireChallengeAccess(t, finalText))

			// Enabling HTTPS again and applying the list again change nothing.
			_, _, _, againStaged, againFinal := planFor(t, finalText, req)
			assert.Equal(t, finalText, againStaged)
			assert.Equal(t, finalText, againFinal)

			reapplied, err := access_list.Apply(finalText, nil)
			require.NoError(t, err)
			assert.Equal(t, finalText, reapplied)

			// Removing the list removes the exception as well.
			changes = nil
			for i := range mustParseNgxConfig(t, finalText).Servers {
				changes = append(changes, access_list.Change{Server: i, Mode: access_list.ModePublic})
			}
			public, err := access_list.Apply(finalText, changes)
			require.NoError(t, err)
			assert.Zero(t, requireChallengeAccess(t, public))
			assert.NotContains(t, public, "nginx-ui/access/")
		})
	}
}

func TestPlanHTTPSKeepsChallengeReachableNextToPendingTLSServer(t *testing.T) {
	config := accessConfig(accessRedirectServer, accessInclude) + accessConfig(accessPendingTLSServer, "")
	for _, redirect := range []bool{false, true} {
		_, _, _, stagedText, finalText := planFor(t, config, HTTPSPlanRequest{
			Domains:             []string{"example.com"},
			RedirectHTTPToHTTPS: redirect,
			SiteDisabled:        true,
		})
		assert.Equal(t, 1, requireChallengeAccess(t, stagedText))
		// The generated redirect serves nothing that a list could protect.
		want := 1
		if redirect {
			want = 0
		}
		assert.Equal(t, want, requireChallengeAccess(t, finalText))
	}
}

// The challenge location is the template, byte for byte, when Nginx UI does
// not restrict the server. Rules written by hand are left to the user.
func TestPlanHTTPSLeavesChallengeUnchangedWithoutAccessList(t *testing.T) {
	for name, access := range map[string]string{
		"public":             "",
		"hand-written rules": "    allow 192.0.2.0/24;\n    deny all;\n",
		"unrelated include":  "    include snippets/site.conf;\n",
	} {
		for _, shape := range accessShapes {
			if shape.pending && strings.Contains(access, "include") {
				continue
			}
			t.Run(name+"/"+shape.name, func(t *testing.T) {
				plan, err := PlanHTTPS(mustParseNgxConfig(t, accessConfig(shape.config, access)), HTTPSPlanRequest{
					Domains:             []string{"example.com"},
					RedirectHTTPToHTTPS: shape.redirect,
					SiteDisabled:        shape.pending,
					ChallengeLocation:   testChallengeLocation,
				})
				require.NoError(t, err)
				final, err := plan.BuildFinal(testCertPath, testKeyPath)
				require.NoError(t, err)

				for _, cfg := range []*nginx.NgxConfig{plan.Staged, final} {
					for _, server := range cfg.Servers {
						for _, location := range server.Locations {
							if isChallengeLocation(location) {
								assert.Equal(t, testChallengeLocation, location)
							}
						}
					}
				}
			})
		}
	}
}

func TestPlanHTTPSDoesNotTouchAccessOfOtherServers(t *testing.T) {
	config := accessConfig(accessHTTPServer, "") + accessConfig(accessOtherServer, accessInclude)
	_, staged, final, _, _ := planFor(t, config, HTTPSPlanRequest{Domains: []string{"example.com"}, RedirectHTTPToHTTPS: true})
	for _, cfg := range []*nginx.NgxConfig{staged, final} {
		found := false
		for _, server := range cfg.Servers {
			if serverNames(server) != "other.test" {
				continue
			}
			found = true
			require.Len(t, server.Locations, 1)
			assert.NotContains(t, server.Locations[0].Content, "allow")
		}
		assert.True(t, found)
	}
}
