package mcp

import (
	"bytes"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/0xJacky/Nginx-UI/api"
	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/internal/middleware"
	"github.com/0xJacky/Nginx-UI/internal/nodeauth"
	"github.com/0xJacky/Nginx-UI/internal/user"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
)

var writeMCPTools = map[string]struct{}{
	"certificate_issue":        {},
	"inspect_block_add":        {},
	"inspect_block_remove":     {},
	"inspect_event":            {},
	"inspect_events":           {},
	"inspect_exception_add":    {},
	"inspect_exception_remove": {},
	"inspect_findings":         {},
	"nginx_config_add":         {},
	"nginx_config_enable":      {},
	"nginx_config_mkdir":       {},
	"nginx_config_modify":      {},
	"nginx_config_rename":      {},
	"reload_nginx":             {},
	"restart_nginx":            {},
}

var readOnlyMCPTools = map[string]struct{}{
	"certificate_get":        {},
	"certificate_list":       {},
	"inspect_blocks":         {},
	"inspect_clients":        {},
	"inspect_overview":       {},
	"inspect_status":         {},
	"inspect_top":            {},
	"nginx_config_base_path": {},
	"nginx_config_get":       {},
	"nginx_config_history":   {},
	"nginx_config_list":      {},
	"nginx_status":           {},
	"upstream_status":        {},
}

var errInvalidMCPRequestBody = errors.New("invalid MCP request body")

type mcpToolCallProbe struct {
	Method string `json:"method"`
	Params struct {
		Name string `json:"name"`
	} `json:"params"`
}

func InitRouter(r *gin.Engine) {
	r.Any("/mcp", middleware.IPWhiteList(), mcpAuthRequired(), authorizeMCPToolRequest(),
		func(c *gin.Context) {
			internalmcp.ServeHTTP(c)
		})
	r.Any("/mcp_message", middleware.IPWhiteList(), mcpAuthRequired(), authorizeMCPToolRequest(),
		func(c *gin.Context) {
			internalmcp.ServeHTTP(c)
		})
}

func mcpAuthRequired() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.URL.Query().Has("node_secret") {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"message": "Authorization failed"})
			return
		}

		authorization := strings.TrimSpace(c.GetHeader("Authorization"))
		token := authorization
		if strings.HasPrefix(strings.ToLower(authorization), "bearer ") {
			token = strings.TrimSpace(authorization[len("Bearer "):])
		}
		if strings.HasPrefix(token, "nui_pat_") {
			principal, err := internalmcp.VerifyServiceToken(token, time.Now())
			if err != nil {
				c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"message": "Authorization failed"})
				return
			}
			c.Set(internalmcp.ServiceTokenPrincipalKey, principal)
			c.Next()
			return
		}
		if token != "" {
			// WebSocket short tokens must not authorize HTTP MCP requests.
			currentUser, ok := user.GetTokenUser(token)
			if ok {
				c.Set("user", currentUser)
				if !currentUser.IsAdmin() {
					// Held to the tools of a token with the mcp:read scope.
					c.Set(internalmcp.ServiceTokenPrincipalKey, internalmcp.ReadOnlyUserPrincipal(currentUser))
				}
				c.Next()
				return
			}
		}

		legacySecret := strings.TrimSpace(c.GetHeader("X-Node-Secret"))
		configuredSecret := settings.NodeSettings.Secret
		if legacySecret != "" && configuredSecret != "" &&
			len(legacySecret) == len(configuredSecret) &&
			subtle.ConstantTimeCompare([]byte(legacySecret), []byte(configuredSecret)) == 1 {
			principal := &nodeauth.Principal{
				CredentialID:         "legacy",
				ControllerInstanceID: "legacy",
				AuthMethod:           model.NodeAuthMethodLegacy,
			}
			c.Set(nodeauth.GinPrincipalKey, principal)
			c.Set("user", user.GetInitUser(c))
			c.Next()
			return
		}

		c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"message": "Authorization failed"})
	}
}

func authorizeMCPToolRequest() gin.HandlerFunc {
	requireSecureSession := middleware.RequireSecureSession()

	return func(c *gin.Context) {
		var body []byte
		if c.Request.Body != nil {
			var err error
			body, err = io.ReadAll(c.Request.Body)
			if err != nil {
				c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{
					"message": "Failed to read request body",
				})
				return
			}
			c.Request.Body = io.NopCloser(bytes.NewReader(body))
		}
		c.Request = c.Request.WithContext(internalmcp.WithCaller(c.Request.Context(), internalmcp.Caller{
			Address:      c.ClientIP(),
			Name:         api.ActorName(c),
			ReadOnlyUser: readOnlyUser(c),
		}))

		requiredScope := model.MCPTokenScopeRead
		if c.Request.Method == http.MethodPost {
			var err error
			requiredScope, err = classifyMCPRequest(body)
			if err != nil {
				c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{
					"message": "Invalid MCP request body",
				})
				return
			}
		}
		if value, ok := c.Get(internalmcp.ServiceTokenPrincipalKey); ok {
			principal, valid := value.(*internalmcp.ServiceTokenPrincipal)
			if !valid || !principal.HasScope(requiredScope) {
				c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"message": "MCP token scope is insufficient"})
				return
			}
			// Record service-token callers on the request context so tool
			// handlers can apply service-token-only restrictions.
			c.Request = c.Request.WithContext(internalmcp.WithServiceToken(c.Request.Context()))
			// mcp:read is a read-only role that must not receive stored secrets.
			// Tool handlers only see the request context, so record it there.
			if !principal.HasScope(model.MCPTokenScopeWrite) {
				c.Request = c.Request.WithContext(internalmcp.WithReadOnlyServiceToken(c.Request.Context()))
			}
			c.Next()
			return
		}

		if requiredScope == model.MCPTokenScopeWrite {
			requireSecureSession(c)
			return
		}
		c.Next()
	}
}

// readOnlyUser reports whether a read-only user, or a token one created, sent
// the request.
func readOnlyUser(c *gin.Context) bool {
	value, ok := c.Get(internalmcp.ServiceTokenPrincipalKey)
	if !ok {
		return false
	}
	principal, valid := value.(*internalmcp.ServiceTokenPrincipal)
	return valid && principal != nil && (principal.UserSession || principal.ReadOnlyCreator)
}

func classifyMCPRequest(body []byte) (string, error) {
	body = bytes.TrimSpace(body)
	if len(body) == 0 || body[0] != '{' {
		return "", errInvalidMCPRequestBody
	}

	var message mcpToolCallProbe
	if err := json.Unmarshal(body, &message); err != nil {
		return "", errInvalidMCPRequestBody
	}

	if message.Method != "tools/call" {
		return model.MCPTokenScopeRead, nil
	}

	if _, ok := readOnlyMCPTools[message.Params.Name]; ok {
		return model.MCPTokenScopeRead, nil
	}
	if _, ok := writeMCPTools[message.Params.Name]; ok {
		return model.MCPTokenScopeWrite, nil
	}

	// Unknown tools fail closed. This keeps newly added mutating tools behind
	// write scope and secure-session checks until they are explicitly classified.
	return model.MCPTokenScopeWrite, nil
}
