package site

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/tufanbarisyildirim/gonginx/parser"
	cSettings "github.com/uozi-tech/cosy/settings"
)

// setupMaintenanceTestSettings snapshots and restores the settings globals mutated
// by maintenance-config tests, then installs canonical test values. Pass
// nginxConfigDir == "" to leave settings.NginxSettings.ConfigDir at its prior
// value (still restored on cleanup).
func setupMaintenanceTestSettings(t *testing.T, nginxConfigDir string) {
	t.Helper()
	originalListener := *settings.ListenerSettings
	t.Cleanup(func() { *settings.ListenerSettings = originalListener })
	*settings.ListenerSettings = settings.Listener{}
	originalPort := cSettings.ServerSettings.Port
	originalHTTPS := cSettings.ServerSettings.EnableHTTPS
	originalChallengePort := settings.CertSettings.HTTPChallengePort
	originalConfigDir := settings.NginxSettings.ConfigDir
	originalBypassIP := settings.NginxSettings.MaintenanceBypassIP
	originalMaintenanceHost := settings.NginxSettings.MaintenanceHost
	t.Cleanup(func() {
		cSettings.ServerSettings.Port = originalPort
		cSettings.ServerSettings.EnableHTTPS = originalHTTPS
		settings.CertSettings.HTTPChallengePort = originalChallengePort
		settings.NginxSettings.ConfigDir = originalConfigDir
		settings.NginxSettings.MaintenanceBypassIP = originalBypassIP
		settings.NginxSettings.MaintenanceHost = originalMaintenanceHost
	})

	if nginxConfigDir != "" {
		settings.NginxSettings.ConfigDir = nginxConfigDir
	}
	cSettings.ServerSettings.Port = 9000
	cSettings.ServerSettings.EnableHTTPS = false
	settings.CertSettings.HTTPChallengePort = "9180"
	settings.NginxSettings.MaintenanceHost = ""
	settings.NginxSettings.MaintenanceBypassIP = ""
}

func TestCreateMaintenanceConfig_BypassPreservesOriginalSite(t *testing.T) {
	setupMaintenanceTestSettings(t, "")
	settings.NginxSettings.MaintenanceBypassIP = "203.0.113.10"

	p := parser.NewStringParser(`server {
    listen 80;
    server_name example.com;
    root /srv/example;
    location /api {
        proxy_pass http://backend;
    }
}`, parser.WithSkipValidDirectivesErr())
	conf, err := p.Parse()
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	content := createMaintenanceConfig(conf, "", "example.com")
	for _, expected := range []string{
		"203.0.113.10 1;",
		"root /srv/example;",
		"location /api",
		"proxy_pass http://backend;",
		"return 418;",
		"rewrite ^ /pages/maintenance break;",
	} {
		if !strings.Contains(content, expected) {
			t.Fatalf("maintenance config missing %q:\n%s", expected, content)
		}
	}
}

func TestCreateMaintenanceConfig_BypassPreservesServerLuaBlock(t *testing.T) {
	setupMaintenanceTestSettings(t, "")
	settings.NginxSettings.MaintenanceBypassIP = "203.0.113.10"

	p := parser.NewStringParser(`server {
    listen 443 ssl;
    server_name example.com;
    ssl_certificate_by_lua_block {
        auto_ssl:ssl_certificate()
    }
}`, parser.WithSkipValidDirectivesErr())
	conf, err := p.Parse()
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	content := createMaintenanceConfig(conf, "", "example.com")
	if !strings.Contains(content, "203.0.113.10 1;") || !strings.Contains(content, "auto_ssl:ssl_certificate()") {
		t.Fatalf("maintenance config = %q, want the bypass site to keep its Lua block", content)
	}
}

func TestCreateMaintenanceConfig_InvalidBypassUsesRegularMaintenance(t *testing.T) {
	setupMaintenanceTestSettings(t, "")
	settings.NginxSettings.MaintenanceBypassIP = "203.0.113.10; return 200"

	p := parser.NewStringParser(`server {
    listen 80;
    server_name example.com;
    root /srv/example;
}`, parser.WithSkipValidDirectivesErr())
	conf, err := p.Parse()
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	content := createMaintenanceConfig(conf, "", "example.com")
	if strings.Contains(content, "203.0.113.10") || strings.Contains(content, "root /srv/example") {
		t.Fatalf("invalid bypass leaked into maintenance config:\n%s", content)
	}
}

func TestCreateMaintenanceConfig_PreservesForwardedHost(t *testing.T) {
	setupMaintenanceTestSettings(t, "")

	p := parser.NewStringParser(`server {
    listen 80;
    server_name example.com;
}`, parser.WithSkipValidDirectivesErr())

	conf, err := p.Parse()
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	content := createMaintenanceConfig(conf, "", "")

	if !strings.Contains(content, "proxy_set_header X-Forwarded-Host $http_host;") {
		t.Fatalf("maintenance config = %q, want forwarded host header preservation", content)
	}

	if !strings.Contains(content, "proxy_set_header X-Forwarded-Proto $scheme;") {
		t.Fatalf("maintenance config = %q, want forwarded proto header preservation", content)
	}

	if !strings.Contains(content, "proxy_pass http://127.0.0.1:9000;") {
		t.Fatalf("maintenance config = %q, want proxy to nginx-ui backend", content)
	}
}

func TestCreateMaintenanceConfig_UsesConfiguredMaintenanceHost(t *testing.T) {
	setupMaintenanceTestSettings(t, "")
	settings.NginxSettings.MaintenanceHost = "https://maintenance.internal:9443"

	p := parser.NewStringParser(`server {
    listen 443 ssl;
    server_name example.com;
}`, parser.WithSkipValidDirectivesErr())
	conf, err := p.Parse()
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	content := createMaintenanceConfig(conf, "", "example.com")
	if !strings.Contains(content, "proxy_pass https://maintenance.internal:9443;") {
		t.Fatalf("maintenance config = %q, want configured maintenance host", content)
	}
	if !strings.Contains(content, "proxy_pass http://127.0.0.1:9000;") {
		t.Fatalf("maintenance config = %q, want metadata endpoint to stay on the local listener", content)
	}
}

// TestDisableMaintenanceRestoresMaintenanceConfigWhenReloadFails guards against
// leaving a site with neither the normal nor the maintenance config enabled:
// when Nginx accepts the new config on `-t` but fails to reload it, the site
// must fall back to the maintenance config that was actually still loaded.
func TestDisableMaintenanceRestoresMaintenanceConfigWhenReloadFails(t *testing.T) {
	confDir, _ := setupSiteMutationTest(t)
	availablePath := filepath.Join(confDir, "sites-available", "example.com")
	if err := os.WriteFile(availablePath, []byte("server {\n    listen 80;\n}\n"), 0o644); err != nil {
		t.Fatalf("failed to write available config: %v", err)
	}

	if err := EnableMaintenance(context.Background(), "example.com"); err != nil {
		t.Fatalf("EnableMaintenance() error = %v", err)
	}

	maintenancePath, err := ResolveEnabledMaintenancePath("example.com")
	if err != nil {
		t.Fatalf("ResolveEnabledMaintenancePath() error = %v", err)
	}
	maintenanceContentBefore, err := os.ReadFile(maintenancePath)
	if err != nil {
		t.Fatalf("failed to read maintenance config: %v", err)
	}

	enabledPath, err := resolveEnabledSymlinkPath("example.com")
	if err != nil {
		t.Fatalf("resolveEnabledSymlinkPath() error = %v", err)
	}

	reloadMarker := filepath.Join(t.TempDir(), "reload-attempted")
	settings.NginxSettings.ReloadCmd = fmt.Sprintf(
		"if [ ! -e %q ]; then touch %q; exit 1; fi", reloadMarker, reloadMarker)

	if err := DisableMaintenance(context.Background(), "example.com"); err == nil {
		t.Fatalf("DisableMaintenance() error = nil, want reload failure")
	}

	if _, statErr := os.Lstat(enabledPath); !os.IsNotExist(statErr) {
		t.Fatalf("enabled symlink stat error = %v, want the normal symlink rolled back", statErr)
	}

	maintenanceContentAfter, readErr := os.ReadFile(maintenancePath)
	if readErr != nil {
		t.Fatalf("failed to read maintenance config after rollback: %v", readErr)
	}
	if string(maintenanceContentAfter) != string(maintenanceContentBefore) {
		t.Fatalf("maintenance config after rollback = %q, want %q", maintenanceContentAfter, maintenanceContentBefore)
	}
}

func TestCreateMaintenanceConfig_ForwardsSiteName(t *testing.T) {
	setupMaintenanceTestSettings(t, "")

	p := parser.NewStringParser(`server {
    listen 80;
    server_name example.com;
}`, parser.WithSkipValidDirectivesErr())

	conf, err := p.Parse()
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	content := createMaintenanceConfig(conf, "", `example.com"conf`)

	if !strings.Contains(content, `proxy_set_header X-Maintenance-Site "example.com\"conf";`) {
		t.Fatalf("maintenance config = %q, want escaped site name header", content)
	}
}

func TestCreateMaintenanceConfig_KeepsHTTPLevelDirectives(t *testing.T) {
	setupMaintenanceTestSettings(t, "")

	p := parser.NewStringParser(`upstream wordpress_backend {
    zone wordpress_backend 64k;
    server wordpress-app:9000;
}
map $http_upgrade $connection_upgrade {
    default upgrade;
    '' close;
}
limit_req_zone $binary_remote_addr zone=one:10m rate=1r/s;
server {
    listen 80;
    server_name shop.example.com;
    location ~ \.php$ {
        fastcgi_pass wordpress_backend;
    }
}`, parser.WithSkipValidDirectivesErr())

	conf, err := p.Parse()
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	content := createMaintenanceConfig(conf, "", "shop.example.com")

	for _, want := range []string{
		"upstream wordpress_backend {",
		"server wordpress-app:9000;",
		"map $http_upgrade $connection_upgrade {",
		"limit_req_zone $binary_remote_addr zone=one:10m rate=1r/s;",
	} {
		if !strings.Contains(content, want) {
			t.Fatalf("maintenance config = %q, want %q", content, want)
		}
	}
	if strings.Contains(content, "fastcgi_pass") {
		t.Fatalf("maintenance config = %q, want the site's locations dropped", content)
	}
}

func TestCreateMaintenanceConfig_WithMetadataHeadersAndEndpoint(t *testing.T) {
	setupMaintenanceTestSettings(t, "")

	p := parser.NewStringParser(`server {
    listen 80;
    server_name example.com;
}`, parser.WithSkipValidDirectivesErr())

	conf, err := p.Parse()
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	content := createMaintenanceConfigWithPayload(conf, "", "example.com", MaintenancePayload{
		StartTime:           "2026-09-09 10:00:00",
		EndTime:             "2026-09-09 12:00:00",
		Contact:             "ops@example.com",
		AdditionInformation: "planned db migration",
	})

	expected := []string{
		`proxy_set_header X-Maintenance-Site "example.com";`,
		`proxy_set_header X-Maintenance-Start-Time "2026-09-09 10:00:00";`,
		`proxy_set_header X-Maintenance-End-Time "2026-09-09 12:00:00";`,
		`proxy_set_header X-Maintenance-Contact "ops@example.com";`,
		`proxy_set_header X-Maintenance-Additional-Information "planned db migration";`,
		`location = /pages/maintenance/meta {`,
	}

	for _, fragment := range expected {
		if !strings.Contains(content, fragment) {
			t.Fatalf("maintenance config = %q, want %q", content, fragment)
		}
	}
}

func TestCreateMaintenanceConfig_PreservesTLSHandshakeDirectives(t *testing.T) {
	nginxConfigDir := t.TempDir()
	sitesAvailableDir := filepath.Join(nginxConfigDir, "sites-available")
	snippetsDir := filepath.Join(nginxConfigDir, "snippets")
	if err := os.MkdirAll(sitesAvailableDir, 0755); err != nil {
		t.Fatalf("failed to create sites-available dir: %v", err)
	}
	if err := os.MkdirAll(snippetsDir, 0755); err != nil {
		t.Fatalf("failed to create snippets dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(snippetsDir, "ssl-options.conf"), []byte(`ssl_protocols TLSv1.2 TLSv1.3;
ssl_ciphers HIGH:!aNULL:!MD5;
location /unexpected {
    proxy_pass http://127.0.0.1:12345;
}
`), 0644); err != nil {
		t.Fatalf("failed to write ssl include: %v", err)
	}

	setupMaintenanceTestSettings(t, nginxConfigDir)

	p := parser.NewStringParser(`server {
    listen 443 ssl;
    server_name example.com;
    include snippets/ssl-options.conf;
    include snippets/proxy.conf;
    ssl_certificate /etc/letsencrypt/live/example.com/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/example.com/privkey.pem;
    ssl_prefer_server_ciphers on;
}`, parser.WithSkipValidDirectivesErr())

	conf, err := p.Parse()
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	content := createMaintenanceConfig(conf, sitesAvailableDir, "")

	expectedDirectives := []string{
		"ssl_certificate /etc/letsencrypt/live/example.com/fullchain.pem;",
		"ssl_certificate_key /etc/letsencrypt/live/example.com/privkey.pem;",
		"ssl_prefer_server_ciphers on;",
		"ssl_protocols TLSv1.2 TLSv1.3;",
		"ssl_ciphers HIGH:!aNULL:!MD5;",
	}

	for _, expected := range expectedDirectives {
		if !strings.Contains(content, expected) {
			t.Fatalf("maintenance config = %q, want TLS directive %q", content, expected)
		}
	}

	unexpectedContent := []string{
		"include snippets/ssl-options.conf;",
		"include snippets/proxy.conf;",
		"proxy_pass http://127.0.0.1:12345;",
		"location /unexpected",
	}

	for _, unexpected := range unexpectedContent {
		if strings.Contains(content, unexpected) {
			t.Fatalf("maintenance config = %q, want to exclude %q", content, unexpected)
		}
	}
}

func TestCreateMaintenanceConfig_RecursivelyExpandsTLSIncludesAndSkipsCycles(t *testing.T) {
	nginxConfigDir := t.TempDir()
	sitesAvailableDir := filepath.Join(nginxConfigDir, "sites-available")
	snippetsDir := filepath.Join(nginxConfigDir, "snippets")
	if err := os.MkdirAll(sitesAvailableDir, 0755); err != nil {
		t.Fatalf("failed to create sites-available dir: %v", err)
	}
	if err := os.MkdirAll(snippetsDir, 0755); err != nil {
		t.Fatalf("failed to create snippets dir: %v", err)
	}

	if err := os.WriteFile(filepath.Join(snippetsDir, "a.conf"), []byte(`include b.conf;
ssl_session_cache shared:SSL:10m;
`), 0644); err != nil {
		t.Fatalf("failed to write a.conf: %v", err)
	}
	if err := os.WriteFile(filepath.Join(snippetsDir, "b.conf"), []byte(`include a.conf;
ssl_session_timeout 10m;
`), 0644); err != nil {
		t.Fatalf("failed to write b.conf: %v", err)
	}

	setupMaintenanceTestSettings(t, nginxConfigDir)

	p := parser.NewStringParser(`server {
    listen 443 ssl;
    server_name example.com;
    include snippets/a.conf;
    ssl_certificate /cert.pem;
    ssl_certificate_key /key.pem;
}`, parser.WithSkipValidDirectivesErr())

	conf, err := p.Parse()
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	content := createMaintenanceConfig(conf, sitesAvailableDir, "")

	for _, expected := range []string{
		"ssl_session_cache shared:SSL:10m;",
		"ssl_session_timeout 10m;",
	} {
		if !strings.Contains(content, expected) {
			t.Fatalf("maintenance config = %q, want recursive TLS directive %q", content, expected)
		}
	}
}

func TestCreateMaintenanceConfig_ExpandsNestedRelativeWildcardIncludes(t *testing.T) {
	nginxConfigDir := t.TempDir()
	sitesAvailableDir := filepath.Join(nginxConfigDir, "sites-available")
	snippetsDir := filepath.Join(nginxConfigDir, "snippets")
	tlsDir := filepath.Join(snippetsDir, "tls")
	if err := os.MkdirAll(sitesAvailableDir, 0755); err != nil {
		t.Fatalf("failed to create sites-available dir: %v", err)
	}
	if err := os.MkdirAll(tlsDir, 0755); err != nil {
		t.Fatalf("failed to create tls dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(snippetsDir, "base.conf"), []byte("include tls/*.conf;\n"), 0644); err != nil {
		t.Fatalf("failed to write base include: %v", err)
	}
	if err := os.WriteFile(filepath.Join(tlsDir, "options.conf"), []byte("ssl_protocols TLSv1.2 TLSv1.3;\n"), 0644); err != nil {
		t.Fatalf("failed to write nested wildcard include: %v", err)
	}

	setupMaintenanceTestSettings(t, nginxConfigDir)

	p := parser.NewStringParser(`server {
    listen 443 ssl;
    server_name example.com;
    include snippets/base.conf;
    ssl_certificate /cert.pem;
    ssl_certificate_key /key.pem;
}`, parser.WithSkipValidDirectivesErr())

	conf, err := p.Parse()
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	content := createMaintenanceConfig(conf, sitesAvailableDir, "")
	if !strings.Contains(content, "ssl_protocols TLSv1.2 TLSv1.3;") {
		t.Fatalf("maintenance config = %q, want TLS directive from nested relative wildcard include", content)
	}
	if strings.Contains(content, "include tls/*.conf;") {
		t.Fatalf("maintenance config = %q, want nested wildcard include omitted", content)
	}
}

func TestCreateMaintenanceConfig_SkipsServerDirectivesFromIncludes(t *testing.T) {
	nginxConfigDir := t.TempDir()
	sitesAvailableDir := filepath.Join(nginxConfigDir, "sites-available")
	snippetsDir := filepath.Join(nginxConfigDir, "snippets")
	if err := os.MkdirAll(sitesAvailableDir, 0755); err != nil {
		t.Fatalf("failed to create sites-available dir: %v", err)
	}
	if err := os.MkdirAll(snippetsDir, 0755); err != nil {
		t.Fatalf("failed to create snippets dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(snippetsDir, "common.conf"), []byte(`listen 8443 ssl;
server_name internal.example.com;
http2 on;
ssl_protocols TLSv1.3;
`), 0644); err != nil {
		t.Fatalf("failed to write common include: %v", err)
	}

	setupMaintenanceTestSettings(t, nginxConfigDir)

	p := parser.NewStringParser(`server {
    listen 443 ssl;
    server_name example.com;
    include snippets/common.conf;
    ssl_certificate /cert.pem;
    ssl_certificate_key /key.pem;
}`, parser.WithSkipValidDirectivesErr())

	conf, err := p.Parse()
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	content := createMaintenanceConfig(conf, sitesAvailableDir, "")
	for _, unexpected := range []string{
		"listen 8443 ssl;",
		"server_name internal.example.com;",
		"http2 on;",
	} {
		if strings.Contains(content, unexpected) {
			t.Fatalf("maintenance config = %q, want include server directive %q omitted", content, unexpected)
		}
	}
	if !strings.Contains(content, "ssl_protocols TLSv1.3;") {
		t.Fatalf("maintenance config = %q, want TLS directive from include", content)
	}
}

func TestCreateMaintenanceConfig_PreservesTLSBlockDirectives(t *testing.T) {
	nginxConfigDir := t.TempDir()
	sitesAvailableDir := filepath.Join(nginxConfigDir, "sites-available")
	if err := os.MkdirAll(sitesAvailableDir, 0755); err != nil {
		t.Fatalf("failed to create sites-available dir: %v", err)
	}

	setupMaintenanceTestSettings(t, nginxConfigDir)

	p := parser.NewStringParser(`server {
    listen 443 ssl;
    server_name example.com;
    ssl_certificate_by_lua_block {
        auto_ssl:ssl_certificate()
    }
}`, parser.WithSkipValidDirectivesErr())

	conf, err := p.Parse()
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	content := createMaintenanceConfig(conf, sitesAvailableDir, "")
	if !strings.Contains(content, "ssl_certificate_by_lua_block") || !strings.Contains(content, "auto_ssl:ssl_certificate()") {
		t.Fatalf("maintenance config = %q, want TLS block directive preserved", content)
	}
}

func TestCreateMaintenanceConfig_PreservesLuaBlockWithSemicolonsAndBraces(t *testing.T) {
	nginxConfigDir := t.TempDir()
	sitesAvailableDir := filepath.Join(nginxConfigDir, "sites-available")
	if err := os.MkdirAll(sitesAvailableDir, 0755); err != nil {
		t.Fatalf("failed to create sites-available dir: %v", err)
	}

	setupMaintenanceTestSettings(t, nginxConfigDir)

	// Regression guard for Raw-field fidelity: the lua block contains both a
	// statement-terminator (;) and a nested {} literal that could trip a naive
	// dumper or scanner. The whole block must round-trip intact through Raw.
	p := parser.NewStringParser(`server {
    listen 443 ssl;
    server_name example.com;
    ssl_certificate_by_lua_block {
        local opts = { ttl = 3600 }
        ngx.log(ngx.INFO, "ttl=" .. opts.ttl .. "; ok")
    }
}`, parser.WithSkipValidDirectivesErr())

	conf, err := p.Parse()
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	content := createMaintenanceConfig(conf, sitesAvailableDir, "")

	// Token-level invariants. The gonginx dumper may normalize whitespace inside
	// the lua block, so assert on tokens that must survive verbatim instead of
	// matching the exact source layout:
	//   - the lua-string semicolon "; ok" must NOT be treated as a directive
	//     terminator;
	//   - the nested lua table braces must NOT collapse the outer directive.
	for _, expected := range []string{
		"ssl_certificate_by_lua_block",
		`"; ok"`,
		"ttl = 3600",
	} {
		if !strings.Contains(content, expected) {
			t.Fatalf("maintenance config = %q, want lua block fragment %q preserved", content, expected)
		}
	}

	// The outer block must still parse as a single nginx directive. If the lua
	// `{ ttl = 3600 }` were misread as nested nginx blocks we would see more
	// than one opening of the directive.
	if got := strings.Count(content, "ssl_certificate_by_lua_block {"); got != 1 {
		t.Fatalf("maintenance config = %q, want exactly one ssl_certificate_by_lua_block opener, got %d", content, got)
	}
}

func TestCreateMaintenanceConfig_PreservesQuotedTLSDirectiveParams(t *testing.T) {
	nginxConfigDir := t.TempDir()
	sitesAvailableDir := filepath.Join(nginxConfigDir, "sites-available")
	if err := os.MkdirAll(sitesAvailableDir, 0755); err != nil {
		t.Fatalf("failed to create sites-available dir: %v", err)
	}

	setupMaintenanceTestSettings(t, nginxConfigDir)

	p := parser.NewStringParser(`server {
    listen 443 ssl;
    server_name example.com;
    ssl_certificate "/etc/nginx/certs/example cert.pem";
    ssl_certificate_key "/etc/nginx/certs/example key.pem";
}`, parser.WithSkipValidDirectivesErr())

	conf, err := p.Parse()
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	content := createMaintenanceConfig(conf, sitesAvailableDir, "")
	for _, expected := range []string{
		`ssl_certificate "/etc/nginx/certs/example cert.pem";`,
		`ssl_certificate_key "/etc/nginx/certs/example key.pem";`,
	} {
		if !strings.Contains(content, expected) {
			t.Fatalf("maintenance config = %q, want quoted TLS directive %q", content, expected)
		}
	}
}

func TestCreateMaintenanceConfig_ExpandsWildcardTLSIncludesInSortedOrder(t *testing.T) {
	nginxConfigDir := t.TempDir()
	sitesAvailableDir := filepath.Join(nginxConfigDir, "sites-available")
	tlsDir := filepath.Join(nginxConfigDir, "snippets", "tls")
	if err := os.MkdirAll(sitesAvailableDir, 0755); err != nil {
		t.Fatalf("failed to create sites-available dir: %v", err)
	}
	if err := os.MkdirAll(tlsDir, 0755); err != nil {
		t.Fatalf("failed to create tls dir: %v", err)
	}

	files := map[string]string{
		"b.conf": "ssl_ciphers HIGH:!aNULL:!MD5;\n",
		"a.conf": "ssl_protocols TLSv1.2 TLSv1.3;\n",
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(tlsDir, name), []byte(content), 0644); err != nil {
			t.Fatalf("failed to write %s: %v", name, err)
		}
	}

	setupMaintenanceTestSettings(t, nginxConfigDir)

	p := parser.NewStringParser(`server {
    listen 443 ssl;
    server_name example.com;
    include snippets/tls/*.conf;
    ssl_certificate /cert.pem;
    ssl_certificate_key /key.pem;
}`, parser.WithSkipValidDirectivesErr())

	conf, err := p.Parse()
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	content := createMaintenanceConfig(conf, sitesAvailableDir, "")

	protocolsIndex := strings.Index(content, "ssl_protocols TLSv1.2 TLSv1.3;")
	ciphersIndex := strings.Index(content, "ssl_ciphers HIGH:!aNULL:!MD5;")
	if protocolsIndex == -1 || ciphersIndex == -1 {
		t.Fatalf("maintenance config = %q, want wildcard TLS directives", content)
	}
	if protocolsIndex > ciphersIndex {
		t.Fatalf("maintenance config = %q, want wildcard files expanded in sorted order", content)
	}
	if strings.Contains(content, "include snippets/tls/*.conf;") {
		t.Fatalf("maintenance config = %q, want wildcard include omitted", content)
	}
}

func TestCreateMaintenanceConfig_SkipsWildcardIncludesOutsideNginxConfigDir(t *testing.T) {
	nginxConfigDir := t.TempDir()
	outsideDir := t.TempDir()
	sitesAvailableDir := filepath.Join(nginxConfigDir, "sites-available")
	if err := os.MkdirAll(sitesAvailableDir, 0755); err != nil {
		t.Fatalf("failed to create sites-available dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(outsideDir, "ssl.conf"), []byte("ssl_ciphers HIGH;\n"), 0644); err != nil {
		t.Fatalf("failed to write outside include: %v", err)
	}

	setupMaintenanceTestSettings(t, nginxConfigDir)

	p := parser.NewStringParser(fmt.Sprintf(`server {
    listen 443 ssl;
    server_name example.com;
    include %s;
    ssl_certificate /cert.pem;
    ssl_certificate_key /key.pem;
}`, filepath.ToSlash(filepath.Join(outsideDir, "*.conf"))), parser.WithSkipValidDirectivesErr())

	conf, err := p.Parse()
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	content := createMaintenanceConfig(conf, sitesAvailableDir, "")
	if strings.Contains(content, "ssl_ciphers HIGH;") {
		t.Fatalf("maintenance config = %q, want to skip wildcard outside nginx config dir", content)
	}
}

func TestCreateMaintenanceConfig_LimitsWildcardIncludeMatches(t *testing.T) {
	nginxConfigDir := t.TempDir()
	sitesAvailableDir := filepath.Join(nginxConfigDir, "sites-available")
	tlsDir := filepath.Join(nginxConfigDir, "snippets", "tls")
	if err := os.MkdirAll(sitesAvailableDir, 0755); err != nil {
		t.Fatalf("failed to create sites-available dir: %v", err)
	}
	if err := os.MkdirAll(tlsDir, 0755); err != nil {
		t.Fatalf("failed to create tls dir: %v", err)
	}

	for i := 0; i < maintenanceMaxWildcardMatches+1; i++ {
		name := fmt.Sprintf("%02d.conf", i)
		content := fmt.Sprintf("ssl_conf_command Options%d Value%d;\n", i, i)
		if err := os.WriteFile(filepath.Join(tlsDir, name), []byte(content), 0644); err != nil {
			t.Fatalf("failed to write %s: %v", name, err)
		}
	}

	setupMaintenanceTestSettings(t, nginxConfigDir)

	p := parser.NewStringParser(`server {
    listen 443 ssl;
    server_name example.com;
    include snippets/tls/*.conf;
    ssl_certificate /cert.pem;
    ssl_certificate_key /key.pem;
}`, parser.WithSkipValidDirectivesErr())

	conf, err := p.Parse()
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	content := createMaintenanceConfig(conf, sitesAvailableDir, "")
	if !strings.Contains(content, "ssl_conf_command Options31 Value31;") {
		t.Fatalf("maintenance config = %q, want last allowed wildcard match", content)
	}
	if strings.Contains(content, "ssl_conf_command Options32 Value32;") {
		t.Fatalf("maintenance config = %q, want wildcard matches capped at %d", content, maintenanceMaxWildcardMatches)
	}
}

func TestCreateMaintenanceConfig_LimitsWildcardIncludeMatchesAfterFiltering(t *testing.T) {
	nginxConfigDir := t.TempDir()
	outsideDir := t.TempDir()
	sitesAvailableDir := filepath.Join(nginxConfigDir, "sites-available")
	tlsDir := filepath.Join(nginxConfigDir, "snippets", "tls")
	if err := os.MkdirAll(sitesAvailableDir, 0755); err != nil {
		t.Fatalf("failed to create sites-available dir: %v", err)
	}
	if err := os.MkdirAll(tlsDir, 0755); err != nil {
		t.Fatalf("failed to create tls dir: %v", err)
	}

	outsideFile := filepath.Join(outsideDir, "outside.conf")
	if err := os.WriteFile(outsideFile, []byte("ssl_ciphers EVIL;\n"), 0644); err != nil {
		t.Fatalf("failed to write outside file: %v", err)
	}
	for i := 0; i < maintenanceMaxWildcardMatches; i++ {
		linkPath := filepath.Join(tlsDir, fmt.Sprintf("%02d-escape.conf", i))
		if err := os.Symlink(outsideFile, linkPath); err != nil {
			t.Skipf("symlink creation is not available in this environment: %v", err)
		}
	}
	if err := os.WriteFile(filepath.Join(tlsDir, "zz-real.conf"), []byte("ssl_protocols TLSv1.2 TLSv1.3;\n"), 0644); err != nil {
		t.Fatalf("failed to write legal wildcard include: %v", err)
	}

	setupMaintenanceTestSettings(t, nginxConfigDir)

	p := parser.NewStringParser(`server {
    listen 443 ssl;
    server_name example.com;
    include snippets/tls/*.conf;
    ssl_certificate /cert.pem;
    ssl_certificate_key /key.pem;
}`, parser.WithSkipValidDirectivesErr())

	conf, err := p.Parse()
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	content := createMaintenanceConfig(conf, sitesAvailableDir, "")
	if !strings.Contains(content, "ssl_protocols TLSv1.2 TLSv1.3;") {
		t.Fatalf("maintenance config = %q, want legal wildcard match after filtering invalid matches", content)
	}
	if strings.Contains(content, "ssl_ciphers EVIL;") {
		t.Fatalf("maintenance config = %q, want symlink escape still filtered", content)
	}
}

func TestCreateMaintenanceConfig_RejectsWildcardSymlinkEscape(t *testing.T) {
	nginxConfigDir := t.TempDir()
	outsideDir := t.TempDir()
	sitesAvailableDir := filepath.Join(nginxConfigDir, "sites-available")
	tlsDir := filepath.Join(nginxConfigDir, "snippets", "tls")
	if err := os.MkdirAll(sitesAvailableDir, 0755); err != nil {
		t.Fatalf("failed to create sites-available dir: %v", err)
	}
	if err := os.MkdirAll(tlsDir, 0755); err != nil {
		t.Fatalf("failed to create tls dir: %v", err)
	}
	outsideFile := filepath.Join(outsideDir, "evil.conf")
	if err := os.WriteFile(outsideFile, []byte("ssl_ciphers EVIL;\n"), 0644); err != nil {
		t.Fatalf("failed to write outside file: %v", err)
	}
	linkPath := filepath.Join(tlsDir, "ssl-escape.conf")
	if err := os.Symlink(outsideFile, linkPath); err != nil {
		t.Skipf("symlink creation is not available in this environment: %v", err)
	}

	setupMaintenanceTestSettings(t, nginxConfigDir)

	p := parser.NewStringParser(`server {
    listen 443 ssl;
    server_name example.com;
    include snippets/tls/*.conf;
    ssl_certificate /cert.pem;
    ssl_certificate_key /key.pem;
}`, parser.WithSkipValidDirectivesErr())

	conf, err := p.Parse()
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	content := createMaintenanceConfig(conf, sitesAvailableDir, "")
	if strings.Contains(content, "ssl_ciphers EVIL;") {
		t.Fatalf("maintenance config = %q, want to reject wildcard symlink escape", content)
	}
}

func TestMaintenanceIncludeExpander_AllowsCertbotOptionsPath(t *testing.T) {
	originalConfigDir := settings.NginxSettings.ConfigDir
	originalCertbotPath := certbotNginxTLSOptionsPath
	t.Cleanup(func() {
		settings.NginxSettings.ConfigDir = originalConfigDir
		certbotNginxTLSOptionsPath = originalCertbotPath
	})

	settings.NginxSettings.ConfigDir = t.TempDir()
	certbotDir := t.TempDir()
	certbotNginxTLSOptionsPath = filepath.Join(certbotDir, "options-ssl-nginx.conf")
	if err := os.WriteFile(certbotNginxTLSOptionsPath, []byte("ssl_protocols TLSv1.3;\n"), 0644); err != nil {
		t.Fatalf("failed to write certbot options path: %v", err)
	}

	expander := newMaintenanceIncludeExpander()

	if !expander.isAllowedSingleInclude(certbotNginxTLSOptionsPath) {
		t.Fatalf("expected certbot options path %q to be allowed", certbotNginxTLSOptionsPath)
	}

	if expander.isAllowedSingleInclude("/etc/letsencrypt/other.conf") {
		t.Fatalf("expected unrelated path under /etc/letsencrypt to be rejected")
	}

	if expander.isAllowedSingleInclude("/etc/passwd") {
		t.Fatalf("expected arbitrary system path to be rejected")
	}
}

func TestMaintenanceIncludeExpander_RejectsCertbotOptionsSymlink(t *testing.T) {
	originalConfigDir := settings.NginxSettings.ConfigDir
	originalCertbotPath := certbotNginxTLSOptionsPath
	t.Cleanup(func() {
		settings.NginxSettings.ConfigDir = originalConfigDir
		certbotNginxTLSOptionsPath = originalCertbotPath
	})

	settings.NginxSettings.ConfigDir = t.TempDir()
	certbotDir := t.TempDir()
	outsideDir := t.TempDir()
	certbotNginxTLSOptionsPath = filepath.Join(certbotDir, "options-ssl-nginx.conf")
	outsideFile := filepath.Join(outsideDir, "outside.conf")
	if err := os.WriteFile(outsideFile, []byte("ssl_ciphers EVIL;\n"), 0644); err != nil {
		t.Fatalf("failed to write outside file: %v", err)
	}
	if err := os.Symlink(outsideFile, certbotNginxTLSOptionsPath); err != nil {
		t.Skipf("symlink creation is not available in this environment: %v", err)
	}

	expander := newMaintenanceIncludeExpander()
	if expander.isAllowedSingleInclude(certbotNginxTLSOptionsPath) {
		t.Fatalf("expected certbot options symlink to be rejected")
	}
}

func TestResolveMaintenanceBaseDir_UsesBaseDirUnderConfigDir(t *testing.T) {
	nginxConfigDir := t.TempDir()
	sitesAvailableDir := filepath.Join(nginxConfigDir, "sites-available")
	if err := os.MkdirAll(sitesAvailableDir, 0755); err != nil {
		t.Fatalf("failed to create sites-available dir: %v", err)
	}

	got := resolveMaintenanceBaseDir(sitesAvailableDir, filepath.Clean(nginxConfigDir))
	if got != filepath.Clean(sitesAvailableDir) {
		t.Fatalf("resolveMaintenanceBaseDir = %q, want %q", got, filepath.Clean(sitesAvailableDir))
	}
}

func TestResolveMaintenanceBaseDir_FallsBackWhenBaseDirEscapesConfigDir(t *testing.T) {
	nginxConfigDir := t.TempDir()
	outsideDir := t.TempDir()

	got := resolveMaintenanceBaseDir(outsideDir, filepath.Clean(nginxConfigDir))
	if got != filepath.Clean(nginxConfigDir) {
		t.Fatalf("resolveMaintenanceBaseDir = %q, want fallback to confDir %q", got, filepath.Clean(nginxConfigDir))
	}
}

func TestMaintenanceIncludeExpander_ResolveIncludePathSkipsExistingRelativeEscape(t *testing.T) {
	originalConfigDir := settings.NginxSettings.ConfigDir
	t.Cleanup(func() {
		settings.NginxSettings.ConfigDir = originalConfigDir
	})

	nginxConfigDir := t.TempDir()
	sitesAvailableDir := filepath.Join(nginxConfigDir, "sites-available")
	outsideDir := t.TempDir()
	if err := os.MkdirAll(sitesAvailableDir, 0755); err != nil {
		t.Fatalf("failed to create sites-available dir: %v", err)
	}
	outsideFile := filepath.Join(outsideDir, "ssl.conf")
	if err := os.WriteFile(outsideFile, []byte("ssl_ciphers EVIL;\n"), 0644); err != nil {
		t.Fatalf("failed to write outside file: %v", err)
	}

	settings.NginxSettings.ConfigDir = nginxConfigDir
	expander := newMaintenanceIncludeExpander()
	includePath, err := filepath.Rel(sitesAvailableDir, outsideFile)
	if err != nil {
		t.Fatalf("failed to build relative escape include path: %v", err)
	}

	resolvedPath := expander.resolveIncludePath(includePath, sitesAvailableDir)
	if filepath.Clean(resolvedPath) == filepath.Clean(outsideFile) {
		t.Fatalf("resolveIncludePath(%q) = %q, want existing path outside nginx config dir ignored", includePath, resolvedPath)
	}
}

func TestMaintenanceIncludeExpander_ResolveIncludePathFallsBackToConfDirOnEscape(t *testing.T) {
	originalConfigDir := settings.NginxSettings.ConfigDir
	t.Cleanup(func() {
		settings.NginxSettings.ConfigDir = originalConfigDir
	})

	nginxConfigDir := t.TempDir()
	sitesAvailableDir := filepath.Join(nginxConfigDir, "sites-available")
	if err := os.MkdirAll(sitesAvailableDir, 0755); err != nil {
		t.Fatalf("failed to create sites-available dir: %v", err)
	}

	settings.NginxSettings.ConfigDir = nginxConfigDir
	expander := newMaintenanceIncludeExpander()

	resolvedPath := expander.resolveIncludePath(filepath.Join("..", "..", "escape.conf"), sitesAvailableDir)
	if resolvedPath != filepath.Clean(nginxConfigDir) {
		t.Fatalf("resolveIncludePath escape fallback = %q, want confDir %q", resolvedPath, filepath.Clean(nginxConfigDir))
	}
}

func TestMaintenanceIncludeExpander_ResolveWildcardIncludePathRejectsAbsoluteEscape(t *testing.T) {
	originalConfigDir := settings.NginxSettings.ConfigDir
	t.Cleanup(func() {
		settings.NginxSettings.ConfigDir = originalConfigDir
	})

	nginxConfigDir := t.TempDir()
	outsideDir := t.TempDir()
	settings.NginxSettings.ConfigDir = nginxConfigDir
	expander := newMaintenanceIncludeExpander()

	outsidePattern := filepath.Join(outsideDir, "*.conf")
	resolvedPath := expander.resolveWildcardIncludePath(outsidePattern, nginxConfigDir)
	if filepath.Clean(resolvedPath) == filepath.Clean(outsidePattern) {
		t.Fatalf("resolveWildcardIncludePath(%q) = %q, want absolute path outside nginx config dir rejected", outsidePattern, resolvedPath)
	}
}

func TestMaintenanceIncludeExpander_ExtractIncludeFileRejectsDisallowedPath(t *testing.T) {
	originalConfigDir := settings.NginxSettings.ConfigDir
	t.Cleanup(func() {
		settings.NginxSettings.ConfigDir = originalConfigDir
	})

	settings.NginxSettings.ConfigDir = t.TempDir()
	outsideDir := t.TempDir()
	outsideFile := filepath.Join(outsideDir, "ssl.conf")
	if err := os.WriteFile(outsideFile, []byte("ssl_ciphers EVIL;\n"), 0644); err != nil {
		t.Fatalf("failed to write outside include: %v", err)
	}

	expander := newMaintenanceIncludeExpander()
	if directives := expander.extractIncludeFile(outsideFile, 1); len(directives) != 0 {
		t.Fatalf("extractIncludeFile(%q) returned %d directives, want disallowed path rejected", outsideFile, len(directives))
	}
}

func TestCreateMaintenanceConfig_EnforcesIncludeDepthLimit(t *testing.T) {
	nginxConfigDir := t.TempDir()
	sitesAvailableDir := filepath.Join(nginxConfigDir, "sites-available")
	snippetsDir := filepath.Join(nginxConfigDir, "snippets")
	if err := os.MkdirAll(sitesAvailableDir, 0755); err != nil {
		t.Fatalf("failed to create sites-available dir: %v", err)
	}
	if err := os.MkdirAll(snippetsDir, 0755); err != nil {
		t.Fatalf("failed to create snippets dir: %v", err)
	}

	// Build a chain s1 -> s2 -> ... -> s7, each carrying a unique ssl_conf_command.
	// Top-level include into s1 starts at depth 1, so the chain must exceed
	// maintenanceMaxIncludeDepth + 1 levels to ensure the last link is dropped.
	chainLen := maintenanceMaxIncludeDepth + 2
	for i := 1; i <= chainLen; i++ {
		var body strings.Builder
		body.WriteString(fmt.Sprintf("ssl_conf_command Level%d Value%d;\n", i, i))
		if i < chainLen {
			body.WriteString(fmt.Sprintf("include s%d.conf;\n", i+1))
		}
		path := filepath.Join(snippetsDir, fmt.Sprintf("s%d.conf", i))
		if err := os.WriteFile(path, []byte(body.String()), 0644); err != nil {
			t.Fatalf("failed to write %s: %v", path, err)
		}
	}

	setupMaintenanceTestSettings(t, nginxConfigDir)

	p := parser.NewStringParser(`server {
    listen 443 ssl;
    server_name example.com;
    include snippets/s1.conf;
    ssl_certificate /cert.pem;
    ssl_certificate_key /key.pem;
}`, parser.WithSkipValidDirectivesErr())

	conf, err := p.Parse()
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	content := createMaintenanceConfig(conf, sitesAvailableDir, "")

	// Levels 1..maintenanceMaxIncludeDepth must be present.
	for i := 1; i <= maintenanceMaxIncludeDepth; i++ {
		expected := fmt.Sprintf("ssl_conf_command Level%d Value%d;", i, i)
		if !strings.Contains(content, expected) {
			t.Fatalf("maintenance config = %q, want directive from depth %d (%q)", content, i, expected)
		}
	}

	// Anything beyond the depth limit must be dropped.
	for i := maintenanceMaxIncludeDepth + 1; i <= chainLen; i++ {
		unexpected := fmt.Sprintf("ssl_conf_command Level%d Value%d;", i, i)
		if strings.Contains(content, unexpected) {
			t.Fatalf("maintenance config = %q, want directive at depth %d to be dropped (%q)", content, i, unexpected)
		}
	}
}

func TestCreateMaintenanceConfig_AcceptsAbsoluteIncludeInsideConfigDir(t *testing.T) {
	nginxConfigDir := t.TempDir()
	sitesAvailableDir := filepath.Join(nginxConfigDir, "sites-available")
	snippetsDir := filepath.Join(nginxConfigDir, "snippets")
	if err := os.MkdirAll(sitesAvailableDir, 0755); err != nil {
		t.Fatalf("failed to create sites-available dir: %v", err)
	}
	if err := os.MkdirAll(snippetsDir, 0755); err != nil {
		t.Fatalf("failed to create snippets dir: %v", err)
	}

	absoluteInclude := filepath.Join(snippetsDir, "absolute-ssl.conf")
	if err := os.WriteFile(absoluteInclude, []byte("ssl_protocols TLSv1.3;\n"), 0644); err != nil {
		t.Fatalf("failed to write absolute include: %v", err)
	}

	setupMaintenanceTestSettings(t, nginxConfigDir)

	p := parser.NewStringParser(fmt.Sprintf(`server {
    listen 443 ssl;
    server_name example.com;
    include %s;
    ssl_certificate /cert.pem;
    ssl_certificate_key /key.pem;
}`, filepath.ToSlash(absoluteInclude)), parser.WithSkipValidDirectivesErr())

	conf, err := p.Parse()
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	content := createMaintenanceConfig(conf, sitesAvailableDir, "")

	if !strings.Contains(content, "ssl_protocols TLSv1.3;") {
		t.Fatalf("maintenance config = %q, want directive from absolute include under config dir", content)
	}
	if strings.Contains(content, "include "+filepath.ToSlash(absoluteInclude)) {
		t.Fatalf("maintenance config = %q, want absolute include directive itself to be omitted", content)
	}
}

func TestCreateMaintenanceConfig_IsolatesIncludeExpansionPerServer(t *testing.T) {
	nginxConfigDir := t.TempDir()
	sitesAvailableDir := filepath.Join(nginxConfigDir, "sites-available")
	snippetsDir := filepath.Join(nginxConfigDir, "snippets")
	if err := os.MkdirAll(sitesAvailableDir, 0755); err != nil {
		t.Fatalf("failed to create sites-available dir: %v", err)
	}
	if err := os.MkdirAll(snippetsDir, 0755); err != nil {
		t.Fatalf("failed to create snippets dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(snippetsDir, "shared-ssl.conf"), []byte("ssl_protocols TLSv1.3;\n"), 0644); err != nil {
		t.Fatalf("failed to write shared include: %v", err)
	}

	setupMaintenanceTestSettings(t, nginxConfigDir)

	p := parser.NewStringParser(`server {
    listen 443 ssl;
    server_name a.example.com;
    include snippets/shared-ssl.conf;
    ssl_certificate /cert-a.pem;
    ssl_certificate_key /key-a.pem;
}
server {
    listen 443 ssl;
    server_name b.example.com;
    include snippets/shared-ssl.conf;
    ssl_certificate /cert-b.pem;
    ssl_certificate_key /key-b.pem;
}`, parser.WithSkipValidDirectivesErr())

	conf, err := p.Parse()
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	content := createMaintenanceConfig(conf, sitesAvailableDir, "")

	// The shared include must appear in both generated server blocks, proving
	// the visited cache does not leak across server-block expansions.
	if strings.Count(content, "ssl_protocols TLSv1.3;") != 2 {
		t.Fatalf("maintenance config = %q, want shared TLS directive expanded once per server block", content)
	}
	if !strings.Contains(content, "server_name a.example.com;") || !strings.Contains(content, "server_name b.example.com;") {
		t.Fatalf("maintenance config = %q, want both server_name directives preserved", content)
	}
}

func TestCreateMaintenanceConfigUnixSocket(t *testing.T) {
	for _, bypassIP := range []string{"", "203.0.113.10"} {
		t.Run("bypass="+bypassIP, func(t *testing.T) {
			setupMaintenanceTestSettings(t, "")
			settings.NginxSettings.MaintenanceBypassIP = bypassIP
			settings.ListenerSettings.UnixSocket = "/run/nginx-ui/nginx-ui.sock"
			p := parser.NewStringParser(`server { listen 80; server_name example.com; }`, parser.WithSkipValidDirectivesErr())
			conf, err := p.Parse()
			if err != nil {
				t.Fatal(err)
			}
			for _, https := range []bool{false, true} {
				cSettings.ServerSettings.EnableHTTPS = https
				scheme := "http"
				if https {
					scheme = "https"
				}
				content := createMaintenanceConfig(conf, "", "example.com")
				// Both the page and the metadata endpoint reach the local
				// Unix listener, written unquoted because the path charset
				// is restricted by settings.Listener.Address.
				want := "proxy_pass " + scheme + "://unix:/run/nginx-ui/nginx-ui.sock:;"
				if strings.Count(content, want) != 2 || strings.Contains(content, "127.0.0.1:9000") || strings.Contains(content, `"`+scheme+"://unix") {
					t.Fatalf("maintenance config = %q, want %q twice and no TCP backend", content, want)
				}
				if !strings.Contains(content, "proxy_pass http://127.0.0.1:9180;") {
					t.Fatal("ACME challenge listener changed")
				}
			}
		})
	}
}

// A custom MaintenanceHost only replaces the page upstream. The metadata
// endpoint is served by this Nginx UI instance and must keep targeting the
// local listener, otherwise the page loses its site specific information.
func TestCreateMaintenanceConfigUnixSocketRespectsMaintenanceHost(t *testing.T) {
	for _, bypassIP := range []string{"", "203.0.113.10"} {
		t.Run("bypass="+bypassIP, func(t *testing.T) {
			setupMaintenanceTestSettings(t, "")
			settings.NginxSettings.MaintenanceBypassIP = bypassIP
			settings.ListenerSettings.UnixSocket = "/run/nginx-ui/nginx-ui.sock"
			settings.NginxSettings.MaintenanceHost = "https://maintenance.internal:9443"
			p := parser.NewStringParser(`server { listen 80; server_name example.com; }`, parser.WithSkipValidDirectivesErr())
			conf, err := p.Parse()
			if err != nil {
				t.Fatal(err)
			}

			content := createMaintenanceConfig(conf, "", "example.com")
			if strings.Count(content, "proxy_pass https://maintenance.internal:9443;") != 1 {
				t.Fatalf("maintenance config = %q, want configured maintenance host for the page only", content)
			}
			if strings.Count(content, "proxy_pass http://unix:/run/nginx-ui/nginx-ui.sock:;") != 1 {
				t.Fatalf("maintenance config = %q, want local Unix listener for the metadata endpoint", content)
			}
		})
	}
}

func TestCreateMaintenanceConfigUnixSocketRejectsInvalidMaintenanceHost(t *testing.T) {
	for _, bypassIP := range []string{"", "203.0.113.10"} {
		t.Run("bypass="+bypassIP, func(t *testing.T) {
			setupMaintenanceTestSettings(t, "")
			settings.NginxSettings.MaintenanceBypassIP = bypassIP
			settings.ListenerSettings.UnixSocket = "/run/nginx-ui/nginx-ui.sock"
			settings.NginxSettings.MaintenanceHost = "http://host; return 200"
			p := parser.NewStringParser(`server { listen 80; server_name example.com; }`, parser.WithSkipValidDirectivesErr())
			conf, err := p.Parse()
			if err != nil {
				t.Fatal(err)
			}

			content := createMaintenanceConfig(conf, "", "example.com")
			want := "proxy_pass http://unix:/run/nginx-ui/nginx-ui.sock:;"
			if strings.Count(content, want) != 2 || strings.Contains(content, "return 200") {
				t.Fatalf("maintenance config = %q, want safe local Unix fallback %q", content, want)
			}
		})
	}
}

// A maintenance host that would add statements of its own falls back to the
// local upstream, with and without a bypass address.
func TestCreateMaintenanceConfigRefusesStatementsInMaintenanceHost(t *testing.T) {
	hosts := []string{
		"http://127.0.0.1;internal",
		"http://$http_x_target",
		"http://[::1%25$host];access_log%20zz.conf%20stage;add_header%20X%20]",
	}
	for _, host := range hosts {
		for _, bypassIP := range []string{"", "203.0.113.10"} {
			t.Run(host+" bypass="+bypassIP, func(t *testing.T) {
				setupMaintenanceTestSettings(t, "")
				settings.NginxSettings.MaintenanceBypassIP = bypassIP
				settings.NginxSettings.MaintenanceHost = host
				p := parser.NewStringParser(`server { listen 80; server_name example.com; }`, parser.WithSkipValidDirectivesErr())
				conf, err := p.Parse()
				if err != nil {
					t.Fatal(err)
				}

				content := createMaintenanceConfig(conf, "", "example.com")
				want := "proxy_pass http://127.0.0.1:9000;"
				if strings.Count(content, want) != 2 {
					t.Fatalf("maintenance config = %q, want the local upstream %q twice", content, want)
				}
				for _, injected := range []string{"internal", "access_log", "$http_x_target", "add_header"} {
					if strings.Contains(content, injected) {
						t.Fatalf("maintenance config holds %q: %q", injected, content)
					}
				}
			})
		}
	}
}

func TestCreateMaintenanceConfig_KeepsAccessListInclude(t *testing.T) {
	setupMaintenanceTestSettings(t, "")

	p := parser.NewStringParser(`server {
    listen 80;
    server_name nas.example.com;
    include nginx-ui/access/lan.conf;
    root /srv/nas;
}`, parser.WithSkipValidDirectivesErr())
	conf, err := p.Parse()
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	content := createMaintenanceConfig(conf, "", "nas.example.com")
	if !strings.Contains(content, "include nginx-ui/access/lan.conf;") {
		t.Fatalf("maintenance config dropped the access list include:\n%s", content)
	}
	acme := content[strings.Index(content, "acme-challenge"):]
	acme = acme[:strings.Index(acme, "}")]
	if !strings.Contains(acme, "allow all;") {
		t.Fatalf("ACME challenge location is not kept reachable:\n%s", content)
	}
	if strings.Contains(content, "root /srv/nas;") {
		t.Fatalf("maintenance config kept a regular directive:\n%s", content)
	}
}

func TestCreateMaintenanceConfig_PublicSiteHasNoAccessException(t *testing.T) {
	setupMaintenanceTestSettings(t, "")

	p := parser.NewStringParser(`server {
    listen 80;
    server_name blog.example.com;
}`, parser.WithSkipValidDirectivesErr())
	conf, err := p.Parse()
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	content := createMaintenanceConfig(conf, "", "blog.example.com")
	if strings.Contains(content, "allow all;") {
		t.Fatalf("public site got an access exception:\n%s", content)
	}
}
