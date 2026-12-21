package config

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/cache"
	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	appsettings "github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/uozi-tech/cosy"
	cosyModel "github.com/uozi-tech/cosy/model"
	"gorm.io/driver/sqlite"
)

// Markers that occur in exactly one file each, so a search for one lists that
// file only when the search matched its content.
const (
	listSearchKeyMarker        = "list-search-marker-in-key-file"
	listSearchPEMMarker        = "list-search-marker-in-pem-key"
	listSearchReferencedMarker = "list-search-marker-in-password-list"
	listSearchOrdinaryMarker   = "list-search-marker-in-ordinary-config"
)

// setupConfigListSearch serves the configuration list on a fresh database and
// configuration tree: a private key by extension, a private key by content, a
// password list that nginx.conf names, and an ordinary configuration file.
// Each file is in the search index with its full text, as the scanner hands
// it over. caller sets the service token principal of the request, if any.
func setupConfigListSearch(t *testing.T, caller *internalmcp.ServiceTokenPrincipal) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	cache.InitInMemoryCache()
	t.Cleanup(cache.Shutdown)
	require.NoError(t, cache.InitSearchIndex(t.Context()))

	confDir := t.TempDir()
	original := *appsettings.NginxSettings
	appsettings.NginxSettings.ConfigDir = confDir
	appsettings.NginxSettings.ConfigPath = ""
	appsettings.NginxSettings.HostMode = ""
	appsettings.NginxSettings.ContainerName = ""
	t.Cleanup(func() { *appsettings.NginxSettings = original })

	cosyModel.ClearCollection()
	cosy.RegisterModels(model.ConfigBackup{}, model.Config{}, model.Namespace{})
	db := cosy.InitDB(sqlite.Open(filepath.Join(t.TempDir(), "config-list-search.db")))
	model.Use(db)
	t.Cleanup(func() { model.Use(nil) })
	query.SetDefault(db)

	for _, dir := range []string{"ssl", "conf.d"} {
		require.NoError(t, os.MkdirAll(filepath.Join(confDir, dir), 0o755))
	}
	for name, content := range map[string]string{
		"nginx.conf":         "events {}\nhttp {\n    auth_basic_user_file conf.d/admin.users;\n}\n",
		"ssl/site.key":       listSearchKeyMarker + "\n",
		"ssl/bundle.pem":     "-----BEGIN PRIVATE KEY-----\n" + listSearchPEMMarker + "\n-----END PRIVATE KEY-----\n",
		"conf.d/admin.users": "admin:" + listSearchReferencedMarker + "\n",
		"conf.d/app.conf":    "# " + listSearchOrdinaryMarker + "\nserver { listen 8081; }\n",
	} {
		path := filepath.Join(confDir, name)
		require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
		require.NoError(t, cache.GetSearchIndexer().IndexDocument(cache.SearchDocument{
			ID: path, Type: "config", Name: filepath.Base(path), Path: path, Content: content,
		}))
	}

	router := gin.New()
	group := router.Group("/", func(c *gin.Context) {
		if caller != nil {
			c.Set(internalmcp.ServiceTokenPrincipalKey, caller)
		}
		c.Next()
	})
	InitRouter(group)
	return router
}

// listedConfigNames searches the list of dir and returns the names it lists.
func listedConfigNames(t *testing.T, router http.Handler, dir, search string) []string {
	t.Helper()
	request := httptest.NewRequest(http.MethodGet, "/configs?dir="+dir+"&search="+search, nil)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	var list struct {
		Data []struct {
			Name string `json:"name"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &list), recorder.Body.String())
	names := make([]string, 0, len(list.Data))
	for _, item := range list.Data {
		names = append(names, item.Name)
	}
	return names
}

var (
	readOnlyListCaller = &internalmcp.ServiceTokenPrincipal{
		PublicID: "token-ro", Name: "ro", Scopes: []string{model.APITokenScopeRead},
	}
	writeListCaller = &internalmcp.ServiceTokenPrincipal{
		PublicID: "token-rw", Name: "rw", Scopes: []string{model.APITokenScopeWrite},
	}
)

// A read-only service token is refused the content of secret files, so the
// list search must not match that content either. Names still match.
func TestConfigListSearchSkipsWithheldFilesForReadOnlyToken(t *testing.T) {
	router := setupConfigListSearch(t, readOnlyListCaller)

	// The direct read is withheld from the read-only token.
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/config?path=ssl/site.key", nil))
	require.Equal(t, http.StatusForbidden, recorder.Code, recorder.Body.String())

	require.NotContains(t, listedConfigNames(t, router, "ssl", listSearchKeyMarker), "site.key")
	require.NotContains(t, listedConfigNames(t, router, "ssl", listSearchPEMMarker), "bundle.pem")
	require.NotContains(t, listedConfigNames(t, router, "conf.d", listSearchReferencedMarker), "admin.users")

	require.Equal(t, []string{"app.conf"}, listedConfigNames(t, router, "conf.d", listSearchOrdinaryMarker))
	require.Equal(t, []string{"site.key"}, listedConfigNames(t, router, "ssl", "site.key"))
	require.Equal(t, []string{"bundle.pem"}, listedConfigNames(t, router, "ssl", "bundle"))
	require.Equal(t, []string{"admin.users"}, listedConfigNames(t, router, "conf.d", "admin.users"))
}

// Callers that may read every file keep finding them by content, except
// private keys, whose text the index does not keep for anyone.
func TestConfigListSearchKeepsReadableMatchesForManagementCallers(t *testing.T) {
	for _, caller := range []struct {
		name      string
		principal *internalmcp.ServiceTokenPrincipal
	}{
		{"interactive administrator", nil},
		{"api:write token", writeListCaller},
	} {
		t.Run(caller.name, func(t *testing.T) {
			router := setupConfigListSearch(t, caller.principal)

			require.Equal(t, []string{"admin.users"}, listedConfigNames(t, router, "conf.d", listSearchReferencedMarker))
			require.Equal(t, []string{"app.conf"}, listedConfigNames(t, router, "conf.d", listSearchOrdinaryMarker))
			require.Equal(t, []string{"site.key"}, listedConfigNames(t, router, "ssl", "site.key"))

			require.Empty(t, listedConfigNames(t, router, "ssl", listSearchKeyMarker))
			require.Empty(t, listedConfigNames(t, router, "ssl", listSearchPEMMarker))
		})
	}
}

// A file that is gone can stay in the index under its old name for a while.
// A read-only token's search does not match its text, which may now be in a
// secret file, even where a listed file has the same name.
func TestConfigListSearchSkipsGoneFilesForReadOnlyToken(t *testing.T) {
	router := setupConfigListSearch(t, readOnlyListCaller)
	gone := filepath.Join(appsettings.NginxSettings.ConfigDir, "old", "app.conf")
	require.NoError(t, cache.GetSearchIndexer().IndexDocument(cache.SearchDocument{
		ID: gone, Type: "config", Name: "app.conf", Path: gone, Content: "# list-search-marker-in-gone-file\n",
	}))

	require.Empty(t, listedConfigNames(t, router, "conf.d", "list-search-marker-in-gone-file"))
	require.Equal(t, []string{"app.conf"}, listedConfigNames(t, router, "conf.d", listSearchOrdinaryMarker))
}

// A content match counts for a read-only token only on the listed file
// itself, not on a secret file elsewhere that has the same name. A listed
// symlink matches through its target, as the scanner indexes it.
func TestConfigListSearchMatchesListedFilesForReadOnlyToken(t *testing.T) {
	router := setupConfigListSearch(t, readOnlyListCaller)
	confDir := appsettings.NginxSettings.ConfigDir
	index := func(name, content string) {
		path := filepath.Join(confDir, name)
		require.NoError(t, cache.GetSearchIndexer().IndexDocument(cache.SearchDocument{
			ID: path, Type: "config", Name: filepath.Base(path), Path: path, Content: content,
		}))
	}

	t.Run("secret file elsewhere with a listed name", func(t *testing.T) {
		require.NoError(t, os.MkdirAll(filepath.Join(confDir, "vault"), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(confDir, "nginx.conf"),
			[]byte("events {}\nhttp {\n    auth_basic_user_file conf.d/admin.users;\n    ssl_password_file vault/app.conf;\n}\n"), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(confDir, "vault", "app.conf"), []byte("list-search-marker-in-vault\n"), 0o600))
		index("vault/app.conf", "list-search-marker-in-vault\n")

		require.Empty(t, listedConfigNames(t, router, "conf.d", "list-search-marker-in-vault"))
		require.Equal(t, []string{"app.conf"}, listedConfigNames(t, router, "conf.d", listSearchOrdinaryMarker))
	})

	t.Run("listed symlink to a secret file", func(t *testing.T) {
		require.NoError(t, os.MkdirAll(filepath.Join(confDir, "linked"), 0o755))
		require.NoError(t, os.Symlink(filepath.Join("..", "vault", "app.conf"), filepath.Join(confDir, "linked", "app.conf")))

		require.Empty(t, listedConfigNames(t, router, "linked", "list-search-marker-in-vault"))
	})

	t.Run("listed symlink outside the configuration root", func(t *testing.T) {
		outside := filepath.Join(t.TempDir(), "outside.conf")
		require.NoError(t, os.WriteFile(outside, []byte("# list-search-marker-outside-root\n"), 0o600))
		require.NoError(t, os.Symlink(outside, filepath.Join(confDir, "conf.d", "outside.conf")))
		// The scanner indexes a symlink that leaves the root by its target.
		resolved, err := filepath.EvalSymlinks(outside)
		require.NoError(t, err)
		require.NoError(t, cache.GetSearchIndexer().IndexDocument(cache.SearchDocument{
			ID: resolved, Type: "config", Name: filepath.Base(resolved), Path: resolved, Content: "# list-search-marker-outside-root\n",
		}))

		require.Equal(t, []string{"outside.conf"}, listedConfigNames(t, router, "conf.d", "list-search-marker-outside-root"))
	})

	t.Run("listed symlink", func(t *testing.T) {
		require.NoError(t, os.MkdirAll(filepath.Join(confDir, "enabled"), 0o755))
		require.NoError(t, os.Symlink(filepath.Join("..", "conf.d", "app.conf"), filepath.Join(confDir, "enabled", "app.conf")))
		index("conf.d/app.conf", "# list-search-marker-through-symlink\n")

		require.Equal(t, []string{"app.conf"}, listedConfigNames(t, router, "enabled", "list-search-marker-through-symlink"))
	})
}
