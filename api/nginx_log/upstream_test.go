package nginx_log

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func getUpstreamStats(query string) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	InitRouter(engine.Group("/"))
	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/nginx_log/upstreams"+query, nil))
	return recorder
}

// Without the log index the page still learns why it is empty and which log
// format to use.
func TestUpstreamStatsWithoutIndexing(t *testing.T) {
	recorder := getUpstreamStats("?start_time=1&end_time=2")
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())

	var response map[string]any
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &response))
	assert.Equal(t, false, response["indexing_enabled"])
	assert.Equal(t, []any{}, response["servers"])
	assert.Contains(t, response["log_format"], "log_format nginx_ui_upstream")
	assert.NotNil(t, response["logs"])
}

func TestUpstreamStatsRejectsBadInput(t *testing.T) {
	assert.Equal(t, http.StatusBadRequest, getUpstreamStats("?start_time=-1").Code)
	assert.Equal(t, http.StatusBadRequest, getUpstreamStats("?start_time=soon").Code)
	assert.NotEqual(t, http.StatusOK, getUpstreamStats("?log_path=/etc/passwd").Code)
}
