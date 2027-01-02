package api

import (
	"errors"
	"net/http"

	"github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/gin-gonic/gin"
)

// RespondSecretFileRefusal answers a read that config.SecretFileGuard refused
// with the 403 GET /api/config returns for a secret file, and reports whether
// it did. Only read-only service tokens, and controllers relaying one, are
// refused, never the web UI's login token, so the 403 cannot sign the web UI
// out.
func RespondSecretFileRefusal(c *gin.Context, err error) bool {
	if errors.Is(err, config.ErrSecretFileHiddenFromReadOnly) {
		c.AbortWithStatusJSON(http.StatusForbidden, config.ErrSecretFileHiddenFromReadOnly)
		return true
	}
	if errors.Is(err, config.ErrDataFileHiddenFromServiceToken) {
		c.AbortWithStatusJSON(http.StatusForbidden, config.ErrDataFileHiddenFromServiceToken)
		return true
	}
	return false
}
