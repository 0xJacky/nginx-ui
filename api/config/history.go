package config

import (
	"github.com/0xJacky/Nginx-UI/api"
	"github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/internal/helper"
	"github.com/0xJacky/Nginx-UI/internal/middleware"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/gin-gonic/gin"
	"github.com/uozi-tech/cosy"
	"gorm.io/gorm"
)

func GetConfigHistory(c *gin.Context) {
	// SetEqual("filepath") compares the raw query value against the stored
	// column, which stops matching once the client sends the path base64url
	// encoded to get it past a WAF. Decode first, then filter on the real path.
	core := cosy.Core[model.ConfigBackup](c)

	if filepath, _ := helper.DecodePathParam(c.Query("filepath")); filepath != "" {
		core = core.GormScope(func(tx *gorm.DB) *gorm.DB {
			return tx.Where("filepath = ?", filepath)
		})
	}

	// History keeps earlier revisions of every file saved through the editor,
	// including secret files and Nginx UI data files, so service tokens get
	// the same redaction as a direct file read, also when a controller relays it.
	if middleware.WithholdSecretFiles(c) {
		core.SetTransformer(config.SecretBackupRedactor(config.SecretFileReferences()))
	} else if middleware.WithholdDataFiles(c) {
		core.SetTransformer(config.DataFileBackupRedactor())
	}

	// Revisions are listed by when they were saved.
	api.SortableColumns(core, "created_at", "updated_at").PagingList()
}
