package middleware_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	configapi "github.com/0xJacky/Nginx-UI/api/config"
	sitesapi "github.com/0xJacky/Nginx-UI/api/sites"
	streamsapi "github.com/0xJacky/Nginx-UI/api/streams"
	"github.com/0xJacky/Nginx-UI/internal/cache"
	"github.com/0xJacky/Nginx-UI/internal/middleware"
	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/internal/nodeauth"
	"github.com/0xJacky/Nginx-UI/model"
	appsettings "github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// Markers that occur in exactly one file each, so a search for one lists that
// file only when the search matched its content.
const (
	referencedConfMarker   = "searched-marker-in-conf-password-list"
	ordinaryConfMarker     = "searched-marker-in-ordinary-conf"
	referencedSiteMarker   = "searched-marker-in-site-password-list"
	passwordFileSiteMarker = "searched-marker-in-site-htpasswd"
	ordinarySiteMarker     = "searched-marker-in-ordinary-site"
	referencedStreamMarker = "searched-marker-in-stream-password-file"
	keyStreamMarker        = "searched-marker-in-stream-key"
	ordinaryStreamMarker   = "searched-marker-in-ordinary-stream"
)

type listSearchState struct {
	storedSecretReadState
	// lists serves the configuration, site and stream lists of this node;
	// listController relays them to listNodeID, a child serving the same
	// lists, or to olderListNodeID, a child that ignores the read-only marker.
	lists           http.Handler
	listController  http.Handler
	listNodeID      uint64
	olderListNodeID uint64
	keyFragment     string
}

// listSearchCase is a search of a list that matches the content of file
// only. secret files are refused to read-only service tokens; keyByContent
// files hold no text the index keeps for anyone.
type listSearchCase struct {
	name         string
	list         string
	search       string
	file         string
	secret       bool
	keyByContent bool
}

func (c listSearchCase) path() string {
	separator := "?"
	if strings.Contains(c.list, "?") {
		separator = "&"
	}
	return c.list + separator + "search=" + url.QueryEscape(c.search)
}

// setupListSearchEndpoints adds sites and streams to the stored secret
// fixture: ordinary files, password files a secret directive names and
// password or key files secret by their extension, each in the search index
// with its full text, as the scanner hands it over.
func setupListSearchEndpoints(t *testing.T) listSearchState {
	t.Helper()
	state := setupStoredSecretReadEndpoints(t)
	require.NoError(t, model.UseDB().AutoMigrate(&model.Site{}, &model.Stream{}, &model.Namespace{}))
	require.NoError(t, cache.InitSearchIndex(t.Context()))

	confDir := nginx.GetConfPath()
	for _, dir := range []string{"conf.d", "sites-available", "sites-enabled", "streams-available", "streams-enabled"} {
		require.NoError(t, os.MkdirAll(filepath.Join(confDir, dir), 0o700))
	}
	files := map[string]string{
		"nginx.conf": `events {}
http {
    auth_basic_user_file conf.d/admin.users;
    auth_basic_user_file sites-available/shop.users;
}
stream {
    ssl_password_file streams-available/relay.pass;
}
`,
		"conf.d/admin.users":            "admin:" + referencedConfMarker + "\n",
		"conf.d/app.conf":               "# " + ordinaryConfMarker + "\n",
		"sites-available/shop.conf":     "server {\n    server_name shop.example.com;\n    # " + ordinarySiteMarker + "\n}\n",
		"sites-available/shop.users":    "shop:" + referencedSiteMarker + "\n",
		"sites-available/shop.htpasswd": "shop:" + passwordFileSiteMarker + "\n",
		"streams-available/relay.conf":  "server {\n    listen 9000;\n    # " + ordinaryStreamMarker + "\n}\n",
		"streams-available/relay.pass":  "listen 9443;\n" + referencedStreamMarker + "\n",
		"streams-available/relay.key":   keyStreamMarker + "\n",
		"ssl/example.key":               state.keyPEM,
		"ssl/example.crt":               state.certPEM,
		"ssl/bundle.pem":                state.certPEM + state.keyPEM,
	}
	for name, content := range files {
		path := filepath.Join(confDir, name)
		require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
		docType := "config"
		switch {
		case strings.HasPrefix(name, "sites-"):
			docType = "site"
		case strings.HasPrefix(name, "streams-"):
			docType = "stream"
		}
		require.NoError(t, cache.GetSearchIndexer().IndexDocument(cache.SearchDocument{
			ID: path, Type: docType, Name: filepath.Base(path), Path: path, Content: content,
		}))
	}

	register := func(group *gin.RouterGroup) {
		configapi.InitRouter(group)
		sitesapi.InitRouter(group)
		streamsapi.InitRouter(group)
	}
	lists := gin.New()
	register(lists.Group("/api", middleware.AuthRequired()))
	listController := gin.New()
	register(listController.Group("/api", middleware.AuthRequired(), middleware.Proxy()))

	dropMarker := func(c *gin.Context) {
		values := c.Request.URL.Query()
		values.Del(middleware.ProxyReadOnlyServiceTokenQuery)
		c.Request.URL.RawQuery = values.Encode()
	}
	older := gin.New()
	register(older.Group("/api", dropMarker, middleware.AuthRequired()))

	// A line inside the private key's base64 body.
	keyLines := strings.Split(strings.TrimSpace(state.keyPEM), "\n")
	require.Greater(t, len(keyLines), 2)
	keyFragment := keyLines[1][4:24]
	require.False(t, strings.Contains(state.certPEM, keyFragment))

	return listSearchState{
		storedSecretReadState: state,
		lists:                 lists,
		listController:        listController,
		listNodeID:            startListSearchChild(t, "list-child", lists),
		olderListNodeID:       startListSearchChild(t, "older-list-child", older),
		keyFragment:           keyFragment,
	}
}

// startListSearchChild serves handler as a child node of the controller and
// returns its node id.
func startListSearchChild(t *testing.T, name string, handler http.Handler) uint64 {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)

	node := &model.Node{Name: name, URL: server.URL, Enabled: true, AuthMethod: model.NodeAuthMethodLegacy}
	require.NoError(t, model.UseDB().Create(node).Error)
	encrypted, err := nodeauth.EncryptPrivateCredential(
		nodeauth.LegacyCredentialPurpose(node.ID),
		[]byte(appsettings.NodeSettings.Secret),
	)
	require.NoError(t, err)
	require.NoError(t, model.UseDB().Model(node).Update("encrypted_legacy_secret", encrypted).Error)
	return node.ID
}

func (state listSearchState) cases() []listSearchCase {
	return []listSearchCase{
		{"private key", "/api/configs?dir=ssl", state.keyFragment, "example.key", true, true},
		{"certificate and key bundle", "/api/configs?dir=ssl", state.keyFragment, "bundle.pem", true, true},
		{"password list a directive names", "/api/configs?dir=conf.d", referencedConfMarker, "admin.users", true, false},
		{"ordinary configuration", "/api/configs?dir=conf.d", ordinaryConfMarker, "app.conf", false, false},
		{"site password list a directive names", "/api/sites", referencedSiteMarker, "shop.users", true, false},
		{"site password file", "/api/sites", passwordFileSiteMarker, "shop.htpasswd", true, true},
		{"ordinary site", "/api/sites", ordinarySiteMarker, "shop.conf", false, false},
		{"stream password file a directive names", "/api/streams", referencedStreamMarker, "relay.pass", true, false},
		{"port in a stream password file a directive names", "/api/streams", "9443", "relay.pass", true, false},
		{"terms split between path and password file", "/api/streams", "streams-available " + referencedStreamMarker, "relay.pass", true, false},
		{"stream private key", "/api/streams", keyStreamMarker, "relay.key", true, true},
		{"ordinary stream", "/api/streams", ordinaryStreamMarker, "relay.conf", false, false},
	}
}

// byName searches for the file's own name, which every caller may see.
func (c listSearchCase) byName() listSearchCase {
	c.search = c.file
	return c
}

func listedNames(t *testing.T, recorder *httptest.ResponseRecorder) []string {
	t.Helper()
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

// The configuration, site and stream list searches skip the content of the
// files a read-only service token may not read, on this node and on a child
// the controller relays to. Ordinary files keep matching by content, and
// every file keeps matching by name.
func TestReadOnlyListSearchSkipsWithheldFiles(t *testing.T) {
	state := setupListSearchEndpoints(t)

	for _, target := range []struct {
		name   string
		router http.Handler
		nodeID uint64
	}{
		{"local", state.lists, 0},
		{"relayed", state.listController, state.listNodeID},
	} {
		for _, tc := range state.cases() {
			t.Run(target.name+"/"+tc.name, func(t *testing.T) {
				names := listedNames(t, storedSecretRequest(target.router, tc.path(), state.readToken, target.nodeID))
				if tc.secret {
					require.NotContains(t, names, tc.file)
				} else {
					require.Contains(t, names, tc.file)
				}
			})
			t.Run(target.name+"/by name/"+tc.name, func(t *testing.T) {
				names := listedNames(t, storedSecretRequest(target.router, tc.byName().path(), state.readToken, target.nodeID))
				require.Contains(t, names, tc.file)
			})
		}
	}
}

// api:write tokens and administrators may read every file, so their search
// keeps matching the content of password files a directive names. Private
// keys and password files secret by their extension are matched by name
// only, for every caller, since the index does not keep their text.
func TestListSearchKeepsReadableMatchesForManagementCallers(t *testing.T) {
	state := setupListSearchEndpoints(t)

	for _, caller := range []struct{ name, token string }{
		{"api:write token", state.writeToken},
		{"interactive administrator", state.adminToken},
	} {
		for _, target := range []struct {
			name   string
			router http.Handler
			nodeID uint64
		}{
			{"local", state.lists, 0},
			{"relayed", state.listController, state.listNodeID},
			{"relayed to an older child", state.listController, state.olderListNodeID},
		} {
			for _, tc := range state.cases() {
				t.Run(caller.name+"/"+target.name+"/"+tc.name, func(t *testing.T) {
					names := listedNames(t, storedSecretRequest(target.router, tc.path(), caller.token, target.nodeID))
					if tc.keyByContent {
						require.NotContains(t, names, tc.file)
					} else {
						require.Contains(t, names, tc.file)
					}
				})
				t.Run(caller.name+"/"+target.name+"/by name/"+tc.name, func(t *testing.T) {
					names := listedNames(t, storedSecretRequest(target.router, tc.byName().path(), caller.token, target.nodeID))
					require.Contains(t, names, tc.file)
				})
			}
		}
	}
}

// A child that predates the exchange ignores the read-only marker and does
// not confirm withholding its secret files, so the controller refuses its
// searched lists to a read-only token. Lists without a search, which match
// names only, are still relayed.
func TestReadOnlyListSearchThroughOlderChild(t *testing.T) {
	state := setupListSearchEndpoints(t)

	for _, tc := range state.cases() {
		t.Run("searched/"+tc.name, func(t *testing.T) {
			recorder := storedSecretRequest(state.listController, tc.path(), state.readToken, state.olderListNodeID)
			require.Equal(t, http.StatusForbidden, recorder.Code, recorder.Body.String())
			require.NotContains(t, recorder.Body.String(), tc.file)
			body := decodeJSONBody(t, recorder)
			require.Equal(t, "middleware", body["scope"])
			require.EqualValues(t, 40304, body["code"])
		})
		t.Run("not searched/"+tc.name, func(t *testing.T) {
			names := listedNames(t, storedSecretRequest(state.listController, tc.list, state.readToken, state.olderListNodeID))
			require.Contains(t, names, tc.file)
		})
	}
}
