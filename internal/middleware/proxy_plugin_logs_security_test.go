package middleware_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	internaluser "github.com/0xJacky/Nginx-UI/internal/user"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/stretchr/testify/require"
)

// The log of a plugin may hold anything the plugin wrote. A child cannot tell
// who asked, and an older one answers every caller, so the controller refuses
// a caller who may only read, however the path is written.
func TestProxyRelaysPluginLogsToWritersOnly(t *testing.T) {
	f := setupDecodingPathFixture(t)
	const pluginLog = `{"lines":[{"line":"token=plugin-log-secret"}]}`
	child := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.seen = append(f.seen, r.URL.Path)
		f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(pluginLog))
	}))
	t.Cleanup(child.Close)

	reader := &model.User{Name: "plugin-log-reader", Status: true, Role: model.UserRoleReadOnly}
	require.NoError(t, f.db.Create(reader).Error)
	t.Cleanup(func() { internaluser.InvalidateUserCache(reader.ID) })
	session, err := internaluser.GenerateJWT(reader)
	require.NoError(t, err)

	const target = "/api/plugins/com.example.demo/logs"
	for frontName, front := range map[string]string{
		"direct":            child.URL,
		"decoding proxy":    decodingFrontProxy(t, child.URL),
		"normalizing proxy": normalizingFrontProxy(t, child.URL),
	} {
		require.NoError(t, f.db.Model(&model.Node{}).Where("id IN ?", []uint64{f.legacyNodeID, f.pairedNodeID}).Update("url", front).Error)
		for nodeName, nodeID := range map[string]uint64{"legacy": f.legacyNodeID, "paired": f.pairedNodeID} {
			for caller, token := range map[string]string{"read token": f.readToken, "read-only user": session.Token} {
				t.Run(frontName+" "+nodeName+" "+caller, func(t *testing.T) {
					for _, refused := range []string{target, target + "?lines=10", "/api/plugins/com.example.demo/%6cogs", "/api/%70lugins/com.example.demo/logs"} {
						f.resetChild()
						res := f.send(t, http.MethodGet, refused, token, "", nodeID, "")
						require.Equal(t, http.StatusForbidden, res.Code, "%s: %s", refused, res.Body)
						require.Empty(t, f.childSeen(), refused)
					}
					// These match another route or none.
					for _, other := range []string{
						target + "/",
						"/api/plugins/com.example.demo/LOGS",
						"/api/Plugins/com.example.demo/logs",
						"/api/plugins/com.example.demo//logs",
						"/api//plugins/com.example.demo/logs",
						"/api/plugins/com.example.demo/./logs",
						"/api/plugins/com.example.demo%2flogs",
						"/api/plugins/com.example.demo%252flogs",
						"/api/plugins/com.example.demo/%256cogs",
						"/api/plugins/com.example.demo/usage/../logs",
						"/api/plugins/com.example.demo%252flogs%253f/settings",
						"/api/plugins/com.example.demo%252flogs%2523/usage",
						"/api/plugins/com.example.demo%2flogs%3f/usage",
						"/api/plugins/marketplace/..%252fcom.example.demo%252flogs",
						"/api/plugins/com.example.demo/http/../logs",
						"/api/sites/..%252fplugins%252fcom.example.demo%252flogs",
						"/api/sites/..%255cplugins%255ccom.example.demo%255clogs",
					} {
						f.resetChild()
						res := f.send(t, http.MethodGet, other, token, "", nodeID, "")
						require.NotEqual(t, http.StatusOK, res.Code, other)
						require.NotContains(t, res.Body.String(), "plugin-log-secret", other)
						require.Empty(t, f.childSeen(), other)
					}
				})
			}
			for caller, token := range map[string]string{"write token": f.writeToken, "administrator": f.jwt} {
				t.Run(frontName+" "+nodeName+" "+caller, func(t *testing.T) {
					f.resetChild()
					res := f.send(t, http.MethodGet, target+"?lines=10", token, "", nodeID, "")
					require.Equal(t, http.StatusOK, res.Code, res.Body.String())
					require.JSONEq(t, pluginLog, res.Body.String())
					require.Equal(t, []string{target}, f.childSeen())
				})
			}
		}
	}
}
