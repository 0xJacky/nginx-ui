package config

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uozi-tech/cosy"
	cosysettings "github.com/uozi-tech/cosy/settings"
)

func assertDataDirServeError(t *testing.T, err error) {
	t.Helper()
	require.Error(t, err)
	var cosyErr *cosy.Error
	require.True(t, errors.As(err, &cosyErr), "expected cosy.Error, got %v", err)
	assert.EqualValues(t, 40039, cosyErr.Code)
}

func TestServiceTokenCannotServeDataDirectory(t *testing.T) {
	confDir := t.TempDir()
	dataDir := filepath.Join(t.TempDir(), "nginx-ui-data")
	require.NoError(t, os.MkdirAll(dataDir, 0o755))
	webRoot := filepath.Join(t.TempDir(), "www")
	require.NoError(t, os.MkdirAll(webRoot, 0o755))
	linkToDataDir := filepath.Join(t.TempDir(), "data-link")
	require.NoError(t, os.Symlink(dataDir, linkToDataDir))

	prevConfDir := settings.NginxSettings.ConfigDir
	prevConfFile := settings.NginxSettings.ConfigPath
	prevConfPath := cosysettings.ConfPath
	t.Cleanup(func() {
		settings.NginxSettings.ConfigDir = prevConfDir
		settings.NginxSettings.ConfigPath = prevConfFile
		cosysettings.ConfPath = prevConfPath
	})
	settings.NginxSettings.ConfigDir = confDir
	settings.NginxSettings.ConfigPath = filepath.Join(confDir, "nginx.conf")
	require.NoError(t, os.WriteFile(settings.NginxSettings.ConfigPath, []byte("events {}\n"), 0o644))
	cosysettings.ConfPath = filepath.Join(dataDir, "app.ini")

	sitePath := filepath.Join(confDir, "sites-available", "app.conf")
	require.NoError(t, os.MkdirAll(filepath.Dir(sitePath), 0o755))

	refused := map[string]string{
		"direct root of data dir":                  "server {\n    root " + dataDir + ";\n}\n",
		"alias of app.ini":                         "server {\n    location /a { alias " + filepath.Join(dataDir, "app.ini") + "; }\n}\n",
		"alias of database.db":                     "server {\n    location /d { alias " + filepath.Join(dataDir, "database.db") + "; }\n}\n",
		"parent of data dir":                       "server {\n    root " + filepath.Dir(dataDir) + ";\n}\n",
		"filesystem root":                          "server {\n    root /;\n}\n",
		"symlink to data dir":                      "server {\n    root " + linkToDataDir + ";\n}\n",
		"variable without fixed prefix":            "server {\n    root $host;\n}\n",
		"variable directly under root slash":       "server {\n    root /$host;\n}\n",
		"variable under parent of data dir":        "server {\n    root " + filepath.Dir(dataDir) + "/$host;\n}\n",
		"variable under data dir":                  "server {\n    root " + dataDir + "/$host;\n}\n",
		"variable under symlink to data dir":       "server {\n    root " + linkToDataDir + "/$host;\n}\n",
		"user-defined variable in root":            "server {\n    set $x \"../../etc/nginx-ui\";\n    root " + webRoot + "/$x;\n}\n",
		"regex capture variable in alias":          "server {\n    location /x { alias " + webRoot + "/$1; }\n}\n",
		"request arg variable in root":             "server {\n    root " + webRoot + "/$arg_dir;\n}\n",
		"safe variable with traversal suffix":      "server {\n    root " + webRoot + "/$host/../../etc/nginx-ui;\n}\n",
		"safe variable adjacent to leading dot":    "server {\n    root " + webRoot + "/.$host/etc/nginx-ui;\n}\n",
		"safe variable adjacent to trailing dot":   "server {\n    root " + webRoot + "/$host./etc/nginx-ui;\n}\n",
		"adjacent safe variables forming dot-dot":  "server {\n    root " + webRoot + "/$host$host/etc/nginx-ui;\n}\n",
		"unsafe non-regex server_name with dotdot": "server {\n    server_name \"../../etc/nginx-ui\";\n    root " + webRoot + "/$host;\n}\n",
		"unsafe regex server_name with dotdot":     "server {\n    server_name \"~../../etc/nginx-ui\";\n    root " + webRoot + "/$server_name;\n}\n",
	}

	for name, content := range refused {
		t.Run(name, func(t *testing.T) {
			assertDataDirServeError(t, ValidateConfigFileForServiceToken(sitePath, content))
			assertDataDirServeError(t, ValidateConfigDataDirServe(sitePath, []byte(content)))
		})
	}

	t.Run("included file serving data dir is refused for service token", func(t *testing.T) {
		snippetPath := filepath.Join(confDir, "snippets", "data.conf")
		require.NoError(t, os.MkdirAll(filepath.Dir(snippetPath), 0o755))
		require.NoError(t, os.WriteFile(snippetPath, []byte("root "+dataDir+";\n"), 0o644))

		content := "server {\n    include snippets/data.conf;\n}\n"
		err := ValidateConfigFileForServiceToken(sitePath, content)
		require.Error(t, err)
		var cosyErr *cosy.Error
		require.True(t, errors.As(err, &cosyErr), "expected cosy.Error, got %v", err)
		assert.EqualValues(t, 40037, cosyErr.Code)
	})

	t.Run("service token can save ordinary root and alias", func(t *testing.T) {
		allowed := map[string]string{
			"static root and alias":               "server {\n    listen 80;\n    root " + webRoot + ";\n    location /static/ { alias " + webRoot + "/; }\n}\n",
			"root with $host":                     "server {\n    listen 80;\n    server_name example.com *.example.com;\n    root " + webRoot + "/$host;\n}\n",
			"root with braced ${host} and suffix": "server {\n    listen 80;\n    root " + webRoot + "/${host}/public;\n}\n",
			"root with $server_name and $scheme":  "server {\n    listen 80;\n    root " + webRoot + "/$scheme-$server_name;\n}\n",
			"alias with $http_host":               "server {\n    listen 80;\n    location /static/ { alias " + webRoot + "/$http_host/static/; }\n}\n",
			"regex server_name with $host root":   "server {\n    listen 80;\n    server_name ~^(?<sub>[^./]+)\\.example\\.com$;\n    root " + webRoot + "/$host;\n}\n",
		}
		for name, content := range allowed {
			t.Run(name, func(t *testing.T) {
				require.NoError(t, ValidateConfigFileForServiceToken(sitePath, content))
				require.NoError(t, ValidateConfigDataDirServe(sitePath, []byte(content)))
			})
		}
	})

	t.Run("relative root with unknown nginx prefix is refused for service token", func(t *testing.T) {
		restore := SetNginxPathLayoutForTesting("", "")
		defer restore()
		content := "server {\n    listen 80;\n    root html;\n}\n"
		assertDataDirServeError(t, ValidateConfigFileForServiceToken(sitePath, content))
		assertDataDirServeError(t, ValidateConfigDataDirServe(sitePath, []byte(content)))
	})

	t.Run("interactive administrator is not restricted by data dir check", func(t *testing.T) {
		content := "server {\n    root " + dataDir + ";\n    location /v { root " + webRoot + "/$1; }\n}\n"
		require.NoError(t, ValidateConfigFileForCaller(sitePath, content, false, false))
	})
}

func TestInstallationDataFilesAreWithheldFromServiceTokens(t *testing.T) {
	dataDir := t.TempDir()
	confDir := t.TempDir()

	prevConfPath := cosysettings.ConfPath
	prevNodeSecret := settings.NodeSettings.Secret
	prevCryptoSecret := settings.CryptoSettings.Secret
	t.Cleanup(func() {
		cosysettings.ConfPath = prevConfPath
		settings.NodeSettings.Secret = prevNodeSecret
		settings.CryptoSettings.Secret = prevCryptoSecret
	})

	cosysettings.ConfPath = filepath.Join(dataDir, "app.ini")
	settings.NodeSettings.Secret = "synthetic-node-secret-value-123456"
	settings.CryptoSettings.Secret = "synthetic-crypto-secret-value-123456"

	dbPath := filepath.Join(dataDir, settings.DatabaseSettings.GetName()+".db")
	require.NoError(t, os.WriteFile(dbPath, []byte("SQLite format 3\x00rest"), 0o600))

	writeGuard := CallerReadGuard(false, true)
	readGuard := CallerReadGuard(true, true)
	adminGuard := CallerReadGuard(false, false)
	require.Nil(t, adminGuard)

	cases := []struct {
		name    string
		path    string
		content []byte
	}{
		{name: "app.ini by name", path: filepath.Join(confDir, "app.ini"), content: []byte("[server]\nPort = 9000\n")},
		{name: "app.ini backup copy", path: filepath.Join(confDir, "app.ini.bak"), content: []byte("plain")},
		{name: "renamed copy with node secret", path: filepath.Join(confDir, "notes.conf"), content: []byte("[node]\nSecret = synthetic-node-secret-value-123456\n")},
		{name: "renamed copy with ini secret", path: filepath.Join(confDir, "saved.conf"), content: []byte("[app]\nJwtSecret = something\n")},
		{name: "renamed copy with uppercase ini section", path: filepath.Join(confDir, "upper.conf"), content: []byte("[NODE]\nSecret = synthetic-node-secret-value-123456\n")},
		{name: "sqlite header content", path: filepath.Join(confDir, "copy.dat"), content: []byte("SQLite format 3\x00data")},
		{name: "database by path", path: dbPath, content: []byte("bytes")},
		{name: "install secret by name", path: filepath.Join(confDir, ".install_secret"), content: []byte("token")},
		{name: "backup zip by name", path: filepath.Join(confDir, "nginx-ui-backup-20270101.zip"), content: []byte("PK")},
		{name: "backup key by name", path: filepath.Join(confDir, "nightly.zip.key"), content: []byte("key")},
		{name: "backup key by content", path: filepath.Join(confDir, "key.txt"), content: []byte("MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=:MDEyMzQ1Njc4OWFiY2RlZg==")},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.True(t, IsInstallationDataFile(tc.path, tc.content))
			assert.ErrorIs(t, writeGuard.Check(tc.path, tc.content), ErrDataFileHiddenFromServiceToken)
			assert.ErrorIs(t, readGuard.Check(tc.path, tc.content), ErrSecretFileHiddenFromReadOnly)
		})
	}

	t.Run("ordinary config and private key remain readable to write token", func(t *testing.T) {
		normalPath := filepath.Join(confDir, "nginx.conf")
		normalContent := []byte("events {}\nhttp { server { listen 80; } }\n")
		assert.False(t, IsInstallationDataFile(normalPath, normalContent))
		assert.NoError(t, writeGuard.Check(normalPath, normalContent))
		assert.NoError(t, readGuard.Check(normalPath, normalContent))

		keyPath := filepath.Join(confDir, "ssl", "site.key")
		keyContent := []byte("-----BEGIN PRIVATE KEY-----\nsynthetic\n-----END PRIVATE KEY-----\n")
		assert.False(t, IsInstallationDataFile(keyPath, keyContent))
		assert.NoError(t, writeGuard.Check(keyPath, keyContent))
		assert.ErrorIs(t, readGuard.Check(keyPath, keyContent), ErrSecretFileHiddenFromReadOnly)
	})

	t.Run("history redactor redacts data files only", func(t *testing.T) {
		redact := DataFileBackupRedactor()
		dataBackup := redact(&model.ConfigBackup{
			FilePath: filepath.Join(confDir, "app.ini"),
			Content:  "[node]\nSecret = synthetic-node-secret-value-123456\n",
		})
		assert.Equal(t, settings.RedactedSensitiveValue, dataBackup.Content)

		normalBackup := redact(&model.ConfigBackup{
			FilePath: filepath.Join(confDir, "nginx.conf"),
			Content:  "events {}",
		})
		assert.Equal(t, "events {}", normalBackup.Content)
	})
}
