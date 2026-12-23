package notification

import (
	"net/http"
	"net/http/httptest"
	"testing"

	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/internal/testdb"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uozi-tech/cosy"
	"gorm.io/driver/sqlite"
)

// Notifications stored before site alerts left URL secrets out still hold them.
func TestStoredURLSecretsAreHiddenFromReadOnlyCallers(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cosy.RegisterModels(&model.Notification{})
	db := cosy.InitDB(sqlite.Open(testdb.DSN(t)))
	model.Use(db)
	query.Use(db)
	query.SetDefault(db)
	t.Cleanup(func() { model.Use(nil) })

	const target = "https://status.example.com/up?token=abc123"
	require.NoError(t, db.Create(&model.Notification{
		Title:   "Site Health Check Failed",
		Details: map[string]any{"site": "Status page", "target": target, "error": `Get "` + target + `": EOF`},
	}).Error)
	require.NoError(t, db.Create(&model.Notification{Title: "Without details"}).Error)

	for _, tc := range []struct {
		name   string
		scopes []string
		hidden bool
	}{
		{"api:read", []string{model.APITokenScopeRead}, true},
		{"api:write", []string{model.APITokenScopeWrite}, false},
		{"administrator", nil, false},
	} {
		router := gin.New()
		router.Use(func(c *gin.Context) {
			if tc.scopes != nil {
				c.Set(internalmcp.ServiceTokenPrincipalKey, &internalmcp.ServiceTokenPrincipal{Scopes: tc.scopes})
			}
		})
		InitRouter(router.Group("/"))

		for _, path := range []string{"/notifications", "/notifications/1"} {
			t.Run(tc.name+" "+path, func(t *testing.T) {
				recorder := httptest.NewRecorder()
				router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
				require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
				body := recorder.Body.String()
				assert.Contains(t, body, "Status page")
				assert.Contains(t, body, "status.example.com/up?token=")
				assert.Contains(t, body, ": EOF")
				if tc.hidden {
					assert.NotContains(t, body, "abc123")
				} else {
					assert.Contains(t, body, "abc123")
				}
			})
		}
	}
}
