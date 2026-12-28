package certificate

import (
	"net/http"

	"github.com/0xJacky/Nginx-UI/internal/certreplace"
	"github.com/gin-gonic/gin"
	"github.com/spf13/cast"
	"github.com/uozi-tech/cosy"
)

// GetReplaceTargets lists the sites and streams that load a certificate, with
// what replacing it by this certificate would change.
func GetReplaceTargets(c *gin.Context) {
	preview, err := certreplace.List(cast.ToUint64(c.Param("id")))
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	c.JSON(http.StatusOK, preview)
}

// ReplaceOnTargets points the selected sites and streams at this certificate,
// all of them or none.
func ReplaceOnTargets(c *gin.Context) {
	var request certreplace.Request
	if !cosy.BindAndValid(c, &request) {
		return
	}
	result, err := certreplace.Replace(c.Request.Context(), cast.ToUint64(c.Param("id")), request)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}
