package upstream

import (
	"errors"
	"net"
	"net/http"
	"path/filepath"
	"sort"
	"strings"

	"github.com/0xJacky/Nginx-UI/api"
	"github.com/0xJacky/Nginx-UI/internal/ingress"
	"github.com/0xJacky/Nginx-UI/internal/site"
	"github.com/0xJacky/Nginx-UI/internal/upstream"
	"github.com/0xJacky/Nginx-UI/internal/upstream/convert"
	"github.com/0xJacky/Nginx-UI/internal/upstream/managed"
	"github.com/0xJacky/Nginx-UI/internal/upstream/serverstate"
	"github.com/gin-gonic/gin"
	"github.com/spf13/cast"
	"github.com/uozi-tech/cosy"
	"github.com/uozi-tech/cosy/logger"
)

// ExternalUpstream is an upstream block defined outside the managed files, for
// example inside a site configuration. Its settings are edited in its own file,
// but each server can be switched on and off from the upstream list.
type ExternalUpstream struct {
	Name       string               `json:"name"`
	Servers    []serverstate.Server `json:"servers"`
	ConfigPath string               `json:"config_path"`
	Source     serverstate.Source   `json:"source"`
	// Zone holds the parameters of the block's zone directive, which a
	// conversion keeps; empty when the block has none.
	Zone string `json:"zone,omitempty"`
	// ReadOnly is set when the file could not be read back, so the servers
	// come from the scanner and cannot be toggled.
	ReadOnly bool `json:"read_only"`
}

// ListManagedUpstreams returns the upstreams managed by Nginx UI plus the
// upstream blocks found elsewhere in the configuration.
func ListManagedUpstreams(c *gin.Context) {
	items, err := managed.List()
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	managedPaths := make(map[string]bool, len(items))
	for _, item := range items {
		managedPaths[filepath.Clean(item.Path)] = true
	}

	markIngressOwners(items...)

	external := make([]ExternalUpstream, 0)
	listed := make(map[string]bool)
	for _, group := range serverstate.List() {
		listed[group.Name] = true
		if group.Source.Type == serverstate.SourceManaged || managedPaths[filepath.Clean(group.ConfigPath)] {
			continue
		}
		external = append(external, ExternalUpstream{
			Name:       group.Name,
			Servers:    group.Servers,
			ConfigPath: group.ConfigPath,
			Source:     group.Source,
			Zone:       group.Zone,
		})
	}

	// Upstreams the scanner knows about but whose file could not be read back.
	for name, def := range upstream.GetUpstreamService().GetAllUpstreamDefinitions() {
		if listed[name] || managedPaths[filepath.Clean(def.ConfigPath)] {
			continue
		}
		servers := make([]serverstate.Server, 0, len(def.Servers))
		for _, target := range def.Servers {
			socket := upstream.SocketAddress(net.JoinHostPort(target.Host, target.Port))
			servers = append(servers, serverstate.Server{Address: socket, Socket: socket})
		}
		external = append(external, ExternalUpstream{
			Name:       name,
			Servers:    servers,
			ConfigPath: def.ConfigPath,
			Source:     serverstate.Source{Type: serverstate.SourceConfig, Name: def.ConfigPath},
			ReadOnly:   true,
		})
	}
	sort.SliceStable(external, func(i, j int) bool { return external[i].Name < external[j].Name })

	c.JSON(http.StatusOK, gin.H{
		"data":     items,
		"external": external,
		"dir":      managed.Dir(),
		// Whether the target nginx has session persistence and drain mode.
		"sticky_supported": managed.SupportsSticky(),
		// Whether the target nginx looks up servers while it runs, and the DNS
		// servers of the machine it runs on.
		"resolve_supported": managed.SupportsResolve(),
		"system_resolver":   managed.SystemResolver(),
		// The nodes a new group reaches without choosing any.
		"inherited_sync_node_ids": managed.InheritedSyncNodeIDs(),
	})
}

// GetManagedUpstream returns one managed upstream with its references.
func GetManagedUpstream(c *gin.Context) {
	detail, err := managed.Get(c.Param("name"))
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	markIngressOwners(detail)
	c.JSON(http.StatusOK, detail)
}

// syncTargetsRequest carries the nodes a group syncs to. Leaving out
// sync_node_ids keeps the stored targets, so a client that does not know them
// cannot clear them; an empty list does.
type syncTargetsRequest struct {
	SyncNodeIDs   *[]uint64 `json:"sync_node_ids"`
	SyncOverwrite bool      `json:"sync_overwrite"`
}

func (r syncTargetsRequest) targets() *managed.SyncTargets {
	if r.SyncNodeIDs == nil {
		return nil
	}
	return &managed.SyncTargets{NodeIDs: *r.SyncNodeIDs, Overwrite: r.SyncOverwrite}
}

// createUpstreamRequest lets a create call leave out `zone`: the outer field
// shadows Upstream.Zone when decoding, so its absence can be told apart from
// an explicit false.
type createUpstreamRequest struct {
	managed.Upstream
	syncTargetsRequest
	Zone *bool `json:"zone"`
}

type updateUpstreamRequest struct {
	managed.Upstream
	syncTargetsRequest
}

// CreateManagedUpstream adds a new upstream group. New groups get a shared
// memory zone unless the request turns it off explicitly.
func CreateManagedUpstream(c *gin.Context) {
	var req createUpstreamRequest
	if !cosy.BindAndValid(c, &req) {
		return
	}
	req.Upstream.Zone = req.Zone == nil || *req.Zone
	if err := req.CheckSubmitted(); err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	detail, err := managed.SaveWithTargets(&req.Upstream, true, api.ActorName(c), req.targets())
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	c.JSON(http.StatusOK, detail)
}

// UpdateManagedUpstream replaces the servers and settings of an upstream. The
// name in the path wins over the body, because renaming would orphan every
// site that references the group.
func UpdateManagedUpstream(c *gin.Context) {
	var req updateUpstreamRequest
	if !cosy.BindAndValid(c, &req) {
		return
	}
	req.Name = c.Param("name")
	if rejectIngressUpstream(c, req.Name) {
		return
	}
	if err := req.CheckSubmitted(); err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	detail, err := managed.SaveWithTargets(&req.Upstream, false, api.ActorName(c), req.targets())
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	markIngressOwners(detail)
	c.JSON(http.StatusOK, detail)
}

// PreviewManagedUpstream validates an upstream and returns the configuration
// it would be saved as, without touching the disk.
func PreviewManagedUpstream(c *gin.Context) {
	var req managed.Upstream
	if !cosy.BindAndValid(c, &req) {
		return
	}

	content, err := managed.Prepare(&req)
	if err == nil {
		err = req.CheckSubmitted()
	}
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"content":   content,
		"file_name": managed.FileName(req.Name),
	})
}

// DeleteManagedUpstream removes an upstream that no site references anymore.
func DeleteManagedUpstream(c *gin.Context) {
	if rejectIngressUpstream(c, c.Param("name")) {
		return
	}
	if err := managed.Delete(c.Param("name")); err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "ok"})
}

// SetUpstreamServerState switches one server of an upstream block on or off by
// adding or removing its `down` parameter. Managed groups, sites, streams and
// other configuration files are each saved the way their own editor saves
// them, so a rejected `nginx -t` or reload rolls the file back.
func SetUpstreamServerState(c *gin.Context) {
	var req serverstate.Request
	if !cosy.BindAndValid(c, &req) {
		return
	}
	// Drain an ingress server through the ingress API (PATCH .../servers),
	// which the next apply would otherwise undo.
	if rejectIngressUpstream(c, req.Upstream) {
		return
	}
	if req.ConfigPath != "" && respondIngressError(c, ingress.CheckManagedPath(req.ConfigPath, isForced(c))) {
		return
	}

	group, err := serverstate.SetEnabled(req, api.ActorName(c))
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	c.JSON(http.StatusOK, group)
}

// ConvertSiteUpstream moves an upstream block defined inside a site file into
// a managed upstream group of the same name. Both files are applied with one
// nginx test and reload and rolled back together on failure.
func ConvertSiteUpstream(c *gin.Context) {
	var req convert.Request
	if !cosy.BindAndValid(c, &req) {
		return
	}
	if name := strings.TrimSpace(req.Site); name != "" &&
		respondIngressError(c, site.CheckManaged(name, site.Force(isForced(c)))) {
		return
	}

	detail, err := convert.Convert(c.Request.Context(), req, api.ActorName(c))
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	c.JSON(http.StatusOK, detail)
}

// markIngressOwners sets ManagedBy on the upstreams an ingress generates, so
// the page can lock them before the API refuses a change. The store is only
// queried when a name carries the reserved prefix. A failed lookup leaves the
// field empty: the guards still refuse the change, they just do it later.
func markIngressOwners(details ...*managed.Detail) {
	hasCandidate := false
	for _, detail := range details {
		if strings.HasPrefix(detail.Name, managed.IngressPrefix) {
			hasCandidate = true
			break
		}
	}
	if !hasCandidate {
		return
	}
	owners, err := ingress.UpstreamOwners()
	if err != nil {
		logger.Warnf("resolve ingress upstream owners: %v", err)
		return
	}
	for _, detail := range details {
		if owner := owners[detail.Name]; owner != "" {
			detail.ManagedBy = ingress.ManagedBy(owner)
		}
	}
}

func isForced(c *gin.Context) bool {
	return cast.ToBool(c.Query("force"))
}

// rejectIngressUpstream refuses, unless the request passes ?force=1, a change
// to an upstream an ingress generates: the next apply or reconcile would
// overwrite it. It responds and reports true when the request must stop.
func rejectIngressUpstream(c *gin.Context, name string) bool {
	return respondIngressError(c, ingress.CheckUpstream(name, isForced(c)))
}

// respondIngressError answers a refused change to something an ingress
// generates with 409 Conflict and any other error through cosy. It reports
// whether it responded.
func respondIngressError(c *gin.Context, err error) bool {
	if err == nil {
		return false
	}
	var cErr *cosy.Error
	if ingress.IsManagedError(err) && errors.As(err, &cErr) {
		c.JSON(http.StatusConflict, cErr)
		return true
	}
	cosy.ErrHandler(c, err)
	return true
}
