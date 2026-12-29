package middleware

import (
	"io"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

const (
	// The build puts a hash of the content into the name of every file below
	// assets/, so a new release never reuses the URL of an old file.
	hashedAssetCache = "public, max-age=31536000, immutable"
	// Everything else keeps its name, index.html above all, and has to be
	// checked against the running version.
	namedAssetCache = "no-cache"
)

// serveAssets answers requests for the files in dist and leaves every other
// request to the next handler. Clients that accept gzip get the copy with the
// .gz suffix the build writes next to a file, so nothing is compressed while
// serving. modTime is the time of the build: embedded files have none.
func serveAssets(dist fs.FS, modTime time.Time) gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead {
			return
		}

		name := strings.TrimPrefix(path.Clean("/"+c.Request.URL.Path), "/")
		if name == "" {
			name = "index.html"
		}
		file, ok := openAsset(dist, name)
		if !ok {
			return
		}
		defer file.Close()

		cacheControl := namedAssetCache
		if strings.HasPrefix(name, "assets/") {
			cacheControl = hashedAssetCache
		}
		c.Header("Cache-Control", cacheControl)

		if compressed, found := openAsset(dist, name+".gz"); found {
			defer compressed.Close()
			c.Writer.Header().Add("Vary", "Accept-Encoding")
			if acceptsGzip(c.GetHeader("Accept-Encoding")) {
				c.Header("Content-Encoding", "gzip")
				file = compressed
			}
		}

		// The name decides the content type, also for the compressed copy.
		http.ServeContent(c.Writer, c.Request, name, modTime, file)
		c.Abort()
	}
}

type assetFile interface {
	fs.File
	io.ReadSeeker
}

func openAsset(dist fs.FS, name string) (assetFile, bool) {
	file, err := dist.Open(name)
	if err != nil {
		return nil, false
	}
	asset, seekable := file.(assetFile)
	info, err := file.Stat()
	if err != nil || !seekable || !info.Mode().IsRegular() {
		_ = file.Close()
		return nil, false
	}
	return asset, true
}

func acceptsGzip(header string) bool {
	for encoding := range strings.SplitSeq(header, ",") {
		name, params, _ := strings.Cut(encoding, ";")
		if strings.TrimSpace(name) != "gzip" {
			continue
		}
		quality := strings.TrimRight(strings.ReplaceAll(params, " ", ""), "0")
		return quality != "q=" && quality != "q=0."
	}
	return false
}
