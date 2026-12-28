package inspect

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/inspect"
	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
)

func TestReadOnlyCallersSeeNoPathsOrUserAgents(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ask := func(scopes []string, f inspect.Filter, dimension string) (bool, int) {
		recorder := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(recorder)
		c.Request = httptest.NewRequest(http.MethodGet, "/api/inspect/top", nil)
		if scopes != nil {
			c.Set(internalmcp.ServiceTokenPrincipalKey, &internalmcp.ServiceTokenPrincipal{Scopes: scopes})
		}
		return readOnlyAllows(c, f, dimension), recorder.Code
	}
	readOnly := []string{model.APITokenScopeRead}
	for _, dimension := range []string{"path", "user_agent"} {
		allowed, code := ask(readOnly, inspect.Filter{}, dimension)
		assert.False(t, allowed, dimension)
		assert.Equal(t, http.StatusForbidden, code)
	}
	allowed, code := ask(readOnly, inspect.Filter{PathLike: "admin"}, "")
	assert.False(t, allowed)
	assert.Equal(t, http.StatusForbidden, code)

	allowed, _ = ask(readOnly, inspect.Filter{Client: "203.0.113.9"}, "host")
	assert.True(t, allowed)
	allowed, _ = ask([]string{model.APITokenScopeRead, model.APITokenScopeWrite}, inspect.Filter{}, "path")
	assert.True(t, allowed)
	// An administrator who signed in carries no such principal.
	allowed, _ = ask(nil, inspect.Filter{PathLike: "admin"}, "path")
	assert.True(t, allowed)
}

func TestDimensionsLeaveOutWhatTheCallerMayNotSee(t *testing.T) {
	gin.SetMode(gin.TestMode)
	list := func(scopes []string) []string {
		recorder := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(recorder)
		c.Request = httptest.NewRequest(http.MethodGet, "/api/inspect/dimensions", nil)
		if scopes != nil {
			c.Set(internalmcp.ServiceTokenPrincipalKey, &internalmcp.ServiceTokenPrincipal{Scopes: scopes})
		}
		GetDimensions(c)
		var body struct{ Dimensions []string }
		assert.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &body))
		return body.Dimensions
	}
	assert.Contains(t, list(nil), "path")
	readOnly := list([]string{model.APITokenScopeRead})
	assert.NotContains(t, readOnly, "path")
	assert.NotContains(t, readOnly, "user_agent")
	assert.Contains(t, readOnly, "client")
}
