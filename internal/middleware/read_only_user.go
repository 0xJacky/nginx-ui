package middleware

import (
	"net/http"

	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/internal/nodeauth"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/gin-gonic/gin"
)

// A read-only user reaches a route only when it is listed below, so a route
// added later is refused until somebody decides about it. The registration
// test in the router package walks every route and asks for that decision.
//
// readOnlyUserRoutes serve what a service token with the api:read scope may
// read. The request carries the principal of such a token, so the scope and
// interactive checks, the redaction in the handlers and the rules of the node
// proxy that apply to the token apply to the user as well. Keep a route out
// of this list when it acts on something, reaches a plugin, or uses the AI
// provider, even if a token may call it.
var readOnlyUserRoutes = routeSet(
	"GET /api/access_lists",
	"GET /api/access_lists/:id",
	"GET /api/access_lists/:id/usage",
	"GET /api/acme_users",
	"GET /api/acme_users/:id",
	"GET /api/analytic",
	"GET /api/analytic/history",
	"GET /api/analytic/init",
	"GET /api/analytic/intro",
	"GET /api/analytic/nodes",
	"GET /api/auto_backup",
	"GET /api/auto_backup/:id",
	"GET /api/auto_backup/storage_backends",
	"GET /api/basic_auth_files",
	"GET /api/basic_auth_files/:id",
	"GET /api/blocklist_sources",
	"GET /api/blocklist_sources/:id",
	"GET /api/blocklist_sources/kinds",
	"GET /api/cert_advisories",
	"GET /api/cert_deploy_targets",
	"GET /api/cert_deploy_targets/:id",
	"GET /api/cert_deploy_targets/:id/deployments",
	"GET /api/cert_deploy_targets/kinds",
	"GET /api/certificate/challenge_methods",
	"GET /api/certificate/dns_provider/:code",
	"GET /api/certificate/dns_providers",
	"GET /api/certs",
	"GET /api/certs/:id",
	"GET /api/certs/:id/deploy_targets",
	"GET /api/cluster/sync_tasks/:id",
	"GET /api/code_completion/enabled",
	"GET /api/config",
	"GET /api/config_base_path",
	"GET /api/config_histories",
	"GET /api/config_sync_batch/:id",
	"GET /api/configs",
	"GET /api/default_site_template",
	"GET /api/dns/ddns",
	"GET /api/dns/domains",
	"GET /api/dns/domains/:id",
	"GET /api/dns/domains/:id/ddns",
	"GET /api/dns/domains/:id/record-lines",
	"GET /api/dns/domains/:id/records",
	"GET /api/dns_credentials",
	"GET /api/dns_credentials/:id",
	"GET /api/events",
	"GET /api/external_notifies",
	"GET /api/external_notifies/:id",
	"GET /api/external_notifies/channels",
	"GET /api/geolite/status",
	"GET /api/ingresses",
	"GET /api/ingresses/:name",
	"GET /api/inspect/blocks",
	"GET /api/inspect/clients",
	"GET /api/inspect/clients/:addr",
	"GET /api/inspect/dimensions",
	"GET /api/inspect/overview",
	"GET /api/inspect/series",
	"GET /api/inspect/sites",
	"GET /api/inspect/snippets",
	"GET /api/inspect/status",
	"GET /api/inspect/streams",
	"GET /api/inspect/timeseries",
	"GET /api/inspect/top",
	"GET /api/licenses",
	"GET /api/licenses/backend",
	"GET /api/licenses/frontend",
	"GET /api/licenses/stats",
	"GET /api/namespaces",
	"GET /api/namespaces/:id",
	"GET /api/nginx/detail_status",
	"GET /api/nginx/detail_status/ws",
	"GET /api/nginx/directives",
	"GET /api/nginx/modules",
	"GET /api/nginx/performance",
	"GET /api/nginx/status",
	"GET /api/nginx/stub_status",
	"GET /api/nginx_log",
	"GET /api/nginx_log/default_log_dir",
	"GET /api/nginx_log/preflight",
	"GET /api/nginx_log/settings/advanced_indexing/status",
	"GET /api/nginx_log/upstreams",
	"GET /api/nginx_logs",
	"GET /api/node",
	"GET /api/nodes",
	"GET /api/nodes/:id",
	"GET /api/nodes/enabled",
	"GET /api/notifications",
	"GET /api/notifications/:id",
	"GET /api/plugins",
	"GET /api/plugins/:id/logs",
	"GET /api/plugins/:id/settings",
	"GET /api/plugins/:id/usage",
	"GET /api/plugins/marketplace",
	"GET /api/plugins/marketplace/:id",
	"GET /api/plugins/marketplace/consent",
	"GET /api/plugins/marketplace/sources",
	"GET /api/plugins/matrix",
	"GET /api/plugins/spec",
	"GET /api/plugins/updates",
	"GET /api/plugins/webapp",
	"GET /api/self_check",
	"GET /api/self_check/timeout",
	"GET /api/self_check/websocket",
	"GET /api/settings",
	"GET /api/settings/auth/banned_ips",
	"GET /api/settings/nginx/listen_candidates",
	"GET /api/settings/server/name",
	"GET /api/site_navigation",
	"GET /api/site_navigation/health_check/:id",
	"GET /api/site_navigation/probe_kinds",
	"GET /api/site_navigation/status",
	"GET /api/site_navigation_ws",
	"GET /api/sites",
	"GET /api/sites/:name",
	"GET /api/sites/:name/logs",
	"GET /api/snippet_sync",
	"GET /api/snippet_templates",
	"GET /api/snippet_templates/:name",
	"GET /api/snippets",
	"GET /api/snippets/:file",
	"GET /api/streams",
	"GET /api/streams/:name",
	"GET /api/system/stats",
	"GET /api/templates/block/:name",
	"GET /api/templates/blocks",
	"GET /api/templates/configs",
	"GET /api/templates/listen",
	"GET /api/upgrade/channel",
	"GET /api/upgrade/current",
	"GET /api/upgrade/release",
	"GET /api/upstream/availability",
	"GET /api/upstream/availability_ws",
	"GET /api/upstream/health_check/status",
	"GET /api/upstream/socket/:socket",
	"GET /api/upstream/sockets",
	"GET /api/upstream_discoveries",
	"GET /api/upstream_discoveries/:id",
	"GET /api/upstream_discoveries/kinds",
	"GET /api/upstreams",
	"GET /api/upstreams/:name",
	"GET /api/users",
	"GET /api/users/:id",
)

// readOnlyUserOwnRoutes act on nothing but the account, the sessions and the
// tokens of the caller, writes included. They run as that user and not as a
// token. POST /api/user is not among them: it changes the name, and names are
// how OIDC logins and the audit log tell users apart.
var readOnlyUserOwnRoutes = routeSet(
	"GET /api/2fa_secure_session/passkey",
	"POST /api/2fa_secure_session/passkey",
	"POST /api/2fa_secure_session/otp",
	"GET /api/2fa_secure_session/status",
	"GET /api/2fa_status",
	"GET /api/begin_passkey_register",
	"POST /api/finish_passkey_register",
	"GET /api/mcp/tokens",
	"POST /api/mcp/tokens",
	"DELETE /api/mcp/tokens/:id",
	"POST /api/mcp/tokens/:id/rotate",
	"POST /api/otp_enroll",
	"GET /api/otp_reset",
	"GET /api/otp_secret",
	"GET /api/passkeys",
	"DELETE /api/passkeys/:id",
	"POST /api/passkeys/:id",
	"GET /api/recovery_codes",
	"GET /api/recovery_codes_generate",
	"GET /api/service_tokens",
	"POST /api/service_tokens",
	"DELETE /api/service_tokens/:id",
	"POST /api/service_tokens/:id/rotate",
	"POST /api/token/short",
	"GET /api/user",
	"POST /api/user/language",
	"POST /api/user/password",
)

func routeSet(routes ...string) map[string]struct{} {
	set := make(map[string]struct{}, len(routes))
	for _, route := range routes {
		set[route] = struct{}{}
	}
	return set
}

func routeIn(routes map[string]struct{}, c *gin.Context) bool {
	_, listed := routes[c.Request.Method+" "+c.FullPath()]
	return listed
}

// readableByReadOnlyUser reports whether the route is listed as readable and
// open to a token with the api:read scope.
func readableByReadOnlyUser(c *gin.Context) bool {
	return routeIn(readOnlyUserRoutes, c) &&
		apiScopeForRequest(c) == model.APITokenScopeRead &&
		!serviceTokenRequiresInteractiveUser(c)
}

// authorizeUserRole holds a logged-in user to their role. It runs as part of
// the authentication, before a route-level guard and before Proxy forwards the
// request to another node.
func authorizeUserRole(c *gin.Context, u *model.User) bool {
	if u.IsAdmin() {
		return true
	}
	if routeIn(readOnlyUserOwnRoutes, c) {
		// See forwardsOwnRoute for the request that selects another node.
		return true
	}
	if readableByReadOnlyUser(c) {
		c.Set(internalmcp.ServiceTokenPrincipalKey, internalmcp.ReadOnlyUserPrincipal(u))
		return true
	}
	c.AbortWithStatusJSON(http.StatusForbidden, ErrReadOnlyUser)
	return false
}

// forwardsOwnRoute reports whether Proxy is about to forward a request a
// read-only user may only make for their own account. The account belongs to
// this node. Forwarded, the request would act on another node with the rights
// this node has there.
func forwardsOwnRoute(c *gin.Context) bool {
	if _, isNode := c.Get(nodeauth.GinPrincipalKey); isNode {
		return false
	}
	if _, isPrincipal := c.Get(internalmcp.ServiceTokenPrincipalKey); isPrincipal {
		return false
	}
	value, _ := c.Get("user")
	u, ok := value.(*model.User)
	return ok && u != nil && !u.IsAdmin()
}

// ReadOnlyUserRoutes returns the routes a read-only user may reach, for the
// test that compares them with the registered ones.
func ReadOnlyUserRoutes() (readable, own map[string]struct{}) {
	return readOnlyUserRoutes, readOnlyUserOwnRoutes
}
