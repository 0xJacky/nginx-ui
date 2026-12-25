package settings

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	cSettings "github.com/uozi-tech/cosy/settings"
)

func TestSetup(t *testing.T) {
	_ = os.Setenv("NGINX_UI_OFFICIAL_DOCKER", "true")

	// Server
	_ = os.Setenv("NGINX_UI_SERVER_HOST", "127.0.0.1")
	_ = os.Setenv("NGINX_UI_SERVER_PORT", "8080")
	_ = os.Setenv("NGINX_UI_SERVER_RUN_MODE", "testing")

	// App
	_ = os.Setenv("NGINX_UI_APP_PAGE_SIZE", "20")
	_ = os.Setenv("NGINX_UI_APP_JWT_SECRET", "newSecret123")

	// Database
	_ = os.Setenv("NGINX_UI_DB_NAME", "testDB")

	// Auth
	_ = os.Setenv("NGINX_UI_AUTH_IP_WHITE_LIST", "127.0.0.1,192.168.1.1")
	_ = os.Setenv("NGINX_UI_AUTH_TRUSTED_PROXIES", "127.0.0.1,10.0.0.0/8,2001:db8::/32")
	_ = os.Setenv("NGINX_UI_AUTH_BAN_THRESHOLD_MINUTES", "20")
	_ = os.Setenv("NGINX_UI_AUTH_MAX_ATTEMPTS", "20")
	_ = os.Setenv("NGINX_UI_AUTH_SECURE_SESSION_TIMEOUT_MINUTES", "60")

	// Casdoor
	_ = os.Setenv("NGINX_UI_CASDOOR_ENDPOINT", "https://casdoor.example.com")
	_ = os.Setenv("NGINX_UI_CASDOOR_CLIENT_ID", "clientId")
	_ = os.Setenv("NGINX_UI_CASDOOR_CLIENT_SECRET", "clientSecret")
	_ = os.Setenv("NGINX_UI_CASDOOR_CERTIFICATE_PATH", "cert.pem")
	_ = os.Setenv("NGINX_UI_CASDOOR_ORGANIZATION", "org1")
	_ = os.Setenv("NGINX_UI_CASDOOR_APPLICATION", "app1")
	_ = os.Setenv("NGINX_UI_CASDOOR_REDIRECT_URI", "https://redirect.example.com")

	// Oidc
	_ = os.Setenv("NGINX_UI_OIDC_CLIENT_ID", "clientId")
	_ = os.Setenv("NGINX_UI_OIDC_CLIENT_SECRET", "clientSecret")
	_ = os.Setenv("NGINX_UI_OIDC_ENDPOINT", "https://casdoor.example.com/oidc")
	_ = os.Setenv("NGINX_UI_OIDC_REDIRECT_URI", "https://redirect.example.com")
	_ = os.Setenv("NGINX_UI_OIDC_SCOPES", "openid profile email username")
	_ = os.Setenv("NGINX_UI_OIDC_IDENTIFIER", "username")
	_ = os.Setenv("NGINX_UI_OIDC_TRUST_UNVERIFIED_EMAIL", "true")
	_ = os.Setenv("NGINX_UI_OIDC_AUTO_CREATE_USER", "true")
	_ = os.Setenv("NGINX_UI_OIDC_GROUPS_CLAIM", "roles")
	_ = os.Setenv("NGINX_UI_OIDC_ALLOWED_GROUPS", "nginx-admins,nginx-users")
	_ = os.Setenv("NGINX_UI_OIDC_ADMIN_GROUPS", "nginx-admins")

	// Cert
	_ = os.Setenv("NGINX_UI_CERT_EMAIL", "test")
	_ = os.Setenv("NGINX_UI_CERT_CA_DIR", "/test/ca")
	_ = os.Setenv("NGINX_UI_CERT_RENEWAL_INTERVAL", "14")
	_ = os.Setenv("NGINX_UI_CERT_RENEW_AFTER_ISSUANCE_DAYS", "15")
	_ = os.Setenv("NGINX_UI_CERT_RECURSIVE_NAMESERVERS", "8.8.8.8,1.1.1.1")
	_ = os.Setenv("NGINX_UI_CERT_HTTP_CHALLENGE_PORT", "1080")

	// Cluster
	_ = os.Setenv("NGINX_UI_CLUSTER_NODE",
		"http://10.0.0.1:9000?name=node1&node_secret=my-node-secret&enabled=true,"+
			"http://10.0.0.2:9000?name=node2&node_secret=my-node-secret&enabled=false")

	// Crypto
	_ = os.Setenv("NGINX_UI_CRYPTO_SECRET", "mySecret")

	// Http
	_ = os.Setenv("NGINX_UI_HTTP_GITHUB_PROXY", "http://proxy.example.com")
	_ = os.Setenv("NGINX_UI_HTTP_INSECURE_SKIP_VERIFY", "true")
	_ = os.Setenv("NGINX_UI_HTTP_WEBSOCKET_TRUSTED_ORIGINS", "http://localhost:5173,https://admin.example.com")

	// Logrotate
	_ = os.Setenv("NGINX_UI_LOGROTATE_ENABLED", "true")
	_ = os.Setenv("NGINX_UI_LOGROTATE_CMD", "logrotate /custom/logrotate.conf")
	_ = os.Setenv("NGINX_UI_LOGROTATE_INTERVAL", "60")

	// Nginx
	_ = os.Setenv("NGINX_UI_NGINX_ACCESS_LOG_PATH", "/tmp/nginx/access.log")
	_ = os.Setenv("NGINX_UI_NGINX_ERROR_LOG_PATH", "/tmp/nginx/error.log")
	_ = os.Setenv("NGINX_UI_NGINX_CONFIG_DIR", "/etc/nginx/conf")
	_ = os.Setenv("NGINX_UI_NGINX_PID_PATH", "/var/run/nginx.pid")
	_ = os.Setenv("NGINX_UI_NGINX_TEST_CONFIG_CMD", "nginx -t")
	_ = os.Setenv("NGINX_UI_NGINX_RELOAD_CMD", "nginx -s reload")
	_ = os.Setenv("NGINX_UI_NGINX_RESTART_CMD", "nginx -s restart")
	_ = os.Setenv("NGINX_UI_NGINX_LOG_DIR_WHITE_LIST", "/var/log/nginx")
	_ = os.Setenv("NGINX_UI_NGINX_HOST_SERVICE_MANAGER", "launchd")
	_ = os.Setenv("NGINX_UI_NGINX_HOST_LAUNCHD_SERVICE", "homebrew.mxcl.nginx")
	_ = os.Setenv("NGINX_UI_NGINX_HOST_LAUNCHCTL_PATH", "/bin/launchctl")

	// Node
	_ = os.Setenv("NGINX_UI_NODE_NAME", "test")
	_ = os.Setenv("NGINX_UI_NODE_SECRET", "nodeSecret")
	_ = os.Setenv("NGINX_UI_NODE_SKIP_INSTALLATION", "true")
	_ = os.Setenv("NGINX_UI_NODE_DEMO", "true")

	// OpenAI
	_ = os.Setenv("NGINX_UI_OPENAI_MODEL", "gpt4o")
	_ = os.Setenv("NGINX_UI_OPENAI_BASE_URL", "https://api.openai.com")
	_ = os.Setenv("NGINX_UI_OPENAI_PROXY", "https://proxy.openai.com")
	_ = os.Setenv("NGINX_UI_OPENAI_TOKEN", "token123")

	// Terminal
	_ = os.Setenv("NGINX_UI_TERMINAL_START_CMD", "bash")

	// WebAuthn
	_ = os.Setenv("NGINX_UI_WEBAUTHN_RP_DISPLAY_NAME", "WebAuthn")
	_ = os.Setenv("NGINX_UI_WEBAUTHN_RPID", "localhost")
	_ = os.Setenv("NGINX_UI_WEBAUTHN_RP_ORIGINS", "http://localhost:3002")

	Init("../app.example.ini")

	// Server
	assert.Equal(t, "127.0.0.1", cSettings.ServerSettings.Host)
	assert.Equal(t, uint(8080), cSettings.ServerSettings.Port)
	assert.Equal(t, "testing", cSettings.ServerSettings.RunMode)

	// App
	assert.Equal(t, 20, cSettings.AppSettings.PageSize)
	assert.Equal(t, "newSecret123", cSettings.AppSettings.JwtSecret)

	// Database
	assert.Equal(t, "testDB", DatabaseSettings.Name)

	// Auth
	assert.Equal(t, []string{"127.0.0.1", "192.168.1.1"}, AuthSettings.IPWhiteList)
	assert.Equal(t, []string{"127.0.0.1", "10.0.0.0/8", "2001:db8::/32"}, AuthSettings.TrustedProxies)
	assert.Equal(t, 20, AuthSettings.BanThresholdMinutes)
	assert.Equal(t, 20, AuthSettings.MaxAttempts)
	assert.Equal(t, 60, AuthSettings.SecureSessionTimeoutMinutes)

	// Casdoor
	assert.Equal(t, "https://casdoor.example.com", CasdoorSettings.Endpoint)
	assert.Equal(t, "clientId", CasdoorSettings.ClientId)
	assert.Equal(t, "clientSecret", CasdoorSettings.ClientSecret)
	assert.Equal(t, "cert.pem", CasdoorSettings.CertificatePath)
	assert.Equal(t, "org1", CasdoorSettings.Organization)
	assert.Equal(t, "app1", CasdoorSettings.Application)
	assert.Equal(t, "https://redirect.example.com", CasdoorSettings.RedirectUri)

	// Oidc
	assert.Equal(t, "clientId", OIDCSettings.ClientId)
	assert.Equal(t, "clientSecret", OIDCSettings.ClientSecret)
	assert.Equal(t, "https://casdoor.example.com/oidc", OIDCSettings.Endpoint)
	assert.Equal(t, "https://redirect.example.com", OIDCSettings.RedirectUri)
	assert.Equal(t, "openid profile email username", OIDCSettings.Scopes)
	assert.Equal(t, "username", OIDCSettings.Identifier)
	assert.True(t, OIDCSettings.TrustUnverifiedEmail)
	assert.True(t, OIDCSettings.AutoCreateEnabled())
	assert.Equal(t, "roles", OIDCSettings.GetGroupsClaim())
	assert.Equal(t, []string{"nginx-admins", "nginx-users"}, OIDCSettings.GetAllowedGroups())
	assert.Equal(t, []string{"nginx-admins"}, OIDCSettings.GetAdminGroups())

	// Cert
	assert.Equal(t, "test", CertSettings.Email)
	assert.Equal(t, "1080", CertSettings.HTTPChallengePort)
	assert.Equal(t, "/test/ca", CertSettings.CADir)
	assert.Equal(t, 14, CertSettings.RenewalInterval)
	assert.Equal(t, 15, CertSettings.RenewAfterIssuanceDays)
	assert.Equal(t, []string{"8.8.8.8", "1.1.1.1"}, CertSettings.RecursiveNameservers)

	// Cluster
	assert.Equal(t,
		[]string{
			"http://10.0.0.1:9000?name=node1&node_secret=my-node-secret&enabled=true",
			"http://10.0.0.2:9000?name=node2&node_secret=my-node-secret&enabled=false"},
		ClusterSettings.Node)

	// Crypto
	assert.Equal(t, "mySecret", CryptoSettings.Secret)

	// Http
	assert.Equal(t, "http://proxy.example.com", HTTPSettings.GithubProxy)
	assert.Equal(t, "http://proxy.example.com:8080", HTTPSettings.HTTPProxy)
	assert.Equal(t, true, HTTPSettings.InsecureSkipVerify)
	assert.Equal(t, []string{"http://localhost:5173", "https://admin.example.com"}, HTTPSettings.WebSocketTrustedOrigins)

	// Logrotate
	assert.Equal(t, true, LogrotateSettings.Enabled)
	assert.Equal(t, "logrotate /custom/logrotate.conf", LogrotateSettings.CMD)
	assert.Equal(t, 60, LogrotateSettings.Interval)

	// Nginx
	assert.Equal(t, "/tmp/nginx/access.log", NginxSettings.AccessLogPath)
	assert.Equal(t, "/tmp/nginx/error.log", NginxSettings.ErrorLogPath)
	assert.Equal(t, "/etc/nginx/conf", NginxSettings.ConfigDir)
	assert.Equal(t, "/var/run/nginx.pid", NginxSettings.PIDPath)
	assert.Equal(t, "nginx -t", NginxSettings.TestConfigCmd)
	assert.Equal(t, "nginx -s reload", NginxSettings.ReloadCmd)
	assert.Equal(t, "nginx -s restart", NginxSettings.RestartCmd)
	assert.Equal(t, []string{"/var/log/nginx"}, NginxSettings.LogDirWhiteList)
	assert.Equal(t, HostServiceManagerLaunchd, NginxSettings.HostServiceManager)
	assert.Equal(t, "homebrew.mxcl.nginx", NginxSettings.HostLaunchdService)
	assert.Equal(t, "/bin/launchctl", NginxSettings.HostLaunchctlPath)
	assert.Empty(t, NginxSettings.GetHostSudoPrefix())

	// Node
	assert.Equal(t, "test", NodeSettings.Name)
	assert.Equal(t, "nodeSecret", NodeSettings.Secret)
	assert.Equal(t, true, NodeSettings.SkipInstallation)
	assert.Equal(t, true, NodeSettings.Demo)

	// OpenAI
	assert.Equal(t, "gpt4o", OpenAISettings.Model)
	assert.Equal(t, "https://api.openai.com", OpenAISettings.BaseUrl)
	assert.Equal(t, "https://proxy.openai.com", OpenAISettings.Proxy)
	assert.Equal(t, "token123", OpenAISettings.Token)

	// Terminal
	assert.Equal(t, "bash", TerminalSettings.StartCmd)

	// WebAuthn
	assert.Equal(t, "WebAuthn", WebAuthnSettings.RPDisplayName)
	assert.Equal(t, "localhost", WebAuthnSettings.RPID)
	assert.Equal(t, []string{"http://localhost:3002"}, WebAuthnSettings.RPOrigins)

	os.Clearenv()
}

func TestGetMaintenanceHost(t *testing.T) {
	tests := []struct {
		name  string
		value string
		want  string
	}{
		{name: "default", want: "http://127.0.0.1:9000"},
		{name: "custom host", value: "https://maintenance.internal:9443", want: "https://maintenance.internal:9443"},
		{name: "trailing slash", value: "http://maintenance.internal/", want: "http://maintenance.internal"},
		{name: "directive injection", value: "http://host; return 200", want: "http://127.0.0.1:9000"},
		{name: "path", value: "https://maintenance.internal/page", want: "http://127.0.0.1:9000"},
		{name: "credentials", value: "https://user:pass@maintenance.internal", want: "http://127.0.0.1:9000"},
		{name: "unsupported scheme", value: "file:///tmp/page", want: "http://127.0.0.1:9000"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			nginxSettings := &Nginx{MaintenanceHost: test.value}
			if got := nginxSettings.GetMaintenanceHost("http://127.0.0.1:9000"); got != test.want {
				t.Fatalf("GetMaintenanceHost() = %q, want %q", got, test.want)
			}
		})
	}
}

// The official image hands Nginx restarts to s6. Opting out of the docker
// socket features (OTA upgrade) must not bring back the generic restart, which
// starts a daemonized Nginx outside s6 that keeps the ports.
func TestOfficialDockerRestartsThroughS6WithoutDockerSocket(t *testing.T) {
	t.Setenv("NGINX_UI_OFFICIAL_DOCKER", "true")
	t.Setenv("NGINX_UI_IGNORE_DOCKER_SOCKET", "true")
	NginxSettings.RestartCmd = ""

	Init("../app.example.ini")

	assert.Equal(t, "nginx -s stop", NginxSettings.RestartCmd)
}

// The opt-out documented for new installations is the environment variable
// that sets the policy itself, so its name has to match what the parser reads.
func TestMFARequiredEnvMatchesParsedSetting(t *testing.T) {
	confPath := filepath.Join(t.TempDir(), "app.ini")
	assert.NoError(t, os.WriteFile(confPath, []byte("[app]\n[server]\nPort = 9000\n[auth]\nMFARequired = true\n"), 0600))
	previous := AuthSettings.MFARequired
	t.Cleanup(func() { AuthSettings.MFARequired = previous })

	t.Setenv(MFARequiredEnv, "false")
	Init(confPath)
	assert.Equal(t, "NGINX_UI_AUTH_MFA_REQUIRED", MFARequiredEnv)
	assert.True(t, MFARequiredSetByEnv())
	assert.False(t, AuthSettings.MFARequired, "the environment overrides app.ini")
	assert.False(t, NewInstallMFARequired(), "a new installation honors the opt-out")

	t.Setenv(MFARequiredEnv, "true")
	Init(confPath)
	assert.True(t, AuthSettings.MFARequired)
	assert.True(t, NewInstallMFARequired())
}

// Without the environment variable a new installation requires MFA, while an
// existing app.ini that never stored the key keeps the old default.
func TestNewInstallMFARequiredDefaultsOnWithoutTouchingExistingConfig(t *testing.T) {
	confPath := filepath.Join(t.TempDir(), "app.ini")
	assert.NoError(t, os.WriteFile(confPath, []byte("[app]\n[server]\nPort = 9000\n[auth]\nMaxAttempts = 10\n"), 0600))
	previous := AuthSettings.MFARequired
	t.Cleanup(func() { AuthSettings.MFARequired = previous })
	AuthSettings.MFARequired = false

	t.Setenv(MFARequiredEnv, "")
	Init(confPath)
	assert.False(t, MFARequiredSetByEnv(), "an empty variable is not an opt-out")
	assert.False(t, AuthSettings.MFARequired, "upgrading keeps the stored behaviour")
	assert.True(t, NewInstallMFARequired())
}

// cosy also parses every section without the NGINX_UI_ prefix, so the
// unprefixed variable decides the policy too and must count as an opt-out.
func TestMFARequiredSetByUnprefixedEnv(t *testing.T) {
	t.Setenv(MFARequiredEnv, "")
	t.Setenv("AUTH_MFA_REQUIRED", "false")
	assert.True(t, MFARequiredSetByEnv())

	t.Setenv("AUTH_MFA_REQUIRED", " ")
	assert.False(t, MFARequiredSetByEnv())
}

// packageDefaultAuth is the Auth value before any test or app.ini touches it.
var packageDefaultAuth = *AuthSettings

// Existing installations whose app.ini lacks the key load the package default.
// New installations get MFA by saving it, never through this default.
func TestMFARequiredPackageDefaultStaysOff(t *testing.T) {
	assert.False(t, packageDefaultAuth.MFARequired)
	assert.False(t, packageDefaultAuth.MFARequiredForSSO)
}
