package middleware

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strconv"
	"strings"
	"testing"

	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/internal/nodeauth"
	"github.com/0xJacky/Nginx-UI/internal/testdb"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestConfirmDataDirProtectedSetsHeaderOnlyForServiceTokenRelay(t *testing.T) {
	c := newTestGinContext(t, http.MethodGet, "/api/config_base_path?"+proxyServiceTokenQuery+"=1", nil)
	c.Set(nodeauth.GinPrincipalKey, &nodeauth.Principal{CredentialID: "node-1"})
	ConfirmDataDirProtected(c)
	assert.Equal(t, "?1", c.Writer.Header().Get(configDataDirProtectedHeader))

	adminCtx := newTestGinContext(t, http.MethodGet, "/api/config_base_path", nil)
	ConfirmDataDirProtected(adminCtx)
	assert.Empty(t, adminCtx.Writer.Header().Get(configDataDirProtectedHeader))
}

func TestWithholdDataFilesConfirmsForRelayedServiceToken(t *testing.T) {
	relayed := newTestGinContext(t, http.MethodGet, "/api/config?"+proxyServiceTokenQuery+"=1", nil)
	relayed.Set(nodeauth.GinPrincipalKey, &nodeauth.Principal{CredentialID: "node-1"})
	assert.True(t, WithholdDataFiles(relayed))
	assert.Equal(t, "?1", relayed.Writer.Header().Get(dataFilesWithheldHeader))

	directToken := newTestGinContext(t, http.MethodGet, "/api/config", nil)
	directToken.Set(internalmcp.ServiceTokenPrincipalKey, &internalmcp.ServiceTokenPrincipal{
		Scopes: []string{model.APITokenScopeWrite},
	})
	assert.True(t, WithholdDataFiles(directToken))
	assert.Empty(t, directToken.Writer.Header().Get(dataFilesWithheldHeader))

	admin := newTestGinContext(t, http.MethodGet, "/api/config", nil)
	assert.False(t, WithholdDataFiles(admin))
	assert.Empty(t, admin.Writer.Header().Get(dataFilesWithheldHeader))
}

func TestRefuseConfigWriteRelayChecksChildCapability(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(testdb.DSN(t)), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.Node{}, &model.NodeCredential{}))
	originalDB := model.UseDB()
	model.Use(db)
	t.Cleanup(func() { model.Use(originalDB) })

	newChild := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, configCapabilityPath, r.URL.Path)
		assert.True(t, r.URL.Query().Has(proxyServiceTokenQuery))
		w.Header().Set(configDataDirProtectedHeader, "?1")
		w.WriteHeader(http.StatusOK)
	}))
	defer newChild.Close()

	oldChild := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer oldChild.Close()

	prevCrypto := settings.CryptoSettings.Secret
	prevInstanceID := settings.NodeSettings.InstanceID
	settings.CryptoSettings.Secret = "test-crypto-secret-for-proxy-config-protection"
	settings.NodeSettings.InstanceID = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	t.Cleanup(func() {
		settings.CryptoSettings.Secret = prevCrypto
		settings.NodeSettings.InstanceID = prevInstanceID
	})

	seedNode := func(name, url string) *model.Node {
		node := &model.Node{Name: name, URL: url, AuthMethod: model.NodeAuthMethodLegacy, CredentialStatus: model.NodeCredentialStatusActive, Enabled: true}
		require.NoError(t, db.Create(node).Error)
		encrypted, encErr := nodeauth.EncryptPrivateCredential(nodeauth.LegacyCredentialPurpose(node.ID), []byte("synthetic-secret"))
		require.NoError(t, encErr)
		require.NoError(t, db.Model(node).Update("encrypted_legacy_secret", encrypted).Error)
		node.EncryptedLegacySecret = encrypted
		return node
	}
	newNode := seedNode("new", newChild.URL)
	oldNode := seedNode("old", oldChild.URL)

	cNew := newTestGinContext(t, http.MethodPost, "/api/configs", nil)
	assert.False(t, refuseConfigWriteRelay(cNew, newNode))

	wOld := httptest.NewRecorder()
	cOld, _ := gin.CreateTestContext(wOld)
	cOld.Request = httptest.NewRequest(http.MethodPost, "/api/configs", nil)
	assert.True(t, refuseConfigWriteRelay(cOld, oldNode))
	assert.Equal(t, http.StatusForbidden, wOld.Code)
	assert.Contains(t, wOld.Body.String(), "40309")
}

func TestProxyFallbackRedactsDataFilesFromOlderChildForWriteToken(t *testing.T) {
	t.Run("config read of app.ini from older child is refused", func(t *testing.T) {
		proxy := &httputil.ReverseProxy{}
		configureProxyResponse(proxy, 1, "/api/config", true, false, nil)

		resp := newProxyTestResponse(`{"name":"app.ini","file_path":"/etc/nginx/app.ini","content":"[node]\nSecret = synthetic\n"}`)
		require.NoError(t, proxy.ModifyResponse(resp))
		assert.Equal(t, http.StatusForbidden, resp.StatusCode)
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		assert.NotContains(t, string(body), "synthetic")
		var payload map[string]any
		require.NoError(t, json.Unmarshal(body, &payload))
		assert.EqualValues(t, 40040, payload["code"])
	})

	t.Run("confirmed child 403 refusal is relayed", func(t *testing.T) {
		proxy := &httputil.ReverseProxy{}
		configureProxyResponse(proxy, 1, "/api/config", true, false, nil)

		refusal := `{"scope":"config","code":40040,"message":"Nginx UI data files are hidden from service tokens"}`
		resp := newProxyTestResponse(refusal)
		resp.StatusCode = http.StatusForbidden
		resp.Header.Set(dataFilesWithheldHeader, "?1")
		require.NoError(t, proxy.ModifyResponse(resp))
		assert.Equal(t, http.StatusForbidden, resp.StatusCode)
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		assert.JSONEq(t, refusal, string(body))
	})

	t.Run("config history from older child redacts app.ini entry", func(t *testing.T) {
		proxy := &httputil.ReverseProxy{}
		configureProxyResponse(proxy, 1, "/api/config_histories", true, false, nil)

		raw := `{"data":[{"filepath":"/etc/nginx/app.ini","content":"[node]\nSecret = synthetic\n"},{"filepath":"/etc/nginx/nginx.conf","content":"events {}"}]}`
		resp := newProxyTestResponse(raw)
		require.NoError(t, proxy.ModifyResponse(resp))
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		assert.NotContains(t, string(body), "synthetic")
		assert.Contains(t, string(body), settings.RedactedSensitiveValue)
		assert.Contains(t, string(body), "events {}")
	})

	t.Run("normal nginx.conf from older child stays readable", func(t *testing.T) {
		proxy := &httputil.ReverseProxy{}
		configureProxyResponse(proxy, 1, "/api/config", true, false, nil)

		plain := `{"name":"nginx.conf","file_path":"/etc/nginx/nginx.conf","content":"events {}"}`
		resp := newProxyTestResponse(plain)
		require.NoError(t, proxy.ModifyResponse(resp))
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		assert.JSONEq(t, plain, string(body))
	})

	t.Run("custom template block with data file content from older child is refused", func(t *testing.T) {
		proxy := &httputil.ReverseProxy{}
		configureProxyResponse(proxy, 1, templateBlockProxyRoute, true, false, nil)

		raw := `{"origin":"custom","filename":"notes.conf","name":"notes","custom":"[node]\nSecret = synthetic\n"}`
		resp := newProxyTestResponse(raw)
		require.NoError(t, proxy.ModifyResponse(resp))
		assert.Equal(t, http.StatusForbidden, resp.StatusCode)
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		assert.NotContains(t, string(body), "synthetic")
		var payload map[string]any
		require.NoError(t, json.Unmarshal(body, &payload))
		assert.EqualValues(t, 40040, payload["code"])
	})

	t.Run("ordinary custom and built-in template blocks from older child stay readable", func(t *testing.T) {
		proxy := &httputil.ReverseProxy{}
		configureProxyResponse(proxy, 1, templateBlockProxyRoute, true, false, nil)

		for _, raw := range []string{
			`{"origin":"custom","filename":"cors.conf","name":"CORS","custom":"add_header X-Test 1;"}`,
			`{"origin":"builtin","filename":"proxy.conf","name":"Proxy","custom":"proxy_pass http://127.0.0.1:8080;"}`,
		} {
			resp := newProxyTestResponse(raw)
			require.NoError(t, proxy.ModifyResponse(resp))
			assert.Equal(t, http.StatusOK, resp.StatusCode)
			body, err := io.ReadAll(resp.Body)
			require.NoError(t, err)
			assert.JSONEq(t, raw, string(body))
		}
	})

	t.Run("snippet list from older child redacts data file snippet header", func(t *testing.T) {
		assert.True(t, isProxyDataFileResponseRoute("/api/snippets"))
		assert.True(t, isProxyDataFileResponseRoute("/api/templates/blocks"))
		assert.True(t, proxyRequiresIdentityEncoding("/api/snippets", true, false))
		assert.True(t, proxyRequiresIdentityEncoding("/api/templates/blocks", true, false))

		proxy := &httputil.ReverseProxy{}
		configureProxyResponse(proxy, 1, "/api/snippets", true, false, nil)

		raw := `{"data":[` +
			`{"file":"app.ini.conf","name":"Copied config","description":"[node]\nSecret = synthetic\n"},` +
			`{"file":"custom.conf","name":"Notes","description":"[node]\nSecret = child-secret\n"},` +
			`{"file":"nested.conf","name":"Nested","name_i18n":{"en":"[app]\nJwtSecret = short\n"},"description":"ok"},` +
			`{"file":"cors.conf","name":"CORS","description":"Headers"}` +
			`]}`
		resp := newProxyTestResponse(raw)
		require.NoError(t, proxy.ModifyResponse(resp))
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		assert.NotContains(t, string(body), "synthetic")
		assert.NotContains(t, string(body), "child-secret")
		assert.NotContains(t, string(body), "JwtSecret")
		assert.Contains(t, string(body), "CORS")
		assert.Contains(t, string(body), "Headers")
	})

	t.Run("cluster sync and site disable routes require proxy config write protection", func(t *testing.T) {
		for _, route := range []string{
			http.MethodPost + " /api/nodes/sync",
			http.MethodPost + " /api/namespaces/:id/sync",
			http.MethodPost + " /api/sites/:name/disable",
			http.MethodPost + " /api/sites/batch/disable",
		} {
			_, ok := proxyConfigWriteRoutes[route]
			assert.True(t, ok, "missing proxy config write route %s", route)
		}
	})

	t.Run("searched lists from unconfirmed older child are refused for write token", func(t *testing.T) {
		for _, route := range []string{"/api/configs", "/api/sites", "/api/streams"} {
			proxy := &httputil.ReverseProxy{}
			configureProxyResponse(proxy, 1, route, true, false, nil)

			searched := newProxyTestResponse(`{"data":[{"name":"app.ini"}]}`)
			searched.Request = httptest.NewRequest(http.MethodGet, route+"?search=secret", nil)
			require.NoError(t, proxy.ModifyResponse(searched))
			assert.Equal(t, http.StatusForbidden, searched.StatusCode, route)

			unsearched := newProxyTestResponse(`{"data":[{"name":"nginx.conf"}]}`)
			unsearched.Request = httptest.NewRequest(http.MethodGet, route, nil)
			require.NoError(t, proxy.ModifyResponse(unsearched))
			assert.Equal(t, http.StatusOK, unsearched.StatusCode, route)

			confirmed := newProxyTestResponse(`{"data":[{"name":"nginx.conf"}]}`)
			confirmed.Request = httptest.NewRequest(http.MethodGet, route+"?search=nginx", nil)
			confirmed.Header.Set(dataFilesWithheldHeader, "?1")
			require.NoError(t, proxy.ModifyResponse(confirmed))
			assert.Equal(t, http.StatusOK, confirmed.StatusCode, route)
		}
	})
}

func TestAuthRequiredTagsServiceTokenContextForOutboundSync(t *testing.T) {
	_, writeToken, _ := setupAPIServiceTokenTest(t)
	db := model.UseDB()
	require.NoError(t, db.AutoMigrate(&model.Node{}, &model.NodeCredential{}))

	var seenQuery string
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == configCapabilityPath {
			if r.URL.Query().Has(proxyServiceTokenQuery) {
				w.Header().Set(configDataDirProtectedHeader, "?1")
			}
			w.WriteHeader(http.StatusOK)
			return
		}
		seenQuery = r.URL.RawQuery
		w.WriteHeader(http.StatusOK)
	}))
	defer remote.Close()

	var oldPostCalled bool
	oldRemote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			oldPostCalled = true
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer oldRemote.Close()

	node := &model.Node{
		Model:            model.Model{ID: 7},
		Name:             "sync-target",
		URL:              remote.URL,
		AuthMethod:       model.NodeAuthMethodLegacy,
		CredentialStatus: model.NodeCredentialStatusActive,
		Enabled:          true,
	}
	require.NoError(t, db.Create(node).Error)
	encrypted, encErr := nodeauth.EncryptPrivateCredential(nodeauth.LegacyCredentialPurpose(node.ID), []byte("legacy-sync-secret"))
	require.NoError(t, encErr)
	require.NoError(t, db.Model(node).Update("encrypted_legacy_secret", encrypted).Error)
	node.EncryptedLegacySecret = encrypted

	oldNode := &model.Node{
		Model:            model.Model{ID: 8},
		Name:             "old-sync-target",
		URL:              oldRemote.URL,
		AuthMethod:       model.NodeAuthMethodLegacy,
		CredentialStatus: model.NodeCredentialStatusActive,
		Enabled:          true,
	}
	require.NoError(t, db.Create(oldNode).Error)
	oldEnc, encErr := nodeauth.EncryptPrivateCredential(nodeauth.LegacyCredentialPurpose(oldNode.ID), []byte("legacy-old-secret"))
	require.NoError(t, encErr)
	require.NoError(t, db.Model(oldNode).Update("encrypted_legacy_secret", oldEnc).Error)
	oldNode.EncryptedLegacySecret = oldEnc

	router := gin.New()
	router.POST("/api/sites/:name", AuthRequired(), func(c *gin.Context) {
		require.True(t, internalmcp.IsServiceTokenContext(c.Request.Context()))
		resp, err := nodeauth.SendResourceRequestWithContext(c.Request.Context(), node, http.MethodPost, "sites", "demo.conf", "enable", nil)
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, resp.StatusCode())

		_, err = nodeauth.SendResourceRequestWithContext(c.Request.Context(), oldNode, http.MethodPost, "sites", "demo.conf", "enable", nil)
		assert.ErrorIs(t, err, nodeauth.ErrNodeCannotProtectConfigDataDir)
		c.Status(http.StatusOK)
	})

	rec := serviceTokenRequest(router, http.MethodPost, "/api/sites/demo.conf", writeToken)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, seenQuery, proxyServiceTokenQuery+"=1")
	assert.False(t, oldPostCalled, "older child node must not receive service-token outbound write")

	// Administrator context (no service token) can still sync to an older node.
	resp, err := nodeauth.SendResourceRequestWithContext(t.Context(), oldNode, http.MethodPost, "sites", "demo.conf", "enable", nil)
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, resp.StatusCode())
	assert.True(t, oldPostCalled)
}

func TestProxyWsConfigWriteProtectionForServiceToken(t *testing.T) {
	_, writeToken, _ := setupAPIServiceTokenTest(t)
	db := model.UseDB()
	require.NoError(t, db.AutoMigrate(&model.Node{}, &model.NodeCredential{}))
	query.SetDefault(db)

	var upgradedWSQuery string
	upgradedChild := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == configCapabilityPath {
			if r.URL.Query().Has(proxyServiceTokenQuery) {
				w.Header().Set(configDataDirProtectedHeader, "?1")
			}
			w.WriteHeader(http.StatusOK)
			return
		}
		upgradedWSQuery = r.URL.RawQuery
		upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err == nil {
			_ = conn.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""))
			_ = conn.Close()
		}
	}))
	defer upgradedChild.Close()

	var oldWSReached bool
	oldChild := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == configCapabilityPath {
			w.WriteHeader(http.StatusOK)
			return
		}
		oldWSReached = true
		w.WriteHeader(http.StatusOK)
	}))
	defer oldChild.Close()

	seedNode := func(name, url string) *model.Node {
		node := &model.Node{Name: name, URL: url, AuthMethod: model.NodeAuthMethodLegacy, CredentialStatus: model.NodeCredentialStatusActive, Enabled: true}
		require.NoError(t, db.Create(node).Error)
		encrypted, encErr := nodeauth.EncryptPrivateCredential(nodeauth.LegacyCredentialPurpose(node.ID), []byte("ws-proxy-secret"))
		require.NoError(t, encErr)
		require.NoError(t, db.Model(node).Update("encrypted_legacy_secret", encrypted).Error)
		node.EncryptedLegacySecret = encrypted
		return node
	}
	upgradedNode := seedNode("upgraded-ws", upgradedChild.URL)
	oldNode := seedNode("old-ws", oldChild.URL)

	router := gin.New()
	router.GET("/api/sites/:name/https", AuthRequiredWS(), ProxyWs(), func(c *gin.Context) {
		t.Error("local handler must not run when proxying")
	})
	controller := httptest.NewServer(router)
	defer controller.Close()

	encodedToken := url.QueryEscape(base64.RawURLEncoding.EncodeToString([]byte(writeToken)))

	t.Run("older child node is refused with 40309", func(t *testing.T) {
		req, err := http.NewRequest(http.MethodGet,
			controller.URL+"/api/sites/demo.conf/https?token="+encodedToken+"&x_node_id="+strconv.FormatUint(oldNode.ID, 10), nil)
		require.NoError(t, err)
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		defer resp.Body.Close()
		assert.Equal(t, http.StatusForbidden, resp.StatusCode)
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		assert.Contains(t, string(body), "40309")
		assert.False(t, oldWSReached)
	})

	t.Run("upgraded child node receives relayed service token marker", func(t *testing.T) {
		wsURL := "ws" + strings.TrimPrefix(controller.URL, "http") +
			"/api/sites/demo.conf/https?token=" + encodedToken + "&x_node_id=" + strconv.FormatUint(upgradedNode.ID, 10)
		conn, resp, err := websocket.DefaultDialer.Dial(wsURL, http.Header{"Origin": {controller.URL}})
		require.NoError(t, err)
		if resp != nil && resp.Body != nil {
			_ = resp.Body.Close()
		}
		_ = conn.Close()
		assert.Contains(t, upgradedWSQuery, proxyServiceTokenQuery+"=")
	})
}

func TestRefuseDataFilePayloadChecksPathOnceRegardlessOfSize(t *testing.T) {
	prev := checkInstallationDataFile
	t.Cleanup(func() { checkInstallationDataFile = prev })

	var pathChecks int
	checkInstallationDataFile = func(path string, content []byte) bool {
		if path != "" {
			pathChecks++
		}
		return prev(path, content)
	}

	items := make([]any, 500)
	for i := range items {
		items[i] = map[string]any{
			"directive": "add_header",
			"params":    "X-Value-" + strconv.Itoa(i),
		}
	}
	payload := map[string]any{
		"file_path": "/etc/nginx/sites-available/large.conf",
		"config":    "server { listen 80; }",
		"tokenized": items,
	}

	require.NoError(t, refuseDataFilePayload(payload))
	assert.Equal(t, 1, pathChecks, "path check must run once regardless of string count")
}

func TestProxyLogEndpointsProtectDataFilesForServiceTokens(t *testing.T) {
	t.Run("relayed HTTP log page endpoints withhold data files from older child and allow normal logs", func(t *testing.T) {
		for _, route := range []string{"/api/nginx_log", "/api/nginx_log/page"} {
			assert.True(t, isProxyConfigReadRoute(route), route)
			assert.True(t, isProxyDataFileResponseRoute(route), route)
			assert.True(t, proxyRequiresIdentityEncoding(route, true, false), route)

			proxy := &httputil.ReverseProxy{}
			configureProxyResponse(proxy, 1, route, true, false, nil)

			dataResp := newProxyTestResponse(`{"page":1,"content":"[app]\r\nJwtSecret = short\r\n"}`)
			require.NoError(t, proxy.ModifyResponse(dataResp))
			assert.Equal(t, http.StatusForbidden, dataResp.StatusCode, route)
			body, err := io.ReadAll(dataResp.Body)
			require.NoError(t, err)
			assert.NotContains(t, string(body), "JwtSecret")
			var payload map[string]any
			require.NoError(t, json.Unmarshal(body, &payload))
			assert.EqualValues(t, 40040, payload["code"])

			normal := `{"page":1,"content":"203.0.113.7 - - \"GET / HTTP/1.1\" 200\n"}`
			normalResp := newProxyTestResponse(normal)
			require.NoError(t, proxy.ModifyResponse(normalResp))
			assert.Equal(t, http.StatusOK, normalResp.StatusCode, route)
			normalBody, err := io.ReadAll(normalResp.Body)
			require.NoError(t, err)
			assert.JSONEq(t, normal, string(normalBody))

			refusal := `{"scope":"config","code":40040,"message":"Nginx UI data files are hidden from service tokens"}`
			confirmedRefusal := newProxyTestResponse(refusal)
			confirmedRefusal.StatusCode = http.StatusForbidden
			confirmedRefusal.Header.Set(dataFilesWithheldHeader, "?1")
			require.NoError(t, proxy.ModifyResponse(confirmedRefusal))
			assert.Equal(t, http.StatusForbidden, confirmedRefusal.StatusCode, route)
			assert.Empty(t, confirmedRefusal.Header.Get(dataFilesWithheldHeader))
		}
	})

	t.Run("relayed WebSocket log feed requires Data-Files-Withheld for write token while keeping admin access", func(t *testing.T) {
		state := setupProxyAuthorizationTest(t)
		db := model.UseDB()
		query.SetDefault(db)

		var upgradedWSQuery string
		upgradedChild := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			upgradedWSQuery = r.URL.RawQuery
			upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
			var respHeader http.Header
			if r.URL.Query().Has(proxyServiceTokenQuery) {
				respHeader = http.Header{dataFilesWithheldHeader: {"?1"}}
			}
			conn, err := upgrader.Upgrade(w, r, respHeader)
			if err == nil {
				_ = conn.WriteMessage(websocket.TextMessage, []byte("203.0.113.7 - - \"GET / HTTP/1.1\" 200"))
				_ = conn.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""))
				_ = conn.Close()
			}
		}))
		defer upgradedChild.Close()

		oldChild := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
			conn, err := upgrader.Upgrade(w, r, nil)
			if err == nil {
				_ = conn.WriteMessage(websocket.TextMessage, []byte("203.0.113.7 - - \"GET /old HTTP/1.1\" 200"))
				_ = conn.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""))
				_ = conn.Close()
			}
		}))
		defer oldChild.Close()

		seedNode := func(name, targetURL string) *model.Node {
			node := &model.Node{Name: name, URL: targetURL, AuthMethod: model.NodeAuthMethodLegacy, CredentialStatus: model.NodeCredentialStatusActive, Enabled: true}
			require.NoError(t, db.Create(node).Error)
			encrypted, encErr := nodeauth.EncryptPrivateCredential(nodeauth.LegacyCredentialPurpose(node.ID), []byte("ws-log-secret"))
			require.NoError(t, encErr)
			require.NoError(t, db.Model(node).Update("encrypted_legacy_secret", encrypted).Error)
			node.EncryptedLegacySecret = encrypted
			return node
		}
		upgradedNode := seedNode("upgraded-log-ws", upgradedChild.URL)
		oldNode := seedNode("old-log-ws", oldChild.URL)

		router := gin.New()
		router.GET("/api/nginx_log", AuthRequiredWS(), ProxyWs(), func(c *gin.Context) {
			t.Error("local handler must not run when proxying")
		})
		controller := httptest.NewServer(router)
		defer controller.Close()

		encodeToken := func(tok string) string {
			return url.QueryEscape(base64.RawURLEncoding.EncodeToString([]byte(tok)))
		}

		// Write token against older child is refused with 40310.
		oldWSURL := "ws" + strings.TrimPrefix(controller.URL, "http") +
			"/api/nginx_log?token=" + encodeToken(state.writeToken) + "&x_node_id=" + strconv.FormatUint(oldNode.ID, 10)
		_, resp, err := websocket.DefaultDialer.Dial(oldWSURL, http.Header{"Origin": {controller.URL}})
		require.Error(t, err)
		require.NotNil(t, resp)
		assert.Equal(t, http.StatusForbidden, resp.StatusCode)
		body, readErr := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		require.NoError(t, readErr)
		assert.Contains(t, string(body), "40310")

		// Write token against upgraded child succeeds and relays normal log lines.
		upgradedWSURL := "ws" + strings.TrimPrefix(controller.URL, "http") +
			"/api/nginx_log?token=" + encodeToken(state.writeToken) + "&x_node_id=" + strconv.FormatUint(upgradedNode.ID, 10)
		conn, resp, err := websocket.DefaultDialer.Dial(upgradedWSURL, http.Header{"Origin": {controller.URL}})
		require.NoError(t, err)
		require.NotNil(t, resp)
		assert.Empty(t, resp.Header.Get(dataFilesWithheldHeader))
		_, msg, err := conn.ReadMessage()
		require.NoError(t, err)
		assert.Contains(t, string(msg), "GET / HTTP/1.1")
		_ = conn.Close()
		assert.Contains(t, upgradedWSQuery, proxyServiceTokenQuery+"=")

		// Interactive administrator against older child still connects and relays logs.
		adminWSURL := "ws" + strings.TrimPrefix(controller.URL, "http") +
			"/api/nginx_log?token=" + encodeToken(state.jwt) + "&x_node_id=" + strconv.FormatUint(oldNode.ID, 10)
		adminConn, _, err := websocket.DefaultDialer.Dial(adminWSURL, http.Header{"Origin": {controller.URL}})
		require.NoError(t, err)
		_, adminMsg, err := adminConn.ReadMessage()
		require.NoError(t, err)
		assert.Contains(t, string(adminMsg), "GET /old HTTP/1.1")
		_ = adminConn.Close()
	})
}
