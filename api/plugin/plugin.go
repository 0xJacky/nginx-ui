package plugin

import (
	"context"
	"errors"
	"net/http"
	"strings"

	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/internal/pkgsign"
	plugin "github.com/0xJacky/Nginx-UI/internal/plugin"
	"github.com/0xJacky/Nginx-UI/internal/plugin/protocol"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/spf13/cast"
	"github.com/uozi-tech/cosy"
	"github.com/uozi-tech/cosy/logger"
)

// defaultLogLines is how much of the stderr tail the UI asks for.
const defaultLogLines = 500

// settingsResponse is the body of both settings endpoints.
type settingsResponse struct {
	Schema *protocol.SettingsSchema `json:"schema"`
	Values map[string]any           `json:"values"`
}

// logsResponse is the body of the logs endpoint.
type logsResponse struct {
	Lines []plugin.LogLine `json:"lines"`
}

// GetPluginList returns every plugin this node knows about.
func GetPluginList(c *gin.Context) {
	c.JSON(http.StatusOK, internalmcp.StatusTextsFor(internalmcp.IsReadOnlyServiceTokenRequest(c), plugin.GetManager().List()))
}

// GetSpec advertises the plugin protocol this node implements.
func GetSpec(c *gin.Context) {
	c.JSON(http.StatusOK, plugin.GetManager().Spec())
}

// GetWebappEntries lists the browser bundles the UI has to load.
func GetWebappEntries(c *gin.Context) {
	c.JSON(http.StatusOK, plugin.GetManager().WebappEntries())
}

// InspectPlugin reads an uploaded package without installing it. The package
// is kept for a while so the install can refer to it by id.
func InspectPlugin(c *gin.Context) {
	if !settings.PluginSettings.AllowUploads {
		cosy.ErrHandler(c, plugin.ErrUploadsDisabled)
		return
	}
	sweepUploads()

	form, err := readUpload(c)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	defer form.cleanup()
	if form.path == "" {
		cosy.ErrHandler(c, errUploadFileMissing())
		return
	}
	archivePath := form.path

	result, err := plugin.GetManager().Inspect(archivePath)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	// Without an id the install just takes a second upload.
	if id, err := keepUpload(archivePath); err != nil {
		logger.Warn("Keep inspected plugin upload: ", err)
	} else {
		result.UploadID = id
	}
	c.JSON(http.StatusOK, result)
}

// delegated reports whether the caller is a service token (api:write, or an
// MCP client), which can never take the two-factor step-up. It may install,
// update and enable plugins only within what an administrator already
// trusts, see plugin.InstallOptions.Delegated. A cluster node principal is not
// delegated: the controller that signed the request checked its own caller,
// and Proxy refuses to relay a service token to the routes that rely on this.
func delegated(c *gin.Context) bool {
	return internalmcp.IsServiceTokenRequest(c)
}

// refuseDelegated answers a request a service token may not make with 403 and
// reports whether it did. Only service tokens get this answer, so it cannot
// sign the web UI out.
func refuseDelegated(c *gin.Context, refused bool, err error) bool {
	if !refused || !delegated(c) {
		return false
	}
	c.AbortWithStatusJSON(http.StatusForbidden, err)
	return true
}

// delegablePlugin keeps a service token from pushing to the nodes an
// installed plugin that no official or partner key signed. An administrator
// installed it for this node only: a push installs the plugin on each node and
// approves its permissions there, with the key a community package was
// trusted by. EnableWith applies the same rule to turning a plugin on. It
// answers the refusal itself and reports whether the call may go ahead.
func delegablePlugin(c *gin.Context, id string) bool {
	if !delegated(c) {
		return true
	}
	info, err := plugin.GetManager().Get(id)
	if err != nil {
		cosy.ErrHandler(c, err)
		return false
	}
	return !refuseDelegated(c, !plugin.DelegableTrust(info.Trust),
		cosy.WrapErrorWithParams(plugin.ErrDelegatedTrust, info.Trust))
}

// InstallPlugin installs or upgrades a plugin from an uploaded package, or
// from the package an earlier inspect kept under upload_id. A controller that
// pushes a community package names the key that signed it in
// author_public_key, since this node has no catalog entry to find it in.
func InstallPlugin(c *gin.Context) {
	if !settings.PluginSettings.AllowUploads {
		cosy.ErrHandler(c, plugin.ErrUploadsDisabled)
		return
	}
	sweepUploads()

	form, err := readUpload(c)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	defer form.cleanup()

	authorKey := strings.TrimSpace(form.fields["author_public_key"])
	// A key named in the request would make any package it signed community
	// trust, so a service token naming one is refused rather than ignored.
	if refuseDelegated(c, authorKey != "", plugin.ErrDelegatedAuthorKey) {
		return
	}
	if authorKey != "" {
		if _, err = pkgsign.ParseTrustedKeys([]string{authorKey}); err != nil {
			cosy.ErrHandler(c, cosy.WrapErrorWithParams(plugin.ErrSignatureInvalid, "author_public_key: "+err.Error()))
			return
		}
	}

	archivePath := form.path
	if uploadID := form.fields["upload_id"]; uploadID != "" {
		// The kept package wins over a file sent along with the id.
		var cleanup func()
		archivePath, cleanup, err = takeUpload(uploadID)
		if err != nil {
			cosy.ErrHandler(c, err)
			return
		}
		defer cleanup()
	} else if archivePath == "" {
		cosy.ErrHandler(c, errUploadFileMissing())
		return
	}

	info, err := plugin.GetManager().Install(detach(c), archivePath, plugin.InstallOptions{
		Enable:           form.fields["enable"] == "true",
		ReplaceConflicts: form.fields["replace_conflicts"] == "true",
		AuthorPublicKey:  authorKey,
		Delegated:        delegated(c),
	})
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	c.JSON(http.StatusOK, info)
}

// UninstallPlugin removes a plugin, its data directory and its database rows.
func UninstallPlugin(c *gin.Context) {
	id, ok := pluginID(c)
	if !ok {
		return
	}
	if err := plugin.GetManager().Uninstall(detach(c), id, c.Query("cascade") == "true"); err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{})
}

// EnablePlugin turns a plugin on, optionally approving its permission set.
func EnablePlugin(c *gin.Context) {
	id, ok := pluginID(c)
	if !ok {
		return
	}

	var body struct {
		ApprovePermissions bool `json:"approve_permissions"`
		ReplaceConflicts   bool `json:"replace_conflicts"`
	}
	// The UI sends an empty body when it does not need to approve anything.
	_ = c.ShouldBindJSON(&body)
	if refuseDelegated(c, body.ApprovePermissions, plugin.ErrDelegatedApproval) {
		return
	}

	info, err := plugin.GetManager().EnableWith(detach(c), id, plugin.EnableOptions{
		ApprovePermissions: body.ApprovePermissions,
		ReplaceConflicts:   body.ReplaceConflicts,
		Delegated:          delegated(c),
	})
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	c.JSON(http.StatusOK, info)
}

// DisablePlugin turns a plugin off together with whatever requires it.
func DisablePlugin(c *gin.Context) {
	id, ok := pluginID(c)
	if !ok {
		return
	}
	info, err := plugin.GetManager().Disable(detach(c), id)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	c.JSON(http.StatusOK, info)
}

// SetPluginChannel changes the release channel an installed plugin takes
// updates from.
func SetPluginChannel(c *gin.Context) {
	id, ok := pluginID(c)
	if !ok {
		return
	}

	var body struct {
		Channel string `json:"channel"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	info, err := plugin.GetManager().SetChannel(detach(c), id, body.Channel)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	c.JSON(http.StatusOK, info)
}

// GetPluginSettings returns the settings form and the stored values, with
// every secret replaced by the redaction placeholder.
func GetPluginSettings(c *gin.Context) {
	id, ok := pluginID(c)
	if !ok {
		return
	}
	schema, values, err := plugin.GetManager().Settings(id)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	c.JSON(http.StatusOK, settingsResponse{Schema: schema, Values: values})
}

// SavePluginSettings validates and stores the settings, then pushes them into
// a running plugin.
func SavePluginSettings(c *gin.Context) {
	id, ok := pluginID(c)
	if !ok {
		return
	}

	var body struct {
		Settings map[string]any `json:"settings"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	manager := plugin.GetManager()
	if err := manager.SaveSettings(detach(c), id, body.Settings); err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	schema, values, err := manager.Settings(id)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	c.JSON(http.StatusOK, settingsResponse{Schema: schema, Values: values})
}

// TestPluginSettings asks the plugin to test candidate settings without
// storing them. The body has the shape of SavePluginSettings. The answer is
// only ever the bounded outcome, never the settings themselves.
func TestPluginSettings(c *gin.Context) {
	id, ok := pluginID(c)
	if !ok {
		return
	}

	// The manager checks the size of the merged settings too; this stops a
	// large body before it is decoded.
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, plugin.MaxSettingsTestBytes)
	var body struct {
		Settings map[string]any `json:"settings"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			cosy.ErrHandler(c, plugin.ErrSettingsTestTooLarge)
			return
		}
		cosy.ErrHandler(c, err)
		return
	}

	// The manager keeps the call running to its timeout even when the caller
	// goes away, so the one-test-per-plugin limit holds.
	outcome, err := plugin.GetManager().TestSettings(c.Request.Context(), id, body.Settings)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	c.JSON(http.StatusOK, outcome)
}

// GetPluginUsage lists what depends on a plugin on this node, so the UI can
// warn before it is switched off.
func GetPluginUsage(c *gin.Context) {
	id, ok := pluginID(c)
	if !ok {
		return
	}
	usage, err := plugin.GetManager().Usage(c, id)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	c.JSON(http.StatusOK, usage)
}

// GetPluginLogs returns the tail of the plugin stderr buffer.
func GetPluginLogs(c *gin.Context) {
	id, ok := pluginID(c)
	if !ok {
		return
	}

	manager := plugin.GetManager()
	if _, err := manager.Get(id); err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	lines := manager.Logs(id)
	limit := defaultLogLines
	if requested := cast.ToInt(c.Query("lines")); requested > 0 {
		limit = requested
	}
	if len(lines) > limit {
		lines = lines[len(lines)-limit:]
	}
	if lines == nil {
		lines = []plugin.LogLine{}
	}
	c.JSON(http.StatusOK, logsResponse{Lines: lines})
}

// outbound returns the context for work that sends requests. gin reuses c for
// another request once the handler returns, while the connection pool of
// net/http can still be dialing with the context it was given.
func outbound(c *gin.Context) context.Context {
	return cosy.RequestContext(c)
}

// detach keeps a mutation running after the client disconnects, so files and
// database rows are never left half applied. Request values stay reachable.
func detach(c *gin.Context) context.Context {
	return context.WithoutCancel(outbound(c))
}

// pluginID reads and validates the :id route parameter.
func pluginID(c *gin.Context) (string, bool) {
	id := c.Param("id")
	if !plugin.IsValidID(id) {
		cosy.ErrHandler(c, plugin.ErrPluginNotFound)
		return "", false
	}
	return id, true
}
