package nginx_log

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/nginx_log"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGetLogListGroupsFiltersAndSorts(t *testing.T) {
	gin.SetMode(gin.TestMode)

	nginx_log.AddLogPath("/var/log/nginx/api-test-a.access.log", "access", "api-test-a.access.log", "/etc/nginx/api-test.conf")
	nginx_log.AddLogPath("/var/log/nginx/api-test-a.access.log.1", "access", "api-test-a.access.log.1", "/etc/nginx/api-test.conf")
	nginx_log.AddLogPath("/var/log/nginx/api-test-b.error.log", "error", "api-test-b.error.log", "/etc/nginx/api-test.conf")
	t.Cleanup(func() { nginx_log.RemoveLogPathsFromConfig("/etc/nginx/api-test.conf") })

	list := func(query string) map[string]any {
		t.Helper()
		router := gin.New()
		router.GET("/nginx_logs", GetLogList)
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/nginx_logs?"+query, nil))
		require.Equal(t, http.StatusOK, recorder.Code)

		var body map[string]any
		require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &body))
		return body
	}

	body := list("name=api-test&sort_by=name")
	assert.Contains(t, body, "summary")
	data, ok := body["data"].([]any)
	require.True(t, ok)
	require.Len(t, data, 2, "the rotated file folds into its main log")
	first := data[0].(map[string]any)
	assert.Equal(t, "/var/log/nginx/api-test-a.access.log", first["path"])
	assert.Equal(t, "access", first["type"])
	assert.Equal(t, "/etc/nginx/api-test.conf", first["config_file"])
	assert.Equal(t, "not_indexed", first["index_status"], "nothing is indexed without the indexing services")

	errors := list("name=api-test&type=error")["data"].([]any)
	require.Len(t, errors, 1)
	assert.Equal(t, "/var/log/nginx/api-test-b.error.log", errors[0].(map[string]any)["path"])
}

// TestGetLogListSortDirection sends the queries of the list table: sort_by and
// order together, or neither when no column is sorted.
func TestGetLogListSortDirection(t *testing.T) {
	gin.SetMode(gin.TestMode)

	const configFile = "/etc/nginx/api-sort.conf"
	for _, name := range []string{"api-sort-b.log", "api-sort-c.log", "api-sort-a.log"} {
		nginx_log.AddLogPath("/var/log/nginx/"+name, "access", name, configFile)
	}
	t.Cleanup(func() { nginx_log.RemoveLogPathsFromConfig(configFile) })

	router := gin.New()
	router.GET("/nginx_logs", GetLogList)

	up := []string{"api-sort-a.log", "api-sort-b.log", "api-sort-c.log"}
	down := []string{"api-sort-c.log", "api-sort-b.log", "api-sort-a.log"}
	for query, want := range map[string][]string{
		"":                                up,
		"&sort_by=name&order=asc":         up,
		"&sort_by=name&order=desc":        down,
		"&sort_by=last_indexed&order=asc": up,
		"&sort_by=type&order=desc":        up,
	} {
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/nginx_logs?type=access&name=api-sort&page=1&page_size=20"+query, nil))
		require.Equal(t, http.StatusOK, recorder.Code)

		var body struct {
			Data []nginx_log.NginxLogWithIndex `json:"data"`
		}
		require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &body))
		got := make([]string, 0, len(body.Data))
		for _, item := range body.Data {
			got = append(got, item.Name)
		}
		assert.Equal(t, want, got, "query %q", query)
	}
}
