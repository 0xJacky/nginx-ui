//go:build unembed

package router

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/analytic"
	"github.com/0xJacky/Nginx-UI/internal/clustersync"
	"github.com/0xJacky/Nginx-UI/internal/kernel"
	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/internal/nodeauth"
	"github.com/0xJacky/Nginx-UI/internal/plugin"
	"github.com/0xJacky/Nginx-UI/internal/probe"
	"github.com/0xJacky/Nginx-UI/internal/upstream"
	internaluser "github.com/0xJacky/Nginx-UI/internal/user"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uozi-tech/cosy"
	cosyModel "github.com/uozi-tech/cosy/model"
	cosyRouter "github.com/uozi-tech/cosy/router"
)

const (
	statusTextMark  = "MARK-status"
	statusText      = `Get "https://u:` + statusTextMark + `@feed.example/list": EOF`
	statusTextShort = `https://feed.example`
	statusProbeKind = "plugin:status-text-test"
)

type statusTextProbe struct{}

func (statusTextProbe) ProbeKinds() []probe.Kind { return []probe.Kind{{Kind: statusProbeKind}} }

func (statusTextProbe) Probe(context.Context, string, probe.Request) (probe.Outcome, error) {
	return probe.Outcome{Status: probe.Down, Message: statusText}, nil
}

func createStatusTextNode(t *testing.T, name, url string) *model.Node {
	t.Helper()
	node := &model.Node{Name: name, URL: url, Enabled: true, AcceptPluginSync: true, AuthMethod: model.NodeAuthMethodLegacy}
	db := model.UseDB()
	require.NoError(t, db.Create(node).Error)
	encrypted, err := nodeauth.EncryptPrivateCredential(nodeauth.LegacyCredentialPurpose(node.ID), []byte(settings.NodeSettings.Secret))
	require.NoError(t, err)
	require.NoError(t, db.Model(node).Update("encrypted_legacy_secret", encrypted).Error)
	return node
}

// The outcome a plugin, a synchronization or a check of a server reports can
// quote an address. Read-only callers get it in short form, from this node and
// from another one, while administrators and tokens with the write scope get the
// text as it is stored.
func TestReadOnlyCallersGetShortAddressesInStatusTexts(t *testing.T) {
	credentials := readOnlyRouteCredentials(t)
	cosyModel.ClearCollection()
	t.Cleanup(cosyModel.ClearCollection)
	cosy.RegisterModels(model.BlocklistSource{}, model.UpstreamDiscovery{}, model.CertDeployTarget{}, model.DnsDomain{},
		model.DnsCredential{}, model.Node{})
	db := model.UseDB()
	cosy.InitDB(db.Dialector)
	require.NoError(t, db.AutoMigrate(&model.BlocklistSource{}, &model.UpstreamDiscovery{}, &model.CertDeployTarget{},
		&model.CertDeployment{}, &model.Cert{}, &model.DnsDomain{}, &model.DnsCredential{}, &model.Node{}, &model.Plugin{},
		&model.PluginKV{}, &model.UpstreamConfig{}, &model.Site{}, &model.Stream{}, &model.Namespace{}, &model.Config{}))

	node0, nginx0, plugin0, check0, context0 := *settings.NodeSettings, *settings.NginxSettings, *settings.PluginSettings,
		*settings.UpstreamCheckSettings, kernel.Context
	t.Cleanup(func() {
		*settings.NodeSettings, *settings.NginxSettings, *settings.PluginSettings = node0, nginx0, plugin0
		*settings.UpstreamCheckSettings, kernel.Context = check0, context0
	})
	kernel.Context = t.Context()
	settings.NodeSettings.Secret = "status-text-node-secret"
	settings.NginxSettings.ConfigDir = t.TempDir()
	settings.PluginSettings.Dir = t.TempDir()
	settings.UpstreamCheckSettings.Enabled = true
	require.NoError(t, os.WriteFile(filepath.Join(settings.NginxSettings.ConfigDir, "extra.conf"), []byte("# extra\n"), 0o644))

	source := &model.BlocklistSource{Name: "feed", Kind: "plugin:a", LastStatus: model.RefreshStatusFailed, LastMessage: statusText}
	binding := &model.UpstreamDiscovery{UpstreamName: "app", Kind: "plugin:b", Service: "app", LastStatus: model.RefreshStatusFailed, LastMessage: statusText}
	deployment := &model.CertDeployment{TargetID: 1, CertID: 1, Status: model.CertDeploymentFailed, Message: statusText}
	for _, record := range []any{
		source, binding, deployment, &model.Cert{Name: "cert"}, &model.CertDeployTarget{Name: "cdn", Kind: "plugin:c", Enabled: true},
		&model.DnsDomain{Domain: "a.example", DDNSConfig: &model.DDNSConfig{Enabled: true, LastError: statusText}},
		&model.Plugin{PluginID: "com.example.broken", LastError: statusText},
		&model.UpstreamConfig{Socket: "10.255.255.1:5432", Enabled: true, ProbeKind: statusProbeKind},
	} {
		require.NoError(t, db.Create(record).Error)
	}
	require.NoError(t, plugin.GetManager().LoadOffline(context.Background()))
	t.Cleanup(func() {
		assert.NoError(t, db.Unscoped().Where("1 = 1").Delete(&model.Plugin{}).Error)
		assert.NoError(t, plugin.GetManager().LoadOffline(context.Background()))
		assert.Empty(t, plugin.GetManager().List())
	})

	service := upstream.GetUpstreamService()
	service.ClearTargets()
	service.InvalidateDisabledSocketsCache()
	unregister := probe.RegisterSource(statusTextProbe{})
	t.Cleanup(func() {
		unregister()
		service.ClearTargets()
		service.InvalidateDisabledSocketsCache()
	})
	require.NoError(t, upstream.ScanConfig("/etc/nginx/conf.d/app.conf",
		[]byte("upstream app { server 10.255.255.1:5432; }\nserver { location / { proxy_pass http://app; } }")))
	service.PerformAvailabilityTest()
	require.Eventually(t, func() bool { return service.GetAvailabilityMap()["10.255.255.1:5432"] != nil }, 5*time.Second, 10*time.Millisecond)

	// One node is this server itself. The other one fails with the text.
	server := httptest.NewServer(cosyRouter.GetEngine())
	t.Cleanup(server.Close)
	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, statusText, http.StatusInternalServerError)
	}))
	t.Cleanup(failing.Close)
	self, other := createStatusTextNode(t, "self", server.URL), createStatusTextNode(t, "other", failing.URL)
	for _, node := range []*model.Node{self, other} {
		analytic.NodeMap[node.ID] = &analytic.Node{Node: node, NodeStat: analytic.NodeStat{
			Status: true, UpstreamStatusMap: map[string]*upstream.Status{"10.255.255.1:5432": {Message: statusText}},
		}}
		t.Cleanup(func() { delete(analytic.NodeMap, node.ID) })
	}

	task, err := clustersync.StartNodesSync(t.Context(), []uint64{other.ID}, clustersync.Scope{Configs: true})
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		current, err := clustersync.GetTask(task.ID)
		return err == nil && current.Status == clustersync.TaskFinished
	}, 10*time.Second, 10*time.Millisecond)

	admin := &model.User{Name: "second admin", Status: true, Role: model.UserRoleAdmin}
	require.NoError(t, db.Create(admin).Error)
	session, err := internaluser.GenerateJWT(admin)
	require.NoError(t, err)
	_, writeToken, err := internalmcp.CreateServiceToken("writer", []string{model.APITokenScopeWrite}, nil, admin.ID)
	require.NoError(t, err)
	adminShort, err := internaluser.GenerateShortTokenForSession(admin.ID, session.Token, testBrowserCookie, "")
	require.NoError(t, err)
	readerShort, err := internaluser.GenerateShortTokenForSession(credentials.readerUser.ID, credentials.reader, testBrowserCookie, "")
	require.NoError(t, err)

	callers := []struct {
		name, token, shortToken string
		full                    bool
	}{
		{"administrator", session.Token, adminShort, true},
		{"api:write token", writeToken, "", true},
		{"read-only user", credentials.reader, readerShort, false},
		{"api:read token", credentials.readerToken, "", false},
	}
	check := func(t *testing.T, full bool, answer string) {
		t.Helper()
		if full {
			assert.Contains(t, answer, statusTextMark)
			return
		}
		assert.NotContains(t, answer, statusTextMark)
		assert.Contains(t, answer, statusTextShort)
	}

	for _, path := range []string{
		"/api/blocklist_sources", "/api/blocklist_sources/1",
		"/api/upstream_discoveries", "/api/upstream_discoveries/1",
		"/api/cert_deploy_targets/1/deployments", "/api/certs/1/deploy_targets",
		"/api/dns/ddns", "/api/dns/domains", "/api/dns/domains/1", "/api/dns/domains/1/ddns",
		"/api/plugins", "/api/plugins/matrix", "/api/cluster/sync_tasks/" + task.ID,
		"/api/upstream/availability", "/api/upstream/sockets", "/api/nodes", "/api/nodes/1",
	} {
		for _, caller := range callers {
			for where, node := range map[string]string{"local": "", "relayed": "1"} {
				t.Run(where+" "+path+" "+caller.name, func(t *testing.T) {
					request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL+path, nil)
					require.NoError(t, err)
					request.Header.Set("Authorization", "Bearer "+caller.token)
					if node != "" {
						request.Header.Set("X-Node-ID", node)
					}
					response, err := http.DefaultClient.Do(request)
					require.NoError(t, err)
					defer response.Body.Close()
					body, err := io.ReadAll(response.Body)
					require.NoError(t, err)
					require.Equal(t, http.StatusOK, response.StatusCode, string(body))
					check(t, caller.full, string(body))
				})
			}
		}
	}

	for _, path := range []string{"/api/upstream/availability_ws", "/api/analytic/intro", "/api/analytic/nodes"} {
		for _, caller := range callers {
			for where, node := range map[string]string{"local": "", "relayed": "&x_node_id=1"} {
				t.Run(where+" "+path+" "+caller.name, func(t *testing.T) {
					header := newWebSocketUpgradeRequest(path, server.URL).Header
					for _, name := range []string{"Connection", "Upgrade", "Sec-Websocket-Key", "Sec-Websocket-Version"} {
						header.Del(name)
					}
					query := "?token=" + caller.shortToken + node
					if caller.shortToken == "" {
						// A service token is accepted in the header only.
						header.Set("Authorization", "Bearer "+caller.token)
						query = "?" + node
					}
					connection, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+path+query, header)
					require.NoError(t, err)
					defer connection.Close()
					require.NoError(t, connection.SetReadDeadline(time.Now().Add(10*time.Second)))
					_, message, err := connection.ReadMessage()
					require.NoError(t, err)
					check(t, caller.full, string(message))
				})
			}
		}
	}

	// The records keep the text.
	require.NoError(t, db.First(source).Error)
	require.NoError(t, db.First(binding).Error)
	require.NoError(t, db.First(deployment).Error)
	for _, text := range []string{source.LastMessage, binding.LastMessage, deployment.Message} {
		assert.Equal(t, statusText, text)
	}
}
