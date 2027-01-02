package config

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/testdb"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uozi-tech/cosy"
	cosysettings "github.com/uozi-tech/cosy/settings"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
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
		"ssl_server_name variable in root":         "server {\n    root " + webRoot + "/$ssl_server_name;\n}\n",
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

	t.Run("off-by-slash alias next to data dir is refused while matched slashes stay allowed", func(t *testing.T) {
		parentDir := filepath.Dir(dataDir)
		siblingDir := filepath.Join(parentDir, "nginx")
		require.NoError(t, os.MkdirAll(siblingDir, 0o755))

		aliasRefused := map[string]string{
			"missing trailing slash on alias":           "server {\n    location /x/ { alias " + siblingDir + "; }\n}\n",
			"missing trailing slash on prefix location": "server {\n    location /x { alias " + siblingDir + "/; }\n}\n",
			"missing trailing slash on caret-tilde":     "server {\n    location ^~ /x { alias " + siblingDir + "/; }\n}\n",
			"off-by-slash alias after lua block":        "server {\n    location /a/ { content_by_lua_block { ngx.say(\"ok\") } }\n    location /x { alias " + siblingDir + "/; }\n}\n",
		}
		for name, content := range aliasRefused {
			t.Run(name, func(t *testing.T) {
				assertDataDirServeError(t, ValidateConfigFileForServiceToken(sitePath, content))
				assertDataDirServeError(t, ValidateConfigDataDirServe(sitePath, []byte(content)))
			})
		}

		aliasAllowed := map[string]string{
			"matching trailing slashes on prefix location": "server {\n    location /x/ { alias " + siblingDir + "/; }\n}\n",
			"exact location alias outside data dir":        "server {\n    location = /x { alias " + siblingDir + "; }\n}\n",
		}
		for name, content := range aliasAllowed {
			t.Run(name, func(t *testing.T) {
				require.NoError(t, ValidateConfigFileForServiceToken(sitePath, content))
				require.NoError(t, ValidateConfigDataDirServe(sitePath, []byte(content)))
			})
		}

		t.Run("data-extension file renamed to conf still checked for data dir serve", func(t *testing.T) {
			pemPath := filepath.Join(confDir, "conf.d", "cert.pem")
			assertDataDirServeError(t, ValidateConfigDataDirServe(pemPath, []byte("server { root "+dataDir+"; }\n")))
		})
	})

	t.Run("custom host private key and local auto-backup storage paths are protected", func(t *testing.T) {
		keyParent := t.TempDir()
		hostKeyDir := filepath.Join(keyParent, "keys")
		require.NoError(t, os.MkdirAll(hostKeyDir, 0o755))
		hostKeyPath := filepath.Join(hostKeyDir, "host_key")
		require.NoError(t, os.WriteFile(hostKeyPath, []byte("synthetic-key"), 0o600))

		backupParent := t.TempDir()
		backupDir := filepath.Join(backupParent, "nginx-ui-backups")
		backupSibling := filepath.Join(backupParent, "public")
		require.NoError(t, os.MkdirAll(backupDir, 0o755))
		require.NoError(t, os.MkdirAll(backupSibling, 0o755))

		prevHostKey := settings.NginxSettings.HostPrivateKeyPath
		settings.NginxSettings.HostPrivateKeyPath = hostKeyPath
		t.Cleanup(func() { settings.NginxSettings.HostPrivateKeyPath = prevHostKey })

		db, err := gorm.Open(sqlite.Open(testdb.DSN(t)), &gorm.Config{})
		require.NoError(t, err)
		require.NoError(t, db.AutoMigrate(&model.AutoBackup{}))
		prevDB := model.UseDB()
		model.Use(db)
		query.SetDefault(db)
		t.Cleanup(func() {
			model.Use(prevDB)
			if prevDB != nil {
				query.SetDefault(prevDB)
			} else {
				query.AutoBackup = nil
			}
		})
		require.NoError(t, db.Create(&model.AutoBackup{
			Name:        "daily",
			StorageType: model.StorageTypeLocal,
			StoragePath: backupDir,
		}).Error)

		assertDataDirServeError(t, ValidateConfigFileForServiceToken(sitePath, "server { root "+hostKeyDir+"; }\n"))
		assertDataDirServeError(t, ValidateConfigFileForServiceToken(sitePath, "server { location = /k { alias "+hostKeyPath+"; } }\n"))
		assertDataDirServeError(t, ValidateConfigFileForServiceToken(sitePath, "server { root "+backupDir+"; }\n"))
		assertDataDirServeError(t, ValidateConfigFileForServiceToken(sitePath, "server { location /b/ { alias "+backupSibling+"; } }\n"))

		require.NoError(t, ValidateConfigFileForServiceToken(sitePath, "server { location /b/ { alias "+backupSibling+"/; } }\n"))
		require.NoError(t, ValidateConfigFileForServiceToken(sitePath, "server { root "+webRoot+"; }\n"))

		assert.True(t, IsInstallationDataFile(filepath.Join(backupDir, "daily_1700000000.zip"), nil))
		assert.False(t, IsInstallationDataFile(filepath.Join(webRoot, "archive.zip"), nil))

		// Symlinks with non-archive names pointing to local auto-backup archives
		// or key files must also be recognized via the resolved path suffix.
		archivePath := filepath.Join(backupDir, "daily_1700000000.zip")
		archiveKeyPath := filepath.Join(backupDir, "daily_1700000000.zip.key")
		plainBackupNote := filepath.Join(backupDir, "notes.txt")
		require.NoError(t, os.WriteFile(archivePath, []byte("PK\x03\x04synthetic-zip"), 0o600))
		require.NoError(t, os.WriteFile(archiveKeyPath, []byte("synthetic-key"), 0o600))
		require.NoError(t, os.WriteFile(plainBackupNote, []byte("plain note"), 0o600))

		linkToArchive := filepath.Join(confDir, "conf.d", "archive.conf")
		linkToArchiveKey := filepath.Join(confDir, "conf.d", "archive-key.conf")
		linkToPlainNote := filepath.Join(confDir, "conf.d", "notes.conf")
		require.NoError(t, os.MkdirAll(filepath.Dir(linkToArchive), 0o755))
		require.NoError(t, os.Symlink(archivePath, linkToArchive))
		require.NoError(t, os.Symlink(archiveKeyPath, linkToArchiveKey))
		require.NoError(t, os.Symlink(plainBackupNote, linkToPlainNote))

		assert.True(t, IsInstallationDataFile(linkToArchive, nil))
		assert.True(t, IsInstallationDataFile(linkToArchiveKey, nil))
		assert.False(t, IsInstallationDataFile(linkToPlainNote, nil))
	})

	t.Run("symlinked main database directory is protected", func(t *testing.T) {
		externalDBDir := filepath.Join(t.TempDir(), "external-db")
		require.NoError(t, os.MkdirAll(externalDBDir, 0o755))
		realDB := filepath.Join(externalDBDir, settings.DatabaseSettings.GetName()+".db")
		require.NoError(t, os.WriteFile(realDB, []byte("SQLite format 3\x00"), 0o600))
		dbLink := filepath.Join(dataDir, settings.DatabaseSettings.GetName()+".db")
		require.NoError(t, os.Symlink(realDB, dbLink))
		t.Cleanup(func() { _ = os.Remove(dbLink) })

		assertDataDirServeError(t, ValidateConfigFileForServiceToken(sitePath, "server { root "+externalDBDir+"; }\n"))
		require.NoError(t, ValidateConfigFileForServiceToken(sitePath, "server { root "+webRoot+"; }\n"))
	})

	t.Run("editing nginx.conf allows untouched already-included site directives but refuses new ones", func(t *testing.T) {
		enabledDir := filepath.Join(confDir, "sites-enabled")
		availDir := filepath.Join(confDir, "sites-available")
		snippetsDir := filepath.Join(confDir, "snippets")
		require.NoError(t, os.MkdirAll(enabledDir, 0o755))
		require.NoError(t, os.MkdirAll(availDir, 0o755))
		require.NoError(t, os.MkdirAll(snippetsDir, 0o755))

		// Pre-existing enabled site uses a set-variable root refused for service tokens.
		legacySite := filepath.Join(enabledDir, "legacy.conf")
		require.NoError(t, os.WriteFile(legacySite, []byte(
			"server {\n    listen 80;\n    set $base "+webRoot+";\n    root $base/public;\n}\n",
		), 0o644))

		// Disabled site serving dataDir is NOT included by nginx.conf.
		badDisabled := filepath.Join(availDir, "bad-disabled.conf")
		require.NoError(t, os.WriteFile(badDisabled, []byte(
			"server {\n    listen 80;\n    root "+dataDir+";\n}\n",
		), 0o644))

		nginxConf := settings.NginxSettings.ConfigPath
		origNginxConf := "events {\n    worker_connections 512;\n}\nhttp {\n    map $host $site_root {\n        default " + webRoot + ";\n    }\n    include sites-enabled/*;\n}\n"
		require.NoError(t, os.WriteFile(nginxConf, []byte(origNginxConf), 0o644))

		// Unrelated edit to nginx.conf must succeed and must not read included files an extra time.
		var legacyReads int
		prevHook := readIncludedFileHook
		readIncludedFileHook = func(p string) {
			if filepath.Base(p) == "legacy.conf" {
				legacyReads++
			}
		}
		t.Cleanup(func() { readIncludedFileHook = prevHook })

		editedOK := "events {\n    worker_connections 1024;\n}\nhttp {\n    gzip on;\n    map $host $site_root {\n        default " + webRoot + ";\n    }\n    include sites-enabled/*;\n}\n"
		require.NoError(t, ValidateConfigFileForServiceToken(nginxConf, editedOK))
		assert.Equal(t, 1, legacyReads, "included file should be read once during validation, not an extra time")
		readIncludedFileHook = prevHook

		// Changing a map entry must trigger the full include check.
		editedMap := "events {\n    worker_connections 1024;\n}\nhttp {\n    map $host $site_root {\n        default " + dataDir + ";\n    }\n    include sites-enabled/*;\n}\n"
		err := ValidateConfigFileForServiceToken(nginxConf, editedMap)
		require.Error(t, err)
		var cosyErr *cosy.Error
		require.True(t, errors.As(err, &cosyErr), "expected cosy.Error, got %v", err)
		assert.EqualValues(t, 40037, cosyErr.Code)

		// Adding a new include pointing to a file serving dataDir must be refused.
		editedNewInclude := "events {\n    worker_connections 1024;\n}\nhttp {\n    map $host $site_root {\n        default " + webRoot + ";\n    }\n    include sites-enabled/*;\n    include sites-available/bad-disabled.conf;\n}\n"
		err = ValidateConfigFileForServiceToken(nginxConf, editedNewInclude)
		require.Error(t, err)
		require.True(t, errors.As(err, &cosyErr), "expected cosy.Error, got %v", err)
		assert.EqualValues(t, 40037, cosyErr.Code)

		// Adding the same include in a new server block must trigger the full check.
		editedDupBlock := "events {\n    worker_connections 1024;\n}\nhttp {\n    map $host $site_root {\n        default " + webRoot + ";\n    }\n    include sites-enabled/*;\n    server {\n        listen 8080;\n        include sites-enabled/*;\n    }\n}\n"
		err = ValidateConfigFileForServiceToken(nginxConf, editedDupBlock)
		require.Error(t, err)
		require.True(t, errors.As(err, &cosyErr), "expected cosy.Error, got %v", err)
		assert.EqualValues(t, 40037, cosyErr.Code)

		// Changing set or enclosing location around an include in a site file must trigger the full check.
		serveSnippet := filepath.Join(snippetsDir, "serve-var.conf")
		require.NoError(t, os.WriteFile(serveSnippet, []byte("root $docroot;\n"), 0o644))
		siteWithSet := filepath.Join(availDir, "set-site.conf")
		origSetSite := "server {\n    listen 80;\n    set $docroot " + webRoot + ";\n    location /static/ {\n        include snippets/serve-var.conf;\n    }\n}\n"
		require.NoError(t, os.WriteFile(siteWithSet, []byte(origSetSite), 0o644))

		// Unrelated edit on the site passes.
		require.NoError(t, ValidateConfigFileForServiceToken(siteWithSet,
			"server {\n    listen 80;\n    gzip on;\n    set $docroot "+webRoot+";\n    location /static/ {\n        include snippets/serve-var.conf;\n    }\n}\n"))

		// Changing set is refused.
		err = ValidateConfigFileForServiceToken(siteWithSet,
			"server {\n    listen 80;\n    set $docroot "+dataDir+";\n    location /static/ {\n        include snippets/serve-var.conf;\n    }\n}\n")
		require.Error(t, err)
		require.True(t, errors.As(err, &cosyErr), "expected cosy.Error, got %v", err)
		assert.EqualValues(t, 40037, cosyErr.Code)

		// Changing the enclosing location around the include is refused.
		err = ValidateConfigFileForServiceToken(siteWithSet,
			"server {\n    listen 80;\n    set $docroot "+webRoot+";\n    location /static {\n        include snippets/serve-var.conf;\n    }\n}\n")
		require.Error(t, err)
		require.True(t, errors.As(err, &cosyErr), "expected cosy.Error, got %v", err)
		assert.EqualValues(t, 40037, cosyErr.Code)

		// Adding a bad root directly in nginx.conf itself must be refused.
		editedBadRoot := "events {\n    worker_connections 1024;\n}\nhttp {\n    server { root " + dataDir + "; }\n    map $host $site_root {\n        default " + webRoot + ";\n    }\n    include sites-enabled/*;\n}\n"
		assertDataDirServeError(t, ValidateConfigFileForServiceToken(nginxConf, editedBadRoot))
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
		{name: "sqlite wal magic content", path: filepath.Join(confDir, "copy.wal"), content: []byte{0x37, 0x7f, 0x06, 0x82, 0x00, 0x00}},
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

func BenchmarkIsInstallationDataFile1000Files(b *testing.B) {
	dataDir := b.TempDir()
	confDir := b.TempDir()

	prevConfPath := cosysettings.ConfPath
	prevInspectDB := settings.InspectSettings.DatabasePath
	prevHostKey := settings.NginxSettings.HostPrivateKeyPath
	b.Cleanup(func() {
		cosysettings.ConfPath = prevConfPath
		settings.InspectSettings.DatabasePath = prevInspectDB
		settings.NginxSettings.HostPrivateKeyPath = prevHostKey
	})

	cosysettings.ConfPath = filepath.Join(dataDir, "app.ini")
	settings.InspectSettings.DatabasePath = filepath.Join(dataDir, "inspect.db")
	settings.NginxSettings.HostPrivateKeyPath = filepath.Join(dataDir, "host_key")
	for _, f := range []string{"app.ini", settings.DatabaseSettings.GetName() + ".db", "inspect.db", ".install_secret", "known_hosts", "host_key"} {
		require.NoError(b, os.WriteFile(filepath.Join(dataDir, f), []byte("data"), 0o600))
	}

	const fileCount = 1000
	paths := make([]string, fileCount)
	content := []byte("server {\n    listen 80;\n    server_name example.com;\n    root /var/www/html;\n}\n")
	for i := range fileCount {
		p := filepath.Join(confDir, "site-"+string(rune('0'+(i/100)%10))+string(rune('0'+(i/10)%10))+string(rune('0'+i%10))+".conf")
		require.NoError(b, os.WriteFile(p, content, 0o644))
		paths[i] = p
	}

	b.ResetTimer()
	for range b.N {
		for _, p := range paths {
			if IsInstallationDataFile(p, content) {
				b.Fatalf("ordinary config %s matched as installation data file", p)
			}
		}
	}
}

func TestDataFileSnapshotConcurrentAndDetectsNewFiles(t *testing.T) {
	dataDir := t.TempDir()
	confDir := t.TempDir()

	prevConfPath := cosysettings.ConfPath
	cosysettings.ConfPath = filepath.Join(dataDir, "app.ini")
	t.Cleanup(func() { cosysettings.ConfPath = prevConfPath })

	normalPath := filepath.Join(confDir, "site.conf")
	require.NoError(t, os.WriteFile(normalPath, []byte("server { listen 80; }\n"), 0o644))

	// Warm snapshot before database.db exists.
	assert.False(t, IsInstallationDataFile(normalPath, []byte("server { listen 80; }\n")))

	// A data file created after the snapshot is still detected immediately.
	dbPath := filepath.Join(dataDir, settings.DatabaseSettings.GetName()+".db")
	require.NoError(t, os.WriteFile(dbPath, []byte("bytes"), 0o600))
	linkToDB := filepath.Join(confDir, "linked.conf")
	require.NoError(t, os.Symlink(dbPath, linkToDB))

	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			assert.False(t, IsInstallationDataFile(normalPath, []byte("server { listen 80; }\n")))
			assert.True(t, IsInstallationDataFile(dbPath, nil))
			assert.True(t, IsInstallationDataFile(linkToDB, nil))
		})
	}
	wg.Wait()
}

func TestWindowsDataDirPathHandling(t *testing.T) {
	locWithSlash := &locationContext{pattern: "/static/"}
	locWithoutSlash := &locationContext{pattern: "/static"}

	// Trailing backslash is a separator on Windows, but not on Linux/macOS.
	assert.False(t, locWithSlash.aliasNeedsParentCheck(`C:\www\`, true))
	assert.True(t, locWithSlash.aliasNeedsParentCheck(`C:\www`, true))
	assert.True(t, locWithoutSlash.aliasNeedsParentCheck(`C:\www\`, true))
	assert.True(t, locWithSlash.aliasNeedsParentCheck(`/etc/foo\`, false))
	assert.False(t, locWithSlash.aliasNeedsParentCheck(`/etc/foo/`, false))

	// Leading-slash paths on Windows resolve against the drive root, not prefix.
	cand, ok := resolveDataDirCandidate("/", `C:\nginx`, true)
	assert.True(t, ok)
	assert.Equal(t, "C:/", cand)

	cand, ok = resolveDataDirCandidate("/nginx-ui", `C:\nginx`, true)
	assert.True(t, ok)
	assert.Equal(t, "C:/nginx-ui", cand)

	cand, ok = resolveDataDirCandidate(`/nginx-ui/app.ini`, `C:\nginx`, true)
	assert.True(t, ok)
	assert.Equal(t, "C:/nginx-ui/app.ini", cand)

	cand, ok = resolveDataDirCandidate(`\nginx-ui`, `C:\nginx`, true)
	assert.True(t, ok)
	assert.Equal(t, `C:\nginx-ui`, cand)

	// Double-slash / UNC / device paths in any mix fail closed.
	for _, rejected := range []string{
		`\\?\C:\nginx-ui`,
		`//?/C:/nginx-ui`,
		`\\.\C:\nginx-ui`,
		`\\localhost\c$\nginx-ui`,
		`//127.0.0.1/c$/nginx-ui`,
		`//nginx-ui`,
		`///nginx-ui`,
		`/\/nginx-ui`,
		`\/\nginx-ui`,
		`C:nginx-ui`,
		`C:`,
	} {
		_, ok = resolveDataDirCandidate(rejected, `C:\nginx`, true)
		assert.False(t, ok, "expected %q to fail closed on Windows", rejected)
	}

	// Relative and drive-root targets fail closed when prefix lacks a non-drive-relative drive.
	for _, badPrefix := range []string{"", ".", "nginx", "/nginx", "C:nginx", "C:"} {
		_, ok = resolveDataDirCandidate("html", badPrefix, true)
		assert.False(t, ok, "expected relative target with prefix %q to fail closed", badPrefix)
		_, ok = resolveDataDirCandidate("/nginx-ui", badPrefix, true)
		assert.False(t, ok, "expected drive-root target with prefix %q to fail closed", badPrefix)
	}

	// Normal relative and absolute Windows paths still resolve cleanly.
	cand, ok = resolveDataDirCandidate("html", `C:\nginx`, true)
	assert.True(t, ok)
	assert.Equal(t, `C:\nginx\html`, cand)

	cand, ok = resolveDataDirCandidate(`C:\www\site`, `C:\nginx`, true)
	assert.True(t, ok)
	assert.Equal(t, `C:\www\site`, cand)

	cand, ok = resolveDataDirCandidate(`C:/www/site`, `C:\nginx`, true)
	assert.True(t, ok)
	assert.Equal(t, `C:/www/site`, cand)
}

func TestIsInstallationDataFileRecognizesCRLFIniContent(t *testing.T) {
	copyPath := filepath.Join(t.TempDir(), "copy.conf")

	for name, content := range map[string]string{
		"app section with CRLF":    "[app]\r\nJwtSecret = short\r\n",
		"node section with CRLF":   "  [node] \r\nSecret = child-secret\r\n",
		"crypto section with CRLF": "[crypto]\r\nSecret = rotated-value\r\n",
		"server section with CRLF": "[server]\r\nNodeSecret = node-token\r\n",
	} {
		t.Run(name, func(t *testing.T) {
			assert.True(t, IsInstallationDataFile(copyPath, []byte(content)))
		})
	}

	assert.False(t, IsInstallationDataFile(copyPath, []byte("server {\r\n    listen 80;\r\n}\r\n")))
	assert.False(t, IsInstallationDataFile(copyPath, []byte("203.0.113.7 - - \"GET / HTTP/1.1\" 200\r\n")))
}
