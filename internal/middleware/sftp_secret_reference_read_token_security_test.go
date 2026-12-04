package middleware_test

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/model"
	appsettings "github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/require"
)

// sftpTargetConfDir holds the configuration on the stand-in SFTP target. It
// must not exist on the machine running the tests, so a scan that wrongly
// reads the local disk finds nothing there.
const sftpTargetConfDir = "/nginxui-remote-target-test/etc/nginx"

// With an SFTP target, a file the host's configuration names in a secret
// directive is refused to an api:read token, directly and when a controller
// relays the read, and its history is redacted, as on a local installation.
// Ordinary files stay readable and an api:write token reads everything.
func TestAPIReadServiceTokenCannotReadSecretReferencedOnSFTPTarget(t *testing.T) {
	if _, err := os.Lstat(filepath.Dir(filepath.Dir(sftpTargetConfDir))); err == nil {
		t.Skip("the local disk holds the remote test path")
	}
	state := setupStoredSecretReadEndpoints(t)
	t.Cleanup(nginx.UseRootedTargetFilesystemForTesting(t.TempDir()))
	appsettings.NginxSettings.ConfigDir = sftpTargetConfDir
	appsettings.NginxSettings.ConfigPath = filepath.Join(sftpTargetConfDir, "nginx.conf")

	const secret = "passphrase-on-the-ssh-host"
	secretPath := filepath.Join(sftpTargetConfDir, "ssl", "site.pass")
	require.NoError(t, nginx.MkdirAll(filepath.Dir(secretPath), 0o755))
	for path, content := range map[string]string{
		filepath.Join(sftpTargetConfDir, "nginx.conf"): "events {}\nhttp {\n    ssl_password_file ssl/site.pass;\n}\n",
		secretPath: secret,
		filepath.Join(sftpTargetConfDir, "ssl", "notes.txt"): "ordinary notes",
	} {
		require.NoError(t, nginx.WriteFile(path, []byte(content), 0o600))
	}
	require.NoError(t, model.UseDB().Create(&model.ConfigBackup{
		Name: "site.pass", FilePath: secretPath, Content: "earlier-passphrase",
	}).Error)

	for _, target := range storedSecretTargets {
		t.Run(target.name, func(t *testing.T) {
			router, nodeID := target.router(state), target.nodeID(state)

			recorder := storedSecretRequest(router, configPath("ssl/site.pass"), state.readToken, nodeID)
			require.NotContains(t, recorder.Body.String(), secret)
			require.Equal(t, http.StatusForbidden, recorder.Code, recorder.Body.String())

			recorder = storedSecretRequest(router, configPath("ssl/notes.txt"), state.readToken, nodeID)
			require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
			require.Contains(t, recorder.Body.String(), "ordinary notes")

			recorder = storedSecretRequest(router, "/api/config_histories", state.readToken, nodeID)
			require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
			require.NotContains(t, recorder.Body.String(), "earlier-passphrase")
			require.Equal(t, appsettings.RedactedSensitiveValue, configBackupContent(t, decodeJSONBody(t, recorder), "site.pass"))

			recorder = storedSecretRequest(router, configPath("ssl/site.pass"), state.writeToken, nodeID)
			require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
			require.Contains(t, recorder.Body.String(), secret)
		})
	}
}
