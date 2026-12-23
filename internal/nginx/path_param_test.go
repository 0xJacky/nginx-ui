package nginx

import (
	"strings"
	"testing"
)

func TestPathParamFor(t *testing.T) {
	tests := []struct {
		name string
		goos string
		in   string
		want string
	}{
		{"windows backslashes", "windows", `C:\nginx\conf\ssl\fullchain.cer`, `C:/nginx/conf/ssl/fullchain.cer`},
		{"windows space is quoted", "windows", `C:\Program Files\nginx\conf\ssl\a.cer`, `"C:/Program Files/nginx/conf/ssl/a.cer"`},
		{"windows forward slashes kept", "windows", `C:/nginx/conf/a.cer`, `C:/nginx/conf/a.cer`},
		{"windows relative path kept", "windows", `ssl/a.cer`, `ssl/a.cer`},
		{"windows quoted keeps quotes", "windows", `"C:/Program Files/a.cer"`, `"C:/Program Files/a.cer"`},
		{"windows quoted backslashes", "windows", `"C:\Program Files\nginx\a.cer"`, `"C:/Program Files/nginx/a.cer"`},
		{"windows quoted escaped backslashes", "windows", `"C:\\Program Files\\nginx\\a.cer"`, `"C:/Program Files/nginx/a.cer"`},
		{"windows single quoted", "windows", `'C:\nginx\a.cer'`, `'C:/nginx/a.cer'`},
		{"windows variable", "windows", `C:\certs\$ssl_server_name.crt`, `C:/certs/$ssl_server_name.crt`},
		{"windows data value kept", "windows", `data:$cert_pem`, `data:$cert_pem`},
		{"windows empty", "windows", ``, ``},
		{"windows trailing comment kept", "windows", `C:\a b.cer # note`, `C:\a b.cer # note`},
		{"windows escaped space kept", "windows", `C:/a\ b.cer`, `C:/a\ b.cer`},
		{"windows escaped quote kept", "windows", `"C:\a\"b.cer"`, `"C:\a\"b.cer"`},
		{"linux unchanged", "linux", `/etc/nginx/ssl/a b.cer`, `/etc/nginx/ssl/a b.cer`},
		{"linux backslash unchanged", "linux", `/etc/nginx/a\ b.cer`, `/etc/nginx/a\ b.cer`},
		{"darwin unchanged", "darwin", `/opt/homebrew/etc/nginx/a.cer`, `/opt/homebrew/etc/nginx/a.cer`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := pathParamFor(tt.goos, tt.in); got != tt.want {
				t.Fatalf("pathParamFor(%q, %q) = %q, want %q", tt.goos, tt.in, got, tt.want)
			}
		})
	}
}

func TestIsPathDirective(t *testing.T) {
	for _, directive := range []string{"ssl_certificate", "SSL_Certificate_Key", "include", "auth_basic_user_file", "root"} {
		if !isPathDirective(directive) {
			t.Errorf("isPathDirective(%q) = false, want true", directive)
		}
	}
	for _, directive := range []string{"access_log", "error_log", "server_name", "proxy_pass", ""} {
		if isPathDirective(directive) {
			t.Errorf("isPathDirective(%q) = true, want false", directive)
		}
	}
}

// TestBuildConfig_WindowsCertificatePaths covers the paths the HTTPS setup
// puts into a site on Windows: they must reach the file with forward slashes
// and, when they hold a space, quoted, so nginx reads each as one path.
func TestBuildConfig_WindowsCertificatePaths(t *testing.T) {
	newConfig := func() *NgxConfig {
		server := NewNgxServer()
		server.Directives = append(server.Directives,
			&NgxDirective{Directive: "listen", Params: "443 ssl"},
			&NgxDirective{Directive: "ssl_certificate", Params: `C:\Program Files\nginx\conf\ssl\example.com\fullchain.cer`},
			&NgxDirective{Directive: "ssl_certificate_key", Params: `C:\nginx\conf\ssl\example.com\private.key`},
			&NgxDirective{Directive: "include", Params: `"C:/Program Files/nginx/conf/snippets/ssl.conf"`},
		)
		return &NgxConfig{Servers: []*NgxServer{server}}
	}

	t.Run("windows", func(t *testing.T) {
		stubTargetGOOS(t, "windows")
		built, err := newConfig().BuildConfig()
		if err != nil {
			t.Fatalf("BuildConfig() error = %v", err)
		}
		for _, want := range []string{
			`ssl_certificate "C:/Program Files/nginx/conf/ssl/example.com/fullchain.cer";`,
			`ssl_certificate_key C:/nginx/conf/ssl/example.com/private.key;`,
			`include "C:/Program Files/nginx/conf/snippets/ssl.conf";`,
			`listen 443 ssl;`,
		} {
			if !strings.Contains(built, want) {
				t.Errorf("BuildConfig() missing %q:\n%s", want, built)
			}
		}
		if strings.Contains(built, `\`) {
			t.Errorf("BuildConfig() kept a backslash:\n%s", built)
		}
	})

	t.Run("linux unchanged", func(t *testing.T) {
		stubTargetGOOS(t, "linux")
		server := NewNgxServer()
		server.Directives = append(server.Directives,
			&NgxDirective{Directive: "ssl_certificate", Params: `/etc/nginx/ssl/example.com/fullchain.cer`},
		)
		built, err := (&NgxConfig{Servers: []*NgxServer{server}}).BuildConfig()
		if err != nil {
			t.Fatalf("BuildConfig() error = %v", err)
		}
		if want := `ssl_certificate /etc/nginx/ssl/example.com/fullchain.cer;`; !strings.Contains(built, want) {
			t.Errorf("BuildConfig() missing %q:\n%s", want, built)
		}
	})
}
