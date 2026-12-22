package audit

import (
	"net/http"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uozi-tech/cosy/logger"
	cosySettings "github.com/uozi-tech/cosy/settings"
)

// requireNoAuditSink checks that the test binary runs without a known audit sink.
// It does not change the sink settings: cosy goroutines left over from earlier
// tests still read them, and the race detector flags any write.
func requireNoAuditSink(t *testing.T) {
	t.Helper()
	require.Nil(t, logger.GetMonitorReporter())
	require.False(t, cosySettings.SLSSettings.Enable())
	require.False(t, cosySettings.LogIntakeSettings.Enable())
}

// TestAuditLogStripsEntryWithoutKnownSink makes sure installs without an audit
// sink do not pay for a full redaction pass, while an entry that some other
// destination may read holds nothing sensitive.
func TestAuditLogStripsEntryWithoutKnownSink(t *testing.T) {
	requireNoAuditSink(t)

	requestID := "no-sink-request"
	// LoggingMiddleware hands over no snapshot when there is no sink.
	pending := pendingAuditFor(requestID)
	close(pending.ready)

	body := `{"password":"` + syntheticSecret + `"}`
	logMap := map[string]string{
		logger.FieldRequestID: requestID,
		"req_url":             "/api/user/password?note=" + syntheticSecret,
		"req_header":          `{"X-Note":["` + syntheticSecret + `"]}`,
		"req_body":            body,
		"resp_status_code":    "200",
	}
	handleAuditLog(logMap)

	assert.Equal(t, redactedRequestBody, logMap["req_body"])
	assert.Equal(t, "/api/user/password", logMap["req_url"])
	assert.Equal(t, "200", logMap["resp_status_code"])
	for field, value := range logMap {
		assert.NotContains(t, value, syntheticSecret, field)
	}
	select {
	case <-pending.released:
	default:
		t.Fatal("the request was not released")
	}
	_, stillPending := pendingAudits.Load(requestID)
	assert.False(t, stillPending)
}

func TestAuditSinkConfigured(t *testing.T) {
	noSLS, noIntake := &cosySettings.SLS{}, &cosySettings.LogIntake{}
	assert.False(t, auditSinkConfigured(nil, noSLS, noIntake))
	assert.True(t, auditSinkConfigured(func(string, map[string]string) {}, noSLS, noIntake))
	assert.True(t, auditSinkConfigured(nil, &cosySettings.SLS{
		AccessKeyId:         "id",
		AccessKeySecret:     "secret",
		EndPoint:            "endpoint",
		ProjectName:         "project",
		APILogStoreName:     "api",
		DefaultLogStoreName: "default",
	}, noIntake))
	intake := cosySettings.LogIntake{URL: "http://intake", Token: "token", Service: "nginx-ui", APILogStoreID: "api"}
	assert.True(t, auditSinkConfigured(nil, noSLS, &intake))
	// Such an intake only receives the run log.
	intake.APILogStoreID, intake.DefaultLogStoreID = "", "default"
	assert.False(t, auditSinkConfigured(nil, noSLS, &intake))
}

// TestLoggingMiddlewareInstalledTwiceAuditsOnce makes a second installation
// harmless: without the guard every request waited out the full context hold
// and was logged twice.
func TestLoggingMiddlewareInstalledTwiceAuditsOnce(t *testing.T) {
	server := newAuditedServer(t, func(engine *gin.Engine) {
		engine.Use(LoggingMiddleware())
		engine.POST("/api/sites/:name", bindAndEcho)
	})

	started := time.Now()
	server.send(t, http.MethodPost, "/api/sites/example", `{"content":"server_name example;"}`)
	assert.Less(t, time.Since(started), auditContextHoldTimeout/2)

	entries := server.waitForLogs(t, 1)
	assert.Contains(t, entries[0]["req_body"], "server_name example;")
	// Give a duplicate entry time to show up.
	time.Sleep(100 * time.Millisecond)
	server.mu.Lock()
	defer server.mu.Unlock()
	require.Len(t, server.logs, 1)
}
