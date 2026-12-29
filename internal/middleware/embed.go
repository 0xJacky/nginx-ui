//go:build !unembed

package middleware

import (
	"io/fs"

	"github.com/0xJacky/Nginx-UI/app"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/uozi-tech/cosy/logger"
)

// ServeStatic serves the web app that is embedded in the binary.
func ServeStatic() gin.HandlerFunc {
	fsys, err := app.GetDistFS()
	if err == nil {
		fsys, err = fs.Sub(fsys, "dist")
	}
	if err != nil {
		logger.Fatal("Open the embedded web app:", err)
	}
	return serveAssets(fsys, settings.BuildTime())
}
