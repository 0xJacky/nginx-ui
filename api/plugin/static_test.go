package plugin

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/plugin/protocol"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// documentPayloads are files a browser renders as a document when it opens
// their URL in a tab. Each one runs a script unless the response is sandboxed.
var documentPayloads = map[string]string{
	// No extension: the server sniffs the body as text/html.
	"payload": "<html><script>alert(document.domain)</script></html>",
	"p.svg":   `<svg xmlns="http://www.w3.org/2000/svg"><script>alert(document.domain)</script></svg>`,
	"p.xhtml": `<html xmlns="http://www.w3.org/1999/xhtml"><script>alert(document.domain)</script></html>`,
	"p.html":  "<script>alert(document.domain)</script>",
	"P.HTM":   "<script>alert(document.domain)</script>",
}

// assertSandboxed checks the headers every response of a plugin static route
// carries, whatever its status.
func assertSandboxed(t *testing.T, header http.Header, target string) {
	t.Helper()
	assert.Equal(t, pageSandboxCSP, header.Get("Content-Security-Policy"), target)
	assert.Equal(t, "nosniff", header.Get("X-Content-Type-Options"), target)
}

func TestStaticRoutesSandboxEveryResponse(t *testing.T) {
	manager := setupManager(t)

	// A pages only plugin: without a bundle path the webapp route is still
	// rooted at webapp/.
	pagesOnly := webappManifest("official.pages")
	pagesOnly.Webapp = &protocol.ManifestWebapp{Pages: []protocol.ManifestPage{
		{Path: "status", Title: map[string]string{"en": "Status"}, File: "pages/index.html"},
	}}
	pagesFiles := map[string]string{"pages/index.html": "<h1>status</h1>"}
	for name, body := range documentPayloads {
		pagesFiles["webapp/"+name] = body
		pagesFiles["pages/"+name] = body
	}
	installTestPlugin(t, manager, pagesOnly, pagesFiles, true)

	bundleFiles := map[string]string{"webapp/main.js": "export default {}"}
	for name, body := range documentPayloads {
		bundleFiles["webapp/"+name] = body
	}
	installTestPlugin(t, manager, webappManifest("official.bundle"), bundleFiles, true)

	engine := gin.New()
	InitStaticRouter(engine)

	for _, prefix := range []string{
		"/plugins/official.pages/webapp/",
		"/plugins/official.pages/pages/",
		"/plugins/official.bundle/webapp/",
	} {
		for name, body := range documentPayloads {
			target := prefix + name
			recorder := getStatic(engine, target, "")
			require.Equal(t, http.StatusOK, recorder.Code, target)
			assert.Equal(t, body, recorder.Body.String(), target)
			assertSandboxed(t, recorder.Header(), target)
		}

		// Error responses carry the headers too.
		for _, missing := range []string{"missing", "missing.svg", "..%2fplugin.json", ""} {
			target := prefix + missing
			recorder := getStatic(engine, target, "")
			assert.Equal(t, http.StatusNotFound, recorder.Code, target)
			assertSandboxed(t, recorder.Header(), target)
		}
	}

	// A range request and a revalidation answer with the headers too.
	ranged := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/plugins/official.pages/webapp/payload", nil)
	request.Header.Set("Range", "bytes=0-5")
	engine.ServeHTTP(ranged, request)
	require.Equal(t, http.StatusPartialContent, ranged.Code)
	assert.Equal(t, "<html>", ranged.Body.String())
	assertSandboxed(t, ranged.Header(), "range")

	first := getStatic(engine, "/plugins/official.pages/webapp/p.svg", "")
	require.Equal(t, http.StatusOK, first.Code)
	revalidated := getStatic(engine, "/plugins/official.pages/webapp/p.svg", first.Header().Get("Last-Modified"))
	require.Equal(t, http.StatusNotModified, revalidated.Code)
	assertSandboxed(t, revalidated.Header(), "revalidation")

	// An unknown plugin and an invalid id are refused with the headers as well.
	for _, target := range []string{
		"/plugins/official.ghost/webapp/payload",
		"/plugins/official.ghost/pages/payload",
		"/plugins/Not_A_Valid_ID/webapp/payload",
	} {
		recorder := getStatic(engine, target, "")
		assert.Equal(t, http.StatusNotFound, recorder.Code, target)
		assertSandboxed(t, recorder.Header(), target)
	}
}

// TestStaticRoutesKeepBundleContentTypes guards the assets the host loads as
// subresources: nosniff makes the browser refuse a script or a stylesheet
// whose Content-Type does not match, so every bundle file type has to keep its
// own. Browsers ignore the sandbox policy on script and style subresources.
func TestStaticRoutesKeepBundleContentTypes(t *testing.T) {
	manager := setupManager(t)
	manifest := webappManifest("official.alpha")
	manifest.Webapp.StylePath = "webapp/style.css"
	manifest.Webapp.Chunks = map[string]string{"charts": "webapp/chunks/charts.js"}
	installTestPlugin(t, manager, manifest, map[string]string{
		"webapp/main.js":          "(function(){})()",
		"webapp/main.mjs":         "export default {}",
		"webapp/style.css":        "a{color:red}",
		"webapp/chunks/charts.js": "(function(){})()",
		"webapp/icon.svg":         `<svg xmlns="http://www.w3.org/2000/svg"></svg>`,
		"webapp/icon.png":         "\x89PNG\r\n\x1a\n",
		"webapp/data.json":        "{}",
		"webapp/font.woff2":       "wOF2",
	}, true)

	engine := gin.New()
	InitStaticRouter(engine)

	for name, want := range map[string]string{
		"main.js":          "text/javascript",
		"main.mjs":         "text/javascript",
		"style.css":        "text/css",
		"chunks/charts.js": "text/javascript",
		"icon.svg":         "image/svg+xml",
		"icon.png":         "image/png",
		"data.json":        "application/json",
		"font.woff2":       "font/woff2",
	} {
		target := "/plugins/official.alpha/webapp/" + name
		recorder := getStatic(engine, target, "")
		require.Equal(t, http.StatusOK, recorder.Code, target)
		assert.Contains(t, recorder.Header().Get("Content-Type"), want, target)
		assertSandboxed(t, recorder.Header(), target)
	}
}
