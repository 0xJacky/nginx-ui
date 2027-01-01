package config

import (
	"net/http"
	"path/filepath"
	"strings"

	"github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/internal/helper"
	"github.com/0xJacky/Nginx-UI/internal/middleware"
	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/gin-gonic/gin"
	"github.com/uozi-tech/cosy"
)

func Rename(c *gin.Context) {
	var json struct {
		BasePath    string   `json:"base_path"`
		OrigName    string   `json:"orig_name"`
		NewName     string   `json:"new_name"`
		SyncNodeIds []uint64 `json:"sync_node_ids" gorm:"serializer:json"`
	}
	if !cosy.BindAndValid(c, &json) {
		return
	}

	if json.OrigName == json.NewName {
		c.JSON(http.StatusOK, gin.H{
			"message": "ok",
		})
		return
	}

	// Decode paths from URL encoding
	decodedBasePath := helper.UnescapeURL(json.BasePath)

	decodedOrigName := helper.UnescapeURL(json.OrigName)

	decodedNewName := helper.UnescapeURL(json.NewName)

	origFullPath, err := config.ResolveConfPath(decodedBasePath, decodedOrigName)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	newFullPath, err := config.ResolveConfPath(decodedBasePath, decodedNewName)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	stat, err := nginx.Stat(origFullPath)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	if !stat.IsDir() && rejectManagedSiteFile(c, origFullPath) {
		return
	}

	if !stat.IsDir() {
		err = config.ValidateConfigFilename(newFullPath)
		if err != nil {
			cosy.ErrHandler(c, err)
			return
		}
	}

	// Nothing may be moved into, out of or over the nginx modules
	// directory, whose files load_module trusts without the two-factor
	// step-up: neither end may lie in it or hold it.
	for _, path := range []string{origFullPath, newFullPath} {
		if err = config.ValidateConfigWritePath(path); err != nil {
			cosy.ErrHandler(c, err)
			return
		}
	}

	if middleware.ActsForServiceToken(c) {
		if err = config.ValidateConfigPathDataDirServe(origFullPath); err != nil {
			cosy.ErrHandler(c, err)
			return
		}
	}

	destinationExists, err := nginx.Exists(newFullPath)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	if destinationExists {
		c.JSON(http.StatusNotAcceptable, gin.H{
			"message": "target file already exists",
		})
		return
	}

	if err = config.Rename(c.Request.Context(), origFullPath, newFullPath, json.SyncNodeIds); err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"path": strings.TrimLeft(filepath.Join(json.BasePath, json.NewName), "/"),
	})
}
