package mcp

import (
	"os"
	"path/filepath"
	"testing"

	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/require"
)

const (
	mcpVariableUsersHash = "alice:$apr1$abcdefgh$hashvalue123"
	mcpStaticUsersHash   = "bob:$apr1$ijklmnop$controlhash456"
)

// setupMCPVariableSecretFixture stores a basic auth file that the
// configuration names through a variable, next to one it names statically.
func setupMCPVariableSecretFixture(t *testing.T) (fixture mcpReadOnlyFixture, variablePath string) {
	t.Helper()
	fixture = setupMCPReadOnlyFixture(t)

	confDir := nginx.GetConfPath()
	variablePath = filepath.Join(confDir, "auth", "corp", "users")
	require.NoError(t, os.MkdirAll(filepath.Dir(variablePath), 0o700))
	for path, content := range map[string]string{
		variablePath: mcpVariableUsersHash,
		filepath.Join(confDir, "auth", "static-users"): mcpStaticUsersHash,
		filepath.Join(confDir, "auth", "README.txt"):   "rotate monthly",
		filepath.Join(confDir, "nginx.conf"): `events {}
http {
    map $host $realm { default corp; }
    server {
        location /a { auth_basic "a"; auth_basic_user_file auth/$realm/users; }
        location /b { auth_basic "b"; auth_basic_user_file auth/static-users; }
    }
}
`,
	} {
		require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	}
	require.NoError(t, model.UseDB().Create(&model.ConfigBackup{
		Name:     "users",
		FilePath: variablePath,
		Content:  mcpVariableUsersHash,
	}).Error)
	return fixture, variablePath
}

// A file that a secret directive names through a variable is refused to
// mcp:read like one it names statically, and so is its history.
func TestMCPReadTokenCannotReadSecretFileNamedThroughVariable(t *testing.T) {
	fixture, variablePath := setupMCPVariableSecretFixture(t)
	_, readToken, err := internalmcp.CreateServiceToken("mcp-reader", []string{model.MCPTokenScopeRead}, nil, fixture.userID)
	require.NoError(t, err)

	for _, file := range []struct{ path, secret string }{
		{"auth/static-users", "controlhash456"},
		{"auth/corp/users", "hashvalue123"},
	} {
		t.Run(file.path, func(t *testing.T) {
			body := callMCPTool(t, fixture.router, readToken, "nginx_config_get", map[string]string{"relative_path": file.path})
			require.NotContains(t, body, file.secret)
			require.Contains(t, body, "secret files are hidden from read-only service tokens")
		})
	}

	t.Run("configuration history", func(t *testing.T) {
		body := callMCPTool(t, fixture.router, readToken, "nginx_config_history", map[string]string{"filepath": variablePath})
		require.NotContains(t, body, "hashvalue123")
		require.Contains(t, body, settings.RedactedSensitiveValue)
	})

	t.Run("ordinary files stay readable", func(t *testing.T) {
		body := callMCPTool(t, fixture.router, readToken, "nginx_config_get", map[string]string{"relative_path": "nginx.conf"})
		require.Contains(t, body, "auth_basic_user_file")
		body = callMCPTool(t, fixture.router, readToken, "nginx_config_get", map[string]string{"relative_path": "auth/README.txt"})
		require.Contains(t, body, "rotate monthly")
	})
}

func TestMCPWriteTokenAndAdministratorKeepSecretFileNamedThroughVariable(t *testing.T) {
	fixture, variablePath := setupMCPVariableSecretFixture(t)
	_, writeToken, err := internalmcp.CreateServiceToken("mcp-writer", []string{model.MCPTokenScopeWrite}, nil, fixture.userID)
	require.NoError(t, err)

	for _, token := range []string{writeToken, fixture.adminToken} {
		body := callMCPTool(t, fixture.router, token, "nginx_config_get", map[string]string{"relative_path": "auth/corp/users"})
		require.Contains(t, body, "hashvalue123")

		body = callMCPTool(t, fixture.router, token, "nginx_config_history", map[string]string{"filepath": variablePath})
		require.Contains(t, body, "hashvalue123")
		require.NotContains(t, body, settings.RedactedSensitiveValue)
	}
}
