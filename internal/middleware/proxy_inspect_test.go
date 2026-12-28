package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
)

// A child node answers the controller's node principal in full, so the
// controller refuses what would tell a read-only token the paths of one client
// before relaying it.
func TestReadOnlyProxyRefusesInspectClientDetail(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for target, refused := range map[string]bool{
		"/api/inspect/top?dimension=path":                                    false,
		"/api/inspect/top?dimension=path&client=203.0.113.9":                 true,
		"/api/inspect/series?dimension=user_agent&client=::1":                true,
		"/api/inspect/top?dimension=client&path_like=admin":                  true,
		"/api/inspect/top?dimension=rule&client=203.0.113.9":                 false,
		"/api/inspect/top?dimension=host&client=203.0.113.9&path_like=admin": true,
		"/api/inspect/overview?client=203.0.113.9":                           false,
		"/api/inspect/overview?client=203.0.113.9&path=/admin":               true,
		"/api/inspect/timeseries?client=203.0.113.9&user_agent=curl":         true,
		"/api/inspect/timeseries?path_like=admin":                            false,
		"/api/inspect/top?dimension=path&where=%7B%22groups%22%3A%5B%7B%22conditions%22%3A%5B%7B%22field%22%3A%22client%22%2C%22operator%22%3A%22eq%22%2C%22value%22%3A%221.2.3.4%22%7D%5D%7D%5D%7D": true,
	} {
		recorder := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(recorder)
		c.Request = httptest.NewRequest(http.MethodGet, target, nil)
		route := c.Request.URL.Path
		assert.Equal(t, refused, refuseReadOnlyProxyRequest(c, route), target)
		if refused {
			assert.Equal(t, http.StatusForbidden, recorder.Code, target)
			assert.Contains(t, recorder.Body.String(), `"scope":"middleware"`, target)
		}
	}
	// Other routes are relayed as they are.
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/inspect/status?client=203.0.113.9&path=/admin", nil)
	assert.False(t, refuseReadOnlyProxyRequest(c, "/api/inspect/status"))
}
