package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// A child authenticates a relayed request as the controller's node principal,
// so it cannot keep a service token from its plugin trust settings or its
// GitHub proxy. The
// controller refuses such a relay itself and still forwards every other
// settings write.
func TestProxyRefusesServiceTokenPluginSettingsRelay(t *testing.T) {
	state := setupProxyAuthorizationTest(t)
	childReached := false
	sentinel := func(c *gin.Context) {
		childReached = true
		c.Status(http.StatusNoContent)
	}
	register := func(group *gin.RouterGroup) {
		group.POST("settings", RequireSecureSession(), sentinel)
		group.POST("settings/:section", RequireSecureSession(), sentinel)
	}
	child := gin.New()
	register(child.Group("/api", AuthRequired()))
	childServer := httptest.NewServer(child)
	defer childServer.Close()
	state.nodeID = registerProxyTestNode(t, childServer.URL)
	controller := gin.New()
	register(controller.Group("/api", AuthRequired(), Proxy()))

	tests := []struct {
		name, path, token, body string
		remote                  bool
		want                    int
	}{
		{"token relays the plugin section", "settings/plugin", state.writeToken, `{"developer_mode":true}`, true, 403},
		{"token relays a combined save naming plugin", "settings", state.writeToken, `{"plugin":{"developer_mode":true}}`, true, 403},
		{"token relays plugin in another case", "settings", state.writeToken, `{"PLUGIN":{"developer_mode":true}}`, true, 403},
		{"token relays a body that is not an object", "settings", state.writeToken, `["plugin"]`, true, 403},
		{"token relays the GitHub proxy", "settings/http", state.writeToken, `{"github_proxy":"https://mirror.example"}`, true, 403},
		{"token relays the GitHub proxy in a combined save", "settings", state.writeToken, `{"Http":{"GitHub_Proxy":"https://mirror.example"}}`, true, 403},
		{"token relays a malformed http section", "settings", state.writeToken, `{"http":["github_proxy"]}`, true, 403},
		{"token repeats plugin to hide a change", "settings", state.writeToken, `{"plugin":{"developer_mode":true},"plugin":null}`, true, 403},
		{"token repeats plugin as an empty object", "settings", state.writeToken, `{"plugin":{"developer_mode":true},"plugin":{}}`, true, 403},
		{"token repeats http to hide the GitHub proxy", "settings", state.writeToken, `{"http":{"github_proxy":"https://mirror.example"},"http":{}}`, true, 403},
		{"token repeats the GitHub proxy field", "settings/http", state.writeToken, `{"http_proxy":"http://proxy.example:3128","github_proxy":"https://mirror.example","http_proxy":""}`, true, 403},
		{"token escapes the section name", "settings", state.writeToken, `{"plugi\u006e":{"developer_mode":true}}`, true, 403},
		{"token escapes the field name", "settings/http", state.writeToken, `{"github\u005fproxy":"https://mirror.example"}`, true, 403},
		{"token appends a second document", "settings/http", state.writeToken, `{"http_proxy":""}{"github_proxy":"https://mirror.example"}`, true, 403},
		{"token folds plugin with a non-ASCII letter", "settings", state.writeToken, `{"plug\u0130n":{"developer_mode":true}}`, true, 403},
		{"token relays a non-ASCII http field", "settings/http", state.writeToken, `{"github_pr\u00f8xy":"https://mirror.example"}`, true, 403},
		{"token relays a null plugin section", "settings", state.writeToken, `{"plugin":null,"openai":{"model":"example"}}`, true, 204},
		{"token relays other http settings", "settings/http", state.writeToken, `{"http_proxy":"http://proxy.example:3128"}`, true, 204},
		{"token relays another section", "settings/openai", state.writeToken, `{"model":"example"}`, true, 204},
		{"token relays a combined save without trust settings", "settings", state.writeToken, `{"http":{"http_proxy":"http://proxy.example:3128"},"plugin":{},"openai":{"model":"example"}}`, true, 204},
		{"token relays an empty body", "settings", state.writeToken, ``, true, 204},
		{"token saves locally", "settings", state.writeToken, `{"plugin":{"developer_mode":true}}`, false, 204},
		{"administrator relays the plugin section", "settings/plugin", state.plainJWT, `{"developer_mode":true}`, true, 204},
		{"administrator relays a combined save naming plugin", "settings", state.plainJWT, `{"plugin":{"developer_mode":true}}`, true, 204},
		{"administrator relays the GitHub proxy", "settings/http", state.plainJWT, `{"github_proxy":"https://mirror.example"}`, true, 204},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			childReached = false
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			req := httptest.NewRequest(http.MethodPost, "/api/"+tc.path, strings.NewReader(tc.body)).WithContext(ctx)
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer "+tc.token)
			if tc.remote {
				req.Header.Set("X-Node-ID", strconv.FormatUint(state.nodeID, 10))
			}
			res := httptest.NewRecorder()
			controller.ServeHTTP(res, req)
			require.Equal(t, tc.want, res.Code, res.Body.String())
			require.Equal(t, tc.want == 204, childReached)
		})
	}
}
