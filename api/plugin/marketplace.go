package plugin

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"unicode"

	"github.com/0xJacky/Nginx-UI/api"
	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/internal/middleware"
	plugin "github.com/0xJacky/Nginx-UI/internal/plugin"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/uozi-tech/cosy"
)

// maxMarketplaceSources bounds the source list so one node cannot be turned
// into a crawler by a single settings write.
const maxMarketplaceSources = 16

// marketplaceListResponse is the body of the catalog endpoint.
type marketplaceListResponse struct {
	Plugins []plugin.CatalogEntry  `json:"plugins"`
	Sources []plugin.CatalogSource `json:"sources"`
	// HostPlatform is the "<goos>-<goarch>" key installable_release was
	// resolved for.
	HostPlatform string `json:"host_platform"`
	// Delisted are the installed plugins the catalogs took down.
	Delisted []plugin.DelistedNotice `json:"delisted"`
}

// marketplaceDetailResponse pairs one entry with its proxied readme.
type marketplaceDetailResponse struct {
	Plugin       *plugin.CatalogEntry `json:"plugin"`
	Readme       string               `json:"readme"`
	HostPlatform string               `json:"host_platform"`
}

// marketplaceSourcesResponse is the body of both source endpoints.
type marketplaceSourcesResponse struct {
	Sources []plugin.CatalogSource `json:"sources"`
	Default string                 `json:"default"`
}

// InitMarketplaceRouter registers the marketplace endpoints. It is separate
// from InitRouter so the catalog can be mounted next to the local plugin API.
func InitMarketplaceRouter(r *gin.RouterGroup) {
	// The literal segments are registered before the parameterised route so
	// "sources" and "install" never resolve to a plugin id.
	r.GET("/plugins/marketplace", GetMarketplaceList)
	r.GET("/plugins/marketplace/sources", GetMarketplaceSources)
	r.GET("/plugins/marketplace/consent", GetMarketplaceConsent)
	// Dismissing the notice changes no behaviour, so it needs no step-up.
	r.POST("/plugins/marketplace/consent/acknowledge", middleware.RejectInDemo(),
		middleware.RequireInteractiveUserOrProxy(), AcknowledgeMarketplaceNotice)
	r.GET("/plugins/updates", GetPluginUpdates)
	r.GET("/plugins/marketplace/:id", GetMarketplacePlugin)

	o := r.Group("", middleware.RequireSecureSession(), middleware.RejectInDemo())
	{
		o.POST("/plugins/marketplace/install", InstallFromMarketplace)
		// Only an administrator answers the marketplace disclosure. A service
		// token may not: it could otherwise allow requests nobody agreed to.
		o.POST("/plugins/marketplace/consent", middleware.RequireInteractiveUserOrProxy(), SaveMarketplaceConsent)
		// A catalog names the key its community packages are trusted by, so
		// choosing catalogs is kept to administrators: a service token could
		// otherwise add one that vouches for its own key.
		o.POST("/plugins/marketplace/sources", middleware.RequireInteractiveUserOrProxy(), SaveMarketplaceSources)
		// A probe reads a URL the admin typed, so it needs the same session
		// and checks as saving it.
		o.POST("/plugins/marketplace/sources/probe", middleware.RequireInteractiveUserOrProxy(), ProbeMarketplaceSource)
		o.POST("/plugins/:id/update", UpdatePlugin)
		o.POST("/plugins/:id/replace", ReplacePlugin)
	}
}

// respondCatalog answers with something read from the catalogs. A read-only
// caller gets it without the credentials of the catalog URLs, which then name
// their catalog by internalmcp.CatalogSourceView.
func respondCatalog(c *gin.Context, response any) {
	if !internalmcp.IsReadOnlyServiceTokenRequest(c) {
		c.JSON(http.StatusOK, response)
		return
	}
	redacted, err := internalmcp.RedactedJSON(response, internalmcp.RedactCatalog)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	c.JSON(http.StatusOK, redacted)
}

// respondCatalogError answers with the error of a catalog request, which quotes
// the URL that failed.
func respondCatalogError(c *gin.Context, err error) {
	if internalmcp.IsReadOnlyServiceTokenRequest(c) {
		err = internalmcp.RedactURLsInError(err, plugin.GetManager().Marketplace().Sources()...)
	}
	cosy.ErrHandler(c, err)
}

// requestedSource returns the catalog URL the source parameter selects. A
// read-only caller names a catalog as respondCatalog showed it.
func requestedSource(c *gin.Context) string {
	requested := c.Query("source")
	if requested == "" || !internalmcp.IsReadOnlyServiceTokenRequest(c) {
		return requested
	}
	for _, source := range plugin.GetManager().Marketplace().Sources() {
		if internalmcp.CatalogSourceView(source) == requested {
			return source
		}
	}
	// No catalog has this name. The view of the value matches none either, not
	// even when the caller guessed the credentials of one.
	return internalmcp.CatalogSourceView(requested)
}

// GetMarketplaceList returns the merged catalog, filtered by the query.
func GetMarketplaceList(c *gin.Context) {
	marketplace := plugin.GetManager().Marketplace()
	ctx := outbound(c)

	entries, err := marketplace.Search(ctx, plugin.CatalogFilter{
		Keyword:  c.Query("keyword"),
		Category: c.Query("category"),
		Source:   requestedSource(c),
		Refresh:  c.Query("refresh") == "true",
	})
	if err != nil {
		respondCatalogError(c, err)
		return
	}

	delisted, err := marketplace.DelistedNotices(ctx)
	if err != nil {
		delisted = nil
	}
	respondCatalog(c, marketplaceListResponse{
		Plugins:      entries,
		Sources:      marketplace.SourceList(),
		HostPlatform: plugin.HostPlatform(),
		Delisted:     delisted,
	})
}

// GetMarketplacePlugin returns one entry together with its readme.
func GetMarketplacePlugin(c *gin.Context) {
	id, ok := pluginID(c)
	if !ok {
		return
	}

	entry, readme, err := plugin.GetManager().Marketplace().Detail(outbound(c), id, requestedSource(c))
	if err != nil {
		respondCatalogError(c, err)
		return
	}
	respondCatalog(c, marketplaceDetailResponse{Plugin: entry, Readme: readme, HostPlatform: plugin.HostPlatform()})
}

// InstallFromMarketplace downloads, verifies and installs a catalog release.
func InstallFromMarketplace(c *gin.Context) {
	var body struct {
		ID                 string `json:"id"`
		Version            string `json:"version"`
		Source             string `json:"source"`
		Enable             bool   `json:"enable"`
		ApprovePermissions bool   `json:"approve_permissions"`
		ReplaceConflicts   bool   `json:"replace_conflicts"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	if !plugin.IsValidID(body.ID) {
		cosy.ErrHandler(c, plugin.ErrPluginNotFound)
		return
	}
	if refuseDelegated(c, body.ApprovePermissions, plugin.ErrDelegatedApproval) {
		return
	}

	info, err := plugin.GetManager().Marketplace().Install(detach(c), body.ID, body.Version, body.Source,
		plugin.InstallOptions{
			Enable:             body.Enable,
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

// GetPluginUpdates lists the installed plugins with a newer catalog release.
func GetPluginUpdates(c *gin.Context) {
	updates, err := plugin.GetManager().Marketplace().Updates(outbound(c))
	if err != nil {
		respondCatalogError(c, err)
		return
	}
	respondCatalog(c, updates)
}

// UpdatePlugin upgrades one installed plugin from the catalog, keeping its
// enabled state and its stored settings.
func UpdatePlugin(c *gin.Context) {
	id, ok := pluginID(c)
	if !ok {
		return
	}

	var body struct {
		Version            string `json:"version"`
		ApprovePermissions bool   `json:"approve_permissions"`
	}
	// The UI sends an empty body when it takes the newest release as is.
	_ = c.ShouldBindJSON(&body)
	if refuseDelegated(c, body.ApprovePermissions, plugin.ErrDelegatedApproval) {
		return
	}

	info, err := plugin.GetManager().Marketplace().UpdateWith(detach(c), id, body.Version, plugin.InstallOptions{
		ApprovePermissions: body.ApprovePermissions,
		Delegated:          delegated(c),
	})
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	c.JSON(http.StatusOK, info)
}

// ReplacePlugin swaps an installed plugin for its more trusted marketplace
// package, keeping its settings, data and enabled state.
func ReplacePlugin(c *gin.Context) {
	id, ok := pluginID(c)
	if !ok {
		return
	}

	var body struct {
		Source string `json:"source"`
	}
	_ = c.ShouldBindJSON(&body)

	info, err := plugin.GetManager().Marketplace().Replace(detach(c), id, body.Source, delegated(c))
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	c.JSON(http.StatusOK, info)
}

// GetMarketplaceSources returns the catalogs in merge order, the official one
// first.
func GetMarketplaceSources(c *gin.Context) {
	respondCatalog(c, marketplaceSourcesResponse{
		Sources: plugin.GetManager().Marketplace().SourceList(),
		Default: plugin.OfficialSource(),
	})
}

// ProbeMarketplaceSource reads one catalog URL and reports whether it answers,
// the name it declares and how many plugins it lists.
func ProbeMarketplaceSource(c *gin.Context) {
	var body struct {
		URL string `json:"url"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	rawURL, err := validSourceURL(body.URL)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	c.JSON(http.StatusOK, plugin.GetManager().Marketplace().Probe(outbound(c), rawURL))
}

// SaveMarketplaceSources replaces the catalog list and drops the cache. The
// official catalog cannot be left out, only moved. A body without a sources
// list is refused, so a client that leaves it out cannot remove every custom
// catalog by accident.
func SaveMarketplaceSources(c *gin.Context) {
	var body struct {
		// A pointer tells a missing list from an empty one: the list is
		// replaced, so only an explicit [] removes every custom catalog.
		Sources *[]string `json:"sources"`
	}
	if err := c.ShouldBindJSON(&body); err != nil && !errors.Is(err, io.EOF) {
		cosy.ErrHandler(c, err)
		return
	}
	if body.Sources == nil {
		c.AbortWithStatusJSON(http.StatusBadRequest, plugin.ErrSourcesMissing)
		return
	}

	sources, err := normalizeSources(*body.Sources)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	if err = settings.Update(func() {
		settings.PluginSettings.MarketplaceSources = sources
	}); err != nil {
		api.SettingsSaveError(c, err)
		return
	}

	marketplace := plugin.GetManager().Marketplace()
	marketplace.ClearCache()
	c.JSON(http.StatusOK, marketplaceSourcesResponse{
		Sources: marketplace.SourceList(),
		Default: plugin.OfficialSource(),
	})
}

// normalizeSources trims, de-duplicates and validates the submitted URLs.
// Listed first, the official catalog is where it goes anyway, so it is only
// stored when another source comes before it.
func normalizeSources(raw []string) ([]string, error) {
	sources := make([]string, 0, len(raw))
	for _, item := range raw {
		if strings.TrimSpace(item) == "" {
			continue
		}
		rawURL, err := validSourceURL(item)
		if err != nil {
			return nil, err
		}
		if !contains(sources, rawURL) {
			sources = append(sources, rawURL)
		}
		if len(sources) > maxMarketplaceSources {
			return nil, cosy.WrapErrorWithParams(plugin.ErrCatalogInvalid, "too many sources")
		}
	}
	if official := plugin.OfficialSource(); len(sources) > 0 && sources[0] == official {
		sources = sources[1:]
	}
	return sources, nil
}

// validSourceURL trims one catalog URL and checks it is an http(s) URL the
// settings allow.
func validSourceURL(raw string) (string, error) {
	item := strings.TrimSpace(raw)
	parsed, err := url.Parse(item)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "https" && parsed.Scheme != "http") ||
		strings.ContainsFunc(item, unicode.IsSpace) {
		return "", cosy.WrapErrorWithParams(plugin.ErrCatalogInvalid, item)
	}
	if parsed.Scheme == "http" && !settings.PluginSettings.AllowInsecureDownloadURL {
		return "", plugin.ErrInsecureURL
	}
	return item, nil
}

func contains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
