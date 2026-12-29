package npmimport

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/site"
	"github.com/0xJacky/Nginx-UI/internal/stream"
	"github.com/0xJacky/Nginx-UI/internal/testdb"
	"github.com/0xJacky/Nginx-UI/model"
	dbquery "github.com/0xJacky/Nginx-UI/query"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// schema has the columns of Nginx Proxy Manager 2.x this package reads.
const schema = `
CREATE TABLE proxy_host (id INTEGER PRIMARY KEY, is_deleted INTEGER DEFAULT 0, enabled INTEGER DEFAULT 1,
	domain_names JSON, forward_scheme TEXT DEFAULT 'http', forward_host TEXT, forward_port INTEGER,
	access_list_id INTEGER DEFAULT 0, certificate_id INTEGER DEFAULT 0, caching_enabled INTEGER DEFAULT 0,
	block_exploits INTEGER DEFAULT 0, allow_websocket_upgrade INTEGER DEFAULT 0, advanced_config TEXT DEFAULT '', locations JSON);
CREATE TABLE redirection_host (id INTEGER PRIMARY KEY, is_deleted INTEGER DEFAULT 0, enabled INTEGER DEFAULT 1,
	domain_names JSON, forward_scheme TEXT DEFAULT 'auto', forward_domain_name TEXT, forward_http_code INTEGER DEFAULT 302,
	preserve_path INTEGER DEFAULT 0, certificate_id INTEGER DEFAULT 0, block_exploits INTEGER DEFAULT 0, advanced_config TEXT DEFAULT '');
CREATE TABLE dead_host (id INTEGER PRIMARY KEY, is_deleted INTEGER DEFAULT 0, enabled INTEGER DEFAULT 1,
	domain_names JSON, certificate_id INTEGER DEFAULT 0, advanced_config TEXT DEFAULT '');
CREATE TABLE stream (id INTEGER PRIMARY KEY, is_deleted INTEGER DEFAULT 0, enabled INTEGER DEFAULT 1, incoming_port INTEGER,
	forwarding_host TEXT, forwarding_port INTEGER, tcp_forwarding INTEGER DEFAULT 0, udp_forwarding INTEGER DEFAULT 0, certificate_id INTEGER DEFAULT 0);
CREATE TABLE access_list (id INTEGER PRIMARY KEY, is_deleted INTEGER DEFAULT 0, name TEXT, satisfy_any INTEGER DEFAULT 0, pass_auth INTEGER DEFAULT 0);
CREATE TABLE access_list_auth (id INTEGER PRIMARY KEY, access_list_id INTEGER, username TEXT, password TEXT);
CREATE TABLE access_list_client (id INTEGER PRIMARY KEY, access_list_id INTEGER, directive TEXT, address TEXT);
`

func readDatabase(t *testing.T, statements string) map[string]*Item {
	t.Helper()
	// The name has characters that mean something in a URL.
	path := filepath.Join(t.TempDir(), "npm ?#data.sqlite")
	created := filepath.Join(t.TempDir(), "new.sqlite")
	db, err := sql.Open("sqlite3", created)
	require.NoError(t, err)
	_, err = db.Exec(schema + statements)
	require.NoError(t, err)
	require.NoError(t, db.Close())
	require.NoError(t, os.Rename(created, path))

	items, err := Read(path)
	require.NoError(t, err)
	byID := make(map[string]*Item, len(items))
	for _, item := range items {
		byID[item.ID] = item
	}
	return byID
}

func setupTarget(t *testing.T) (confDir string) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(testdb.DSN(t)), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.Site{}, &model.Stream{}, &model.Namespace{}, &model.Node{}, &model.Config{},
		&model.ConfigBackup{}, &model.BasicAuthFile{}, &model.Ingress{}))
	model.Use(db)
	dbquery.Use(db)
	dbquery.SetDefault(db)

	confDir = t.TempDir()
	for _, dir := range []string{"sites-available", "sites-enabled", "streams-available", "streams-enabled"} {
		require.NoError(t, os.Mkdir(filepath.Join(confDir, dir), 0o755))
	}
	original := *settings.NginxSettings
	t.Cleanup(func() {
		site.WaitForSync()
		stream.WaitForSync()
		*settings.NginxSettings = original
	})
	settings.NginxSettings.ConfigDir = confDir
	settings.NginxSettings.TestConfigCmd = "true"
	settings.NginxSettings.ReloadCmd = "true"
	settings.NginxSettings.RestartCmd = "true"
	return confDir
}

func TestProxyHost(t *testing.T) {
	items := readDatabase(t, `
INSERT INTO proxy_host (id, domain_names, forward_host, forward_port, certificate_id, allow_websocket_upgrade, block_exploits, locations)
VALUES (1, '["app.example.com","www.example.com"]', '10.0.0.5', 8080, 3, 1, 1,
	'[{"path":"/api","forward_scheme":"https","forward_host":"backend/v2","forward_port":443,"advanced_config":""}]');
INSERT INTO proxy_host (id, is_deleted, domain_names, forward_host, forward_port) VALUES (2, 1, '["gone.example.com"]', 'x', 80);
INSERT INTO proxy_host (id, enabled, domain_names, forward_host, forward_port, advanced_config)
VALUES (3, 0, '["*.example.org"]', 'web', 80, 'location / { return 204; }');`)

	require.Len(t, items, 2)
	app := items["proxy_host:1"]
	assert.Empty(t, app.Problem)
	assert.True(t, app.Enabled)
	assert.Equal(t, "app.example.com", app.Name)
	assert.Equal(t, []string{WarningHTTPS, WarningBlockExploits}, app.Warnings)
	headers := "        proxy_http_version 1.1;\n" +
		"        proxy_set_header Upgrade $http_upgrade;\n" +
		"        proxy_set_header Connection $http_connection;\n" +
		"        proxy_set_header Host $host;\n" +
		"        proxy_set_header X-Real-IP $remote_addr;\n" +
		"        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;\n" +
		"        proxy_set_header X-Forwarded-Proto $scheme;\n" +
		"        proxy_set_header X-Forwarded-Scheme $scheme;\n"
	assert.Equal(t, "# Imported from Nginx Proxy Manager\n"+
		"server {\n    listen 80;\n    listen [::]:80;\n    server_name app.example.com www.example.com;\n"+
		"\n    location /api {\n"+headers+"        proxy_pass https://backend:443/v2;\n    }\n"+
		"\n    location / {\n"+headers+"        proxy_pass http://10.0.0.5:8080;\n    }\n"+
		"}\n", app.Content)

	wildcard := items["proxy_host:3"]
	assert.False(t, wildcard.Enabled)
	assert.Equal(t, "wildcard.example.org", wildcard.Name)
	assert.NotContains(t, wildcard.Content, "proxy_pass", "the custom root location replaces the generated one")
}

func TestOtherHosts(t *testing.T) {
	items := readDatabase(t, `
INSERT INTO redirection_host (id, domain_names, forward_domain_name, forward_http_code, preserve_path) VALUES (1, '["old.test"]', 'new.test', 301, 1);
INSERT INTO dead_host (id, domain_names) VALUES (1, '["dead.test"]');
INSERT INTO stream (id, incoming_port, forwarding_host, forwarding_port, tcp_forwarding, udp_forwarding) VALUES (1, 53, 'dns', 5353, 1, 1);`)

	assert.Contains(t, items["redirection_host:1"].Content, "        return 301 $scheme://new.test$request_uri;\n")
	assert.Contains(t, items["dead_host:1"].Content, "        return 404;\n")
	assert.Equal(t, "# Imported from Nginx Proxy Manager\n"+
		"server {\n    listen 53;\n    listen [::]:53;\n    proxy_pass dns:5353;\n}\n"+
		"server {\n    listen 53 udp;\n    listen [::]:53 udp;\n    proxy_pass dns:5353;\n}\n", items["stream:1"].Content)
}

// A value must not be able to end the directive it is written to.
func TestUnsafeValuesAreRefused(t *testing.T) {
	items := readDatabase(t, `
INSERT INTO proxy_host (id, domain_names, forward_host, forward_port) VALUES (1, '["a.test; return 200"]', 'web', 80);
INSERT INTO proxy_host (id, domain_names, forward_host, forward_port) VALUES (2, '["b.test"]', 'web; } server {', 80);
INSERT INTO proxy_host (id, domain_names, forward_host, forward_port) VALUES (3, '["../../nginx.conf"]', 'web', 80);
INSERT INTO proxy_host (id, domain_names, forward_host, forward_port) VALUES (4, 'not json', 'web', 80);
INSERT INTO proxy_host (id, domain_names, forward_host, forward_port, forward_scheme) VALUES (5, '["e.test"]', 'web', 80, 'ftp');
INSERT INTO proxy_host (id, domain_names, forward_host, forward_port, access_list_id) VALUES (6, '["f.test"]', 'web', 80, 1);
INSERT INTO access_list (id, name) VALUES (1, 'x');
INSERT INTO access_list_client (id, access_list_id, directive, address) VALUES (1, 1, 'allow', 'all; #');`)

	require.Len(t, items, 6)
	for id, item := range items {
		assert.Equal(t, ProblemInvalid, item.Problem, id)
		assert.Empty(t, item.Content, id)
	}
}

func TestImportKeepsHostsProtected(t *testing.T) {
	confDir := setupTarget(t)
	statements := `
INSERT INTO proxy_host (id, domain_names, forward_host, forward_port, access_list_id) VALUES (1, '["admin.test"]', 'web', 80, 7);
INSERT INTO proxy_host (id, domain_names, forward_host, forward_port, access_list_id) VALUES (2, '["lost.test"]', 'web', 80, 99);
INSERT INTO access_list (id, name, satisfy_any) VALUES (7, 'Admins', 1);
INSERT INTO access_list_auth (id, access_list_id, username, password) VALUES (1, 7, 'jo', 'secret-password');
INSERT INTO access_list_client (id, access_list_id, directive, address) VALUES (1, 7, 'allow', '10.0.0.0/8');`
	byID := readDatabase(t, statements)
	items := []*Item{byID["proxy_host:1"], byID["proxy_host:2"]}
	require.NoError(t, MarkExisting(items))
	assert.Equal(t, []string{WarningAccessMissing}, items[1].Warnings)

	for _, result := range Import(context.Background(), items, []string{"proxy_host:1", "proxy_host:2"}) {
		require.Nil(t, result.Error, result.Name)
	}

	content, err := os.ReadFile(filepath.Join(confDir, "sites-available", "admin.test"))
	require.NoError(t, err)
	assert.Contains(t, string(content), "        auth_basic \"Restricted\";\n"+
		"        auth_basic_user_file nginx-ui/auth/npm-7.htpasswd;\n"+
		"        proxy_set_header Authorization \"\";\n"+
		"        allow 10.0.0.0/8;\n        deny all;\n        satisfy any;\n")
	passwords, err := os.ReadFile(filepath.Join(confDir, "nginx-ui", "auth", "npm-7.htpasswd"))
	require.NoError(t, err)
	assert.Contains(t, string(passwords), "jo:$")
	assert.NotContains(t, string(passwords), "secret-password")

	content, err = os.ReadFile(filepath.Join(confDir, "sites-available", "lost.test"))
	require.NoError(t, err)
	assert.Contains(t, string(content), "        deny all;\n")

	enabled, err := os.ReadDir(filepath.Join(confDir, "sites-enabled"))
	require.NoError(t, err)
	assert.Empty(t, enabled)

	// The names are taken now, and another host can use the same access list.
	again := readDatabase(t, statements+`
INSERT INTO proxy_host (id, domain_names, forward_host, forward_port, access_list_id) VALUES (3, '["second.test"]', 'web', 80, 7);`)
	items = []*Item{again["proxy_host:1"], again["proxy_host:3"]}
	require.NoError(t, MarkExisting(items))
	assert.Equal(t, ProblemExists, items[0].Problem)
	results := Import(context.Background(), items, []string{"proxy_host:1", "proxy_host:3"})
	require.Len(t, results, 1)
	assert.Nil(t, results[0].Error)
}

func TestRestrictedDirectivesAreRefusedForOneHostOnly(t *testing.T) {
	setupTarget(t)
	byID := readDatabase(t, `
INSERT INTO proxy_host (id, domain_names, forward_host, forward_port, advanced_config)
VALUES (1, '["perl.test"]', 'web', 80, 'perl_set $x "sub { 1 }";');
INSERT INTO proxy_host (id, domain_names, forward_host, forward_port) VALUES (2, '["fine.test"]', 'web', 80);`)
	results := Import(context.Background(), []*Item{byID["proxy_host:1"], byID["proxy_host:2"]}, []string{"proxy_host:1", "proxy_host:2"})
	require.Len(t, results, 2)
	assert.NotNil(t, results[0].Error)
	assert.Nil(t, results[1].Error)
}

func TestReadRefusesOtherFiles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.sqlite")
	require.NoError(t, os.WriteFile(path, []byte("this is not a database, only some text that is long enough"), 0o600))
	_, err := Read(path)
	require.ErrorContains(t, err, "not a readable Nginx Proxy Manager database")
	_, err = Read(filepath.Join(t.TempDir(), "missing.sqlite"))
	require.Error(t, err)
}
