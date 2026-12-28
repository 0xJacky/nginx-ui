package ingress

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var updateGolden = flag.Bool("update", false, "rewrite the golden files in testdata")

// setupRender pins the values the renderer reads from the environment.
func setupRender(t *testing.T, http2Directive bool) {
	t.Helper()
	originalPort := settings.CertSettings.HTTPChallengePort
	originalAllowed := settings.IngressSettings.AllowedBackends
	originalHTTP2 := supportsHTTP2Directive
	originalListenIPv4 := settings.NginxSettings.ListenIPv4
	originalListenIPv6 := settings.NginxSettings.ListenIPv6
	settings.CertSettings.HTTPChallengePort = "9180"
	settings.IngressSettings.AllowedBackends = []string{"127.0.0.1/32", "::1/128"}
	settings.NginxSettings.ListenIPv4 = ""
	settings.NginxSettings.ListenIPv6 = ""
	supportsHTTP2Directive = func() bool { return http2Directive }
	t.Cleanup(func() {
		settings.CertSettings.HTTPChallengePort = originalPort
		settings.IngressSettings.AllowedBackends = originalAllowed
		settings.NginxSettings.ListenIPv4 = originalListenIPv4
		settings.NginxSettings.ListenIPv6 = originalListenIPv6
		supportsHTTP2Directive = originalHTTP2
	})
}

// The listens follow the listen address settings, in both HTTP/2 spellings.
func TestRenderListenAddresses(t *testing.T) {
	for _, http2 := range []bool{true, false} {
		setupRender(t, http2)
		settings.NginxSettings.ListenIPv4 = "203.0.113.10"
		settings.NginxSettings.ListenIPv6 = "2001:db8::1"

		ing := &model.Ingress{Name: "bound", Spec: basicSpec("bound.example.com")}
		ing.Spec.TLS = model.IngressTLS{Mode: model.IngressTLSModeCert, CertID: 1}
		rendered, err := Render(ing, RenderOptions{Cert: readyCert()})
		require.NoError(t, err)

		assert.Contains(t, rendered.SiteContent, "listen 203.0.113.10:80;")
		assert.Contains(t, rendered.SiteContent, "listen [2001:db8::1]:80;")
		if http2 {
			assert.Contains(t, rendered.SiteContent, "listen 203.0.113.10:443 ssl;")
			assert.Contains(t, rendered.SiteContent, "listen [2001:db8::1]:443 ssl;")
		} else {
			assert.Contains(t, rendered.SiteContent, "listen 203.0.113.10:443 ssl http2;")
			assert.Contains(t, rendered.SiteContent, "listen [2001:db8::1]:443 ssl http2;")
		}
		assert.NotContains(t, rendered.SiteContent, "listen 80;")
		assert.NotContains(t, rendered.SiteContent, "listen 443")
	}
}

// goldenText joins the site and the upstream files the way the golden files
// store them.
func goldenText(r *Rendered) string {
	var b strings.Builder
	b.WriteString("# ---- site " + r.SiteName + "\n")
	b.WriteString(r.SiteContent)
	for _, name := range sortedKeys(r.Upstreams) {
		b.WriteString("# ---- upstream " + name + "\n")
		b.WriteString(r.Upstreams[name])
	}
	return b.String()
}

// renderCase is an ingress with the certificate state it renders with and the
// golden file, named after the case, that holds its output.
type renderCase struct {
	name  string
	ing   *model.Ingress
	cert  CertState
	http2 bool
}

// renderCases are the golden cases of the renderer.
func renderCases() []renderCase {
	return []renderCase{
		{
			name: "basic_http",
			ing:  &model.Ingress{Name: "basic", Spec: basicSpec("app.example.com")},
		},
		{
			name: "multi_host_multi_route",
			ing: &model.Ingress{Name: "shop", Spec: model.IngressSpec{
				Hosts: []string{"shop.example.com", "www.shop.example.com"},
				Backends: []model.IngressBackend{
					{Name: "web", LB: model.IngressLBLeastConn, Keepalive: 16, Servers: []model.IngressServer{
						{Address: "127.0.0.1:24001", Weight: 3, MaxFails: 2, FailTimeout: "10s"},
						{Address: "127.0.0.1:24002", Down: true},
						{Address: "127.0.0.1:24003", Backup: true},
					}},
					{Name: "api", LB: model.IngressLBIPHash, Servers: []model.IngressServer{{Address: "[::1]:24010"}}},
				},
				Routes: []model.IngressRoute{
					{PathPrefix: "/", Backend: "web"},
					{PathPrefix: "/ws", Backend: "web", WebSocket: true, ReadTimeout: "300s", SendTimeout: "300s"},
					{PathPrefix: "/api/", Backend: "api", ClientMaxBodySize: "64m"},
				},
				TLS: model.IngressTLS{Mode: model.IngressTLSModeNone},
			}},
		},
		{
			name: "websocket_keepalive_per_backend",
			ing: &model.Ingress{Name: "live", Spec: model.IngressSpec{
				Hosts: []string{"live.example.com"},
				Backends: []model.IngressBackend{
					{Name: "kept", Keepalive: 4, Servers: []model.IngressServer{{Address: "127.0.0.1:24001"}}},
					{Name: "plain", Servers: []model.IngressServer{{Address: "127.0.0.1:24002"}}},
				},
				Routes: []model.IngressRoute{
					{PathPrefix: "/", Backend: "kept", WebSocket: true},
					{PathPrefix: "/plain", Backend: "plain", WebSocket: true},
				},
				TLS: model.IngressTLS{Mode: model.IngressTLSModeNone},
			}},
		},
		{
			name: "cidrs_rate_limit_headers",
			ing: &model.Ingress{Name: "guarded", Spec: model.IngressSpec{
				Hosts:    []string{"guarded.example.com"},
				Backends: basicSpec("x.example.com").Backends,
				Routes: []model.IngressRoute{
					{PathPrefix: "/", Backend: "app"},
					{PathPrefix: "/admin", Backend: "app", AllowCIDRs: []string{"10.0.0.0/8", "2001:db8::1"}},
				},
				TLS: model.IngressTLS{Mode: model.IngressTLSModeNone},
				Policy: model.IngressPolicy{
					AllowCIDRs:        []string{"203.0.113.0/24"},
					RateLimit:         &model.IngressRateLimit{RPS: 20, Burst: 40},
					ClientMaxBodySize: "16m",
					ExtraHeaders:      []model.IngressHeaderSet{{Name: "X-Request-Source", Value: "ingress controller"}},
				},
			}},
		},
		{
			name: "acme_pending",
			ing: &model.Ingress{Name: "pending", Spec: model.IngressSpec{
				Hosts:    []string{"pending.example.com"},
				Backends: basicSpec("x.example.com").Backends,
				Routes:   []model.IngressRoute{{PathPrefix: "/", Backend: "app", WebSocket: true}},
				TLS:      model.IngressTLS{Mode: model.IngressTLSModeACME, RedirectHTTPS: true, HSTS: true},
			}},
			cert: CertState{Reason: "Issuing"},
		},
		{
			name: "acme_ready_redirect_hsts",
			ing: &model.Ingress{Name: "secure", Spec: model.IngressSpec{
				Hosts:    []string{"secure.example.com"},
				Backends: basicSpec("x.example.com").Backends,
				Routes:   []model.IngressRoute{{PathPrefix: "/", Backend: "app", WebSocket: true}},
				TLS:      model.IngressTLS{Mode: model.IngressTLSModeACME, RedirectHTTPS: true, HSTS: true},
				Policy:   model.IngressPolicy{RateLimit: &model.IngressRateLimit{RPS: 5}},
			}},
			cert:  readyCert(),
			http2: true,
		},
		{
			name: "cert_ready_legacy_http2",
			ing: &model.Ingress{Name: "legacy", Spec: model.IngressSpec{
				Hosts:    []string{"*.legacy.example.com"},
				Backends: basicSpec("x.example.com").Backends,
				Routes:   []model.IngressRoute{{PathPrefix: "/", Backend: "app"}},
				TLS:      model.IngressTLS{Mode: model.IngressTLSModeCert, CertID: 3},
			}},
			cert: readyCert(),
		},
		{
			name: "idn_hosts",
			ing: &model.Ingress{Name: "idn", Spec: model.IngressSpec{
				Hosts:    []string{"例子。测试", "Bücher.Example.com", "ab--cd.example.com"},
				Backends: basicSpec("x.example.com").Backends,
				Routes:   basicSpec("x.example.com").Routes,
				TLS:      model.IngressTLS{Mode: model.IngressTLSModeNone},
			}},
		},
	}
}

func TestRenderGolden(t *testing.T) {
	for _, tt := range renderCases() {
		t.Run(tt.name, func(t *testing.T) {
			setupRender(t, tt.http2)
			rendered, err := Render(tt.ing, RenderOptions{Cert: tt.cert})
			require.NoError(t, err)

			again, err := Render(tt.ing, RenderOptions{Cert: tt.cert})
			require.NoError(t, err)
			assert.Equal(t, rendered, again, "rendering must be deterministic")
			assert.Equal(t, hashRendered(rendered), rendered.Hash)
			assert.Len(t, rendered.Hash, 64)

			golden := filepath.Join("testdata", "render", tt.name+".conf")
			got := goldenText(rendered)
			if *updateGolden {
				require.NoError(t, os.MkdirAll(filepath.Dir(golden), 0o755))
				require.NoError(t, os.WriteFile(golden, []byte(got), 0o644))
			}
			want, err := os.ReadFile(golden)
			require.NoError(t, err, "run go test -update to create %s", golden)
			assert.Equal(t, string(want), got)
		})
	}
}

// nginx rejects variable names that do not fit variables_hash_bucket_size, so
// adding keepalive to a backend must not need a longer name.
func TestConnectionVariableKeepaliveIsNotLonger(t *testing.T) {
	for _, name := range []string{"a", strings.Repeat("a", 32), strings.Repeat("a", 40)} {
		assert.LessOrEqual(t, len(connectionVariable(name, true)), len(connectionVariable(name, false)), name)
	}
}

// The variables are global in nginx: two ingresses must never define the same
// one, or the map loaded last wins for both.
func TestConnectionVariableIsUniquePerIngress(t *testing.T) {
	seen := map[string]string{}
	for _, name := range []string{"a", "a-keepalive", "a-connection", "a-keepalive-connection", "a-connection-keepalive"} {
		for _, keepalive := range []bool{false, true} {
			variable := connectionVariable(name, keepalive)
			assert.NotContains(t, seen, variable, "ingress %s shares it with %s", name, seen[variable])
			seen[variable] = name
		}
	}
}

func TestRenderHashChangesWithUpstreams(t *testing.T) {
	setupRender(t, true)
	ing := &model.Ingress{Name: "hash", Spec: basicSpec("hash.example.com")}
	first, err := Render(ing, RenderOptions{})
	require.NoError(t, err)

	ing.Spec.Backends[0].Servers[0].Down = true
	second, err := Render(ing, RenderOptions{})
	require.NoError(t, err)

	assert.Equal(t, first.SiteContent, second.SiteContent)
	assert.NotEqual(t, first.Hash, second.Hash)
}

func TestRenderRejectsUnsafeCertificatePath(t *testing.T) {
	setupRender(t, true)
	ing := &model.Ingress{Name: "unsafe", Spec: basicSpec("unsafe.example.com")}
	ing.Spec.TLS = model.IngressTLS{Mode: model.IngressTLSModeCert, CertID: 1}
	cert := readyCert()
	cert.CertPath = "/etc/nginx/ssl/a b;/fullchain.cer"
	_, err := Render(ing, RenderOptions{Cert: cert})
	requireCode(t, err, ErrCertNotReady)
}

// The paths are the ones the certificate manager stores, spelled by the OS that
// runs nginx.
func TestRenderCertificatePathByTargetOS(t *testing.T) {
	tests := []struct {
		name string
		goos string
		path string
		// want is the directive parameter; empty when the path is refused.
		want string
	}{
		{"windows drive path", "windows", `C:\nginx\conf\ssl\example.com_2048\file.pem`, `C:/nginx/conf/ssl/example.com_2048/file.pem`},
		{"windows drive path with spaces", "windows", `C:\Program Files (x86)\nginx\conf\file.pem`, `"C:/Program Files (x86)/nginx/conf/file.pem"`},
		{"windows forward slashes", "windows", `C:/nginx/conf/file.pem`, `C:/nginx/conf/file.pem`},
		{"windows UNC path", "windows", `\\server\share\file.pem`, `//server/share/file.pem`},
		{"windows UNC path with a space", "windows", `\\server\my share\file.pem`, `"//server/my share/file.pem"`},
		{"windows relative path", "windows", `ssl/file.pem`, `ssl/file.pem`},
		{"windows non-ASCII path", "windows", `D:\证书\file.pem`, `D:/证书/file.pem`},
		{"windows empty", "windows", ``, ``},
		{"windows semicolon", "windows", `C:\ssl\a;b.pem`, ``},
		{"windows opening brace", "windows", `C:\ssl\{a.pem`, ``},
		{"windows closing brace", "windows", `C:\ssl\}a.pem`, ``},
		{"windows double quote", "windows", `C:\ssl\"a.pem`, ``},
		{"windows quoted path", "windows", `"C:\ssl\a.pem"`, ``},
		{"windows single quote", "windows", `C:\ssl\'a.pem`, ``},
		{"windows trailing escaped quote", "windows", `C:\ssl\a\"`, ``},
		{"windows comment", "windows", `C:\ssl\a #b.pem`, ``},
		{"windows variable", "windows", `C:\ssl\$host.pem`, ``},
		{"windows braced variable", "windows", `C:\ssl\${host}.pem`, ``},
		{"windows newline", "windows", "C:\\ssl\\a\nb.pem", ``},
		{"windows carriage return", "windows", "C:\\ssl\\a\rb.pem", ``},
		{"windows tab", "windows", "C:\\ssl\\a\tb.pem", ``},
		{"windows NUL", "windows", "C:\\ssl\\a\x00b.pem", ``},
		{"windows delete character", "windows", "C:\\ssl\\a\x7fb.pem", ``},
		{"windows surrounding space", "windows", ` C:\ssl\a.pem`, ``},
		{"windows two paths", "windows", `C:\a.pem C:\b.pem`, ``},
		{"windows wildcard", "windows", `C:\ssl\*.pem`, ``},
		{"windows alternate data stream", "windows", `C:\ssl\a.pem:key`, ``},
		{"windows drive-relative path", "windows", `C:a.pem`, ``},
		{"windows inline PEM", "windows", `data:abc`, ``},
		{"windows engine key", "windows", `engine:pkcs11:id`, ``},
		{"windows device path", "windows", `\\.\pipe\a`, ``},
		{"windows device path with forward slashes", "windows", `//./pipe/a`, ``},
		{"windows verbatim path", "windows", `\\?\C:\ssl\a.pem`, ``},
		{"windows path nginx resolves elsewhere", "windows", `.\ssl\a.pem`, ``},
		{"windows root-relative path", "windows", `\ssl\a.pem`, ``},
		{"linux path", "linux", `/etc/nginx/ssl/file.pem`, `/etc/nginx/ssl/file.pem`},
		{"linux drive path", "linux", `C:\nginx\conf\file.pem`, ``},
		{"linux backslash", "linux", `/etc/nginx/ssl/a\b.pem`, ``},
		{"linux space", "linux", `/etc/nginx/ssl/a b.pem`, ``},
		{"linux semicolon", "linux", `/etc/nginx/ssl/a;b.pem`, ``},
		{"linux quote", "linux", `/etc/nginx/ssl/a"b.pem`, ``},
		{"linux newline", "linux", "/etc/nginx/ssl/a\nb.pem", ``},
		{"darwin path", "darwin", `/opt/homebrew/etc/nginx/file.pem`, `/opt/homebrew/etc/nginx/file.pem`},
		{"darwin backslash", "darwin", `/opt/homebrew/etc/nginx/a\b.pem`, ``},
		{"darwin space", "darwin", `/opt/homebrew/etc/nginx/a b.pem`, ``},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setupRender(t, true)
			original := renderTargetGOOS
			renderTargetGOOS = func() string { return tt.goos }
			t.Cleanup(func() { renderTargetGOOS = original })

			ing := &model.Ingress{Name: "paths", Spec: basicSpec("paths.example.com")}
			ing.Spec.TLS = model.IngressTLS{Mode: model.IngressTLSModeCert, CertID: 1}

			// The path under test is checked in both directives.
			for directive, cert := range map[string]CertState{
				"ssl_certificate":     {Ready: true, CertPath: tt.path, KeyPath: "ssl/other.pem"},
				"ssl_certificate_key": {Ready: true, CertPath: "ssl/other.pem", KeyPath: tt.path},
			} {
				rendered, err := Render(ing, RenderOptions{Cert: cert})
				if tt.want == "" {
					requireCode(t, err, ErrCertNotReady)
					continue
				}
				require.NoError(t, err)
				// BuildConfig converts path directives again.
				assert.Equal(t, tt.want, nginx.PathParamFor(tt.goos, tt.want))
				assert.Contains(t, rendered.SiteContent, "    "+directive+" "+tt.want+";\n")
			}
		})
	}
}

func TestRenderNoneModeIgnoresCertificate(t *testing.T) {
	setupRender(t, true)
	ing := &model.Ingress{Name: "plain", Spec: basicSpec("plain.example.com")}
	rendered, err := Render(ing, RenderOptions{Cert: readyCert()})
	require.NoError(t, err)
	assert.NotContains(t, rendered.SiteContent, "443")
	assert.NotContains(t, rendered.SiteContent, "acme-challenge")
}

func settingsBackends(t *testing.T, allowed []string) {
	t.Helper()
	original := settings.IngressSettings.AllowedBackends
	settings.IngressSettings.AllowedBackends = allowed
	t.Cleanup(func() { settings.IngressSettings.AllowedBackends = original })
}

// The HTTP-01 location of a rendered ingress proxies to a TCP port, whatever
// the stored challenge port holds.
func TestRenderWritesChallengePortAsTCPPort(t *testing.T) {
	setupRender(t, true)
	settings.CertSettings.HTTPChallengePort = "9180;\n}\nserver {\nlisten 8081;\naccess_log /etc/nginx-ui-ingress.log;\nlocation /keep {\n#"

	ing := &model.Ingress{Name: "acme", Spec: basicSpec("acme.example.com")}
	ing.Spec.TLS = model.IngressTLS{Mode: model.IngressTLSModeACME}
	rendered, err := Render(ing, RenderOptions{})
	require.NoError(t, err)

	assert.Contains(t, rendered.SiteContent, "proxy_pass http://127.0.0.1:9180;")
	assert.NotContains(t, rendered.SiteContent, "access_log")
	assert.NotContains(t, rendered.SiteContent, "8081")
}
