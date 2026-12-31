package site

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestScanForSiteURLs(t *testing.T) {
	const certbotHTTPS = `server {
    server_name example.com www.example.com;

    location / {
        proxy_pass http://127.0.0.1:3000;
        proxy_set_header Host $host;
    }

    listen [::]:443 ssl ipv6only=on; # managed by Certbot
    listen 443 ssl; # managed by Certbot
    ssl_certificate /etc/letsencrypt/live/example.com/fullchain.pem; # managed by Certbot
    ssl_certificate_key /etc/letsencrypt/live/example.com/privkey.pem; # managed by Certbot
}
`
	const certbotRedirect = `server {
    if ($host = www.example.com) {
        return 301 https://$host$request_uri;
    } # managed by Certbot


    if ($host = example.com) {
        return 301 https://$host$request_uri;
    } # managed by Certbot


    listen 80;
    listen [::]:80;
    server_name example.com www.example.com;
    return 404; # managed by Certbot
}
`
	cases := map[string]struct {
		content string
		want    []string
	}{
		"site set up by Certbot": {
			certbotHTTPS + certbotRedirect,
			[]string{"https://example.com", "https://www.example.com"},
		},
		"Certbot without the redirect": {
			certbotHTTPS,
			[]string{"https://example.com", "https://www.example.com"},
		},
		"server_name and port below a location": {
			"server {\n    location /a {\n        root /a;\n    }\n    listen 8443 ssl;\n    server_name example.com;\n}\n",
			[]string{"https://example.com:8443"},
		},
		"server on one line": {
			"server { listen 8080; server_name example.com; root /srv; }\n",
			[]string{"http://example.com:8080"},
		},
		"servers in an http block": {
			"http {\n    server {\n        listen 80;\n        server_name a.example.com;\n    }\n    server {\n        listen 443 ssl;\n        server_name b.example.com;\n    }\n}\n",
			[]string{"http://a.example.com", "https://b.example.com"},
		},
		"redirect in location /": {
			"server {\n    listen 80;\n    server_name example.com;\n    location / {\n        return 301 https://$host$request_uri;\n    }\n}\n",
			[]string{"https://example.com"},
		},
		"redirect in location ^~ /": {
			"server {\n    listen 80;\n    server_name example.com;\n    location ^~ / {\n        return 301 https://$host$request_uri;\n    }\n}\n",
			[]string{"https://example.com"},
		},
		"redirect in a regex location": {
			"server {\n    listen 80;\n    server_name example.com;\n    location ~ ^/(?!\\.well-known) {\n        return 301 https://$host$request_uri;\n    }\n}\n",
			[]string{"https://example.com"},
		},
		"redirect in location ~ .*": {
			"server {\n    listen 80;\n    server_name example.com;\n    location ~ .* {\n        return 301 https://$host$request_uri;\n    }\n}\n",
			[]string{"https://example.com"},
		},
		"redirect behind a TLS proxy": {
			"server {\n    listen 80;\n    server_name example.com;\n    if ($http_x_forwarded_proto = http) {\n        return 301 https://$host$request_uri;\n    }\n}\n",
			[]string{"https://example.com"},
		},
		"redirect below a location": {
			"server {\n    listen 80;\n    server_name example.com;\n    location /.well-known/acme-challenge/ {\n        root /srv;\n    }\n    return 301 https://$host$request_uri;\n}\n",
			[]string{"https://example.com"},
		},
		"redirect in a server on one line": {
			"server { listen 80; server_name example.com; return 301 https://$host$request_uri; }\n",
			[]string{"https://example.com"},
		},
		"redirect to http below a location": {
			"server {\n    listen 80;\n    server_name example.com;\n    location /static {\n        root /srv;\n    }\n    return 301 http://www.example.com$request_uri;\n}\n",
			[]string{"http://example.com"},
		},
		"redirect of one page below a location": {
			"server {\n    listen 8080;\n    server_name example.com;\n    location / {\n        root /srv;\n    }\n    if ($request_uri = /old) {\n        return 301 https://other.example.org/new;\n    }\n}\n",
			[]string{"http://example.com:8080"},
		},
		"redirect of one page inside location /": {
			"server {\n    listen 80;\n    server_name example.com;\n    location /static {\n        root /srv;\n    }\n    location / {\n        if ($request_uri = /old) {\n            return 301 https://other.example.org/new;\n        }\n    }\n}\n",
			[]string{"http://example.com"},
		},
		"redirect only in the second server": {
			"server {\n    listen 80;\n    server_name a.example.com;\n    root /srv;\n}\nserver {\n    listen 80;\n    server_name b.example.com;\n    return 301 https://$host$request_uri;\n}\n",
			[]string{"http://a.example.com", "https://b.example.com"},
		},
		"include below a location": {
			"server {\n    server_name example.com;\n    location / {\n        root /srv;\n    }\n    include snippets/listen.conf;\n}\n",
			[]string{"https://example.com:8443"},
		},
		"listen in the text of a location": {
			"server {\n    listen 80;\n    server_name example.com;\n    location /help {\n        return 200 \"\nlisten 443 ssl;\n\";\n    }\n}\n",
			[]string{"http://example.com"},
		},
		"commented out server": {
			"# server {\n#     listen 443 ssl;\n#     server_name old.example.com;\n# }\nserver {\n    listen 80;\n    server_name example.com;\n}\n",
			[]string{"http://example.com"},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			configDir := t.TempDir()
			setupLogsTestSettings(t, configDir)
			require.NoError(t, os.MkdirAll(filepath.Join(configDir, "snippets"), 0o755))
			require.NoError(t, os.WriteFile(filepath.Join(configDir, "snippets", "listen.conf"), []byte("listen 8443 ssl;\n"), 0o644))

			const site = "urls-scan-test"
			path := filepath.Join(configDir, "sites-available", site)
			t.Cleanup(func() { _ = scanForSite(path, nil) })

			require.NoError(t, scanForSite(path, []byte(tc.content)))
			assert.ElementsMatch(t, tc.want, GetIndexedSite(site).Urls)
		})
	}
}

func TestScanForSiteIndexesTargetsOfBrokenConfig(t *testing.T) {
	configDir := t.TempDir()
	setupLogsTestSettings(t, configDir)

	const site = "broken-scan-test"
	path := filepath.Join(configDir, "sites-available", site)
	t.Cleanup(func() { _ = scanForSite(path, nil) })

	// The closing brace of the server is missing.
	content := "server {\n    listen 80;\n    server_name example.com;\n    access_log /var/log/nginx/broken.log;\n    location / {\n        proxy_pass http://127.0.0.1:3000;\n    }\n"
	require.NoError(t, scanForSite(path, []byte(content)))

	index := GetIndexedSite(site)
	assert.Empty(t, index.Urls)
	assert.Len(t, index.LogDirectives, 1)
	require.Len(t, index.ProxyTargets, 1)
	assert.Equal(t, "127.0.0.1", index.ProxyTargets[0].Host)
	assert.Equal(t, "3000", index.ProxyTargets[0].Port)
}
