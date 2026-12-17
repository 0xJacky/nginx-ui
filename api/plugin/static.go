package plugin

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"

	plugin "github.com/0xJacky/Nginx-UI/internal/plugin"
	"github.com/gin-gonic/gin"
)

// pageSandboxCSP isolates a static page from the host origin. It is sent with
// the page itself, so opening the HTML file directly is sandboxed as well as
// embedding it in the host frame. `allow-scripts` keeps zero-build pages
// working; the opaque origin cannot reach host storage, cookies or the REST
// API.
const pageSandboxCSP = "sandbox allow-scripts"

// ServeWebapp serves the browser bundle of an enabled plugin.
func ServeWebapp(c *gin.Context) {
	serveStatic(c, "webapp")
}

// ServePage serves a zero-build iframe page of an enabled plugin.
func ServePage(c *gin.Context) {
	serveStatic(c, "pages")
}

// serveStatic serves one file inside a plugin directory. The id is validated
// before it reaches the filesystem, and the file is opened through an
// os.Root, so neither the path nor a symlink can lead outside the directory
// the route is rooted at.
func serveStatic(c *gin.Context, kind string) {
	// Set before any validation, so an early abort of the page route still
	// carries the sandbox policy.
	if kind == "pages" {
		c.Header("Content-Security-Policy", pageSandboxCSP)
	}

	id := c.Param("id")
	if !plugin.IsValidID(id) {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}

	rel := strings.TrimPrefix(c.Param("filepath"), "/")
	if rel == "" || strings.ContainsRune(rel, 0) {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}

	dir, err := plugin.GetManager().StaticRoot(id, kind)
	if err != nil {
		// The plugin pages show the icon of a disabled plugin as well.
		dir, err = plugin.GetManager().IconRoot(id, kind, rel)
	}
	if err != nil {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}

	root, err := os.OpenRoot(dir)
	if err != nil {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}
	defer root.Close()

	file, err := root.Open(filepath.FromSlash(rel))
	if err != nil {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}
	// A manifest may root its bundle at the plugin directory, so the browser
	// routes never hand out the manifest itself, under any name, or anything
	// runnable.
	if manifest, err := root.Stat(plugin.ManifestFileName); err == nil && os.SameFile(info, manifest) {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}
	if info.Mode().Perm()&0o111 != 0 {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}

	// Every HTML document served from a plugin root is sandboxed. The webapp
	// route reaches page HTML when the manifest roots its bundle at the plugin
	// directory, so the header cannot depend on the route alone.
	if kind != "pages" && isHTMLFileName(info.Name()) {
		c.Header("Content-Security-Policy", pageSandboxCSP)
	}

	// Browsers revalidate on every load, so an upgraded plugin shows up
	// without a host restart. ServeContent answers with 304 from the mtime.
	c.Header("Cache-Control", "no-cache")
	// ServeFile would redirect a request for index.html to its directory,
	// which has no route, so the content is served directly.
	http.ServeContent(c.Writer, c.Request, info.Name(), info.ModTime(), file)
}

// isHTMLFileName reports whether name has an HTML document extension.
func isHTMLFileName(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".html", ".htm":
		return true
	default:
		return false
	}
}
