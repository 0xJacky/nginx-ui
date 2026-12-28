package plugin

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	plugin "github.com/0xJacky/Nginx-UI/internal/plugin"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// listWithLingeringDial serves the marketplace list from two catalogs on one
// host and returns the dial that is still pending afterwards. The first
// catalog answers only once the second one started to dial, so the second
// request takes over the connection of the first and its own dial outlives the
// handler. The returned function lets that dial go on and waits for its end.
func listWithLingeringDial(t *testing.T, engine *gin.Engine) (dialCtx context.Context, finish func()) {
	t.Helper()

	secondDial := make(chan context.Context, 1)
	proceed, finished := make(chan struct{}), make(chan struct{})
	release := sync.OnceFunc(func() { close(proceed) })
	t.Cleanup(release)
	catalog := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		select {
		case ctx := <-secondDial:
			secondDial <- ctx
		case <-time.After(10 * time.Second):
			t.Error("the second catalog was not dialed")
		}
		_, _ = w.Write([]byte(`{"schema_version":1,"plugins":[]}`))
	}))
	t.Cleanup(catalog.Close)

	var dials atomic.Int32
	transport := &http.Transport{DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
		dialer := &net.Dialer{}
		if dials.Add(1) != 2 {
			return dialer.DialContext(ctx, network, address)
		}
		defer close(finished)
		secondDial <- ctx
		<-proceed
		return dialer.DialContext(ctx, network, address)
	}}
	previous := http.DefaultTransport
	http.DefaultTransport = transport
	t.Cleanup(func() {
		http.DefaultTransport = previous
		transport.CloseIdleConnections()
	})

	settings.PluginSettings.MarketplaceSources = []string{catalog.URL + "/a.json", catalog.URL + "/b.json"}
	plugin.GetManager().Marketplace().ClearCache()
	recorder := serve(engine, httptest.NewRequest(http.MethodGet, "/api/plugins/marketplace", nil))
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())

	return <-secondDial, func() {
		release()
		<-finished
	}
}

// net/http can dial on after the request that asked for the connection was
// answered over another one. That dial must not read the gin context, which
// gin resets for the next request. The race detector reports it if it does.
func TestMarketplaceDialMayOutliveTheRequest(t *testing.T) {
	setupManager(t)
	newMarketplaceFixture(t)
	restore := plugin.SetOfficialSourceForTesting("")
	t.Cleanup(restore)

	engine := gin.New()
	InitMarketplaceRouter(engine.Group("/api"))
	engine.GET("/ping", func(c *gin.Context) { c.Status(http.StatusNoContent) })

	// Under the race detector sync.Pool drops some of the contexts, so one
	// round does not always reuse the context of the list request.
	for range 5 {
		dialCtx, finish := listWithLingeringDial(t, engine)

		var next sync.WaitGroup
		next.Go(finish)
		for range 20 {
			serve(engine, httptest.NewRequest(http.MethodGet, "/ping", nil))
		}
		next.Wait()

		assert.Nil(t, dialCtx.Value(gin.ContextKey), "the dial holds the gin context")
	}
}

// The marketplace handlers hand on the context of the HTTP request,
// not the gin context. A client trace is only visible through the former.
func TestOutboundRequestsUseTheRequestContext(t *testing.T) {
	manager := setupManager(t)
	fixture := newMarketplaceFixture(t)
	const id = "com.example.alpha"
	fixture.publish(t, marketplaceTestManifest(id, "1.0.0"), nil)
	installTestPlugin(t, manager, webappManifest("com.example.installed"), nil, true)

	params := gin.Params{{Key: "id", Value: id}}
	for _, tc := range []struct {
		name, method, body string
		handler            gin.HandlerFunc
	}{
		{"list", http.MethodGet, "", GetMarketplaceList},
		{"detail", http.MethodGet, "", GetMarketplacePlugin},
		{"updates", http.MethodGet, "", GetPluginUpdates},
		{"probe", http.MethodPost, `{"url":"` + fixture.sourceURL() + `"}`, ProbeMarketplaceSource},
		{"install", http.MethodPost, `{"id":"` + id + `"}`, InstallFromMarketplace},
	} {
		t.Run(tc.name, func(t *testing.T) {
			manager.Marketplace().ClearCache()
			c, recorder := newContext(tc.method, "/", strings.NewReader(tc.body), params)
			var connections atomic.Int32
			c.Request = c.Request.WithContext(httptrace.WithClientTrace(c.Request.Context(), &httptrace.ClientTrace{
				GotConn: func(httptrace.GotConnInfo) { connections.Add(1) },
			}))
			tc.handler(c)
			require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
			assert.Positive(t, connections.Load())
		})
	}
}

// The contexts keep what the gin context offered: its values, and no
// cancellation when the client disconnects.
func TestOutboundContextKeepsValuesAndIgnoresDisconnect(t *testing.T) {
	c, _ := newContext(http.MethodGet, "/", nil, nil)
	disconnected, disconnect := context.WithCancel(c.Request.Context())
	c.Request = c.Request.WithContext(disconnected)
	c.Set("key", "value")
	disconnect()

	for name, ctx := range map[string]context.Context{"outbound": outbound(c), "detach": detach(c)} {
		assert.Equal(t, "value", ctx.Value("key"), name)
		assert.NoError(t, ctx.Err(), name)
		assert.Nil(t, ctx.Value(gin.ContextKey), "%s holds the gin context", name)
	}
}
