package middleware_test

import (
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/api/audit"
	sitesapi "github.com/0xJacky/Nginx-UI/api/sites"
	streamsapi "github.com/0xJacky/Nginx-UI/api/streams"
	"github.com/0xJacky/Nginx-UI/internal/middleware"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/uozi-tech/cosy/logger"
)

// auditRecorder keeps the finished audit records of the requests a test sends.
type auditRecorder struct {
	mu      sync.Mutex
	records []map[string]string
}

func recordAudits(t *testing.T) *auditRecorder {
	t.Helper()
	recorder := &auditRecorder{}
	previous := logger.GetMonitorReporter()
	logger.SetMonitorReporter(func(_ string, logMap map[string]string) {
		record := make(map[string]string, len(logMap))
		for key, value := range logMap {
			record[key] = value
		}
		recorder.mu.Lock()
		defer recorder.mu.Unlock()
		recorder.records = append(recorder.records, record)
	})
	t.Cleanup(func() { logger.SetMonitorReporter(previous) })
	return recorder
}

// next waits for the record of the only request in flight and removes it.
func (r *auditRecorder) next(t *testing.T) map[string]string {
	t.Helper()
	var record map[string]string
	require.Eventually(t, func() bool {
		r.mu.Lock()
		defer r.mu.Unlock()
		if len(r.records) == 0 {
			return false
		}
		record, r.records = r.records[0], r.records[1:]
		return true
	}, 30*time.Second, 5*time.Millisecond)
	return record
}

// Callers that may read secret files get their content, and the audit record
// of the read does not. A relayed read is judged by the file extension and the
// content, because the directives that name a file are on the other node.
func TestDetailReadAuditRecordsLeaveOutSecretFiles(t *testing.T) {
	state := setupDetailReadEndpoints(t)
	audits := recordAudits(t)

	audited := gin.New()
	audited.Use(audit.LoggingMiddleware())
	group := audited.Group("/api", middleware.AuthRequired(), middleware.Proxy())
	sitesapi.InitRouter(group)
	streamsapi.InitRouter(group)

	knownOnlyToTheOtherNode := map[string]bool{
		"/api/sites/shop.users":       true,
		"/api/sites/shop.pass":        true,
		"/api/sites/linked-secret":    true,
		"/api/streams/relay.pass":     true,
		"/api/streams/linked-secret":  true,
		"/api/streams/linked-by-name": true,
	}

	for _, caller := range []struct{ name, token string }{
		{"api:write token", state.writeToken},
		{"interactive administrator", state.adminToken},
	} {
		for _, target := range []struct {
			name   string
			nodeID uint64
		}{
			{"local", 0},
			{"relayed", state.readNodeID},
		} {
			cases := append(state.cases(),
				detailReadCase{"site password file with a trailing space", "/api/sites/shop.htpasswd%20", sitePasswordDetail, true},
				detailReadCase{"stream key file with a trailing slash", "/api/streams/link.key%252F", linkedStreamDetail, true},
			)
			for _, tc := range cases {
				if target.nodeID != 0 && knownOnlyToTheOtherNode[tc.path] {
					continue
				}
				t.Run(caller.name+"/"+target.name+"/"+tc.name, func(t *testing.T) {
					response := storedSecretRequest(audited, tc.path, caller.token, target.nodeID)
					require.Equal(t, http.StatusOK, response.Code, response.Body.String())
					require.Contains(t, response.Body.String(), tc.secret)

					record := audits.next(t)
					require.Equal(t, tc.path, record["req_url"])
					if !tc.withheld {
						require.Contains(t, record["resp_body"], tc.secret)
						return
					}
					for field, value := range record {
						require.NotContains(t, value, tc.secret, field)
					}
				})
			}
		}
	}
}
