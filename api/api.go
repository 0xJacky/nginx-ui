package api

import (
	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/gin-gonic/gin"
	"github.com/spf13/cast"
)

// CurrentUser returns the user the request is authenticated as. It panics when
// the request carries no user, so it may only be used on routes that reject
// service tokens (RequireInteractiveUser). Handlers reachable with a service
// token use ActorName instead.
func CurrentUser(c *gin.Context) *model.User {
	return c.MustGet("user").(*model.User)
}

// ActorName returns the name a change made by this request is attributed to:
// "token:<name>" for a service token, the user's name for a logged-in
// administrator or a cluster node, and "" when neither is known. Service
// tokens carry no user, so this never panics on them.
func ActorName(c *gin.Context) string {
	if value, ok := c.Get(internalmcp.ServiceTokenPrincipalKey); ok {
		if principal, valid := value.(*internalmcp.ServiceTokenPrincipal); valid && principal != nil {
			if principal.UserSession {
				return principal.Name
			}
			return "token:" + principal.Name
		}
	}
	if value, ok := c.Get("user"); ok {
		if user, valid := value.(*model.User); valid && user != nil {
			return user.Name
		}
	}
	return ""
}

// BatchIDs returns the ids in the payload of a batch update as they were sent,
// for hooks that run before cosy decodes them.
func BatchIDs(payload map[string]any) []string {
	values, ok := payload["ids"].([]any)
	if !ok {
		values = []any{payload["ids"]}
	}
	ids := make([]string, len(values))
	for i, value := range values {
		ids[i] = cast.ToString(value)
	}
	return ids
}

func SetSSEHeaders(c *gin.Context) {
	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	// https://stackoverflow.com/questions/27898622/server-sent-events-stopped-work-after-enabling-ssl-on-proxy/27960243#27960243
	c.Header("X-Accel-Buffering", "no")
}
