package config

import (
	"path/filepath"
	"testing"
)

// Statements that load an OpenSSL engine, a shared library, or that keep
// the root process serving requests. They need the step-up like a module
// loaded from outside the modules directory.
var engineAndMasterAttackCases = []struct {
	name, statement, param string
}{
	{"ssl_engine", "ssl_engine pkcs11;", "ssl_engine"},
	{"ssl_engine path", "ssl_engine /etc/nginx/staged/0000000001;", "ssl_engine"},
	{"ssl_certificate_key engine", "http { server { ssl_certificate_key engine:pkcs11:id; } }", "ssl_certificate_key"},
	{"quoted engine key", "http { server { ssl_certificate_key \"engine:/etc/nginx/staged/0000000001:id\"; } }", "ssl_certificate_key"},
	{"upper case engine key", "http { server { ssl_certificate_key ENGINE:x:id; } }", "ssl_certificate_key"},
	{"proxy_ssl_certificate_key engine", "http { server { location / { proxy_ssl_certificate_key engine:x:id; } } }", "proxy_ssl_certificate_key"},
	{"grpc_ssl_certificate_key engine", "http { server { location / { grpc_ssl_certificate_key engine:x:id; } } }", "grpc_ssl_certificate_key"},
	{"uwsgi_ssl_certificate_key engine", "http { server { location / { uwsgi_ssl_certificate_key engine:x:id; } } }", "uwsgi_ssl_certificate_key"},
	{"stream ssl_certificate_key engine", "stream { server { ssl_certificate_key engine:x:id; } }", "ssl_certificate_key"},
	{"stream proxy_ssl_certificate_key engine", "stream { server { proxy_ssl_certificate_key engine:x:id; } }", "proxy_ssl_certificate_key"},
	{"mail ssl_certificate_key engine", "mail { server { ssl_certificate_key engine:x:id; } }", "ssl_certificate_key"},
	{"ssl_password_file engine", "http { server { ssl_password_file engine:x; } }", "ssl_password_file"},
	{"master_process off", "master_process off;", "master_process"},
	{"master_process OFF", "master_process OFF;", "master_process"},
}

func TestOpenSSLEnginesAndMasterProcessOffAreRestricted(t *testing.T) {
	confDir := useDataValidationRoot(t)
	nginxConf := filepath.Join(confDir, "nginx.conf")
	included := filepath.Join(confDir, "conf.d", "tls.conf")

	for _, tc := range engineAndMasterAttackCases {
		t.Run(tc.name, func(t *testing.T) {
			content := tc.statement + "\nevents {}\n"
			requireStepUpRestricted(t, ValidateConfigFile(nginxConf, content), tc.param)
			requireStepUpRestricted(t, ValidateConfigContent(content), tc.param)

			writeIncludeTestFile(t, included, tc.statement+"\n")
			requireIncludedDirectiveError(t, ValidateConfigFile(nginxConf, "include conf.d/tls.conf;\nevents {}\n"),
				[]string{included, tc.param})

			// An administrator who passed the step-up may apply it.
			if err := ValidateConfigFileWithRestricted(nginxConf, content, true); err != nil {
				t.Fatalf("step-up save rejected: %v", err)
			}
			found, complete := FindRestrictedDirectives(nginxConf, content)
			if !complete || len(found) != 1 || found[0].Directive != tc.param {
				t.Fatalf("FindRestrictedDirectives = %v (complete=%v), want %s", found, complete, tc.param)
			}
		})
	}
}

func TestOrdinaryKeysAndProcessSettingsStayAllowed(t *testing.T) {
	confDir := useDataValidationRoot(t)
	nginxConf := filepath.Join(confDir, "nginx.conf")
	included := filepath.Join(confDir, "conf.d", "tls.conf")

	for _, statement := range []string{
		"master_process on;",
		"daemon off;",
		"daemon on;",
		"http { server { ssl_certificate /etc/nginx/ssl/cert.pem; ssl_certificate_key /etc/nginx/ssl/key.pem; } }",
		"http { server { ssl_certificate_key \"/etc/nginx/ssl/engine-named.key\"; } }",
		"http { server { ssl_certificate_key ssl/engine:named.key; } }",
		"http { server { ssl_certificate $ssl_server_name.crt; ssl_certificate_key data:$cert_key; } }",
		"http { server { ssl_password_file /etc/nginx/ssl/passwords; } }",
		"http { server { location / { proxy_ssl_certificate_key /etc/nginx/ssl/client.key; } } }",
		"stream { server { ssl_certificate_key /etc/nginx/ssl/key.pem; } }",
	} {
		t.Run(statement, func(t *testing.T) {
			if err := ValidateConfigFile(nginxConf, statement+"\nevents {}\n"); err != nil {
				t.Fatalf("ordinary statement rejected: %v", err)
			}
			writeIncludeTestFile(t, included, statement+"\n")
			if err := ValidateConfigFile(nginxConf, "include conf.d/tls.conf;\nevents {}\n"); err != nil {
				t.Fatalf("ordinary statement in an included file rejected: %v", err)
			}
		})
	}
}
