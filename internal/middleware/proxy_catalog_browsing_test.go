package middleware_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	eventapi "github.com/0xJacky/Nginx-UI/api/event"
	pluginapi "github.com/0xJacky/Nginx-UI/api/plugin"
	"github.com/0xJacky/Nginx-UI/internal/middleware"
	"github.com/0xJacky/Nginx-UI/internal/nodeauth"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type relayedCatalog struct {
	Plugins []struct{ ID, Source string }
	Sources []struct{ URL string }
	Plugin  struct{ ID, Source string }
}

// A node knows its catalogs only by their full URL and compares the source
// parameter with it. A read-only caller of the controller still selects a
// catalog by the name the controller showed.
func TestRelayedCatalogBrowsing(t *testing.T) {
	state := setupStoredSecretReadEndpoints(t)
	sources := []string{
		"https://u:MARK-one@c.example/index.json",
		"https://u:MARK-two@c.example/index.json",
		"https://c.example/index.json",
	}
	ids := []string{"com.example.one", "com.example.two", "com.example.plain"}

	var requested []string
	child := gin.New()
	child.GET("/api/plugins/marketplace", func(c *gin.Context) {
		requested = append(requested, c.Query("source"))
		plugins, listed := []gin.H{}, []gin.H{}
		for i, source := range sources {
			listed = append(listed, gin.H{"url": source})
			if selected := c.Query("source"); selected == "" || selected == source {
				plugins = append(plugins, gin.H{"id": ids[i], "source": source})
			}
		}
		c.JSON(http.StatusOK, gin.H{"plugins": plugins, "sources": listed, "keyword": c.Query("keyword")})
	})
	child.GET("/api/plugins/marketplace/:id", func(c *gin.Context) {
		requested = append(requested, c.Query("source"))
		for i, id := range ids {
			if selected := c.Query("source"); id == c.Param("id") && (selected == "" || selected == sources[i]) {
				c.JSON(http.StatusOK, gin.H{"plugin": gin.H{"id": id, "source": sources[i]}})
				return
			}
		}
		c.JSON(http.StatusInternalServerError, gin.H{"code": 55112})
	})
	nodeID := startListSearchChild(t, "catalog-child", child)

	controller := gin.New()
	pluginapi.InitMarketplaceRouter(controller.Group("/api", middleware.AuthRequired(), middleware.Proxy()))
	browse := func(token, path, source string) (relayedCatalog, string) {
		t.Helper()
		response := storedSecretRequest(controller, path+"?keyword=k&source="+url.QueryEscape(source), token, nodeID)
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		var answer relayedCatalog
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &answer))
		return answer, response.Body.String()
	}
	const list = "/api/plugins/marketplace"

	for name, token := range map[string]string{"reader": state.readToken, "writer": state.writeToken, "administrator": state.adminToken} {
		listed, body := browse(token, list, "")
		assert.Equal(t, name != "reader", strings.Contains(body, "MARK"), name)
		assert.Contains(t, body, `"keyword":"k"`)
		require.Len(t, listed.Plugins, len(ids))
		for i, id := range ids {
			selected, body := browse(token, list, listed.Sources[i].URL)
			require.Len(t, selected.Plugins, 1, name)
			assert.Equal(t, id, selected.Plugins[0].ID, name)
			assert.Equal(t, listed.Sources[i].URL, selected.Plugins[0].Source, name)
			assert.Equal(t, name != "reader", strings.Contains(body, "MARK"), name)

			detail, _ := browse(token, list+"/"+id, listed.Sources[i].URL)
			assert.Equal(t, listed.Sources[i].URL, detail.Plugin.Source, name)
		}
	}

	// The node must not see what a read-only caller asks for: it would tell a
	// right guess of a password from a wrong one.
	requested = nil
	guessed, _ := browse(state.readToken, list, sources[0])
	assert.Empty(t, guessed.Plugins)
	assert.Equal(t, []string{""}, requested)
}

// The controller redacts the event feed itself for a read-only caller, so the
// feed of a node that knows nothing of it is covered. Others get the messages of
// the node as they are.
func TestRelayedEventFeedHidesCredentials(t *testing.T) {
	state := setupStoredSecretReadEndpoints(t)
	const first = `{"event":"notification","data":{"title":"Plugin updates available","details":{"updates":[{"source":"https://u:MARK@c.example/index.json"}]}}}`
	const second = `{"event":"plugin_install_progress","data":{"message":"Get \"https://MARK@c.example\": EOF"}}`
	const last = `{"data":"","event":"heartbeat"}`
	undecodable := []string{`"https://u:MARK@c.example"`, `["https://u:MARK@c.example"]`, `{"data":"https://u:MARK@c.example"`, `null`}
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	answer := func(c *gin.Context) {
		_, authenticated := c.Get(nodeauth.GinPrincipalKey)
		assert.True(t, authenticated, "the handshake is signed")
		assert.Empty(t, c.GetHeader("Authorization"))
		assert.Equal(t, "1", c.Query("kept"))
		conn, err := upgrader.Upgrade(c.Writer, c.Request, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		pong := make(chan struct{}, 1)
		conn.SetPongHandler(func(string) error { pong <- struct{}{}; return nil })
		_ = conn.WriteMessage(websocket.TextMessage, []byte(first))
		_ = conn.WriteMessage(websocket.PingMessage, []byte("p"))
		left := make(chan struct{})
		go func() {
			defer close(left)
			for {
				if _, _, err := conn.ReadMessage(); err != nil {
					return
				}
			}
		}()
		select {
		case <-pong:
		case <-time.After(5 * time.Second):
			t.Error("the ping was not answered")
		}
		_ = conn.WriteMessage(websocket.TextMessage, []byte(second))
		for _, message := range undecodable {
			_ = conn.WriteMessage(websocket.TextMessage, []byte(message))
		}
		_ = conn.WriteMessage(websocket.BinaryMessage, []byte("https://u:MARK@c.example"))
		_ = conn.WriteMessage(websocket.TextMessage, []byte(last))
		<-left
	}
	child := gin.New()
	child.GET("/api/events", middleware.AuthRequiredWS(), answer)
	nodeID := startListSearchChild(t, "event-child", child)
	refusing := gin.New()
	refusing.GET("/api/events", func(c *gin.Context) { c.String(http.StatusTeapot, strings.Repeat("refused", 1000)) })
	refusingID := startListSearchChild(t, "refusing-child", refusing)

	controller := gin.New()
	eventapi.InitRouter(controller.Group("/api", middleware.AuthRequiredWS(), middleware.ProxyWs()))
	server := httptest.NewServer(controller)
	t.Cleanup(server.Close)
	dial := func(token string, node uint64) (*websocket.Conn, *http.Response, error) {
		return websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"/api/events?kept=1",
			http.Header{"Authorization": {"Bearer " + token}, "X-Node-ID": {strconv.FormatUint(node, 10)}})
	}

	for token, readOnly := range map[string]bool{state.readToken: true, state.writeToken: false} {
		conn, _, err := dial(token, nodeID)
		require.NoError(t, err)
		_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
		for _, sent := range []string{first, second} {
			_, message, err := conn.ReadMessage()
			require.NoError(t, err)
			if readOnly {
				assert.NotContains(t, string(message), "MARK")
				assert.Contains(t, string(message), "c.example")
			} else {
				assert.Equal(t, sent, string(message))
			}
		}
		// What cannot be checked is left out, and the feed goes on.
		var rest []string
		for len(rest) == 0 || rest[len(rest)-1] != last {
			_, message, err := conn.ReadMessage()
			require.NoError(t, err)
			rest = append(rest, string(message))
		}
		if readOnly {
			assert.Equal(t, []string{last}, rest)
		} else {
			assert.Equal(t, append(slices.Clone(undecodable), "https://u:MARK@c.example", last), rest)
		}
		_ = conn.Close()

		_, response, err := dial(token, refusingID)
		require.Error(t, err)
		require.NotNil(t, response)
		assert.Equal(t, http.StatusTeapot, response.StatusCode)
		_, err = io.ReadAll(response.Body)
		assert.NoError(t, err)
	}
}
