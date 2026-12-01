package audit

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRedactRequestURI(t *testing.T) {
	tests := []struct {
		name string
		uri  string
		want string
	}{
		{
			name: "no query",
			uri:  "/api/events",
			want: "/api/events",
		},
		{
			name: "websocket token keeps the other parameters in place",
			uri:  "/api/pty?X-Secure-Session-ID=session-id&token=c2Vzc2lvbi1qd3Q&x_node_id=3",
			want: "/api/pty?X-Secure-Session-ID=[REDACTED]&token=[REDACTED]&x_node_id=3",
		},
		{
			name: "short token",
			uri:  "/api/nginx_log?token=abcdefghijklmnop",
			want: "/api/nginx_log?token=[REDACTED]",
		},
		{
			name: "node and install secrets",
			uri:  "/api/node?node_secret=s3cr3t&install_secret=i5&page=2",
			want: "/api/node?node_secret=[REDACTED]&install_secret=[REDACTED]&page=2",
		},
		{
			name: "credential looking names",
			uri:  "/api/plugins/demo/http/ws?access_token=a&apiKey=b&path=%2Fetc",
			want: "/api/plugins/demo/http/ws?access_token=[REDACTED]&apiKey=[REDACTED]&path=%2Fetc",
		},
		{
			name: "escaped name and semicolon separator",
			uri:  "/api/events?%74oken=escaped;token=semi&a=1",
			want: "/api/events?%74oken=[REDACTED];token=[REDACTED]&a=1",
		},
		{
			name: "repeated token and value without name",
			uri:  "/api/events?token=one&token=two&token&=x",
			want: "/api/events?token=[REDACTED]&token=[REDACTED]&token=[REDACTED]&=x",
		},
		{
			name: "oauth callback code and state",
			uri:  "/api/oidc_callback?code=auth-code&state=nonce",
			want: "/api/oidc_callback?code=[REDACTED]&state=[REDACTED]",
		},
		{
			name: "code elsewhere is kept",
			uri:  "/api/certs?code=404",
			want: "/api/certs?code=404",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, RedactRequestURI(tt.uri))
		})
	}
}

func TestAccessLoggerRedactsCredentialQueryValues(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var output bytes.Buffer
	engine := gin.New()
	engine.Use(AccessLogger(&output))
	engine.GET("/api/events", func(c *gin.Context) {
		// Handlers still see the real value; only the log line is redacted.
		assert.Equal(t, "long-session-jwt", c.Query("token"))
		c.Status(http.StatusNoContent)
	})

	request := httptest.NewRequest(http.MethodGet, "/api/events?token=long-session-jwt&x_node_id=7", nil)
	engine.ServeHTTP(httptest.NewRecorder(), request)

	line := output.String()
	require.Equal(t, 1, strings.Count(line, "[GIN]"), line)
	assert.NotContains(t, line, "long-session-jwt")
	assert.Contains(t, line, `"/api/events?token=[REDACTED]&x_node_id=7"`)
	assert.Contains(t, line, "| 204 |")
	assert.Contains(t, line, "GET")
}

// The logged path is decoded, so an escaped "?" in it must not be mistaken for
// the start of the query.
func TestAccessLoggerRedactsQueryAfterEscapedQuestionMarkInPath(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var output bytes.Buffer
	engine := gin.New()
	engine.Use(AccessLogger(&output))
	engine.GET("/api/plugins/:id/http/*path", func(c *gin.Context) {
		c.Status(http.StatusOK)
	})

	request := httptest.NewRequest(http.MethodGet, "/api/plugins/demo/http/a%3Fb?token=long-session-jwt&room=1", nil)
	engine.ServeHTTP(httptest.NewRecorder(), request)

	line := output.String()
	assert.NotContains(t, line, "long-session-jwt")
	assert.Contains(t, line, `"/api/plugins/demo/http/a?b?token=[REDACTED]&room=1"`)
}

func TestSanitizeAuditLogRedactsWebSocketToken(t *testing.T) {
	gin.SetMode(gin.TestMode)
	context, _ := gin.CreateTestContext(httptest.NewRecorder())
	context.Request = httptest.NewRequest(http.MethodGet, "/api/events?token=abcdefghijklmnop&x_node_id=7", nil)
	logMap := map[string]string{"req_url": context.Request.URL.String()}

	sanitizeAuditLog(newRequestSnapshot(context), logMap)

	assert.NotContains(t, logMap["req_url"], "abcdefghijklmnop")
	assert.Contains(t, logMap["req_url"], "x_node_id=7")
}
