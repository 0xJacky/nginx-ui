package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newAssetRouter() *gin.Engine {
	dist := fstest.MapFS{
		"index.html":             {Data: []byte("<html></html>")},
		"favicon.svg":            {Data: []byte("<svg/>")},
		"assets/index-abc.js":    {Data: []byte("plain")},
		"assets/index-abc.js.gz": {Data: []byte("compressed")},
		"assets/small-def.css":   {Data: []byte("a{}")},
	}
	r := gin.New()
	r.Use(serveAssets(dist, time.Date(2026, 12, 29, 0, 0, 0, 0, time.FixedZone("CST", 8*3600))))
	r.GET("/api/sites/:name", func(c *gin.Context) { c.String(http.StatusOK, "site") })
	return r
}

func getAsset(r http.Handler, target string, headers map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, target, nil)
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	recorder := httptest.NewRecorder()
	r.ServeHTTP(recorder, req)
	return recorder
}

func TestHashedAssetsAreCompressedAndCachedForGood(t *testing.T) {
	r := newAssetRouter()

	got := getAsset(r, "/assets/index-abc.js", map[string]string{"Accept-Encoding": "gzip, deflate, br"})
	require.Equal(t, http.StatusOK, got.Code)
	assert.Equal(t, "compressed", got.Body.String())
	assert.Equal(t, "gzip", got.Header().Get("Content-Encoding"))
	assert.Equal(t, "Accept-Encoding", got.Header().Get("Vary"))
	assert.Equal(t, "text/javascript; charset=utf-8", got.Header().Get("Content-Type"))
	assert.Equal(t, "public, max-age=31536000, immutable", got.Header().Get("Cache-Control"))

	for _, encoding := range []string{"", "br", "gzip;q=0", "gzip; q=0.0"} {
		got = getAsset(r, "/assets/index-abc.js", map[string]string{"Accept-Encoding": encoding})
		assert.Equal(t, "plain", got.Body.String(), encoding)
		assert.Empty(t, got.Header().Get("Content-Encoding"), encoding)
		assert.Equal(t, "Accept-Encoding", got.Header().Get("Vary"), encoding)
	}

	got = getAsset(r, "/assets/small-def.css", map[string]string{"Accept-Encoding": "gzip"})
	assert.Equal(t, "a{}", got.Body.String())
}

func TestIndexIsRevalidatedOnEveryVisit(t *testing.T) {
	r := newAssetRouter()

	for _, target := range []string{"/", "/index.html"} {
		got := getAsset(r, target, nil)
		require.Equal(t, http.StatusOK, got.Code, target)
		assert.Equal(t, "<html></html>", got.Body.String())
		assert.Equal(t, "no-cache", got.Header().Get("Cache-Control"))
		// A build time in another zone still has to be sent in GMT.
		assert.Equal(t, "Mon, 28 Dec 2026 16:00:00 GMT", got.Header().Get("Last-Modified"))

		again := getAsset(r, target, map[string]string{"If-Modified-Since": got.Header().Get("Last-Modified")})
		assert.Equal(t, http.StatusNotModified, again.Code)
	}
}

// Every URL with "js" in it used to get the caching headers of the scripts, so
// a browser could show an outdated configuration of a site named like this one.
func TestAPIResponsesGetNoAssetHeaders(t *testing.T) {
	r := newAssetRouter()

	got := getAsset(r, "/api/sites/nodejs.example.com", nil)
	require.Equal(t, http.StatusOK, got.Code)
	assert.Empty(t, got.Header().Get("Cache-Control"))
	assert.Empty(t, got.Header().Get("Last-Modified"))

	for _, target := range []string{"/assets", "/assets/", "/missing.js", "/../go.mod"} {
		got = getAsset(r, target, nil)
		assert.Equal(t, http.StatusNotFound, got.Code, target)
		assert.Empty(t, got.Header().Get("Cache-Control"), target)
	}
}
