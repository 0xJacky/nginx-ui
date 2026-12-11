package settings

import (
	"net/http"

	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/gin-gonic/gin"
	"github.com/uozi-tech/cosy"
)

// GetListenCandidates lists the interface addresses the preference page offers
// for the ListenIPv4 and ListenIPv6 settings.
func GetListenCandidates(c *gin.Context) {
	candidates, err := nginx.GetListenCandidates()
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	c.JSON(http.StatusOK, candidates)
}
