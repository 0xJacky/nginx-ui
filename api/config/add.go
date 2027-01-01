package config

import (
	"net/http"
	"time"

	"github.com/0xJacky/Nginx-UI/api"
	"github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/internal/helper"
	"github.com/0xJacky/Nginx-UI/internal/middleware"
	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/internal/nodeauth"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/gin-gonic/gin"
	"github.com/uozi-tech/cosy"
)

func AddConfig(c *gin.Context) {
	var json struct {
		config.SyncConfigPayload
		SyncNodeIds []uint64 `json:"sync_node_ids"`
		// AllowRestrictedDirectives asks to keep the restricted js_*, perl*
		// and load_module statements in the content. It is honoured only for
		// an interactive administrator with a verified two-factor session.
		AllowRestrictedDirectives bool `json:"allow_restricted_directives"`
	}

	if !cosy.BindAndValid(c, &json) {
		return
	}

	name := json.Name
	content := json.Content

	// Decode paths from URL encoding
	decodedBaseDir := helper.UnescapeURL(json.BaseDir)
	decodedName := helper.UnescapeURL(name)

	dir, err := config.ResolveConfPath(decodedBaseDir)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	path, err := config.ResolveConfPath(decodedBaseDir, decodedName)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	allowRestricted := api.AllowRestrictedDirectives(c, json.AllowRestrictedDirectives)
	if err = config.ValidateConfigFileForCaller(path, content, allowRestricted, middleware.ActsForServiceToken(c)); err != nil {
		api.ConfigSaveError(c, path, content, err)
		return
	}

	if rejectManagedSiteFile(c, path) {
		return
	}

	if !json.Overwrite {
		exists, existsErr := nginx.Exists(path)
		if existsErr != nil {
			cosy.ErrHandler(c, existsErr)
			return
		}
		if exists {
			c.JSON(http.StatusNotAcceptable, gin.H{
				"message": "File exists",
			})
			return
		}
	}

	// check if the dir exists, if not, use mkdirAll to create the dir
	dirExists, err := nginx.Exists(dir)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	if !dirExists {
		err = nginx.MkdirAll(dir, 0755)
		if err != nil {
			cosy.ErrHandler(c, err)
			return
		}
	}

	// Hold the apply lock for the whole write -> test -> reload sequence so a
	// concurrent mutation cannot make this request fail on somebody else's file.
	release := config.LockApply()
	defer release()

	tx := &config.FileTransaction{}
	if err = tx.Write(path, []byte(content), 0644); err != nil {
		cosy.ErrHandler(c, config.RollbackError(err, tx.Rollback))
		return
	}

	// A file Nginx rejects must not survive on disk. The running instance keeps
	// its valid in-memory configuration, so an untested write only breaks the
	// next Nginx start. A newly created file is removed by the rollback.
	if err = tx.TestAndReload(); err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	api.RecordRestrictedDirectiveSave(c, path, content, allowRestricted)

	syncNodeIDs, syncOverwrite := json.SyncNodeIds, json.Overwrite
	q := query.Config
	// The deploy targets are this node's own setting. Another node replicates
	// the file without them, so the stored ones survive the record's
	// replacement below.
	if nodeauth.IsReplicated(c.Request.Context()) && json.SyncNodeIds == nil {
		stored, findErr := q.Where(q.Filepath.Eq(path)).Limit(1).Find()
		if findErr != nil {
			cosy.ErrHandler(c, findErr)
			return
		}
		if len(stored) > 0 {
			syncNodeIDs, syncOverwrite = stored[0].SyncNodeIds, stored[0].SyncOverwrite
		}
	}

	_, err = q.Where(q.Filepath.Eq(path)).Delete()
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	cfg := &model.Config{
		Name:          name,
		Filepath:      path,
		SyncNodeIds:   syncNodeIDs,
		SyncOverwrite: syncOverwrite,
	}

	err = q.Create(cfg)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	err = config.SyncToRemoteServer(c.Request.Context(), cfg, api.ActorName(c))
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	c.JSON(http.StatusOK, config.Config{
		Name:       name,
		Content:    content,
		FilePath:   path,
		ModifiedAt: time.Now(),
	})
}
