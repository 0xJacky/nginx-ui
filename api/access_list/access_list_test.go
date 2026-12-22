package access_list

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestModifyAccessListReportsApplyState(t *testing.T) {
	router := newControlRouter(t)
	router.POST("access_lists/:id", ModifyAccessList)
	previous := settings.NginxSettings.ConfigDir
	settings.NginxSettings.ConfigDir = t.TempDir()
	t.Cleanup(func() { settings.NginxSettings.ConfigDir = previous })

	payload := gin.H{"name": "LAN", "fallback": "deny", "min_reload_interval": 30}
	w := postJSON(router, "/access_lists/1", payload)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var body map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.Equal(t, "not_enabled", body["apply_state"])
	assert.Equal(t, false, body["reload_pending"])
	assert.NotContains(t, body, "reload_at")

	for _, interval := range []int{-1, 3601} {
		payload["min_reload_interval"] = interval
		w = postJSON(router, "/access_lists/1", payload)
		assert.NotEqual(t, http.StatusOK, w.Code, "interval %d", interval)
	}
}
