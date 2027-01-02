package streams

import (
	"cmp"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/0xJacky/Nginx-UI/api"
	"github.com/0xJacky/Nginx-UI/internal/clustersync"
	"github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/internal/helper"
	"github.com/0xJacky/Nginx-UI/internal/middleware"
	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/internal/nodeauth"
	"github.com/0xJacky/Nginx-UI/internal/stream"
	"github.com/0xJacky/Nginx-UI/internal/upstream"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/gin-gonic/gin"
	"github.com/samber/lo"
	"github.com/spf13/cast"
	"github.com/uozi-tech/cosy"
	"gorm.io/gorm/clause"
)

type Stream struct {
	ModifiedAt   time.Time            `json:"modified_at"`
	Advanced     bool                 `json:"advanced"`
	Status       config.Status        `json:"status"`
	Name         string               `json:"name"`
	Config       string               `json:"config"`
	Tokenized    *nginx.NgxConfig     `json:"tokenized,omitempty"`
	Filepath     string               `json:"filepath"`
	NamespaceID  uint64               `json:"namespace_id"`
	Namespace    *model.Namespace     `json:"namespace,omitempty"`
	SyncNodeIDs  []uint64             `json:"sync_node_ids" gorm:"serializer:json"`
	ProxyTargets []config.ProxyTarget `json:"proxy_targets,omitempty"`
	// ApplyState is only set in the response of a save.
	ApplyState config.ApplyState `json:"apply_state,omitempty"`
}

// buildProxyTargets processes stream proxy targets similar to list.go logic
func buildStreamProxyTargets(fileName string) []config.ProxyTarget {
	indexedStream := stream.GetIndexedStream(fileName)

	// Convert proxy targets, expanding upstream references
	var proxyTargets []config.ProxyTarget
	upstreamService := upstream.GetUpstreamService()

	for _, target := range indexedStream.ProxyTargets {
		// Check if target.Host is an upstream name
		if upstreamDef, exists := upstreamService.GetUpstreamDefinition(target.Host); exists {
			// Replace with upstream servers
			for _, server := range upstreamDef.Servers {
				proxyTargets = append(proxyTargets, config.ProxyTarget{
					Host: server.Host,
					Port: server.Port,
					Type: server.Type,
				})
			}
		} else {
			// Regular proxy target
			proxyTargets = append(proxyTargets, config.ProxyTarget{
				Host: target.Host,
				Port: target.Port,
				Type: target.Type,
			})
		}
	}

	return proxyTargets
}

func GetStreams(c *gin.Context) {
	// Parse query parameters. The list table sends sort_by and order. order_by
	// and sort are the former names, still accepted from existing API clients.
	options := &stream.ListOptions{
		Search:      c.Query("search"),
		Name:        c.Query("name"),
		Status:      c.Query("status"),
		OrderBy:     cmp.Or(c.Query("sort_by"), c.Query("order_by")),
		Sort:        cmp.Or(c.Query("order"), c.Query("sort"), "desc"),
		NamespaceID: cast.ToUint64(c.Query("namespace_id")),
		// The search matches file content, which read-only service tokens
		// may not read for secret files.
		WithholdSecretFiles: middleware.WithholdSecretFiles(c),
		WithholdDataFiles:   middleware.WithholdDataFiles(c),
	}

	// Get streams from database
	s := query.Stream
	ns := query.Namespace

	// Get environment groups for association
	namespaces, err := ns.Find()
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	// Create environment group map for quick lookup
	namespaceMap := lo.SliceToMap(namespaces, func(item *model.Namespace) (uint64, *model.Namespace) {
		return item.ID, item
	})

	// Get streams with optional filtering
	var streams []*model.Stream
	if options.NamespaceID == 0 {
		// Local tab: load every record so streams of remote-deploy namespaces
		// can be recognized and left out; files without a record would be listed.
		streams, err = s.Find()
	} else {
		// Remote tab: specific namespace
		streams, err = s.Where(s.NamespaceID.Eq(options.NamespaceID)).Find()
	}
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	// Associate streams with their environment groups
	for _, stream := range streams {
		if stream.NamespaceID > 0 {
			stream.Namespace = namespaceMap[stream.NamespaceID]
		}
	}

	// Get stream configurations using the internal logic
	configs, err := stream.GetStreamConfigs(c, options, streams)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"data": configs,
	})
}

func GetStream(c *gin.Context) {
	respondStream(c, "")
}

// respondStream answers with the stream named in the path. A save passes what
// became of the file in the running Nginx.
func respondStream(c *gin.Context, applyState config.ApplyState) {
	name := helper.UnescapeURL(c.Param("name"))

	// streams-available can hold the secret files a stream uses, such as its
	// key passphrases. A caller that may not read them through GET
	// /api/config may not read them here either.
	guard := config.CallerReadGuard(middleware.WithholdSecretFiles(c), middleware.WithholdDataFiles(c))
	info, err := stream.GetStreamInfo(name, guard)
	if api.RespondSecretFileRefusal(c, err) {
		return
	}
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	// Build response based on advanced mode
	response := Stream{
		ModifiedAt:   info.FileInfo.ModTime(),
		Advanced:     info.Model.Advanced,
		Status:       info.Status,
		Name:         name,
		Filepath:     info.Path,
		NamespaceID:  info.Model.NamespaceID,
		Namespace:    info.Model.Namespace,
		SyncNodeIDs:  info.Model.SyncNodeIDs,
		ProxyTargets: buildStreamProxyTargets(name),
		ApplyState:   applyState,
	}

	if info.Model.Advanced {
		response.Config = info.RawContent
	} else {
		response.Config = info.NgxConfig.FmtCode()
		response.Tokenized = info.NgxConfig
	}

	c.JSON(http.StatusOK, response)
}

func SaveStream(c *gin.Context) {
	name := helper.UnescapeURL(c.Param("name"))

	var json struct {
		Content     string   `json:"content" binding:"required,notrim"`
		NamespaceID uint64   `json:"namespace_id"`
		Namespace   string   `json:"namespace"`
		SyncNodeIDs []uint64 `json:"sync_node_ids"`
		Overwrite   bool     `json:"overwrite"`
		PostAction  string   `json:"post_action"`
		// AllowRestrictedDirectives asks to keep the restricted js_*, perl*
		// and load_module statements in the content. It is honoured only for
		// an interactive administrator with a verified two-factor session.
		AllowRestrictedDirectives bool `json:"allow_restricted_directives"`
	}

	// Validate input JSON
	if !cosy.BindAndValid(c, &json) {
		return
	}

	// Save stream configuration using internal logic
	// A sync from another node identifies the namespace by name so both sides
	// group the stream the same way even though their ids differ.
	namespaceID := json.NamespaceID
	if json.Namespace != "" {
		namespaceID = clustersync.ResolveNamespaceIDByName(json.Namespace)
	}

	// The path is resolved before the save so a rejection can name the file
	// the restricted directives were found in.
	path, err := stream.ResolveAvailablePath(name)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	allowRestricted := api.AllowRestrictedDirectives(c, json.AllowRestrictedDirectives)
	refuseDataDirServe := middleware.ActsForServiceToken(c)

	// A replicated save changes this node's own sync targets only when the
	// sender sent some. The namespace is kept in the same way, because
	// SaveStreamConfig ignores a zero id.
	keepSyncNodes := nodeauth.IsReplicated(c.Request.Context()) && json.SyncNodeIDs == nil

	var applyState config.ApplyState
	err = stream.SaveStreamConfig(c.Request.Context(), name, json.Content, namespaceID, json.SyncNodeIDs, json.Overwrite, json.PostAction,
		stream.AllowRestrictedDirectives(allowRestricted), stream.RefuseDataDirServe(refuseDataDirServe),
		stream.KeepSyncNodes(keepSyncNodes), stream.ReportApplyState(&applyState))
	if err != nil {
		api.ConfigSaveError(c, path, json.Content, err)
		return
	}

	api.RecordRestrictedDirectiveSave(c, path, json.Content, allowRestricted)

	// Return the updated stream
	respondStream(c, applyState)
}

func EnableStream(c *gin.Context) {
	name := helper.UnescapeURL(c.Param("name"))
	if rejectInvalidStreamName(c, name) {
		return
	}

	// Enable the stream by creating a symlink in streams-enabled directory
	err := stream.Enable(c.Request.Context(), name,
		stream.RefuseDataDirServe(middleware.ActsForServiceToken(c)))
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "ok",
	})
}

func DisableStream(c *gin.Context) {
	// Disable the stream by removing the symlink from streams-enabled directory
	err := stream.Disable(c.Request.Context(), helper.UnescapeURL(c.Param("name")))
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "ok",
	})
}

func DeleteStream(c *gin.Context) {
	// Delete the stream configuration file and its symbolic link if exists
	err := stream.Delete(c.Request.Context(), helper.UnescapeURL(c.Param("name")))
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "ok",
	})
}

func RenameStream(c *gin.Context) {
	oldName := helper.UnescapeURL(c.Param("name"))
	if rejectInvalidStreamName(c, oldName) {
		return
	}
	var json struct {
		NewName string `json:"new_name"`
	}
	// Validate input JSON
	if !cosy.BindAndValid(c, &json) {
		return
	}
	if rejectInvalidStreamName(c, json.NewName) {
		return
	}

	if middleware.ActsForServiceToken(c) {
		oldPath, pathErr := stream.ResolveAvailablePath(oldName)
		if pathErr != nil {
			cosy.ErrHandler(c, pathErr)
			return
		}
		if err := config.ValidateConfigPathDataDirServe(oldPath); err != nil {
			cosy.ErrHandler(c, err)
			return
		}
	}

	// Rename the stream configuration file
	err := stream.Rename(c.Request.Context(), oldName, json.NewName)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "ok",
	})
}

func BatchUpdateStreams(c *gin.Context) {
	cosy.Core[model.Stream](c).SetValidRules(gin.H{
		"namespace_id": "required",
	}).
		// The client picks streams by name, but cosy only takes primary keys as ids
		// and refuses others when it decodes the payload, so the names are
		// replaced by the ids of the rows before that.
		BeforeDecodeHook(func(ctx *cosy.Ctx[model.Stream]) {
			names := api.BatchIDs(ctx.Payload)
			effectedPath := make([]string, len(names))
			var streams []*model.Stream
			for i, name := range names {
				path, err := stream.ResolveAvailablePath(name)
				if err != nil {
					ctx.AbortWithError(err)
					return
				}

				effectedPath[i] = path
				streams = append(streams, &model.Stream{
					Path: path,
				})
			}
			s := query.Stream
			err := s.Clauses(clause.OnConflict{
				DoNothing: true,
			}).Create(streams...)
			if err != nil {
				ctx.AbortWithError(err)
				return
			}

			rows, err := s.Select(s.ID).Where(s.Path.In(effectedPath...)).Find()
			if err != nil {
				ctx.AbortWithError(err)
				return
			}
			ids := make([]string, len(rows))
			for i, row := range rows {
				ids[i] = strconv.FormatUint(row.ID, 10)
			}
			ctx.Payload["ids"] = ids
		}).BatchModify()
}

func isInvalidStreamName(name string) bool {
	return name == "" || name == "." ||
		strings.ContainsAny(name, `/\`) || strings.Contains(name, "..")
}

// rejectInvalidStreamName responds with 400 and reports whether name failed
// validation, so callers can bail out before it reaches any path expression.
func rejectInvalidStreamName(c *gin.Context, name string) bool {
	if !isInvalidStreamName(name) {
		return false
	}
	c.JSON(http.StatusBadRequest, gin.H{
		"message": "invalid stream name",
	})
	return true
}
