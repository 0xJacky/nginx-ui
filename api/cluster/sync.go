package cluster

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/0xJacky/Nginx-UI/internal/clustersync"
	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/internal/nodeauth"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/gin-gonic/gin"
	"github.com/spf13/cast"
	"github.com/uozi-tech/cosy"
)

// SyncNodes pushes the local configurations, sites and streams to the selected
// nodes in the background. A freshly added node is brought up to date with a
// single request; the answer is the task to follow.
func SyncNodes(c *gin.Context) {
	var json struct {
		NodeIDs   []uint64 `json:"node_ids" binding:"required"`
		Configs   *bool    `json:"configs"`
		Sites     *bool    `json:"sites"`
		Streams   *bool    `json:"streams"`
		Overwrite *bool    `json:"overwrite"`
	}

	if !cosy.BindAndValid(c, &json) {
		return
	}

	scope := clustersync.FullScope()
	if json.Configs != nil {
		scope.Configs = *json.Configs
	}
	if json.Sites != nil {
		scope.Sites = *json.Sites
	}
	if json.Streams != nil {
		scope.Streams = *json.Streams
	}
	if json.Overwrite != nil {
		scope.Overwrite = *json.Overwrite
	}

	task, err := clustersync.StartNodesSync(c.Request.Context(), json.NodeIDs, scope)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	c.JSON(http.StatusAccepted, task)
}

// SyncNamespace replicates a namespace and all of its sites and streams to every
// node of that namespace, so each node ends up with the same content. The run
// happens in the background; the answer is the task to follow.
func SyncNamespace(c *gin.Context) {
	task, err := clustersync.StartNamespaceSync(c.Request.Context(), cast.ToUint64(c.Param("id")))
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	c.JSON(http.StatusAccepted, task)
}

// GetSyncTask reports the progress or the outcome of a background sync, for a
// browser that missed the task events.
func GetSyncTask(c *gin.Context) {
	task, err := clustersync.GetTask(c.Param("id"))
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	c.JSON(http.StatusOK, internalmcp.StatusTextsFor(internalmcp.IsReadOnlyServiceTokenRequest(c), task))
}

// UpsertNamespace is the receiving end of namespace replication. It creates the
// namespace when the node does not know it yet and keeps its local node
// membership and deploy mode untouched.
func UpsertNamespace(c *gin.Context) {
	var payload namespaceSyncRequest
	if !cosy.BindAndValid(c, &payload) {
		return
	}
	var source string
	if principal, ok := nodeauth.PrincipalFromRequest(c.Request); ok && payload.SourceID != 0 {
		controller := principal.ControllerInstanceID
		if controller == "legacy" {
			controller = principal.ReplicatedFrom
		}
		if controller != "" {
			source = fmt.Sprintf("%s/%d", controller, payload.SourceID)
		}
	}
	namespace, err := upsertNamespace(model.UseDB(), payload, source)
	if errors.Is(err, errNamespaceConflict) {
		c.JSON(http.StatusConflict, gin.H{"message": err.Error()})
		return
	}
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	c.JSON(http.StatusOK, namespace)
}
