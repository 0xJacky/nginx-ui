package middleware_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

// pluginTrustRoutes are the plugin routes whose handler holds a service token
// to official and partner packages and keeps it from approving permissions,
// plus the catalog routes a token may not use at all. A child cannot apply
// those limits to the controller's node principal, so the controller refuses
// a service token before forwarding.
var pluginTrustRoutes = []struct{ method, path string }{
	{http.MethodPost, "/api/plugins"},
	{http.MethodPost, "/api/plugins/demo/enable"},
	{http.MethodPost, "/api/plugins/demo/sync"},
	{http.MethodPost, "/api/plugins/demo/sync_policy"},
	{http.MethodPost, "/api/plugins/marketplace/install"},
	{http.MethodPost, "/api/plugins/marketplace/sources"},
	{http.MethodPost, "/api/plugins/marketplace/sources/probe"},
	{http.MethodPost, "/api/plugins/demo/update"},
	{http.MethodPost, "/api/plugins/demo/replace"},
}

func TestProxyRefusesServiceTokenPluginInstallRelay(t *testing.T) {
	f := setupPluginProxyFixture(t)
	for _, route := range pluginTrustRoutes {
		t.Run(route.method+" "+route.path, func(t *testing.T) {
			res := f.send(route.method, route.path, f.writeToken, true, false)
			require.Equal(t, http.StatusForbidden, res.Code, res.Body.String())
			require.False(t, f.childReached, "a service token must not be relayed")

			// A stepped-up administrator is still forwarded and handled by
			// the child for the node principal.
			f.send(route.method, route.path, f.mfaJWT, true, true)
			require.True(t, f.childReached, "an administrator is relayed")
			require.True(t, f.childSawNode)
		})
	}
}

// Routes that cannot bring new code onto the child stay open to a relayed
// service token.
func TestProxyForwardsOtherPluginRoutesForServiceTokens(t *testing.T) {
	f := setupPluginProxyFixture(t)
	for _, route := range []struct{ method, path string }{
		{http.MethodPost, "/api/plugins/inspect"},
		{http.MethodPost, "/api/plugins/demo/disable"},
		{http.MethodPost, "/api/plugins/demo/channel"},
		{http.MethodPost, "/api/plugins/demo/settings"},
		{http.MethodPost, "/api/plugins/demo/settings/test"},
		{http.MethodDelete, "/api/plugins/demo"},
	} {
		t.Run(route.method+" "+route.path, func(t *testing.T) {
			f.send(route.method, route.path, f.writeToken, true, false)
			require.True(t, f.childReached, "the request is forwarded")
			require.True(t, f.childSawNode)
		})
	}
}
