package inspect

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/inspect"
	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
)

func TestReadOnlyCallersCannotRelateClientsToPaths(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ask := func(scopes []string, f inspect.Filter) (bool, int) {
		recorder := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(recorder)
		c.Request = httptest.NewRequest(http.MethodGet, "/api/inspect/overview", nil)
		if scopes != nil {
			c.Set(internalmcp.ServiceTokenPrincipalKey, &internalmcp.ServiceTokenPrincipal{Scopes: scopes})
		}
		return readOnlyAllows(c, f, ""), recorder.Code
	}
	probe := inspect.Filter{Client: "203.0.113.9", PathLike: "admin"}

	allowed, code := ask([]string{model.APITokenScopeRead}, probe)
	assert.False(t, allowed)
	assert.Equal(t, http.StatusForbidden, code)

	allowed, _ = ask([]string{model.APITokenScopeRead}, inspect.Filter{Client: "203.0.113.9"})
	assert.True(t, allowed)
	allowed, _ = ask([]string{model.APITokenScopeRead, model.APITokenScopeWrite}, probe)
	assert.True(t, allowed)
	// An administrator who signed in carries no such principal.
	allowed, _ = ask(nil, probe)
	assert.True(t, allowed)
}
