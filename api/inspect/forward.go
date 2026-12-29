package inspect

import (
	"net/http"

	"github.com/0xJacky/Nginx-UI/internal/inspect"
	"github.com/0xJacky/Nginx-UI/internal/middleware"
	"github.com/0xJacky/Nginx-UI/internal/nodeauth"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// InitNodeRouter exposes forwarding only to an authenticated controller.
func InitNodeRouter(r *gin.RouterGroup) {
	g := r.Group("node/inspect", middleware.RequireNodePrincipal())
	g.POST("prepare", prepareForwarding)
	g.GET("queue", getForwardQueue)
	g.POST("ack", acknowledgeForwardQueue)
}

func controllerID(c *gin.Context) (string, bool) {
	principal, ok := nodeauth.PrincipalFromRequest(c.Request)
	if !ok {
		return "", false
	}
	id := principal.ControllerInstanceID
	if id == "legacy" {
		id = principal.ReplicatedFrom
	}
	if _, err := uuid.Parse(id); err != nil {
		return "", false
	}
	return id, true
}

func prepareForwarding(c *gin.Context) {
	owner, ok := controllerID(c)
	if !ok {
		c.JSON(http.StatusForbidden, gin.H{"message": "a controller identity is required"})
		return
	}
	var body struct {
		Address string `json:"address" binding:"required"`
		Block   string `json:"block" binding:"required"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"message": err.Error()})
		return
	}
	if err := inspect.PrepareForwarding(owner, body.Address, body.Block); err != nil {
		c.JSON(http.StatusConflict, gin.H{"message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "ok"})
}

func getForwardQueue(c *gin.Context) {
	owner, ok := controllerID(c)
	if !ok {
		c.JSON(http.StatusForbidden, gin.H{"message": "a controller identity is required"})
		return
	}
	id, rows, err := inspect.ForwardBatch(c.Request.Context(), owner)
	if err != nil {
		c.JSON(http.StatusConflict, gin.H{"message": err.Error()})
		return
	}
	if id == "" {
		c.Status(http.StatusNoContent)
		return
	}
	c.JSON(http.StatusOK, gin.H{"queue_id": id, "rows": rows})
}

func acknowledgeForwardQueue(c *gin.Context) {
	owner, ok := controllerID(c)
	if !ok {
		c.JSON(http.StatusForbidden, gin.H{"message": "a controller identity is required"})
		return
	}
	var body struct {
		QueueID string  `json:"queue_id" binding:"required"`
		IDs     []int64 `json:"ids" binding:"required,max=100"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"message": err.Error()})
		return
	}
	if err := inspect.AcknowledgeForwardBatch(c.Request.Context(), owner, body.QueueID, body.IDs); err != nil {
		c.JSON(http.StatusConflict, gin.H{"message": err.Error()})
		return
	}
	c.Status(http.StatusNoContent)
}
