package plugin

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"aead.dev/minisign"
	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/internal/nodeauth"
	plugin "github.com/0xJacky/Nginx-UI/internal/plugin"
	"github.com/0xJacky/Nginx-UI/internal/plugin/protocol"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The callers the plugin routes tell apart.
const (
	callerAdmin = "administrator"
	callerWrite = "api:write token"
	callerMCP   = "mcp:write token"
	callerRead  = "api:read token"
	callerNode  = "node principal"
)

// principalEngine mounts the guarded plugin routes behind a stub that
// authenticates every request as caller. An administrator carries no
// principal: without a user, RequireSecureSession lets the request through,
// which stands in for an administrator who took the step-up.
func principalEngine(caller string) *gin.Engine {
	engine := gin.New()
	group := engine.Group("/api", func(c *gin.Context) {
		switch caller {
		case callerWrite:
			c.Set(internalmcp.ServiceTokenPrincipalKey, &internalmcp.ServiceTokenPrincipal{PublicID: "w", Scopes: []string{model.APITokenScopeWrite}})
		case callerMCP:
			// An MCP client token that also holds api:write, the only way a
			// token without it passes RequireSecureSession.
			c.Set(internalmcp.ServiceTokenPrincipalKey, &internalmcp.ServiceTokenPrincipal{PublicID: "m", Scopes: []string{model.MCPTokenScopeWrite, model.APITokenScopeWrite}})
		case callerRead:
			c.Set(internalmcp.ServiceTokenPrincipalKey, &internalmcp.ServiceTokenPrincipal{PublicID: "r", Scopes: []string{model.APITokenScopeRead}})
		case callerNode:
			c.Set(nodeauth.GinPrincipalKey, &nodeauth.Principal{CredentialID: "legacy", ControllerInstanceID: "legacy"})
		}
		c.Next()
	})
	InitRouter(group)
	InitSyncRouter(group)
	InitMarketplaceRouter(group)
	return engine
}

// uploadRequest builds a multipart install request for archive.
func uploadRequest(t *testing.T, archive string, fields map[string]string) *http.Request {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file", "package.tar.gz")
	require.NoError(t, err)
	content, err := os.ReadFile(archive)
	require.NoError(t, err)
	_, err = part.Write(content)
	require.NoError(t, err)
	for key, value := range fields {
		require.NoError(t, writer.WriteField(key, value))
	}
	require.NoError(t, writer.Close())
	req := httptest.NewRequest(http.MethodPost, "/api/plugins", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	return req
}

func serve(engine *gin.Engine, req *http.Request) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, req)
	return recorder
}

func jsonRequest(method, target, body string) *http.Request {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	return req
}

func decodeInfo(t *testing.T, recorder *httptest.ResponseRecorder) plugin.Info {
	t.Helper()
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	var info plugin.Info
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &info))
	return info
}

// productionPluginPolicy restores the default plugin settings, without the
// developer mode the package's TestMain turns on.
func productionPluginPolicy(t *testing.T) {
	t.Helper()
	previous := *settings.PluginSettings
	t.Cleanup(func() { *settings.PluginSettings = previous })
	settings.PluginSettings.DeveloperMode = false
	settings.PluginSettings.AllowCommunityPlugins = true
	settings.PluginSettings.AllowUploads = true
	settings.PluginSettings.TrustedPublicKeys = []string{}
}

// officialSigner makes a fresh key the official one for the test and returns
// its private half.
func officialSigner(t *testing.T) minisign.PrivateKey {
	t.Helper()
	public, private, err := minisign.GenerateKey(rand.Reader)
	require.NoError(t, err)
	encoded, err := public.MarshalText()
	require.NoError(t, err)
	t.Cleanup(plugin.SetOfficialKeysForTesting(string(encoded)))
	return private
}

func signedPackage(t *testing.T, manifest *protocol.Manifest, key minisign.PrivateKey) string {
	t.Helper()
	archive := buildTestPackage(t, manifest, map[string]string{"webapp/main.js": "/* test */"})
	require.NoError(t, plugin.SignPackage(archive, key))
	return archive
}

func installed(id string) bool {
	_, err := plugin.GetManager().Get(id)
	return err == nil
}

// A write service token that names its own key in author_public_key is
// refused before anything is installed: the key would make its package
// community trust and run on the host.
func TestServiceTokenCannotNameTheSigningKey(t *testing.T) {
	for _, caller := range []string{callerWrite, callerMCP} {
		t.Run(caller, func(t *testing.T) {
			setupManager(t)
			useUploadStore(t)
			productionPluginPolicy(t)
			archive, authorKey := buildSignedUploadPackage(t, "io.github.example.marker")

			recorder := serve(principalEngine(caller), uploadRequest(t, archive, map[string]string{
				"enable":            "true",
				"author_public_key": authorKey,
			}))
			require.Equal(t, http.StatusForbidden, recorder.Code, recorder.Body.String())
			assert.Contains(t, recorder.Body.String(), "55031")
			assert.False(t, installed("io.github.example.marker"))

			// Without the key the signer is unknown and the package unsigned.
			recorder = serve(principalEngine(caller), uploadRequest(t, archive, map[string]string{"enable": "true"}))
			require.NotEqual(t, http.StatusOK, recorder.Code, recorder.Body.String())
			assert.False(t, installed("io.github.example.marker"))
		})
	}

	// A read token never reaches the handler.
	setupManager(t)
	useUploadStore(t)
	productionPluginPolicy(t)
	archive, authorKey := buildSignedUploadPackage(t, "io.github.example.marker")
	recorder := serve(principalEngine(callerRead), uploadRequest(t, archive, map[string]string{"author_public_key": authorKey}))
	require.Equal(t, http.StatusForbidden, recorder.Code)
}

// Community trust is out of reach for a service token whichever key vouches
// for the package, and developer mode does not open unsigned packages to it.
func TestServiceTokenCannotInstallCommunityOrUnsignedPackages(t *testing.T) {
	setupManager(t)
	useUploadStore(t)
	productionPluginPolicy(t)

	archive, authorKey := buildSignedUploadPackage(t, "io.github.example.community")
	settings.PluginSettings.TrustedPublicKeys = []string{authorKey + " Example"}
	recorder := serve(principalEngine(callerWrite), uploadRequest(t, archive, map[string]string{"enable": "true"}))
	require.NotEqual(t, http.StatusOK, recorder.Code, recorder.Body.String())
	assert.Contains(t, recorder.Body.String(), "55030")
	assert.False(t, installed("io.github.example.community"))

	settings.PluginSettings.DeveloperMode = true
	unsigned := buildTestPackage(t, webappManifest("io.github.example.unsigned"), map[string]string{"webapp/main.js": "/* test */"})
	recorder = serve(principalEngine(callerWrite), uploadRequest(t, unsigned, map[string]string{"enable": "true"}))
	require.NotEqual(t, http.StatusOK, recorder.Code, recorder.Body.String())
	assert.Contains(t, recorder.Body.String(), "55030")
	assert.False(t, installed("io.github.example.unsigned"))

	// The administrator keeps both.
	info := decodeInfo(t, serve(principalEngine(callerAdmin), uploadRequest(t, archive, map[string]string{"enable": "true"})))
	assert.Equal(t, plugin.TrustCommunity, info.Trust)
	info = decodeInfo(t, serve(principalEngine(callerAdmin), uploadRequest(t, unsigned, map[string]string{"enable": "true"})))
	assert.Equal(t, plugin.TrustUnsigned, info.Trust)
}

// A service token installs and enables a package an official key signs, but
// a permission the plugin asks for waits for an administrator.
func TestServiceTokenInstallsOfficialPackagesWithoutApprovingPermissions(t *testing.T) {
	setupManager(t)
	useUploadStore(t)
	productionPluginPolicy(t)
	key := officialSigner(t)

	plain := signedPackage(t, webappManifest("io.github.example.plain"), key)
	info := decodeInfo(t, serve(principalEngine(callerWrite), uploadRequest(t, plain, map[string]string{"enable": "true"})))
	assert.Equal(t, plugin.TrustOfficial, info.Trust)
	assert.True(t, info.Enabled, "nothing to approve, so the token may turn it on")

	manifest := webappManifest("io.github.example.kv")
	manifest.Permissions = []string{protocol.PermissionKV}
	asking := signedPackage(t, manifest, key)
	info = decodeInfo(t, serve(principalEngine(callerWrite), uploadRequest(t, asking, map[string]string{"enable": "true"})))
	assert.Equal(t, plugin.TrustOfficial, info.Trust)
	assert.False(t, info.Enabled, "a first install by a token approves nothing")
	assert.Equal(t, plugin.StatusNeedsApproval, info.Status)

	enable := "/api/plugins/io.github.example.kv/enable"
	recorder := serve(principalEngine(callerWrite), jsonRequest(http.MethodPost, enable, `{}`))
	require.NotEqual(t, http.StatusOK, recorder.Code)
	assert.Contains(t, recorder.Body.String(), "55010")

	recorder = serve(principalEngine(callerWrite), jsonRequest(http.MethodPost, enable, `{"approve_permissions":true}`))
	require.Equal(t, http.StatusForbidden, recorder.Code, recorder.Body.String())
	assert.Contains(t, recorder.Body.String(), "55032")

	// A token cannot push a plugin that waits for approval to the nodes.
	recorder = serve(principalEngine(callerWrite), jsonRequest(http.MethodPost, "/api/plugins/io.github.example.kv/sync", `{}`))
	require.NotEqual(t, http.StatusOK, recorder.Code)
	assert.Contains(t, recorder.Body.String(), "55010")

	// The administrator approves it, after which the token may turn it off
	// and on again.
	info = decodeInfo(t, serve(principalEngine(callerAdmin), jsonRequest(http.MethodPost, enable, `{"approve_permissions":true}`)))
	assert.True(t, info.Enabled)
	decodeInfo(t, serve(principalEngine(callerWrite), jsonRequest(http.MethodPost, "/api/plugins/io.github.example.kv/disable", `{}`)))
	info = decodeInfo(t, serve(principalEngine(callerWrite), jsonRequest(http.MethodPost, enable, `{}`)))
	assert.True(t, info.Enabled)

	// An update that asks for more stays down until an administrator approves.
	manifest.Version = "1.2.4"
	manifest.Permissions = []string{protocol.PermissionKV, protocol.PermissionCron}
	upgrade := signedPackage(t, manifest, key)
	info = decodeInfo(t, serve(principalEngine(callerWrite), uploadRequest(t, upgrade, map[string]string{"enable": "true"})))
	assert.False(t, info.Enabled)
	assert.Equal(t, plugin.StatusNeedsApproval, info.Status)

	// Uninstalling stays open to the token.
	recorder = serve(principalEngine(callerWrite), httptest.NewRequest(http.MethodDelete, "/api/plugins/io.github.example.kv", nil))
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	assert.False(t, installed("io.github.example.kv"))
}

// Approving permissions through the marketplace install and update routes is
// refused to a token before anything is downloaded.
func TestServiceTokenCannotApproveThroughTheMarketplace(t *testing.T) {
	setupManager(t)
	engine := principalEngine(callerWrite)

	recorder := serve(engine, jsonRequest(http.MethodPost, "/api/plugins/marketplace/install",
		`{"id":"io.github.example.alpha","approve_permissions":true}`))
	require.Equal(t, http.StatusForbidden, recorder.Code, recorder.Body.String())
	assert.Contains(t, recorder.Body.String(), "55032")

	recorder = serve(engine, jsonRequest(http.MethodPost, "/api/plugins/io.github.example.alpha/update",
		`{"approve_permissions":true}`))
	require.Equal(t, http.StatusForbidden, recorder.Code, recorder.Body.String())
	assert.Contains(t, recorder.Body.String(), "55032")
}

// The catalogs decide which keys vouch for community packages, so a token
// cannot change or probe them. Node principals still can, for an
// administrator relaying through the controller.
func TestServiceTokenCannotChangeMarketplaceSources(t *testing.T) {
	setupManager(t)
	previous := settings.PluginSettings.MarketplaceSources
	t.Cleanup(func() { settings.PluginSettings.MarketplaceSources = previous })

	for _, caller := range []string{callerWrite, callerMCP} {
		for _, path := range []string{"/api/plugins/marketplace/sources", "/api/plugins/marketplace/sources/probe"} {
			recorder := serve(principalEngine(caller), jsonRequest(http.MethodPost, path,
				`{"sources":["https://catalog.example.com/index.json"],"url":"https://catalog.example.com/index.json"}`))
			require.Equal(t, http.StatusForbidden, recorder.Code, caller+" "+path)
		}
	}
	assert.Equal(t, previous, settings.PluginSettings.MarketplaceSources)
}

// A token cannot push a community plugin to the nodes, where it would be
// installed with the key it was trusted by, make it sync automatically, or
// turn it on.
// An official plugin it may push, and anyone may switch a plugin to manual.
func TestServiceTokenSyncAndEnableNeedAnOfficialOrPartnerSignature(t *testing.T) {
	setupSyncManager(t)
	useUploadStore(t)
	productionPluginPolicy(t)

	archive, authorKey := buildSignedUploadPackage(t, "io.github.example.community")
	decodeInfo(t, serve(principalEngine(callerAdmin), uploadRequest(t, archive, map[string]string{
		"enable":            "true",
		"author_public_key": authorKey,
	})))

	engine := principalEngine(callerWrite)
	recorder := serve(engine, jsonRequest(http.MethodPost, "/api/plugins/io.github.example.community/sync", `{}`))
	require.Equal(t, http.StatusForbidden, recorder.Code, recorder.Body.String())
	assert.Contains(t, recorder.Body.String(), "55030")

	recorder = serve(engine, jsonRequest(http.MethodPost, "/api/plugins/io.github.example.community/sync_policy", `{"sync_policy":"auto"}`))
	require.Equal(t, http.StatusForbidden, recorder.Code, recorder.Body.String())

	decodeInfo(t, serve(engine, jsonRequest(http.MethodPost, "/api/plugins/io.github.example.community/sync_policy", `{"sync_policy":"manual"}`)))

	// Nor turn it back on once an administrator turned it off.
	decodeInfo(t, serve(engine, jsonRequest(http.MethodPost, "/api/plugins/io.github.example.community/disable", `{}`)))
	recorder = serve(engine, jsonRequest(http.MethodPost, "/api/plugins/io.github.example.community/enable", `{}`))
	require.NotEqual(t, http.StatusOK, recorder.Code, recorder.Body.String())
	assert.Contains(t, recorder.Body.String(), "55030")

	// The administrator keeps all of it.
	decodeInfo(t, serve(principalEngine(callerAdmin), jsonRequest(http.MethodPost, "/api/plugins/io.github.example.community/enable", `{}`)))
	decodeInfo(t, serve(principalEngine(callerAdmin), jsonRequest(http.MethodPost, "/api/plugins/io.github.example.community/sync_policy", `{"sync_policy":"auto"}`)))

	key := officialSigner(t)
	decodeInfo(t, serve(engine, uploadRequest(t, signedPackage(t, webappManifest("io.github.example.official"), key), map[string]string{"enable": "true"})))
	info := decodeInfo(t, serve(engine, jsonRequest(http.MethodPost, "/api/plugins/io.github.example.official/sync_policy", `{"sync_policy":"auto"}`)))
	assert.Equal(t, model.PluginSyncPolicyAuto, info.SyncPolicy)
	recorder = serve(engine, jsonRequest(http.MethodPost, "/api/plugins/io.github.example.official/sync", `{}`))
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
}

// A controller pushes a community package with the key that signed it, and an
// administrator may name one too: neither is a service token.
func TestAuthorKeyStaysOpenToAdministratorsAndNodes(t *testing.T) {
	for _, caller := range []string{callerAdmin, callerNode} {
		t.Run(caller, func(t *testing.T) {
			setupManager(t)
			useUploadStore(t)
			productionPluginPolicy(t)

			manifest := webappManifest("io.github.example.pushed")
			manifest.Permissions = []string{protocol.PermissionKV}
			archive := buildTestPackage(t, manifest, map[string]string{"webapp/main.js": "/* test */"})
			public, private, err := minisign.GenerateKey(rand.Reader)
			require.NoError(t, err)
			require.NoError(t, plugin.SignPackage(archive, private))
			encoded, err := public.MarshalText()
			require.NoError(t, err)

			info := decodeInfo(t, serve(principalEngine(caller), uploadRequest(t, archive, map[string]string{
				"enable":            "true",
				"author_public_key": string(encoded),
			})))
			assert.Equal(t, plugin.TrustCommunity, info.Trust)
			assert.True(t, info.Enabled, "the first install approves the permissions as before")
		})
	}
}
