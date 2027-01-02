package sites

import (
	"net/http"

	"github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/internal/helper"
	"github.com/0xJacky/Nginx-UI/internal/middleware"
	"github.com/0xJacky/Nginx-UI/internal/site"
	"github.com/gin-gonic/gin"
	"github.com/uozi-tech/cosy"
)

func DuplicateSite(c *gin.Context) {
	// Source name
	src := helper.UnescapeURL(c.Param("name"))
	if rejectInvalidSiteName(c, src) {
		return
	}

	// Destination name
	var json struct {
		Name string `json:"name" binding:"required"`
	}

	if !cosy.BindAndValid(c, &json) {
		return
	}
	if rejectInvalidSiteName(c, json.Name) {
		return
	}

	if middleware.ActsForServiceToken(c) {
		srcPath, pathErr := site.ResolveAvailablePath(src)
		if pathErr != nil {
			cosy.ErrHandler(c, pathErr)
			return
		}
		if err := config.ValidateConfigPathDataDirServe(srcPath); err != nil {
			cosy.ErrHandler(c, err)
			return
		}
	}

	err := site.Duplicate(src, json.Name)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "ok",
	})
}
