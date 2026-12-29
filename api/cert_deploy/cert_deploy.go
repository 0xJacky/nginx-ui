// Package cert_deploy serves the deploy targets certificates are pushed to
// and the outcomes of the pushes.
package cert_deploy

import (
	"context"
	"net/http"
	"time"

	"github.com/0xJacky/Nginx-UI/api"
	"github.com/0xJacky/Nginx-UI/internal/cert/deploy"
	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/internal/middleware"
	"github.com/0xJacky/Nginx-UI/internal/plugin"
	"github.com/0xJacky/Nginx-UI/internal/translation"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/gin-gonic/gin"
	"github.com/spf13/cast"
	"github.com/uozi-tech/cosy"
	"github.com/uozi-tech/cosy/logger"
)

const (
	// validateTimeout bounds the configuration check on save.
	validateTimeout = 30 * time.Second
	// deploymentsLimit bounds the history one request returns.
	deploymentsLimit = 50
)

func InitRouter(r *gin.RouterGroup) {
	// Changing a target decides where private keys are sent, so it needs an
	// interactive administrator with a secure session, and stays closed in
	// demo mode.
	mutationMiddleware := []gin.HandlerFunc{
		middleware.RequireInteractiveUser(),
		middleware.RequireSecureSession(),
		middleware.RejectInDemo(),
	}

	c := cosy.Api[model.CertDeployTarget]("/cert_deploy_targets")
	c.BeforeCreate(mutationMiddleware...).
		BeforeModify(mutationMiddleware...).
		BeforeDestroy(mutationMiddleware...).
		BeforeRecover(mutationMiddleware...)
	c.AllowTrash().AllowPermanentDelete()
	c.GetListHook(func(ctx *cosy.Ctx[model.CertDeployTarget]) {
		ctx.SetFussy("name").SetEqual("kind", "cert_id", "enabled")
		api.SortableColumns(ctx, "name", "enabled", "created_at", "updated_at")
		setTargetView(ctx)
	})
	c.GetHook(setTargetView)
	c.CreateHook(validateTarget, respondTarget)
	c.ModifyHook(validateTarget, respondTarget)
	c.InitRouter(r)

	// Target kinds enabled plugins offer, with the schema of their form.
	r.GET("/cert_deploy_targets/kinds", listKinds)
	r.GET("/cert_deploy_targets/:id/deployments", listDeployments)
	r.GET("/certs/:id/deploy_targets", listCertificateTargets)

	// Pushing sends private keys to an external target.
	o := r.Group("", mutationMiddleware...)
	{
		o.POST("/cert_deploy_targets/test", testTarget)
		o.POST("/cert_deploy_targets/:id/deploy", deployTarget)
		o.POST("/certs/:id/deploy", deployCertificate)
	}
}

// targetView is a target as a read returns it: every stored value whose
// sensitivity is unknown or secret behind the redaction placeholder, or no
// configuration at all for MCP service tokens.
type targetView struct {
	model.Model
	Name    string            `json:"name"`
	Kind    string            `json:"kind"`
	Config  map[string]string `json:"config,omitempty"`
	CertID  uint64            `json:"cert_id"`
	Enabled bool              `json:"enabled"`
}

func viewOfTarget(target *model.CertDeployTarget, hideConfig bool) targetView {
	view := targetView{
		Model:   target.Model,
		Name:    target.Name,
		Kind:    target.Kind,
		CertID:  target.CertID,
		Enabled: target.Enabled,
	}
	if !hideConfig {
		view.Config = deploy.RedactTargetConfig(target)
	}
	return view
}

// setTargetView redacts the credentials of a target for every read. MCP
// service tokens, which only read, get no configuration at all.
func setTargetView(ctx *cosy.Ctx[model.CertDeployTarget]) {
	hideConfig := internalmcp.IsServiceTokenRequest(ctx.Context)
	ctx.SetTransformer(func(target *model.CertDeployTarget) targetView {
		return viewOfTarget(target, hideConfig)
	})
}

// getTarget answers with a stored target and its redacted configuration.
func getTarget(c *gin.Context) {
	id := cast.ToUint64(c.Param("id"))
	if contextID, ok := c.Get("id"); ok {
		id = cast.ToUint64(contextID)
	}
	target, err := query.CertDeployTarget.Where(query.CertDeployTarget.ID.Eq(id)).First()
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	c.JSON(http.StatusOK, viewOfTarget(target, false))
}

// respondTarget answers create and modify with the redacted form of the
// stored target, the same shape a read returns.
func respondTarget(ctx *cosy.Ctx[model.CertDeployTarget]) {
	ctx.ExecutedHook(func(ctx *cosy.Ctx[model.CertDeployTarget]) {
		ctx.Context.Set("id", ctx.Model.ID)
	})
	ctx.SetNextHandler(getTarget)
}

// requestLocale returns the UI language code of the person who triggered the
// request: the X-Locale header when it names a catalog language, otherwise
// the language of the signed in user. Both are normalized to the exact catalog
// code, so a client may send zh-CN or a padded zh_CN and the plugin still
// receives zh_CN. It returns "" when neither is known, so the plugin falls
// back to English, and never fails the request.
func requestLocale(c *gin.Context) string {
	if locale := translation.NormalizeLanguage(c.GetHeader("X-Locale")); locale != "" {
		return locale
	}
	if value, ok := c.Get("user"); ok {
		if user, valid := value.(*model.User); valid && user != nil {
			return translation.NormalizeLanguage(user.Language)
		}
	}
	return ""
}

// validationContext describes the certificate a target serves to the
// configuration check. A certificate the host cannot read is not a reason to
// block a save: the check is advisory and the next push reports it.
func validationContext(certModel *model.Cert) *deploy.CertificateContext {
	if certModel == nil {
		return nil
	}
	certificate, err := deploy.LoadCertificateContext(certModel)
	if err != nil {
		logger.Warnf("[cert-deploy] cannot read certificate %s for target validation: %v", certModel.Name, err)
		return nil
	}
	return &certificate
}

// validateTarget resolves the redaction placeholders a modify may echo and
// records which stored keys are secret, rejects placeholders on create, checks
// the certificate binding and lets the plugin behind the kind check the
// configuration against the bound certificate when a target is created or its
// kind or values change. The payload may carry only some fields on modify, so
// the stored ones fill the gaps.
func validateTarget(ctx *cosy.Ctx[model.CertDeployTarget]) {
	ctx.BeforeExecuteHook(func(ctx *cosy.Ctx[model.CertDeployTarget]) {
		_, hasKind := ctx.Payload["kind"]
		_, hasConfig := ctx.Payload["config"]
		_, hasCert := ctx.Payload["cert_id"]
		kind := ctx.Model.Kind
		if !hasKind {
			kind = ctx.OriginModel.Kind
		}

		if ctx.OriginModel.ID != 0 && hasKind && kind != ctx.OriginModel.Kind && (!hasConfig || ctx.Model.Config == nil) {
			// Without the values of the new kind the stored configuration
			// would be checked against the new kind and kept, so the old
			// credentials would change owner silently.
			ctx.AbortWithError(plugin.ErrDeployKindNeedsValues)
			return
		}

		switch {
		case ctx.OriginModel.ID == 0:
			// A create has no stored values a placeholder could stand for.
			if field, ok := deploy.RedactedConfigField(ctx.Model.Config); ok {
				ctx.AbortWithError(cosy.WrapErrorWithParams(plugin.ErrDeployPlaceholderInvalid, field))
				return
			}
			ctx.Model.ConfigSecretKeys = deploy.EncodeConfigSecretKeys(deploy.ConfigSecretKeysOf(kind, ctx.Model.Config))
		case hasConfig:
			restored, secretKeys, err := restoreSubmittedConfig(ctx.OriginModel.Kind, kind,
				ctx.OriginModel.ConfigSecretKeys, ctx.OriginModel.Config, ctx.Model.Config)
			if err != nil {
				ctx.AbortWithError(err)
				return
			}
			ctx.Model.Config = restored
			ctx.Model.ConfigSecretKeys = secretKeys
			// The column is not in the payload, so add it to the update
			// selection explicitly.
			ctx.AddSelectedFields("config_secret_keys")
		}

		if hasCert && ctx.Model.CertID != 0 {
			if _, err := query.Cert.Where(query.Cert.ID.Eq(ctx.Model.CertID)).First(); err != nil {
				ctx.AbortWithError(err)
				return
			}
		}

		if !hasKind && !hasConfig {
			// Only the certificate binding changed. A target keeps its kind
			// while the plugin behind it is disabled, so a rebind must not be
			// blocked by a kind no source serves right now.
			if !hasCert || !deploy.IsServed(kind) {
				return
			}
		}
		config := ctx.Model.Config
		if !hasConfig {
			config = ctx.OriginModel.Config
		}

		certID := ctx.OriginModel.CertID
		if hasCert {
			certID = ctx.Model.CertID
		}
		var certCtx *deploy.CertificateContext
		if certID != 0 {
			certModel, err := query.Cert.Where(query.Cert.ID.Eq(certID)).First()
			if err != nil {
				logger.Warnf("[cert-deploy] cannot load certificate %d for target validation: %v", certID, err)
			} else {
				certCtx = validationContext(certModel)
			}
		}

		locale := requestLocale(ctx.Context)
		validateCtx, cancel := context.WithTimeout(ctx.RequestContext(), validateTimeout)
		defer cancel()
		if err := deploy.ValidateConfig(deploy.WithLocale(validateCtx, locale), kind, config, certCtx); err != nil {
			ctx.AbortWithError(err)
		}
	})
}

// restoreSubmittedConfig resolves a submitted configuration that may echo
// redaction placeholders against a stored target, and returns the metadata to
// record. Only field keys travel in the returned errors, never values.
func restoreSubmittedConfig(originKind, updateKind, originSecretKeys string, stored, submitted map[string]string) (map[string]string, string, error) {
	originSecretKeysList, originRecorded := deploy.DecodeConfigSecretKeys(originSecretKeys)
	restored, secretKeys, conflict := deploy.RestoreRedactedConfig(originKind, updateKind,
		originSecretKeysList, originRecorded, stored, submitted)
	if conflict == nil {
		return restored, deploy.EncodeConfigSecretKeys(secretKeys), nil
	}
	return nil, "", restoreConflictError(conflict)
}

// restoreConflictError maps a structural restore conflict to a localized
// error code. The conflict carries field keys only, never values.
func restoreConflictError(conflict *deploy.ConfigRestoreConflict) error {
	switch conflict.Reason {
	case deploy.RestoreConflictKindChanged:
		return plugin.ErrDeployKindNeedsValues
	case deploy.RestoreConflictKindUnavailable:
		return cosy.WrapErrorWithParams(plugin.ErrDeployKindUnavailable, conflict.Kind)
	case deploy.RestoreConflictKeyMismatch:
		return cosy.WrapErrorWithParams(plugin.ErrDeployStoredValueMissing, conflict.Field)
	case deploy.RestoreConflictUndeclaredField:
		return cosy.WrapErrorWithParams(plugin.ErrDeployFieldUndeclared, conflict.Field)
	default:
		return cosy.WrapErrorWithParams(plugin.ErrDeployPlaceholderInvalid, conflict.Field)
	}
}

// listKinds returns the target kinds enabled cert.deploy plugins offer, in
// display order. Clients must render the list as returned.
func listKinds(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"data": deploy.Kinds()})
}

// listDeployments returns the latest outcomes of a target, newest first,
// optionally of one certificate. A read-only caller gets the addresses in their
// messages in short form.
func listDeployments(c *gin.Context) {
	deployments, err := deploy.Deployments(cast.ToUint64(c.Param("id")), cast.ToUint64(c.Query("cert_id")), deploymentsLimit)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	c.JSON(http.StatusOK, internalmcp.StatusTextsFor(internalmcp.IsReadOnlyServiceTokenRequest(c), gin.H{"data": deployments}))
}

// certificateTarget is a target bound to a certificate with its latest
// outcome for that certificate.
type certificateTarget struct {
	Target targetView `json:"target"`
	// KindName is the display name of the kind, empty when no enabled
	// plugin offers it right now.
	KindName string                `json:"kind_name,omitempty"`
	Last     *model.CertDeployment `json:"last,omitempty"`
}

// listCertificateTargets returns every target bound to a certificate with
// its latest outcome, see listDeployments.
func listCertificateTargets(c *gin.Context) {
	certID := cast.ToUint64(c.Param("id"))
	targets, err := deploy.TargetsOf(certID)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	kindNames := map[string]string{}
	for _, kind := range deploy.Kinds() {
		kindNames[kind.Kind] = kind.Name
	}

	list := make([]certificateTarget, 0, len(targets))
	for _, target := range targets {
		list = append(list, certificateTarget{
			Target:   viewOfTarget(target, true),
			KindName: kindNames[target.Kind],
			Last:     deploy.LatestDeployment(target.ID, certID),
		})
	}
	c.JSON(http.StatusOK, internalmcp.StatusTextsFor(internalmcp.IsReadOnlyServiceTokenRequest(c), gin.H{"data": list}))
}

// testTargetRequest is a target configuration to try against a certificate.
type testTargetRequest struct {
	Kind   string            `json:"kind" binding:"required"`
	Config map[string]string `json:"config"`
	// CertID picks the certificate, 0 picks the first one nginx serves.
	CertID uint64 `json:"cert_id"`
	// TargetID names a saved target whose stored values fill the placeholders
	// of Config, 0 when Config carries every value.
	TargetID uint64 `json:"target_id"`
}

// testTarget runs a dry run of a target configuration: the plugin checks the
// target without changing anything. Nothing is recorded. A saved target is
// resolved first, so a redacted form can be tested without resubmitting the
// stored credentials.
func testTarget(c *gin.Context) {
	var req testTargetRequest
	if !cosy.BindAndValid(c, &req) {
		return
	}

	switch {
	case req.TargetID != 0:
		target, err := query.CertDeployTarget.Where(query.CertDeployTarget.ID.Eq(req.TargetID)).First()
		if err != nil {
			cosy.ErrHandler(c, err)
			return
		}
		if req.Config == nil {
			if req.Kind != target.Kind {
				cosy.ErrHandler(c, plugin.ErrDeployKindNeedsValues)
				return
			}
			req.Config = target.Config
			break
		}
		restored, _, err := restoreSubmittedConfig(target.Kind, req.Kind,
			target.ConfigSecretKeys, target.Config, req.Config)
		if err != nil {
			cosy.ErrHandler(c, err)
			return
		}
		req.Config = restored
	default:
		if field, ok := deploy.RedactedConfigField(req.Config); ok {
			cosy.ErrHandler(c, cosy.WrapErrorWithParams(plugin.ErrDeployPlaceholderInvalid, field))
			return
		}
	}

	var certCtx *deploy.CertificateContext
	if req.CertID != 0 {
		certModel, err := query.Cert.Where(query.Cert.ID.Eq(req.CertID)).First()
		if err != nil {
			logger.Warnf("[cert-deploy] cannot load certificate %d for target validation: %v", req.CertID, err)
		} else {
			certCtx = validationContext(certModel)
		}
	}
	requestCtx := deploy.WithLocale(c.Request.Context(), requestLocale(c))
	if err := deploy.ValidateConfig(requestCtx, req.Kind, req.Config, certCtx); err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	message, err := deploy.DryRun(requestCtx, req.Kind, req.Config, req.CertID)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": message})
}

// deployTarget pushes every certificate bound to a target once.
func deployTarget(c *gin.Context) {
	results, err := deploy.DeployTarget(deploy.WithLocale(c.Request.Context(), requestLocale(c)), cast.ToUint64(c.Param("id")))
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": results})
}

// deployCertificate pushes a certificate to every enabled target bound to
// it once.
func deployCertificate(c *gin.Context) {
	results, err := deploy.DeployCertificate(deploy.WithLocale(c.Request.Context(), requestLocale(c)), cast.ToUint64(c.Param("id")))
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": results})
}
