package middleware

import (
	"context"
	"net/http"
	"strings"
	"time"

	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/internal/nodeauth"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/gin-gonic/gin"
	"github.com/uozi-tech/cosy/logger"
)

// proxyServiceTokenQuery marks a request relayed for a service token. Like
// proxyReadOnlyServiceTokenQuery it is set or removed by every proxy before
// the node transport signs the query, and honored only behind node
// authentication.
const proxyServiceTokenQuery = "__nginx_ui_proxy_service_token"

// backupCredentialsWithheldHeader confirms that a backup, or the backups of a
// task, leave out the credentials of the installation that makes them. The
// value is the RFC 9651 boolean true.
const backupCredentialsWithheldHeader = "Backup-Credentials-Withheld"

// backupCapabilityPath is a read that changes nothing and that a node answers
// with backupCredentialsWithheldHeader when it knows proxyServiceTokenQuery.
const backupCapabilityPath = "/api/auto_backup/storage_backends"

// proxyBackupTaskRoutes lists the relayed routes that decide what a backup task
// saves and where. Manual backups are not relayed.
var proxyBackupTaskRoutes = map[string]struct{}{
	http.MethodPost + " /api/auto_backup":     {},
	http.MethodPost + " /api/auto_backup/:id": {},
}

// WithholdBackupCredentials reports whether a backup made for this request has
// to leave out the credentials of this installation: the caller is a service
// token, here or on the controller that relays the request. It also says so in
// the response, so call it before the response is written.
func WithholdBackupCredentials(c *gin.Context) bool {
	if !actsForServiceToken(c) {
		return false
	}
	c.Header(backupCredentialsWithheldHeader, "?1")
	return true
}

// ActsForServiceToken reports whether a service token made the request, also
// when a controller relays it.
func ActsForServiceToken(c *gin.Context) bool {
	return actsForServiceToken(c)
}

// actsForServiceToken reports whether a service token made the request, also
// when a controller relays it.
func actsForServiceToken(c *gin.Context) bool {
	if internalmcp.IsServiceTokenRequest(c) {
		return true
	}
	_, isNode := c.Get(nodeauth.GinPrincipalKey)
	return isNode && c.Request.URL.Query().Has(proxyServiceTokenQuery)
}

// setProxyServiceToken replaces any client-supplied marker with the
// controller's own decision, which is only sent on the routes that use it.
func setProxyServiceToken(request *http.Request, marked bool) {
	values := request.URL.Query()
	values.Del(proxyServiceTokenQuery)
	if marked {
		values.Set(proxyServiceTokenQuery, "true")
	}
	request.URL.RawQuery = values.Encode()
}

// refuseBackupTaskRelay refuses to relay the change of a backup task by a
// service token to a node that does not leave its credentials out of the
// backups. The node is asked first, because a task it has created cannot be taken
// back reliably. One that does not confirm is refused.
func refuseBackupTaskRelay(c *gin.Context, node *model.Node) bool {
	withholds, err := nodeWithholdsBackupCredentials(c.Request.Context(), node)
	if err != nil {
		logger.Error(err)
		c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"message": err.Error()})
		return true
	}
	if !withholds {
		logger.GetLogger().Warnw("Refusing to relay a backup task of a service token to an older node",
			"node_id", node.ID, "method", c.Request.Method, "route", proxyRoute(c.FullPath()))
		c.AbortWithStatusJSON(http.StatusForbidden, ErrProxyNodeCannotWithholdBackupCredentials)
		return true
	}
	return false
}

func nodeWithholdsBackupCredentials(ctx context.Context, node *model.Node) (bool, error) {
	client, err := nodeauth.NewHTTPClient(node, 15*time.Second)
	if err != nil {
		return false, err
	}
	target, err := node.GetUrl(backupCapabilityPath)
	if err != nil {
		return false, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return false, err
	}
	setProxyServiceToken(request, true)
	response, err := client.Do(request)
	if err != nil {
		return false, err
	}
	defer response.Body.Close()
	values := response.Header.Values(backupCredentialsWithheldHeader)
	return response.StatusCode == http.StatusOK && len(values) == 1 && strings.Trim(values[0], " \t") == "?1", nil
}
