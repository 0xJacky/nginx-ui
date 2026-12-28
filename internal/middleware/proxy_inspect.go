package middleware

import (
	"net/http"

	"github.com/0xJacky/Nginx-UI/internal/inspect"
	"github.com/gin-gonic/gin"
)

// readOnlyServiceTokenRefusedRequests refuses, before relaying it, a request
// of a read-only service token that a child node would answer in full: the
// child authenticates the controller's node principal, not the token. Each
// entry mirrors the refusal of its local handler.
var readOnlyServiceTokenRefusedRequests = map[string]func(*http.Request) error{
	// Paths and user agents tell what the stored requests hold, which needs
	// the write scope.
	"/api/inspect/overview":   refuseInspectRequestDetail,
	"/api/inspect/series":     refuseInspectRequestDetail,
	"/api/inspect/timeseries": refuseInspectRequestDetail,
	"/api/inspect/top":        refuseInspectRequestDetail,
}

func refuseInspectRequestDetail(request *http.Request) error {
	query := request.URL.Query()
	return inspect.ReadOnlyQuery(inspect.Filter{
		Client:    query.Get("client"),
		Path:      query.Get("path"),
		PathLike:  query.Get("path_like"),
		UserAgent: query.Get("user_agent"),
		Where:     query.Get("where"),
	}, query.Get("dimension"))
}

// refuseReadOnlyProxyRequest answers a request that
// readOnlyServiceTokenRefusedRequests refuses and reports whether it did.
func refuseReadOnlyProxyRequest(c *gin.Context, route string) bool {
	refuse := readOnlyServiceTokenRefusedRequests[route]
	if refuse == nil || refuse(c.Request) == nil {
		return false
	}
	// A refusal with an error scope keeps the session of the web UI.
	c.AbortWithStatusJSON(http.StatusForbidden, ErrProxyReadOnlyRequestDetail)
	return true
}
