//go:build unembed

package router

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/internal/plugin"
	"github.com/0xJacky/Nginx-UI/internal/testaddress"
	internaluser "github.com/0xJacky/Nginx-UI/internal/user"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uozi-tech/cosy"
	cosyModel "github.com/uozi-tech/cosy/model"
	"gorm.io/gorm"
)

// setupStoredAddresses prepares the tables of the records that hold an address
// and restores the settings that do.
func setupStoredAddresses(t *testing.T) *gorm.DB {
	t.Helper()
	cosyModel.ClearCollection()
	t.Cleanup(cosyModel.ClearCollection)
	cosy.RegisterModels(model.AcmeUser{}, model.AutoBackup{}, model.Cert{}, model.Notification{})
	db := model.UseDB()
	cosy.InitDB(db.Dialector)
	require.NoError(t, db.AutoMigrate(&model.AcmeUser{}, &model.AutoBackup{}, &model.Cert{}, &model.Notification{},
		&model.Plugin{}, &model.PluginKV{}, &model.Site{}, &model.Stream{}, &model.Namespace{}, &model.DnsCredential{},
		&model.Node{}, &model.CertDeployTarget{}, &model.CertAdvisoryIgnore{}, &model.Ingress{}))

	http0, openai0, plugin0 := *settings.HTTPSettings, *settings.OpenAISettings, *settings.PluginSettings
	restoreOfficial := plugin.SetOfficialSourceForTesting("")
	t.Cleanup(func() {
		*settings.HTTPSettings, *settings.OpenAISettings, *settings.PluginSettings = http0, openai0, plugin0
		restoreOfficial()
		plugin.GetManager().Marketplace().ClearCache()
	})
	return db
}

// Read-only callers get the stored addresses without the credentials in them,
// while administrators and tokens with the write scope get them in full.
func TestReadOnlyCallersGetAddressesWithoutCredentials(t *testing.T) {
	credentials := readOnlyRouteCredentials(t)
	db := setupStoredAddresses(t)

	catalog := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := "com.example.plain"
		if _, password, _ := r.BasicAuth(); password != "" {
			id = "com.example." + strings.ToLower(password)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"schema_version": plugin.CatalogSchemaVersion,
			"plugins":        []any{map[string]any{"id": id, "releases": []any{}}},
		})
	}))
	t.Cleanup(catalog.Close)
	host := strings.TrimPrefix(catalog.URL, "http://")
	// Two of the catalogs differ in nothing but their password.
	sources := []string{
		"http://u:Mark-Catalog-One@" + host + "/index.json",
		"http://u:Mark-Catalog-Two@" + host + "/index.json",
		catalog.URL + "/index.json",
	}

	const caError = `get directory at 'https://u:MARK-ca@ca.example/dir': EOF`
	require.NoError(t, db.Create(&model.AcmeUser{Name: "acme", Proxy: "u:MARK-acme-proxy@proxy.example:3128",
		CADir: "https://u:MARK-ca@ca.example/dir"}).Error)
	require.NoError(t, db.Create(&model.AutoBackup{Name: "backup", StorageType: model.StorageTypeS3,
		S3Endpoint: "https://u:MARK-s3@s3.example", LastBackupError: "Endpoint: u:MARK-s3@s3.example is not valid"}).Error)
	require.NoError(t, db.Create(&model.Cert{Name: "cert", Status: model.CertStatusFailure, LastError: caError}).Error)
	require.NoError(t, db.Create(&model.AcmeUser{Name: "public", CADir: "https://u:MARK-public-ca@acme-v02.api.letsencrypt.org/directory"}).Error)
	require.NoError(t, db.Create(&model.Cert{Name: "stapled", MustStaple: true, ACMEUserID: 2, ChallengeMethod: "http01", Domains: []string{"stapled.example.com"}, AutoCert: model.AutoCertEnabled}).Error)
	require.NoError(t, db.Create(&model.Notification{Title: "Plugin updates available", Details: map[string]any{
		"plugins": "a", "error": caError, "response": map[string]any{"code": 50010, "params": []any{caError}}, "updates": []any{map[string]any{"id": "a", "source": "https://u:MARK-update@catalog.example/index.json"}},
	}}).Error)

	settings.HTTPSettings.HTTPProxy = ""
	settings.HTTPSettings.GithubProxy = "https://u:MARK-github-proxy@mirror.example"
	settings.OpenAISettings.Provider = "custom"
	settings.OpenAISettings.BaseUrl = "https://u:MARK-base-url@llm.example/v1"
	settings.OpenAISettings.Proxy = "http://u:MARK-openai-proxy@proxy.example:3128"
	settings.OpenAISettings.Token = "MARK-openai-token"
	settings.PluginSettings.MarketplaceSources = sources
	settings.PluginSettings.MarketplaceEnabled = true
	settings.PluginSettings.MarketplaceConsent = settings.MarketplaceConsentAccepted
	settings.PluginSettings.AllowInsecureDownloadURL = true
	plugin.GetManager().Marketplace().ClearCache()

	admin := &model.User{Name: "second admin", Status: true, Role: model.UserRoleAdmin}
	require.NoError(t, db.Create(admin).Error)
	session, err := internaluser.GenerateJWT(admin)
	require.NoError(t, err)
	_, writeToken, err := internalmcp.CreateServiceToken("writer", []string{model.APITokenScopeWrite}, nil, admin.ID)
	require.NoError(t, err)

	const one, two = "Mark-Catalog-One", "Mark-Catalog-Two"
	const plugins = "/api/plugins/marketplace"
	for path, secrets := range map[string][]string{
		"/api/settings":                {"MARK-github-proxy", "MARK-base-url", "MARK-openai-proxy", one, two},
		"/api/acme_users":              {"MARK-acme-proxy", "MARK-ca"},
		"/api/acme_users/1":            {"MARK-acme-proxy", "MARK-ca"},
		"/api/auto_backup":             {"MARK-s3"},
		"/api/auto_backup/1":           {"MARK-s3"},
		"/api/certs":                   {"MARK-ca", "MARK-public-ca"},
		"/api/certs/2":                 {"MARK-public-ca"},
		"/api/cert_advisories":         {"MARK-public-ca"},
		"/api/certs/1":                 {"MARK-ca"},
		"/api/notifications":           {"MARK-ca", "MARK-update"},
		"/api/notifications/1":         {"MARK-ca", "MARK-update"},
		plugins:                        {one, two},
		plugins + "/com.example.plain": {},
		plugins + "/com.example." + "mark-catalog-one": {one},
		plugins + "/sources":                           {one, two},
		plugins + "/consent":                           {one, two},
	} {
		for name, credential := range map[string]string{"administrator": session.Token, "api:write token": writeToken} {
			response := serveAuthenticated(http.MethodGet, path, credential)
			require.Equal(t, http.StatusOK, response.Code, "%s %s", path, response.Body)
			for _, secret := range secrets {
				assert.Contains(t, response.Body.String(), secret, "%s %s", name, path)
			}
		}
		for name, credential := range map[string]string{"read-only user": credentials.reader, "api:read token": credentials.readerToken} {
			response := serveAuthenticated(http.MethodGet, path, credential)
			require.Equal(t, http.StatusOK, response.Code, "%s %s", path, response.Body)
			for _, secret := range append(secrets, "MARK-openai-token") {
				assert.NotContains(t, response.Body.String(), secret, "%s %s", name, path)
			}
		}
	}
	assert.Equal(t, http.StatusForbidden, serveAuthenticated(http.MethodGet, "/api/settings/protected?path=node.secret", credentials.reader).Code)
	assert.Equal(t, http.StatusForbidden, serveWithNode(http.MethodGet, "/api/settings", "", "").Code)

	type catalogAnswer struct {
		Plugins []struct{ ID, Source string }
		Sources []struct{ URL string }
		Plugin  struct{ ID, Source string }
	}
	browse := func(credential, path, source string) (catalogAnswer, int) {
		t.Helper()
		response := serveAuthenticated(http.MethodGet, path+"?source="+url.QueryEscape(source), credential)
		var answer catalogAnswer
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &answer))
		return answer, response.Code
	}
	ids := []string{"com.example.mark-catalog-one", "com.example.mark-catalog-two", "com.example.plain"}

	// The page sends a source back as it was listed. It selects the same catalog
	// for every caller, also where only the password differs.
	for _, credential := range []string{session.Token, writeToken, credentials.reader, credentials.readerToken} {
		listed, code := browse(credential, plugins, "")
		require.Equal(t, http.StatusOK, code)
		require.Len(t, listed.Sources, len(sources))
		require.Len(t, listed.Plugins, len(ids))
		for i, id := range ids {
			selected, _ := browse(credential, plugins, listed.Sources[i].URL)
			require.Len(t, selected.Plugins, 1)
			assert.Equal(t, id, selected.Plugins[0].ID)
			assert.Equal(t, listed.Sources[i].URL, selected.Plugins[0].Source)

			detail, code := browse(credential, plugins+"/"+id, listed.Sources[i].URL)
			require.Equal(t, http.StatusOK, code)
			assert.Equal(t, listed.Sources[i].URL, detail.Plugin.Source)
			_, code = browse(credential, plugins+"/"+id, listed.Sources[(i+1)%len(ids)].URL)
			assert.NotEqual(t, http.StatusOK, code)
		}
		assert.Equal(t, sources[2], listed.Sources[2].URL, "a source without credentials is shown as it is")
	}

	// A right guess of a password answers like a wrong one.
	for _, guess := range []string{sources[0], "http://u:wrong@" + host + "/index.json"} {
		guessed, code := browse(credentials.reader, plugins, guess)
		assert.Equal(t, http.StatusOK, code)
		assert.Empty(t, guessed.Plugins)
		_, code = browse(credentials.reader, plugins+"/"+ids[0], guess)
		assert.NotEqual(t, http.StatusOK, code)
	}

	// The error of a catalog that does not answer quotes its URL.
	catalog.Close()
	for _, userInfo := range []string{"MARK-token", "MARK-token:x-oauth-basic", "MARK-token:", host + "/MARK-token"} {
		settings.PluginSettings.MarketplaceSources = []string{"http://" + userInfo + "@" + host + "/index.json"}
		for _, path := range []string{plugins, plugins + "/com.example.plain", "/api/plugins/updates"} {
			plugin.GetManager().Marketplace().ClearCache()
			full := serveAuthenticated(http.MethodGet, path, session.Token).Body.String()
			assert.Contains(t, full, "MARK-token", path)
			redacted := serveAuthenticated(http.MethodGet, path, credentials.reader).Body.String()
			assert.NotContains(t, redacted, "MARK-token", "%s %s", userInfo, path)
			// A slash in the password leaves no part of the address that is sure.
			assert.Equal(t, !strings.Contains(userInfo, "/"), strings.Contains(redacted, "http://"+host), path)
			assert.Contains(t, redacted, `"code":55102`, path)
		}
	}
}

// Passwords that are hard to tell from the rest of an address do not reach a
// read-only caller either, in no field and in no error.
func TestReadOnlyCallersNeverGetAwkwardPasswords(t *testing.T) {
	const mark = "MARK"
	credentials := readOnlyRouteCredentials(t)
	db := setupStoredAddresses(t)
	catalog := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"schema_version": plugin.CatalogSchemaVersion,
			"plugins":        []any{map[string]any{"id": "com.example.a", "releases": []any{}}},
		})
	}))
	t.Cleanup(catalog.Close)
	host := strings.TrimPrefix(catalog.URL, "http://")
	settings.OpenAISettings.Provider = "custom"
	settings.PluginSettings.MarketplaceEnabled = true
	settings.PluginSettings.MarketplaceConsent = settings.MarketplaceConsentAccepted
	settings.PluginSettings.AllowInsecureDownloadURL = true

	user, backup := &model.AcmeUser{Name: "acme"}, &model.AutoBackup{Name: "backup", StorageType: model.StorageTypeS3}
	record, notification := &model.Cert{Name: "cert", Status: model.CertStatusFailure}, &model.Notification{Title: "Renew Certificate Error"}
	ingress := &model.Ingress{Name: "web", Owner: "ctl"}
	for _, value := range []any{user, backup, record, notification, ingress} {
		require.NoError(t, db.Create(value).Error)
	}

	// The other starts would make the node ask a host that does not exist.
	starts := []string{"http://", "", "//", "http:/", "http://" + host + "/https://", "http://" + host + "/"}
	for i, password := range testaddress.Passwords(mark) {
		for j, userInfo := range testaddress.UserInfos(mark, password) {
			address := starts[(i+j)%len(starts)] + userInfo + "@" + host + "/index.json"
			text := strings.Join(testaddress.Errors(address), "; ")
			settings.HTTPSettings.HTTPProxy, settings.HTTPSettings.GithubProxy = "", address
			settings.OpenAISettings.BaseUrl, settings.OpenAISettings.Proxy = address, address
			settings.PluginSettings.MarketplaceSources = []string{address}
			plugin.GetManager().Marketplace().ClearCache()
			user.Proxy, user.CADir = address, address
			backup.S3Endpoint, backup.LastBackupError = address, "Endpoint: "+address+" is not valid"
			record.LastError, record.Log = text, "{\"message\":\"a\"}\n[Error] "+text
			notification.Details = map[string]any{"error": text, "response": map[string]any{"params": []any{text}},
				"updates": []any{map[string]any{"source": address}}}
			ingress.Status.Conditions = []model.IngressCondition{{Type: "CertReady", Message: text}}
			for _, value := range []any{user, backup, record, notification, ingress} {
				require.NoError(t, db.Save(value).Error)
			}

			for _, path := range []string{
				"/api/settings", "/api/acme_users", "/api/acme_users/1", "/api/auto_backup", "/api/auto_backup/1", "/api/certs", "/api/certs/1",
				"/api/notifications", "/api/notifications/1", "/api/ingresses", "/api/ingresses/web", "/api/plugins/marketplace/sources",
				"/api/plugins/marketplace/consent", "/api/plugins/marketplace", "/api/plugins/marketplace/com.example.a", "/api/plugins/updates",
			} {
				response := serveAuthenticated(http.MethodGet, path, credentials.reader)
				if !strings.HasPrefix(path, "/api/plugins/") {
					require.Equal(t, http.StatusOK, response.Code, "%s %s", path, response.Body)
				}
				require.NotContains(t, response.Body.String(), mark, "%s with %q", path, address)
			}
		}
	}
}
