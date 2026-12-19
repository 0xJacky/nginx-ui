package geolite

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"
)

// Two downloads would write the same files at once, so a second session is
// turned away while one runs.
func TestDownloadGeoLiteDBRefusesConcurrentDownload(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/geolite/download", DownloadGeoLiteDB)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)

	downloading.Lock()
	t.Cleanup(downloading.Unlock)

	url := "ws" + strings.TrimPrefix(server.URL, "http") + "/geolite/download"
	ws, _, err := websocket.DefaultDialer.Dial(url, http.Header{"Origin": {server.URL}})
	require.NoError(t, err)
	defer ws.Close()

	require.NoError(t, ws.SetReadDeadline(time.Now().Add(5*time.Second)))
	var first DownloadProgressResp
	require.NoError(t, ws.ReadJSON(&first))
	require.Equal(t, StatusError, first.Status)
	require.Equal(t, "Another download is already in progress", first.Message)

	// The session ends without starting a download.
	_, _, err = ws.ReadMessage()
	require.Error(t, err)
}
