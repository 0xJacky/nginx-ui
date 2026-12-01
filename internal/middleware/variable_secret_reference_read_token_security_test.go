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

const (
	variableUsersHash = "alice:$apr1$abcdefgh$hashvalue123"
	staticUsersHash   = "bob:$apr1$ijklmnop$controlhash456"
	authReadme        = "rotate the basic auth files monthly"
)

// setupVariableSecretReadEndpoints adds basic auth files that the
// configuration names through a variable and statically, next to files that
// must stay readable.
func setupVariableSecretReadEndpoints(t *testing.T) (state storedSecretReadState, confDir string) {
	t.Helper()
	state = setupStoredSecretReadEndpoints(t)
	confDir = nginx.GetConfPath()

	for path, content := range map[string]string{
		"auth/corp/users":   variableUsersHash,
		"auth/a/b/users":    variableUsersHash,
		"auth/static-users": staticUsersHash,
		"auth/README.txt":   authReadme,
		"nginx.conf": `events {}
http {
    map $host $realm { default corp; }
    server {
        ssl_certificate ssl/example.crt;
        location /a { auth_basic "a"; auth_basic_user_file auth/$realm/users; }
        location /b { auth_basic "b"; auth_basic_user_file auth/static-users; }
    }
}
`,
	} {
		path = filepath.Join(confDir, path)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	}
	require.NoError(t, model.UseDB().Create(&model.ConfigBackup{
		Name:     "users",
		FilePath: filepath.Join(confDir, "auth", "corp", "users"),
		Content:  variableUsersHash,
	}).Error)
	return state, confDir
}

// A file a secret directive names through a variable is refused to an
// api:read token like one it names statically, by relative and absolute path,
// and its history is redacted.
func TestAPIReadServiceTokenCannotReadSecretFileNamedThroughVariable(t *testing.T) {
	state, confDir := setupVariableSecretReadEndpoints(t)

	for _, file := range []struct{ path, secret string }{
		{"auth/static-users", staticUsersHash},
		{"auth/corp/users", variableUsersHash},
		{"auth/a/b/users", variableUsersHash},
	} {
		for _, spelling := range []string{file.path, filepath.Join(confDir, file.path)} {
			t.Run(spelling, func(t *testing.T) {
				recorder := storedSecretRequest(state.local, configPath(spelling), state.readToken, 0)
				require.NotContains(t, recorder.Body.String(), file.secret)
				require.Equal(t, http.StatusForbidden, recorder.Code, recorder.Body.String())
				body := decodeJSONBody(t, recorder)
				require.Equal(t, "config", body["scope"])
				require.EqualValues(t, 40019, body["code"])
			})
		}
	}

	t.Run("configuration history", func(t *testing.T) {
		recorder := storedSecretRequest(state.local, "/api/config_histories", state.readToken, 0)
		require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
		require.NotContains(t, recorder.Body.String(), "hashvalue123")
		require.Equal(t, appsettings.RedactedSensitiveValue, configBackupContent(t, decodeJSONBody(t, recorder), "users"))
	})

	t.Run("ordinary files stay readable", func(t *testing.T) {
		for _, file := range []struct{ path, content string }{
			{"nginx.conf", "auth_basic_user_file"},
			{"auth/README.txt", authReadme},
			{"ssl/example.crt", state.certPEM},
		} {
			recorder := storedSecretRequest(state.local, configPath(file.path), state.readToken, 0)
			require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
			require.Contains(t, decodeJSONBody(t, recorder)["content"], file.content)
		}
	})
}

// api:write tokens and administrators keep reading the file and its history.
func TestSecretFileNamedThroughVariableKeepsOtherCallers(t *testing.T) {
	state, _ := setupVariableSecretReadEndpoints(t)

	for _, caller := range []struct{ name, token string }{
		{"api:write token", state.writeToken},
		{"interactive administrator", state.adminToken},
	} {
		t.Run(caller.name, func(t *testing.T) {
			recorder := storedSecretRequest(state.local, configPath("auth/corp/users"), caller.token, 0)
			require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
			require.Equal(t, variableUsersHash, decodeJSONBody(t, recorder)["content"])

			recorder = storedSecretRequest(state.local, "/api/config_histories", caller.token, 0)
			require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
			require.Equal(t, variableUsersHash, configBackupContent(t, decodeJSONBody(t, recorder), "users"))
		})
	}
}

// When a secret path is a variable alone it can name any file, so an api:read
// token is refused every file nginx does not load as configuration, while the
// configuration itself stays readable and api:write keeps full access.
func TestAPIReadServiceTokenFailsClosedWhenAVariableCanNameAnyFile(t *testing.T) {
	state := setupStoredSecretReadEndpoints(t)
	confDir := nginx.GetConfPath()
	for path, content := range map[string]string{
		"conf.d/site.conf": "server { listen 80; auth_basic_user_file $user_file; }\n",
		"auth/users":       variableUsersHash,
		"nginx.conf":       "events {}\nhttp { include conf.d/*.conf; }\n",
	} {
		path = filepath.Join(confDir, path)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	}

	for _, path := range []string{"auth/users", "ssl/example.crt"} {
		recorder := storedSecretRequest(state.local, configPath(path), state.readToken, 0)
		require.Equal(t, http.StatusForbidden, recorder.Code, recorder.Body.String())
		require.NotContains(t, recorder.Body.String(), "hashvalue123")
		require.EqualValues(t, 40019, decodeJSONBody(t, recorder)["code"])

		recorder = storedSecretRequest(state.local, configPath(path), state.writeToken, 0)
		require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	}
	for _, path := range []string{"nginx.conf", "conf.d/site.conf"} {
		recorder := storedSecretRequest(state.local, configPath(path), state.readToken, 0)
		require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	}
}
