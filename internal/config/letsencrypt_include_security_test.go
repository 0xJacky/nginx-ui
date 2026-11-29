package config

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// certbotOptionsSSLNginx is the options-ssl-nginx.conf Certbot installs.
const certbotOptionsSSLNginx = `ssl_session_cache shared:le_nginx_SSL:10m;
ssl_session_timeout 1440m;
ssl_session_tickets off;

ssl_protocols TLSv1.2 TLSv1.3;
ssl_prefer_server_ciphers off;

ssl_ciphers "ECDHE-ECDSA-AES128-GCM-SHA256:ECDHE-RSA-AES128-GCM-SHA256:ECDHE-ECDSA-AES256-GCM-SHA384";
`

// certbotSite is a server block as Certbot leaves it after `certbot --nginx`.
const certbotSite = `server {
    server_name example.com;
    root /var/www/html;

    listen 443 ssl; # managed by Certbot
    ssl_certificate /etc/letsencrypt/live/example.com/fullchain.pem; # managed by Certbot
    ssl_certificate_key /etc/letsencrypt/live/example.com/privkey.pem; # managed by Certbot
    include /etc/letsencrypt/options-ssl-nginx.conf; # managed by Certbot
    ssl_dhparam /etc/letsencrypt/ssl-dhparams.pem; # managed by Certbot
}
`

// useLetsEncryptStandIn keeps the trusted include directories as shipped,
// with /etc/letsencrypt replaced by a temp dir holding Certbot's snippet.
func useLetsEncryptStandIn(t *testing.T) string {
	t.Helper()
	i := slices.Index(trustedIncludeDirs, "/etc/letsencrypt")
	if i < 0 {
		t.Fatal("/etc/letsencrypt is not a trusted include directory")
	}
	standIn := t.TempDir()
	dirs := slices.Clone(trustedIncludeDirs)
	dirs[i] = standIn
	useTrustedIncludeDirs(t, dirs...)
	writeIncludeTestFile(t, filepath.Join(standIn, "options-ssl-nginx.conf"), certbotOptionsSSLNginx)
	return standIn
}

// Certbot's sites include its shared TLS options, which nginx never writes,
// so a token or cluster sync may save them without the step-up.
func TestLetsEncryptIncludeNeedsNoStepUp(t *testing.T) {
	forEachTargetView(t, func(t *testing.T) {
		confDir := useDataValidationRoot(t)
		letsEncrypt := useLetsEncryptStandIn(t)
		site := filepath.Join(confDir, "sites-available", "example.com")

		for name, content := range map[string]string{
			"include":      "server { include /etc/letsencrypt/options-ssl-nginx.conf; }\n",
			"certbot site": certbotSite,
		} {
			t.Run(name, func(t *testing.T) {
				content = strings.ReplaceAll(content, "/etc/letsencrypt", letsEncrypt)
				if err := ValidateConfigFile(site, content); err != nil {
					t.Fatalf("certbot configuration rejected: %v", err)
				}
				if found, complete := FindRestrictedDirectives(site, content); !complete || len(found) != 0 {
					t.Fatalf("certbot configuration offered for confirmation: %v (complete=%v)", found, complete)
				}
			})
		}
	})
}

// Being trusted for includes, /etc/letsencrypt is kept out of reach of
// nginx's own writes, along with the directories it lies in.
func TestNginxWritesIntoLetsEncryptAreRestricted(t *testing.T) {
	forEachTargetView(t, func(t *testing.T) {
		confDir := useDataValidationRoot(t)
		letsEncrypt := useLetsEncryptStandIn(t)
		nginxConf := filepath.Join(confDir, "nginx.conf")

		statements := writePathAttackStatements(letsEncrypt)
		statements["access_log options"] = "access_log " + filepath.Join(letsEncrypt, "options-ssl-nginx.conf") + ";"
		statements["client_body_temp_path ancestor"] = "client_body_temp_path " + filepath.Dir(letsEncrypt) + ";"
		statements["proxy_temp_path itself"] = "proxy_temp_path " + letsEncrypt + ";"
		for name, statement := range statements {
			t.Run(name, func(t *testing.T) {
				directive := strings.Fields(statement)[0]
				content := "http {\n    " + statement + "\n}\n"
				requireStepUpRestricted(t, ValidateConfigFile(nginxConf, content), directive)
				if err := ValidateConfigFileWithRestricted(nginxConf, content, true); err != nil {
					t.Fatalf("step-up save rejected: %v", err)
				}
			})
		}
	})
}
