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
	// Grouping the paths or user agents of chosen clients returns what the
	// stored requests hold, which needs the write scope.
	"/api/inspect/series": refuseInspectClientDetail,
	"/api/inspect/top":    refuseInspectClientDetail,
}

func refuseInspectClientDetail(request *http.Request) error {
	query := request.URL.Query()
	return inspect.ReadOnlyTop(inspect.Filter{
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
	c.AbortWithStatusJSON(http.StatusForbidden, ErrProxyReadOnlyClientDetail)
	return true
}
