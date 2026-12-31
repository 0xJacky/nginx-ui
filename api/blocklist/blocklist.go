// Package blocklist serves the blocklist sources, whose lists of addresses
// security.blocklist plugins fetch and nginx-ui writes as deny rules.
package blocklist

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/0xJacky/Nginx-UI/api"
	"github.com/0xJacky/Nginx-UI/internal/config"
	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/internal/middleware"
	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/internal/plugin"
	"github.com/0xJacky/Nginx-UI/internal/plugin/protocol"
	internalblocklist "github.com/0xJacky/Nginx-UI/internal/security/blocklist"
	"github.com/0xJacky/Nginx-UI/internal/site"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/gin-gonic/gin"
	"github.com/spf13/cast"
	"github.com/uozi-tech/cosy"
	"gorm.io/gorm"
)

func InitRouter(r *gin.RouterGroup) {
	// A source decides which clients nginx denies, so changing one needs an
	// interactive administrator with a secure session and stays closed in
	// demo mode.
	mutationMiddleware := []gin.HandlerFunc{
		middleware.RequireInteractiveUser(),
		middleware.RequireSecureSession(),
		middleware.RejectInDemo(),
	}

	c := cosy.Api[model.BlocklistSource]("/blocklist_sources")
	c.BeforeCreate(mutationMiddleware...).
		BeforeModify(mutationMiddleware...).
		BeforeDestroy(mutationMiddleware...).
		BeforeRecover(mutationMiddleware...)
	c.AllowTrash().AllowPermanentDelete()
	c.GetListHook(func(ctx *cosy.Ctx[model.BlocklistSource]) {
		ctx.SetFussy("name").SetEqual("kind", "enabled")
		api.SortableColumns(ctx, "name", "enabled", "created_at", "updated_at")
		setView(ctx)
	})
	c.GetHook(setView)
	c.CreateHook(func(ctx *cosy.Ctx[model.BlocklistSource]) { validateSource(ctx, true) })
	c.ModifyHook(func(ctx *cosy.Ctx[model.BlocklistSource]) { validateSource(ctx, false) })
	c.DestroyHook(removeFile)
	c.RecoverHook(scheduleAgain)
	c.InitRouter(r)

	// Source kinds enabled plugins offer, with the schema of their form.
	r.GET("/blocklist_sources/kinds", listKinds)

	o := r.Group("", mutationMiddleware...)
	{
		o.POST("/blocklist_sources/:id/refresh", refreshSource)
		o.POST("/blocklist_sources/:id/sites", applySites)
	}
}

// sourceView is a source with the file it is written to and the include line
// a person adds where the list should apply.
type sourceView struct {
	*model.BlocklistSource
	// Config shadows the stored values, so they can be left out.
	Config map[string]string `json:"config,omitempty"`
	// Include is the directive to add to a server or location block.
	Include string `json:"include"`
	// Path is the absolute path of the file.
	Path string `json:"path"`
	// UsedBy lists the site configuration filenames that currently include this source.
	UsedBy []string `json:"used_by"`
}

func viewOf(source *model.BlocklistSource, redact bool, usedBy []string) sourceView {
	if usedBy == nil {
		usedBy = []string{}
	}
	view := sourceView{
		BlocklistSource: source,
		Config:          source.Config,
		Include:         internalblocklist.IncludeLine(source.ID),
		Path:            internalblocklist.Default().Path(source.ID),
		UsedBy:          usedBy,
	}
	if redact {
		view.Config = nil
	}
	return view
}

// setView adds the file and site usage to every source and keeps the
// credentials of a source away from MCP service tokens, which only read. A
// read-only caller gets the addresses in the last message in short form.
func setView(ctx *cosy.Ctx[model.BlocklistSource]) {
	redact := internalmcp.IsServiceTokenRequest(ctx.Context)
	readOnly := internalmcp.IsReadOnlyServiceTokenRequest(ctx.Context)
	refs := internalblocklist.ScanSiteReferences(internalblocklist.Default().ConfDir())
	ctx.SetTransformer(func(source *model.BlocklistSource) any {
		return internalmcp.StatusTextsFor(readOnly, viewOf(source, redact, refs[source.ID]))
	})
}

// validateSource checks the kind, the required fields and the interval when
// a source is created or changed. The payload may carry only some fields on
// modify, so the stored ones fill the gaps. A change that affects the list
// makes the source due at once.
func validateSource(ctx *cosy.Ctx[model.BlocklistSource], creating bool) {
	ctx.BeforeExecuteHook(func(ctx *cosy.Ctx[model.BlocklistSource]) {
		_, hasKind := ctx.Payload["kind"]
		_, hasConfig := ctx.Payload["config"]
		_, hasRefresh := ctx.Payload["refresh_seconds"]
		_, hasEnabled := ctx.Payload["enabled"]

		kind := ctx.Model.Kind
		if !hasKind && !creating {
			kind = ctx.OriginModel.Kind
		}
		config := ctx.Model.Config
		if !hasConfig && !creating {
			config = ctx.OriginModel.Config
		}

		if creating || hasKind || hasConfig {
			if err := internalblocklist.ValidateConfig(kind, config); err != nil {
				ctx.AbortWithError(err)
				return
			}
		}

		if creating && ctx.Model.RefreshSeconds == 0 {
			ctx.Model.RefreshSeconds = protocol.DefaultBlocklistRefreshSeconds
			if offered, ok := internalblocklist.KindOf(kind); ok && offered.RefreshSeconds > 0 {
				ctx.Model.RefreshSeconds = offered.RefreshSeconds
			}
		}
		if (creating || hasRefresh) && ctx.Model.RefreshSeconds < protocol.MinBlocklistRefreshSeconds {
			ctx.AbortWithError(cosy.WrapErrorWithParams(plugin.ErrRefreshIntervalInvalid, strconv.Itoa(protocol.MinBlocklistRefreshSeconds)))
			return
		}

		if !creating && (hasKind || hasConfig || hasRefresh || hasEnabled) {
			ctx.Model.NextRunAt = nil
			ctx.AddSelectedFields("next_run_at")
		}
	})
}

// removeFile deletes the file of a source before the source goes. It is
// refused while nginx still includes the file.
func removeFile(ctx *cosy.Ctx[model.BlocklistSource]) {
	ctx.BeforeExecuteHook(func(ctx *cosy.Ctx[model.BlocklistSource]) {
		if err := internalblocklist.Default().Remove(ctx.OriginModel.ID); err != nil {
			ctx.AbortWithError(err)
		}
	})
}

// scheduleAgain makes a recovered source due at once, which writes its file
// back.
func scheduleAgain(ctx *cosy.Ctx[model.BlocklistSource]) {
	// The row is updated before it is restored, so that the source is due from
	// the moment the scheduler sees it again.
	ctx.BeforeExecuteHook(func(ctx *cosy.Ctx[model.BlocklistSource]) {
		q := query.BlocklistSource
		if _, err := q.Unscoped().Where(q.ID.Eq(ctx.Model.ID)).UpdateColumnSimple(q.NextRunAt.Null()); err != nil {
			ctx.AbortWithError(err)
		}
	})
}

// listKinds returns the source kinds enabled security.blocklist plugins
// offer.
func listKinds(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"data": internalblocklist.Kinds()})
}

// refreshSource fetches a source now and returns it with the outcome.
func refreshSource(c *gin.Context) {
	source, err := internalblocklist.Default().Refresh(c.Request.Context(), cast.ToUint64(c.Param("id")))
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	refs := internalblocklist.ScanSiteReferences(internalblocklist.Default().ConfDir())
	c.JSON(http.StatusOK, viewOf(source, false, refs[source.ID]))
}

// Hooks replaced in tests to avoid invoking a live nginx binary.
var (
	resolveSitePath  = site.ResolveAvailablePath
	checkSiteManaged = func(name string) error {
		return site.CheckManaged(name)
	}
	// saveSite runs with config.LockApply held, see applySiteOne.
	saveSite = func(ctx context.Context, name, content string, namespaceID uint64, syncNodeIDs []uint64) error {
		return site.SaveLocked(ctx, name, content, true, namespaceID, syncNodeIDs, model.PostSyncActionReloadNginx, site.OwnEdit())
	}
	lockApply = config.LockApply
)

var (
	errRemoteDeployUnsupported = errors.New("sites in remote deploy namespaces cannot include local blocklist files")
	errClusterSyncUnsupported  = errors.New("sites synced to cluster nodes cannot include local blocklist files")
)

type applySitesResult struct {
	Name    string `json:"name"`
	Action  string `json:"action"`
	Success bool   `json:"success"`
	Error   string `json:"error,omitempty"`
}

// applySites adds or removes the blocklist include directive on the selected
// sites, creating an empty placeholder blocklist file first if needed so
// `nginx -t` succeeds even before the source has been refreshed.
func applySites(c *gin.Context) {
	id := cast.ToUint64(c.Param("id"))
	if id == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"message": "invalid blocklist source id"})
		return
	}

	var req struct {
		Add    []string `json:"add" binding:"max=500"`
		Remove []string `json:"remove" binding:"max=500"`
	}
	if !cosy.BindAndValid(c, &req) {
		return
	}
	if len(req.Add) == 0 && len(req.Remove) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"message": "at least one site to add or remove is required"})
		return
	}

	q := query.BlocklistSource
	if _, err := q.Where(q.ID.Eq(id)).First(); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"message": "blocklist source not found"})
			return
		}
		cosy.ErrHandler(c, err)
		return
	}

	if len(req.Add) > 0 {
		if err := internalblocklist.Default().EnsureFile(id); err != nil {
			cosy.ErrHandler(c, err)
			return
		}
	}

	seen := make(map[string]struct{}, len(req.Add)+len(req.Remove))
	results := make([]applySitesResult, 0, len(req.Add)+len(req.Remove))

	for _, name := range req.Add {
		if _, dup := seen[name]; dup {
			continue
		}
		seen[name] = struct{}{}
		err := applySiteOne(c.Request.Context(), name, id, true)
		res := applySitesResult{Name: name, Action: "add", Success: err == nil}
		if err != nil {
			res.Error = err.Error()
		}
		results = append(results, res)
	}

	for _, name := range req.Remove {
		if _, dup := seen[name]; dup {
			continue
		}
		seen[name] = struct{}{}
		err := applySiteOne(c.Request.Context(), name, id, false)
		res := applySitesResult{Name: name, Action: "remove", Success: err == nil}
		if err != nil {
			res.Error = err.Error()
		}
		results = append(results, res)
	}

	refs := internalblocklist.ScanSiteReferences(internalblocklist.Default().ConfDir())
	usedBy := refs[id]
	if usedBy == nil {
		usedBy = []string{}
	}
	c.JSON(http.StatusOK, gin.H{
		"results": results,
		"used_by": usedBy,
	})
}

func applySiteOne(ctx context.Context, name string, sourceID uint64, enable bool) error {
	path, err := resolveSitePath(name)
	if err != nil {
		return err
	}
	if err = checkSiteManaged(name); err != nil {
		return err
	}

	// The site editor saves under the same lock, so holding it from the read
	// to the write keeps a concurrent save from being overwritten with the
	// content read before it.
	release := lockApply()
	defer release()

	var namespaceID uint64
	var syncNodeIDs []uint64
	if db := model.UseDB(); db != nil {
		var record model.Site
		err := db.Preload("Namespace").Where("path = ?", path).First(&record).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			// Saving without the record would clear its namespace and sync
			// nodes.
			return err
		}
		if err == nil {
			if enable {
				if record.Namespace.IsRemoteDeploy() {
					return errRemoteDeployUnsupported
				}
				if len(record.SyncNodeIDs) > 0 || (record.Namespace != nil && len(record.Namespace.SyncNodeIds) > 0) {
					return errClusterSyncUnsupported
				}
			}
			namespaceID = record.NamespaceID
			syncNodeIDs = record.SyncNodeIDs
		}
	}

	raw, err := nginx.ReadFile(path)
	if err != nil {
		return err
	}
	updated, changed, err := internalblocklist.ApplyToContent(string(raw), sourceID, enable)
	if err != nil {
		return err
	}
	if !changed {
		return nil
	}
	return saveSite(ctx, name, updated, namespaceID, syncNodeIDs)
}
