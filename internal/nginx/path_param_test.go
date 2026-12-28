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
		{"windows braced variable", "windows", `C:\certs\${ssl_server_name}.crt`, `C:/certs/${ssl_server_name}.crt`},
		{"windows leading variable kept", "windows", `$cert_value\name`, `$cert_value\name`},
		{"windows quoted leading variable kept", "windows", `"$cert_header\n$cert_body"`, `"$cert_header\n$cert_body"`},
		{"windows data with escapes kept", "windows", `data:-----BEGIN\ CERTIFICATE-----\nMIIC\n`, `data:-----BEGIN\ CERTIFICATE-----\nMIIC\n`},
		{"windows quoted data kept", "windows", `"data:-----BEGIN CERTIFICATE-----\nMIIC/a+b=\n-----END CERTIFICATE-----\n"`, `"data:-----BEGIN CERTIFICATE-----\nMIIC/a+b=\n-----END CERTIFICATE-----\n"`},
		{"windows single quoted data kept", "windows", `'data:-----BEGIN CERTIFICATE-----\nMIIC\n'`, `'data:-----BEGIN CERTIFICATE-----\nMIIC\n'`},
		{"windows multiline data kept", "windows", "\"data:-----BEGIN CERTIFICATE-----\nMIIC\n-----END CERTIFICATE-----\n\"", "\"data:-----BEGIN CERTIFICATE-----\nMIIC\n-----END CERTIFICATE-----\n\""},
		{"windows engine kept", "windows", `engine:pkcs11:slot_0\label`, `engine:pkcs11:slot_0\label`},
		{"windows quoted engine kept", "windows", `"engine:pkcs11:my \"key\" \\ id"`, `"engine:pkcs11:my \"key\" \\ id"`},
		{"windows quoted engine backslash kept", "windows", `"engine:pkcs11:label\id"`, `"engine:pkcs11:label\id"`},
		{"windows store kept", "windows", `"store:pkcs11:object=my\key"`, `"store:pkcs11:object=my\key"`},
		{"windows UNC", "windows", `\\server\share\a.cer`, `//server/share/a.cer`},
		{"windows UNC with space", "windows", `\\server\my share\a.cer`, `"//server/my share/a.cer"`},
		{"windows quoted UNC", "windows", `"\\server\my share\a.cer"`, `"//server/my share/a.cer"`},
		{"windows escaped UNC", "windows", `\\\\server\\share\\a.cer`, `//server/share/a.cer`},
		{"windows quoted escaped UNC", "windows", `"\\\\server\\share\\a.cer"`, `"//server/share/a.cer"`},
		{"windows UNC with forward slashes kept", "windows", `//server/share/a.cer`, `//server/share/a.cer`},
		{"windows escaped drive path", "windows", `C:\\nginx\\a.cer`, `C:/nginx/a.cer`},
		{"windows other leading backslash kept", "windows", `\\nginx\\conf\\a.cer`, `\\nginx\\conf\\a.cer`},
		{"windows single leading backslash kept", "windows", `\conf\a.cer`, `\conf\a.cer`},
		{"windows include pattern", "windows", `C:\nginx\conf\conf.d\*.conf`, `C:/nginx/conf/conf.d/*.conf`},
		{"windows trailing backslash", "windows", `"C:\My Sites\"`, `"C:/My Sites/"`},
		{"windows trailing escaped space kept", "windows", `C:/a\ `, `C:/a\ `},
		{"windows two quoted values kept", "windows", `"C:\a" "C:\b"`, `"C:\a" "C:\b"`},
		{"windows several lines kept", "windows", "C:\\a.cer\nC:\\b.cer", "C:\\a.cer\nC:\\b.cer"},
		{"windows apostrophe and hash inside", "windows", `C:\Users\O'Brien\c#\nginx\a.cer`, `C:/Users/O'Brien/c#/nginx/a.cer`},
		{"windows apostrophe and space", "windows", `C:\Users\Pat O'Brien\a.cer`, `"C:/Users/Pat O'Brien/a.cer"`},
		{"windows second quoted value kept", "windows", `C:\a 'C:\b'`, `C:\a 'C:\b'`},
		{"windows escaped apostrophe kept", "windows", `C:/Users/O\'Brien/a.cer`, `C:/Users/O\'Brien/a.cer`},
		{"windows escaped path with apostrophe kept", "windows", `C:\\Users\\O\'Brien\\a.cer`, `C:\\Users\\O\'Brien\\a.cer`},
		{"windows quoted escaped apostrophe kept", "windows", `"C:/Users/O\'Brien/a.cer"`, `"C:/Users/O\'Brien/a.cer"`},
		{"windows quoted apostrophe", "windows", `"C:\Users\O'Brien\a.cer"`, `"C:/Users/O'Brien/a.cer"`},
		{"windows current directory kept", "windows", `.\ssl\a.cer`, `.\ssl\a.cer`},
		{"windows one letter directory kept", "windows", `"s\\a.cer"`, `"s\\a.cer"`},
		{"windows relative backslashes", "windows", `ssl\a.cer`, `ssl/a.cer`},
		{"windows parent directory", "windows", `..\ssl\a.cer`, `../ssl/a.cer`},
		{"linux quoted data unchanged", "linux", `"data:-----BEGIN CERTIFICATE-----\nMIIC"`, `"data:-----BEGIN CERTIFICATE-----\nMIIC"`},
		{"linux surrounding space unchanged", "linux", ` /etc/nginx/a\b.cer `, ` /etc/nginx/a\b.cer `},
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
	for _, directive := range []string{"ssl_certificate", "SSL_Certificate_Key", "include", "auth_basic_user_file", "root", "proxy_ssl_password_file", "zone_sync_ssl_certificate"} {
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

// TestBuildConfig_KeepsValuesThatAreNotPaths checks that only file paths are
// rewritten: backslashes that belong to inline PEM, engine keys, regular
// expressions, formats and location bodies must reach the file as written.
func TestBuildConfig_KeepsValuesThatAreNotPaths(t *testing.T) {
	const content = `map $uri $target {
    ~^/old\.d/(\d+)$ /new/$1;
}

server {
    listen 443 ssl;
    server_name ~^www\d+\.example\.com$;
    ssl_certificate "data:-----BEGIN CERTIFICATE-----\nMIIC\n-----END CERTIFICATE-----\n";
    ssl_certificate_key "engine:pkcs11:label\id";
    rewrite ^/a\.b/(\w+)$ /c/$1 last;
    add_header X-Path "C:\\temp\\x";
    if ($uri ~ \.php$) {
        return 403;
    }

    location ~ \.(jpg|png)$ {
        root C:\www;
        rewrite ^/x\.y$ /z;
    }
}
`
	build := func(goos string) string {
		t.Helper()
		stubTargetGOOS(t, goos)
		config, err := ParseNgxConfigByContent(content)
		if err != nil {
			t.Fatalf("ParseNgxConfigByContent() error = %v", err)
		}
		built, err := config.BuildConfig()
		if err != nil {
			t.Fatalf("BuildConfig() error = %v", err)
		}
		return built
	}

	linux := build("linux")
	if windows := build("windows"); windows != linux {
		t.Errorf("windows output differs from linux:\n%s\nwant:\n%s", windows, linux)
	}
	for _, line := range strings.Split(content, "\n") {
		if strings.Contains(line, `\`) && !strings.Contains(linux, strings.TrimSpace(line)) {
			t.Errorf("BuildConfig() changed %q:\n%s", strings.TrimSpace(line), linux)
		}
	}
}

// TestBuildConfig_WindowsPathsAreStable checks that a config built for Windows
// is not changed again when it is loaded and saved.
func TestBuildConfig_WindowsPathsAreStable(t *testing.T) {
	stubTargetGOOS(t, "windows")
	server := NewNgxServer()
	server.Directives = append(server.Directives,
		&NgxDirective{Directive: "root", Params: `D:\web sites\example`},
		&NgxDirective{Directive: "ssl_certificate", Params: `\\server\share\ssl\fullchain.cer`},
		&NgxDirective{Directive: "ssl_certificate_key", Params: `C:\nginx\conf\ssl\private.key`},
	)
	first, err := (&NgxConfig{Servers: []*NgxServer{server}}).BuildConfig()
	if err != nil {
		t.Fatalf("BuildConfig() error = %v", err)
	}
	parsed, err := ParseNgxConfigByContent(first)
	if err != nil {
		t.Fatalf("ParseNgxConfigByContent() error = %v", err)
	}
	second, err := parsed.BuildConfig()
	if err != nil {
		t.Fatalf("BuildConfig() error = %v", err)
	}
	if first != second {
		t.Errorf("second build = %s\nwant %s", second, first)
	}
}

func TestParamPath(t *testing.T) {
	for in, want := range map[string]string{
		`/etc/nginx/a.cer`:                `/etc/nginx/a.cer`,
		`"C:/Program Files/nginx/a.cer"`:  `C:/Program Files/nginx/a.cer`,
		`'/etc/nginx/a b.cer'`:            `/etc/nginx/a b.cer`,
		`"C:\\Program Files\\a.cer"`:      `C:\Program Files\a.cer`,
		`C:\nginx\a.cer`:                  `C:\nginx\a.cer`,
		`C:\Program Files\nginx\a.cer`:    `C:\Program Files\nginx\a.cer`,
		`"/etc/nginx/a.cer" "/etc/b.cer"`: `"/etc/nginx/a.cer" "/etc/b.cer"`,
		`"/etc/nginx/unterminated.cer`:    `"/etc/nginx/unterminated.cer`,
		``:                                ``,
	} {
		if got := ParamPath(in); got != want {
			t.Errorf("ParamPath(%q) = %q, want %q", in, got, want)
		}
	}
}
