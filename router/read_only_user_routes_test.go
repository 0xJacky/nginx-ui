//go:build unembed

package router

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/internal/middleware"
	internaluser "github.com/0xJacky/Nginx-UI/internal/user"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uozi-tech/cosy"
	cosyModel "github.com/uozi-tech/cosy/model"
	cosyRouter "github.com/uozi-tech/cosy/router"
)

// publicRoutes answer without a login: sign-in itself, the installation, which
// has its own secret, and static files. A route that is added here must not
// show or change anything of the instance.
var publicRoutes = []string{
	"GET /healthz",
	"GET /pages/maintenance",
	"GET /pages/maintenance/meta",
	"GET /plugins/:id/pages/*filepath",
	"GET /plugins/:id/webapp/*filepath",
	"GET /api/begin_passkey_login",
	"GET /api/casdoor_uri",
	"POST /api/casdoor_callback",
	"POST /api/crypto/public_key",
	"POST /api/finish_passkey_login",
	"POST /api/finish_passkey_pre_auth",
	"GET /api/icp_settings",
	"GET /api/install",
	"POST /api/login",
	"DELETE /api/logout",
	"GET /api/mfa/pre_auth/status",
	"POST /api/mfa/pre_auth/otp",
	"POST /api/mfa/pre_auth/passkey/begin",
	"POST /api/mfa/pre_auth/passkey/finish",
	"POST /api/mfa/pre_auth/totp/begin",
	"POST /api/mfa/pre_auth/totp/finish",
	"GET /api/nginx_log/geo/boundary/:filename",
	"GET /api/oidc_callback",
	"POST /api/oidc_callback",
	"GET /api/oidc_uri",
	"GET /api/passkeys/config",
	"GET /api/setup/self_check",
	"GET /api/setup/self_check/timeout",
	"GET /api/setup/self_check/websocket",
	"POST /api/setup/self_check/:name/fix",
	"POST /api/setup/install",
	"POST /api/setup/restore",
	"GET /api/translation/:code",
}

// actingReads are the GET routes that act on something. A read-only user may
// not reach them, and a service token needs the write scope for them.
var actingReads = []string{
	"GET /api/backup",
	"GET /api/certs/:id/revoke",
	"GET /api/domain/:name/cert",
	"GET /api/geolite/download",
	"GET /api/llm_messages",
	"GET /api/nodes/:id/domain/:name/cert",
	"GET /api/sites/:name/https",
	"GET /api/system/restart",
	"GET /api/upgrade/perform",
}

// refusedReads are the other GET routes a read-only user may not reach. Every
// GET route that is in neither list has to be listed as readable in the
// middleware package. This list says nothing about service tokens: a route
// that acts on something belongs in actingReads.
var refusedReads = []string{
	// It prepares a change a read-only user may not make.
	"GET /api/certs/:id/replace_targets",
	// They reveal credentials or are part of setting them up.
	"GET /api/acme_users/:id/eab",
	"GET /api/host/setup/preview",
	"GET /api/host/setup/publickey",
	"GET /api/host/setup/ssh-targets",
	"GET /api/node/credentials",
	"GET /api/nodes/:id/credentials",
	"GET /api/nodes/:id/secret",
	"GET /api/settings/protected",
	// They browse backup storage with its stored credentials.
	"GET /api/auto_backup/:id/stored",
	// The AI assistant.
	"GET /api/code_completion",
	"GET /api/llm/chat_models",
	"GET /api/llm_sessions",
	"GET /api/llm_sessions/:session_id",
	// A shell on the host.
	"GET /api/pty",
	// Older log lines.
	"GET /api/nginx_log/entries",
	// Older requests as they came in, like older log lines.
	"GET /api/inspect/events",
	"GET /api/inspect/export",
	"GET /api/inspect/events/:id",
	"GET /api/inspect/findings",
	"GET /api/inspect/live",
	// A plugin may write anything to its log, credentials included.
	"GET /api/plugins/:id/logs",
	// The host cannot tell what a plugin does on a request.
	"GET /api/plugins/:id/http/*path",
}

// mcpRoutes decide by the called tool, see TestReadOnlyUserMCP.
var mcpRoutes = []string{"/mcp", "/mcp_message"}

type roleTestCredentials struct {
	reader, readerToken string
	readerUser          *model.User
}

// readOnlyRouteCredentials builds the production router with a read-only user.
// The user has a second factor, so if a route were not refused in time, the
// guard of the sensitive ones would still keep the handler from running.
func readOnlyRouteCredentials(t *testing.T) roleTestCredentials {
	t.Helper()
	debugRouteCredentials(t)

	reader := &model.User{Name: "reader", Status: true, Role: model.UserRoleReadOnly, OTPSecret: []byte("enrolled")}
	require.NoError(t, model.UseDB().Create(reader).Error)
	session, err := internaluser.GenerateJWT(reader)
	require.NoError(t, err)
	_, token, err := internalmcp.CreateServiceToken("by reader",
		[]string{model.APITokenScopeRead, model.MCPTokenScopeRead}, nil, reader.ID)
	require.NoError(t, err)
	return roleTestCredentials{reader: session.Token, readerToken: token, readerUser: reader}
}

// requestPath fills the parameters of a route.
func requestPath(route string) string {
	segments := strings.Split(route, "/")
	for i, segment := range segments {
		if strings.HasPrefix(segment, ":") || strings.HasPrefix(segment, "*") {
			segments[i] = "1"
		}
	}
	return strings.Join(segments, "/")
}

func serveWithNode(method, target, credential, node string) *hijackableRecorder {
	request := httptest.NewRequest(method, target, nil)
	if credential != "" {
		request.Header.Set("Authorization", "Bearer "+credential)
	}
	if node != "" {
		request.Header.Set("X-Node-ID", node)
	}
	return serveRequest(request)
}

func asSet(lists ...[]string) map[string]bool {
	set := map[string]bool{}
	for _, list := range lists {
		for _, entry := range list {
			set[entry] = true
		}
	}
	return set
}

// TestReadOnlyUserRoutes walks every route of the production router. A route
// is either public, listed as reachable for a read-only user, or refused to
// one, whether it is a session, a token the user created, or a request for
// another node. A new GET route fails here until somebody decides about it.
func TestReadOnlyUserRoutes(t *testing.T) {
	credentials := readOnlyRouteCredentials(t)
	readable, own := middleware.ReadOnlyUserRoutes()
	public, refused, mcp := asSet(publicRoutes), asSet(actingReads, refusedReads), asSet(mcpRoutes)

	registered := map[string]bool{}
	for _, route := range cosyRouter.GetEngine().Routes() {
		name := route.Method + " " + route.Path
		registered[name] = true
		_, isReadable := readable[name]
		_, isOwn := own[name]
		path := requestPath(route.Path)

		if public[name] {
			assert.False(t, isReadable || isOwn, "%s is public and also listed for read-only users", name)
			continue
		}
		if mcp[route.Path] {
			continue
		}

		assert.Equal(t, http.StatusForbidden, serveWithNode(route.Method, path, "", "").Code,
			"%s answers without a login; add it to publicRoutes only if that is intended", name)

		if isReadable {
			assert.Equal(t, http.MethodGet, route.Method, "%s cannot be a read", name)
			assert.False(t, refused[name], "%s is listed as readable and as refused", name)
			continue
		}
		if route.Method == http.MethodGet && !isOwn {
			assert.True(t, refused[name],
				"decide whether read-only users may read %s: list it in readOnlyUserRoutes, in actingReads or in refusedReads", name)
		}

		requireRefused := func(kind, credential, node string) {
			response := serveWithNode(route.Method, path, credential, node)
			assert.Equal(t, http.StatusForbidden, response.Code, "%s reached %s: %s", kind, name, response.Body)
			if credential == credentials.reader {
				assert.Contains(t, response.Body.String(), `"code":40305`, "%s %s", kind, name)
			}
		}
		if isOwn && !strings.HasPrefix(route.Path, "/api/service_tokens") && !strings.HasPrefix(route.Path, "/api/mcp/tokens") {
			// Not behind Proxy: the web UI sends the selected node with every
			// request, and these are answered here all the same.
			response := serveWithNode(route.Method, path, credentials.reader, "7")
			assert.NotContains(t, response.Body.String(), `"code":40305`, name)
			assert.NotEqual(t, http.StatusServiceUnavailable, response.Code, "%s was forwarded", name)
		} else {
			requireRefused("a read-only user on another node", credentials.reader, "7")
		}
		requireRefused("a token of a read-only user", credentials.readerToken, "")
		if !isOwn {
			requireRefused("a read-only user", credentials.reader, "")
		}
	}

	for name := range readable {
		assert.True(t, registered[name], "readable route %s is not registered", name)
	}
	for name := range own {
		assert.True(t, registered[name], "own route %s is not registered", name)
	}
	for name := range asSet(publicRoutes, actingReads, refusedReads) {
		assert.True(t, registered[name], "%s is not registered", name)
	}
}

// Older log lines need the write scope, whoever created the token and whichever
// node the request selects.
func TestLogEntriesNeedWriteScope(t *testing.T) {
	readOnlyRouteCredentials(t)
	admin := &model.User{Name: "second admin", Status: true, Role: model.UserRoleAdmin}
	require.NoError(t, model.UseDB().Create(admin).Error)
	for scope, refused := range map[string]bool{model.APITokenScopeRead: true, model.APITokenScopeWrite: false} {
		_, token, err := internalmcp.CreateServiceToken(scope, []string{scope}, nil, admin.ID)
		require.NoError(t, err)
		for _, node := range []string{"", "7"} {
			response := serveWithNode(http.MethodGet, "/api/nginx_log/entries", token, node)
			assert.Equal(t, refused, response.Code == http.StatusForbidden, "%s on node %q: %d", scope, node, response.Code)
		}
	}
}

// The logs of a plugin are for administrators and tokens with the write scope,
// whichever node the request selects. The plugin and node 7 do not exist, so
// a request that is let through ends there.
func TestPluginLogsNeedWriteAccess(t *testing.T) {
	credentials := readOnlyRouteCredentials(t)
	admin := &model.User{Name: "second admin", Status: true, Role: model.UserRoleAdmin}
	require.NoError(t, model.UseDB().Create(admin).Error)
	session, err := internaluser.GenerateJWT(admin)
	require.NoError(t, err)
	token := func(scopes ...string) string {
		_, secret, err := internalmcp.CreateServiceToken("plugin logs", scopes, nil, admin.ID)
		require.NoError(t, err)
		return secret
	}
	for _, caller := range []struct {
		name, credential string
		refused          bool
	}{
		{"administrator", session.Token, false},
		{"api:write token", token(model.APITokenScopeWrite), false},
		{"read-only user", credentials.reader, true},
		{"api:read token", token(model.APITokenScopeRead), true},
		{"api:read token with MCP scopes", token(model.APITokenScopeRead, model.MCPTokenScopeRead, model.MCPTokenScopeWrite), true},
		{"token of a read-only user", credentials.readerToken, true},
	} {
		for _, node := range []string{"", "7"} {
			response := serveWithNode(http.MethodGet, "/api/plugins/com.example.plugin/logs?lines=5", caller.credential, node)
			switch {
			case caller.refused:
				assert.Equal(t, http.StatusForbidden, response.Code, "%s on node %q: %s", caller.name, node, response.Body)
			case node == "":
				assert.Contains(t, response.Body.String(), "plugin not found", caller.name)
			default:
				assert.Equal(t, http.StatusServiceUnavailable, response.Code, "%s on node %q: %s", caller.name, node, response.Body)
			}
		}
	}
}

// A WebSocket handshake authenticates through the query string and through
// another middleware than the other requests.
func TestReadOnlyUserWebSockets(t *testing.T) {
	credentials := readOnlyRouteCredentials(t)
	shortToken, err := internaluser.GenerateShortTokenForSession(credentials.readerUser.ID, credentials.reader, testBrowserCookie, "")
	require.NoError(t, err)

	for _, target := range []string{
		"/api/pty", "/api/code_completion", "/api/upgrade/perform", "/api/domain/a/cert", "/api/nodes/1/domain/a/cert",
		"/api/sites/a/https", "/api/certs/1/revoke", "/api/geolite/download", "/api/plugins/com.example.plugin/http/events",
	} {
		response := serveRequest(newWebSocketUpgradeRequest(target+"?token="+shortToken, "http://example.com"))
		assert.Equal(t, http.StatusForbidden, response.Code, target)
		assert.Contains(t, response.Body.String(), `"code":40305`, target)
	}
}

// The user sees what a token with the api:read scope sees.
func TestReadOnlyUserGetsRedactedAnswers(t *testing.T) {
	credentials := readOnlyRouteCredentials(t)
	// The handler uses the database of cosy.
	cosyModel.ClearCollection()
	t.Cleanup(cosyModel.ClearCollection)
	cosy.RegisterModels(model.ExternalNotify{})
	db := model.UseDB()
	cosy.InitDB(db.Dialector)
	require.NoError(t, db.AutoMigrate(&model.ExternalNotify{}))
	require.NoError(t, db.Create(&model.ExternalNotify{Type: "bark", Config: map[string]string{"device_key": "stored-secret"}}).Error)

	admin := &model.User{Name: "second admin", Status: true, Role: model.UserRoleAdmin}
	require.NoError(t, db.Create(admin).Error)
	adminSession, err := internaluser.GenerateJWT(admin)
	require.NoError(t, err)

	full := serveAuthenticated(http.MethodGet, "/api/external_notifies/1", adminSession.Token)
	require.Equal(t, http.StatusOK, full.Code, full.Body.String())
	assert.Contains(t, full.Body.String(), "stored-secret")

	redacted := serveAuthenticated(http.MethodGet, "/api/external_notifies/1", credentials.reader)
	require.Equal(t, http.StatusOK, redacted.Code, redacted.Body.String())
	assert.NotContains(t, redacted.Body.String(), "stored-secret")
	assert.Contains(t, redacted.Body.String(), settings.RedactedSensitiveValue)
}

// A role change applies to the next request of a session that is open.
func TestRoleChangeAppliesToOpenSession(t *testing.T) {
	credentials := readOnlyRouteCredentials(t)
	db := model.UseDB()
	// An empty body ends in an error of the handler, which only an
	// administrator gets to see.
	status := func() int {
		return serveAuthenticated(http.MethodPost, "/api/ngx/tokenize_config", credentials.reader).Code
	}

	assert.Equal(t, http.StatusForbidden, status())
	require.NoError(t, db.Model(&model.User{}).Where("name = ?", "reader").Update("role", model.UserRoleAdmin).Error)
	assert.NotEqual(t, http.StatusForbidden, status())
	require.NoError(t, db.Model(&model.User{}).Where("name = ?", "reader").Update("role", model.UserRoleReadOnly).Error)
	assert.Equal(t, http.StatusForbidden, status())
	// Fail closed for a value no version knows.
	require.NoError(t, db.Model(&model.User{}).Where("name = ?", "reader").Update("role", "owner").Error)
	assert.Equal(t, http.StatusForbidden, status())
}

func TestReadOnlyUserMCP(t *testing.T) {
	credentials := readOnlyRouteCredentials(t)
	call := func(credential, tool string) *hijackableRecorder {
		request := httptest.NewRequest(http.MethodPost, "/mcp",
			strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"`+tool+`","arguments":{}}}`))
		request.Header.Set("Authorization", "Bearer "+credential)
		request.Header.Set("Content-Type", "application/json")
		return serveRequest(request)
	}

	for name, credential := range map[string]string{"session": credentials.reader, "token": credentials.readerToken} {
		for _, tool := range []string{"nginx_config_add", "nginx_config_modify", "reload_nginx", "restart_nginx", "some_plugin_tool"} {
			assert.Equal(t, http.StatusForbidden, call(credential, tool).Code, "%s %s", name, tool)
		}
		assert.NotEqual(t, http.StatusForbidden, call(credential, "nginx_config_base_path").Code, name)
	}
}

// A read-only user manages the tokens they created and no others.
func TestReadOnlyUserManagesOwnTokens(t *testing.T) {
	credentials := readOnlyRouteCredentials(t)
	// Without a second factor, so the requests reach the handlers.
	require.NoError(t, model.UseDB().Model(&model.User{}).Where("id = ?", credentials.readerUser.ID).Update("otp_secret", nil).Error)
	internaluser.InvalidateUserCache(credentials.readerUser.ID)
	var foreign, own model.MCPServiceToken
	require.NoError(t, model.UseDB().Where("creator_id = 1").First(&foreign).Error)
	require.NoError(t, model.UseDB().Where("creator_id = ?", credentials.readerUser.ID).First(&own).Error)

	send := func(method, target, body string) *hijackableRecorder {
		request := httptest.NewRequest(method, target, strings.NewReader(body))
		request.Header.Set("Authorization", "Bearer "+credentials.reader)
		request.Header.Set("Content-Type", "application/json")
		return serveRequest(request)
	}

	list := send(http.MethodGet, "/api/service_tokens", "")
	require.Equal(t, http.StatusOK, list.Code, list.Body.String())
	assert.Contains(t, list.Body.String(), own.PublicID)
	assert.NotContains(t, list.Body.String(), foreign.PublicID)

	assert.Equal(t, http.StatusNotFound, send(http.MethodPost, "/api/service_tokens/"+foreign.PublicID+"/rotate", "").Code)
	assert.Equal(t, http.StatusNotFound, send(http.MethodDelete, "/api/service_tokens/"+foreign.PublicID, "").Code)
	require.NoError(t, model.UseDB().First(&foreign, foreign.ID).Error)
	assert.Nil(t, foreign.RevokedAt)

	write := send(http.MethodPost, "/api/service_tokens", `{"name":"w","scopes":["api:write"]}`)
	assert.Equal(t, http.StatusBadRequest, write.Code, write.Body.String())
	read := send(http.MethodPost, "/api/service_tokens", `{"name":"r","scopes":["api:read"]}`)
	assert.Equal(t, http.StatusCreated, read.Code, read.Body.String())
	assert.Equal(t, http.StatusNoContent, send(http.MethodDelete, "/api/service_tokens/"+own.PublicID, "").Code)
}
