package site

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/ngxconf/parser"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/require"
)

// maintenanceBranches are the two shapes of the generated maintenance
// configuration: a plain maintenance server, and the original site kept for a
// bypass address.
var maintenanceBranches = []struct {
	name     string
	bypassIP string
}{
	{name: "plain", bypassIP: ""},
	{name: "bypass", bypassIP: "203.0.113.10"},
}

// setupMaintenanceSite writes a site into sites-available and enables it.
func setupMaintenanceSite(t *testing.T, name, content string) (confDir, availablePath, enabledPath string) {
	t.Helper()
	confDir, _ = setupSiteMutationTest(t)
	setupMaintenanceTestSettings(t, "")
	// Registered after the settings above, so a background replication
	// finishes before they are restored.
	t.Cleanup(WaitForSync)

	require.NoError(t, os.MkdirAll(filepath.Join(confDir, "snippets"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(confDir, "snippets", "tls-keylog.conf"),
		[]byte("ssl_key_log /srv/keys/included.log;\nssl_protocols TLSv1.2 TLSv1.3;\n"), 0o644))

	availablePath = filepath.Join(confDir, "sites-available", name)
	require.NoError(t, os.WriteFile(availablePath, []byte(content), 0o644))
	enabledPath, err := resolveEnabledSymlinkPath(name)
	require.NoError(t, err)
	require.NoError(t, os.Symlink(availablePath, enabledPath))
	return confDir, availablePath, enabledPath
}

func readMaintenanceConfig(t *testing.T, name string) string {
	t.Helper()
	path, err := ResolveEnabledMaintenancePath(name)
	require.NoError(t, err)
	content, err := os.ReadFile(path)
	require.NoError(t, err)
	return string(content)
}

// A stored challenge port that would add statements cannot reach the
// generated maintenance configuration, end to end.
func TestEnableMaintenanceWritesDefaultForInvalidChallengePort(t *testing.T) {
	for _, branch := range maintenanceBranches {
		t.Run(branch.name, func(t *testing.T) {
			setupMaintenanceSite(t, "example.com", "server {\n    listen 80;\n    server_name example.com;\n}\n")
			settings.NginxSettings.MaintenanceBypassIP = branch.bypassIP
			settings.CertSettings.HTTPChallengePort = "9180;\n}\n}\nserver {\nlisten 8081;\naccess_log /etc/nginx-ui-generated.log;\nlocation /keep {\n#"

			require.NoError(t, EnableMaintenance(context.Background(), "example.com"))

			content := readMaintenanceConfig(t, "example.com")
			require.Contains(t, content, "proxy_pass http://127.0.0.1:9180;")
			require.NotContains(t, content, "access_log")
			require.NotContains(t, content, "8081")
		})
	}
}

// The challenge port in both branches of the generated configuration is a
// TCP port: a valid custom port is kept, anything else becomes the default.
func TestCreateMaintenanceConfigWritesChallengePortAsTCPPort(t *testing.T) {
	cases := []struct {
		stored string
		want   string
	}{
		{stored: "9180", want: "9180"},
		{stored: "9181", want: "9181"},
		{stored: "", want: "9180"},
		{stored: "0", want: "9180"},
		{stored: "65536", want: "9180"},
		{stored: "9180; return 200", want: "9180"},
		{stored: "$server_port", want: "9180"},
		{stored: "9180;\n}\n}\nlog_format generated 'x';\nserver {\nlisten 8081;\naccess_log /etc/nginx-ui-generated.log generated;\nlocation /keep {\n#", want: "9180"},
	}

	for _, branch := range maintenanceBranches {
		for _, tc := range cases {
			t.Run(branch.name+"/"+tc.stored, func(t *testing.T) {
				setupMaintenanceTestSettings(t, "")
				settings.NginxSettings.MaintenanceBypassIP = branch.bypassIP
				settings.CertSettings.HTTPChallengePort = tc.stored
				conf, err := parser.ParseString("server {\n    listen 80;\n    server_name example.com;\n}\n")
				require.NoError(t, err)

				content := createMaintenanceConfig(conf, "", "example.com")

				require.Contains(t, content, "proxy_pass http://127.0.0.1:"+tc.want+";")
				generated, err := parser.ParseString(content)
				require.NoError(t, err, content)
				require.Len(t, findServerBlocks(generated.Block), 1, content)
				for _, injected := range []string{"access_log", "log_format", "8081", "return 200", "$server_port"} {
					require.NotContains(t, content, injected)
				}
			})
		}
	}
}
