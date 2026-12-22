package snippet

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/api/audit"
	"github.com/0xJacky/Nginx-UI/internal/middleware"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uozi-tech/cosy/logger"
)

// Saving a snippet a secret directive names keeps its content out of the audit
// log, whether the route or the body names the file.
func TestSnippetSaveAuditRecordsLeaveOutSecretFiles(t *testing.T) {
	const marker = "saved-snippet-marker"
	_, confDir, token := serviceTokenSnippetAPI(t)
	// A rename cleans up after the old file.
	require.NoError(t, model.UseDB().AutoMigrate(&model.LLMSession{}))
	require.NoError(t, os.WriteFile(filepath.Join(confDir, "nginx.conf"),
		[]byte("http {\n    ssl_password_file snippets/relay.conf;\n    ssl_password_file snippets/renamed.conf;\n}\n"), 0o600))

	var mu sync.Mutex
	var records []map[string]string
	previous := logger.GetMonitorReporter()
	logger.SetMonitorReporter(func(_ string, logMap map[string]string) {
		mu.Lock()
		defer mu.Unlock()
		records = append(records, map[string]string{
			"req_body": logMap["req_body"], "resp_body": logMap["resp_body"], "session_logs": logMap["session_logs"],
		})
	})
	t.Cleanup(func() { logger.SetMonitorReporter(previous) })

	router := gin.New()
	router.Use(audit.LoggingMiddleware())
	InitRouter(router.Group("/api", middleware.AuthRequired()))

	long := strings.Repeat("# filler\n", 9000)
	for _, tc := range []struct {
		name, target string
		body         gin.H
		secret       bool
	}{
		{"create", "/api/snippets", gin.H{"file": "relay.conf", "content": marker}, true},
		{"save", "/api/snippets/relay.conf", gin.H{"content": marker}, true},
		// The members are sent in alphabetical order, so the file name is cut off.
		{"save a long file", "/api/snippets/relay.conf", gin.H{"content": marker + "\n" + long}, true},
		{"create ordinary", "/api/snippets", gin.H{"file": "cache.conf", "content": marker}, false},
		{"save ordinary", "/api/snippets/cache.conf", gin.H{"content": marker}, false},
		{"save ordinary with an empty name", "/api/snippets/cache.conf", gin.H{"file": "", "content": marker}, false},
		{"refused rename, name cut off", "/api/snippets/cache.conf", gin.H{"file": "relay.conf", "content": marker + "\n" + long}, true},
		{"rename to a secret file", "/api/snippets/cache.conf", gin.H{"file": "renamed.conf", "content": marker}, true},
		{"refused name", "/api/snippets", gin.H{"file": "relay.pass", "content": marker}, true},
		{"refused, name in another member", "/api/snippets", gin.H{"File": "relay.conf", "content": marker}, true},
		{"refused, name cut off", "/api/snippets", gin.H{"file": "relay.conf", "content": marker + "\n" + long}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := postJSON(t, router, tc.target, token, tc.body)
			if !strings.HasPrefix(tc.name, "refused") {
				require.Equal(t, http.StatusOK, response.Code, response.Body.String())
				require.Contains(t, response.Body.String(), marker)
			}

			var record map[string]string
			require.Eventually(t, func() bool {
				mu.Lock()
				defer mu.Unlock()
				if len(records) == 0 {
					return false
				}
				record, records = records[0], records[1:]
				return true
			}, 30*time.Second, 5*time.Millisecond)
			if tc.secret {
				for field, value := range record {
					assert.NotContains(t, value, marker, field)
				}
				return
			}
			assert.Contains(t, record["req_body"], marker)
			assert.Equal(t, response.Body.String(), record["resp_body"])
		})
	}
}
