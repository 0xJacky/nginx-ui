//go:build unembed

package router

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	cosyRouter "github.com/uozi-tech/cosy/router"
)

// The request logger cosy installs captures gin.DefaultWriter when the engine
// is created, so the output is redirected before cosyRouter.Init.
func TestCosyRequestLoggerIsReplacedWithRedactingLogger(t *testing.T) {
	gin.SetMode(gin.TestMode)
	originalWriter := gin.DefaultWriter
	var output bytes.Buffer
	gin.DefaultWriter = &output
	t.Cleanup(func() {
		gin.DefaultWriter = originalWriter
		cosyRouter.Init()
	})

	cosyRouter.Init()
	engine := cosyRouter.GetEngine()
	require.True(t, useRedactingAccessLogger(engine))

	engine.GET("/api/events", func(c *gin.Context) {
		c.Status(http.StatusOK)
	})
	request := httptest.NewRequest(http.MethodGet, "/api/events?token=bG9uZy1zZXNzaW9uLWp3dA&x_node_id=2", nil)
	engine.ServeHTTP(httptest.NewRecorder(), request)

	line := output.String()
	assert.Equal(t, 1, strings.Count(line, "[GIN]"), "exactly one request line: %q", line)
	assert.NotContains(t, line, "bG9uZy1zZXNzaW9uLWp3dA")
	assert.Contains(t, line, `"/api/events?token=[REDACTED]&x_node_id=2"`)
}

func TestUseRedactingAccessLoggerWithoutLogger(t *testing.T) {
	engine := gin.New()
	assert.False(t, useRedactingAccessLogger(engine))
}
