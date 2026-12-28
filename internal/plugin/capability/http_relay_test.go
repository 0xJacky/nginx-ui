package capability

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/cache"
	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/internal/middleware"
	"github.com/0xJacky/Nginx-UI/internal/nodeauth"
	"github.com/0xJacky/Nginx-UI/internal/plugin/protocol"
	"github.com/0xJacky/Nginx-UI/internal/testdb"
	internaluser "github.com/0xJacky/Nginx-UI/internal/user"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"
	"github.com/uozi-tech/cosy/logger"
	cosysettings "github.com/uozi-tech/cosy/settings"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// relayCredentialID names the key a paired controller signs with.
const relayCredentialID = "33333333-3333-4333-8333-333333333333"

// relayFixture is a controller and a child node that both run the http route
// in front of identityPlugin.
type relayFixture struct {
	controller, child *httptest.Server
	nodeID            uint64
	db                *gorm.DB
	tokens            map[string]string
	childCalls        atomic.Int32
}

// mountPluginHTTP mounts the chain of api/plugin.InitHTTPRouter.
func mountPluginHTTP(host HTTPHost) *httptest.Server {
	engine := gin.New()
	engine.Group("/api").Any("/plugins/:id/http/*path",
		middleware.ForWebSocketUpgrade(middleware.AuthRequiredWS(), middleware.AuthRequired()),
		middleware.ForWebSocketUpgrade(middleware.RequireWebSocketOrigin(), func(c *gin.Context) { c.Next() }),
		middleware.ForWebSocketUpgrade(middleware.ProxyWs(), middleware.Proxy()),
		NewHTTPHandler(host),
	)
	return httptest.NewServer(engine)
}

// identityPlugin follows docs/plugin/http.md: it checks the secret and serves
// /private to signed in people only. It counts the requests it receives.
func identityPlugin(where string, calls *atomic.Int32) http.HandlerFunc {
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	return func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		id, name := r.Header.Get("Nginx-UI-User-ID"), r.Header.Get("Nginx-UI-User")
		if r.Header.Get("Nginx-UI-Plugin-Secret") != "test-secret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if middleware.IsWebSocketUpgrade(r) {
			conn, err := upgrader.Upgrade(w, r, nil)
			if err != nil {
				return
			}
			defer conn.Close()
			_ = conn.WriteMessage(websocket.TextMessage, []byte(where+" id="+id+" name="+name))
			return
		}
		if strings.HasPrefix(r.URL.Path, "/private") && id == "" {
			w.WriteHeader(http.StatusTeapot)
			return
		}
		_, _ = io.WriteString(w, where+" id="+id+" name="+name)
	}
}

func setupRelay(t *testing.T, authMethod string) *relayFixture {
	t.Helper()
	logger.Init("fatal")
	cache.InitInMemoryCache()
	oldCrypto, oldInstance, oldSecret, oldJWT := settings.CryptoSettings.Secret, settings.NodeSettings.InstanceID, settings.NodeSettings.Secret, cosysettings.AppSettings.JwtSecret
	settings.CryptoSettings.Secret = "plugin-relay-root"
	settings.NodeSettings.InstanceID = "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
	settings.NodeSettings.Secret = "plugin-relay-child-secret"
	cosysettings.AppSettings.JwtSecret = "plugin-relay-jwt"
	t.Cleanup(func() {
		settings.CryptoSettings.Secret, settings.NodeSettings.InstanceID, settings.NodeSettings.Secret, cosysettings.AppSettings.JwtSecret = oldCrypto, oldInstance, oldSecret, oldJWT
		model.Use(nil)
	})
	db, err := gorm.Open(sqlite.Open(testdb.DSN(t)), &gorm.Config{Logger: gormlogger.Default.LogMode(gormlogger.Silent)})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.Node{}, &model.NodeCredential{}, &model.NodeControllerCredential{}, &model.User{}, &model.Passkey{}, &model.AuthToken{}, &model.MCPServiceToken{}))
	model.Use(db)
	query.SetDefault(db)

	f := &relayFixture{db: db, tokens: map[string]string{}}
	users := []*model.User{
		{Name: "init-admin", Status: true, Role: model.UserRoleAdmin},
		{Name: "second-admin", Status: true, Role: model.UserRoleAdmin},
		{Name: "viewer", Status: true, Role: model.UserRoleReadOnly},
	}
	for _, u := range users {
		require.NoError(t, db.Create(u).Error)
		id := u.ID
		internaluser.InvalidateUserCache(id)
		t.Cleanup(func() { internaluser.InvalidateUserCache(id) })
		payload, err := internaluser.GenerateJWT(u)
		require.NoError(t, err)
		f.tokens[u.Name] = payload.Token
	}
	token := func(name string, owner uint64, scopes ...string) {
		_, raw, err := internalmcp.CreateServiceToken(name, scopes, nil, owner)
		require.NoError(t, err)
		f.tokens[name] = raw
	}
	token("api:read", 2, model.APITokenScopeRead)
	token("api:write", 2, model.APITokenScopeWrite)

	host := func(where string, calls *atomic.Int32) HTTPHost {
		dir := socketTempDir(t)
		startUnixHTTPServer(t, dir, identityPlugin(where, calls))
		return &fakeHTTPHost{info: enabledInfo(), manifest: httpManifest("unix"), dataDir: dir}
	}
	f.child = mountPluginHTTP(host("child", &f.childCalls))
	t.Cleanup(f.child.Close)
	f.controller = mountPluginHTTP(host("controller", new(atomic.Int32)))
	t.Cleanup(f.controller.Close)

	node := &model.Node{Name: "child", URL: f.child.URL, Enabled: true, AuthMethod: authMethod, CredentialStatus: model.NodeCredentialStatusActive}
	require.NoError(t, db.Create(node).Error)
	f.nodeID = node.ID
	if authMethod == model.NodeAuthMethodLegacy {
		encrypted, err := nodeauth.EncryptPrivateCredential(nodeauth.LegacyCredentialPurpose(node.ID), []byte(settings.NodeSettings.Secret))
		require.NoError(t, err)
		require.NoError(t, db.Model(node).Update("encrypted_legacy_secret", encrypted).Error)
		return f
	}
	public, private, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	encrypted, err := nodeauth.EncryptPrivateCredential(nodeauth.SigningCredentialPurpose(relayCredentialID), private)
	require.NoError(t, err)
	require.NoError(t, db.Create(&model.NodeCredential{NodeID: node.ID, CredentialID: relayCredentialID, TargetInstanceID: settings.NodeSettings.InstanceID, PublicKey: public, EncryptedPrivateKey: encrypted, Status: model.NodeCredentialStatusActive}).Error)
	require.NoError(t, db.Create(&model.NodeControllerCredential{CredentialID: relayCredentialID, ControllerInstanceID: "11111111-1111-4111-8111-111111111111", PublicKey: public, Status: model.NodeCredentialStatusActive}).Error)
	return f
}

func (f *relayFixture) do(t *testing.T, server *httptest.Server, method, path, caller string, relay bool) (int, string) {
	t.Helper()
	request, err := http.NewRequest(method, server.URL+"/api/plugins/official.http/http"+path, nil)
	require.NoError(t, err)
	request.Header.Set("Nginx-UI-User-ID", "99")
	request.Header.Set("Nginx-UI-User", "sent by the client")
	request.Header.Set("Authorization", "Bearer "+f.tokens[caller])
	if relay {
		request.Header.Set("X-Node-ID", strconv.FormatUint(f.nodeID, 10))
	}
	response, err := http.DefaultClient.Do(request)
	require.NoError(t, err)
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	return response.StatusCode, strings.TrimSpace(string(body))
}

func (f *relayFixture) dial(caller, origin string, relay bool) (int, string) {
	target := "ws" + strings.TrimPrefix(f.controller.URL, "http") + "/api/plugins/official.http/http/ws"
	if relay {
		target += "?x_node_id=" + strconv.FormatUint(f.nodeID, 10)
	}
	header := http.Header{"Authorization": {"Bearer " + f.tokens[caller]}}
	if origin != "" {
		header.Set("Origin", origin)
	}
	return dialPlugin(target, header)
}

// dialPlugin opens a WebSocket and returns the status of the handshake with
// the first message, or with the body of a refusal.
func dialPlugin(target string, header http.Header) (int, string) {
	conn, response, err := websocket.DefaultDialer.Dial(target, header)
	if err != nil {
		if response != nil {
			body, _ := io.ReadAll(response.Body)
			return response.StatusCode, string(body)
		}
		return 0, err.Error()
	}
	defer conn.Close()
	_, message, err := conn.ReadMessage()
	if err != nil {
		return response.StatusCode, err.Error()
	}
	return response.StatusCode, string(message)
}

const relayedServiceTokenCode = `"code":40306`

// A plugin sees who calls it on its own node. A request relayed from another
// node carries the initial user of the child, whichever administrator made it,
// and a service token is not relayed to a plugin.
func TestPluginHTTPCallerIdentity(t *testing.T) {
	for _, auth := range []string{model.NodeAuthMethodPaired, model.NodeAuthMethodLegacy} {
		t.Run(auth, func(t *testing.T) {
			f := setupRelay(t, auth)
			for _, method := range []string{http.MethodGet, http.MethodPost} {
				for caller, direct := range map[string]string{
					"init-admin":   "child id=1 name=init-admin",
					"second-admin": "child id=2 name=second-admin",
				} {
					status, body := f.do(t, f.child, method, "/private", caller, false)
					require.Equal(t, http.StatusOK, status, body)
					require.Equal(t, direct, body)
					status, body = f.do(t, f.controller, method, "/private", caller, true)
					require.Equal(t, http.StatusOK, status, body)
					require.Equal(t, "child id=1 name=init-admin", body)
				}
				for _, caller := range []string{"api:read", "api:write"} {
					if caller == "api:read" && method == http.MethodPost {
						continue
					}
					status, body := f.do(t, f.child, method, "/open", caller, false)
					require.Equal(t, http.StatusOK, status, body)
					require.Equal(t, "child id= name=", body)
					status, _ = f.do(t, f.child, method, "/private", caller, false)
					require.Equal(t, http.StatusTeapot, status)

					calls := f.childCalls.Load()
					for _, path := range []string{"/open", "/private"} {
						status, body = f.do(t, f.controller, method, path, caller, true)
						require.Equal(t, http.StatusForbidden, status, body)
						require.Contains(t, body, relayedServiceTokenCode)
					}
					require.Equal(t, calls, f.childCalls.Load(), "the plugin on the child was called")
				}
				status, _ := f.do(t, f.controller, method, "/open", "viewer", true)
				require.Equal(t, http.StatusForbidden, status)
			}
		})
	}
}

// The rpc variant carries the identity in params.user.
func TestPluginHTTPCallerIdentityRPC(t *testing.T) {
	f := setupRelay(t, model.NodeAuthMethodPaired)
	var seen []protocol.HTTPUser
	rpcHost := &fakeHTTPHost{info: enabledInfo(), manifest: httpManifest("rpc"), caller: handlerCaller(func(_ string, params json.RawMessage) (any, error) {
		var p protocol.HTTPHandleParams
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, err
		}
		seen = append(seen, p.User)
		return protocol.HTTPHandleResult{Status: http.StatusOK}, nil
	})}
	child := mountPluginHTTP(rpcHost)
	defer child.Close()
	require.NoError(t, f.db.Model(&model.Node{}).Where("id = ?", f.nodeID).Update("url", child.URL).Error)

	for _, caller := range []string{"second-admin", "api:read"} {
		status, body := f.do(t, child, http.MethodGet, "/x", caller, false)
		require.Equal(t, http.StatusOK, status, body)
	}
	status, body := f.do(t, f.controller, http.MethodGet, "/x", "second-admin", true)
	require.Equal(t, http.StatusOK, status, body)
	status, body = f.do(t, f.controller, http.MethodGet, "/x", "api:read", true)
	require.Equal(t, http.StatusForbidden, status, body)
	require.Contains(t, body, relayedServiceTokenCode)
	require.Equal(t, []protocol.HTTPUser{{ID: "2", Name: "second-admin"}, {}, {ID: "1", Name: "init-admin"}}, seen)
}

// A WebSocket follows the same rules. The browser sends the origin of the
// controller, which is not the origin of the child.
func TestPluginWebSocketCallerIdentity(t *testing.T) {
	for _, auth := range []string{model.NodeAuthMethodPaired, model.NodeAuthMethodLegacy} {
		t.Run(auth, func(t *testing.T) {
			f := setupRelay(t, auth)

			status, body := f.dial("api:write", f.controller.URL, false)
			require.Equal(t, http.StatusSwitchingProtocols, status, body)
			require.Equal(t, "controller id= name=", body)

			for _, caller := range []string{"init-admin", "second-admin"} {
				status, body = f.dial(caller, f.controller.URL, true)
				require.Equal(t, http.StatusSwitchingProtocols, status, body)
				require.Equal(t, "child id=1 name=init-admin", body)
			}

			calls := f.childCalls.Load()
			status, body = f.dial("api:write", f.controller.URL, true)
			require.Equal(t, http.StatusForbidden, status, body)
			require.Contains(t, body, relayedServiceTokenCode)
			// The controller checks the origin before it relays the upgrade.
			for _, origin := range []string{"https://foreign.example", f.child.URL, "null", ""} {
				status, body = f.dial("init-admin", origin, true)
				require.Equal(t, http.StatusForbidden, status, "origin %q: %s", origin, body)
			}
			require.Equal(t, calls, f.childCalls.Load(), "the upgrade reached the plugin on the child")
		})
	}
}

// Only a node that proved its identity may send the origin of another host.
// Any other client connects from the origin of the node itself, and failed
// node credentials are refused whatever else the request carries.
func TestPluginWebSocketOriginOnTheNode(t *testing.T) {
	f := setupRelay(t, model.NodeAuthMethodPaired)
	const path = "/api/plugins/official.http/http/ws"
	const foreign = "https://foreign.example"

	_, unknownKey, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	unknownSignature := func(t *testing.T, header http.Header) {
		request, err := http.NewRequest(http.MethodGet, f.child.URL+path, nil)
		require.NoError(t, err)
		require.NoError(t, nodeauth.SignRequestWithKey(request, relayCredentialID, settings.NodeSettings.InstanceID, unknownKey, time.Now()))
		maps.Copy(header, request.Header)
	}
	person := func(caller string) func(*testing.T, http.Header) {
		return func(_ *testing.T, header http.Header) { header.Set("Authorization", "Bearer "+f.tokens[caller]) }
	}
	secret := func(value string) func(*testing.T, http.Header) {
		return func(_ *testing.T, header http.Header) { header.Set("X-Node-Secret", value) }
	}
	type credentials = []func(*testing.T, http.Header)

	for _, tc := range []struct {
		name, origin string
		credentials  credentials
		want         int
	}{
		{"person from the node itself", f.child.URL, credentials{person("init-admin")}, http.StatusSwitchingProtocols},
		{"person from a foreign origin", foreign, credentials{person("init-admin")}, http.StatusForbidden},
		{"person without an origin", "", credentials{person("init-admin")}, http.StatusForbidden},
		{"service token from a foreign origin", foreign, credentials{person("api:write")}, http.StatusForbidden},
		{"nobody from a foreign origin", foreign, nil, http.StatusForbidden},
		{"node secret from a foreign origin", foreign, credentials{secret(settings.NodeSettings.Secret)}, http.StatusSwitchingProtocols},
		{"wrong node secret", foreign, credentials{secret("wrong")}, http.StatusForbidden},
		{"wrong node secret with a person", foreign, credentials{secret("wrong"), person("init-admin")}, http.StatusForbidden},
		{"wrong node secret with a person from the node itself", f.child.URL, credentials{secret("wrong"), person("init-admin")}, http.StatusForbidden},
		{"empty node secret with a person", foreign, credentials{secret(""), person("init-admin")}, http.StatusForbidden},
		{"unknown signature", foreign, credentials{unknownSignature}, http.StatusForbidden},
		{"unknown signature with a person", foreign, credentials{unknownSignature, person("init-admin")}, http.StatusForbidden},
		{"unknown signature with the node secret", foreign, credentials{unknownSignature, secret(settings.NodeSettings.Secret)}, http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			header := http.Header{}
			if tc.origin != "" {
				header.Set("Origin", tc.origin)
			}
			for _, add := range tc.credentials {
				add(t, header)
			}
			calls := f.childCalls.Load()
			status, body := dialPlugin("ws"+strings.TrimPrefix(f.child.URL, "http")+path, header)
			require.Equal(t, tc.want, status, body)
			if tc.want != http.StatusSwitchingProtocols {
				require.Equal(t, calls, f.childCalls.Load(), "the upgrade reached the plugin")
			}
		})
	}
}
