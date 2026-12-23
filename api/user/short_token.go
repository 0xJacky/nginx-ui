package user

import (
	"errors"
	"io"
	"net/http"

	"github.com/0xJacky/Nginx-UI/api"
	"github.com/0xJacky/Nginx-UI/internal/middleware"
	"github.com/0xJacky/Nginx-UI/internal/user"
	"github.com/gin-gonic/gin"
	"github.com/uozi-tech/cosy"
)

// IssueShortToken creates a short token for WebSocket authentication.
// Requires a JWT (via AuthRequired) and the browser session cookie, which the
// handshake has to carry too. With "secure_session" the token also stands for
// the two-factor session in the X-Secure-Session-ID header.
func IssueShortToken(c *gin.Context) {
	sessionCookie := middleware.ShortTokenCookie(c)
	if sessionCookie == "" {
		c.JSON(http.StatusForbidden, gin.H{
			"message": "Session binding cookie required",
		})
		return
	}

	// The body is optional.
	var json struct {
		SecureSession bool `json:"secure_session"`
	}
	if err := c.ShouldBindJSON(&json); err != nil && !errors.Is(err, io.EOF) {
		c.JSON(http.StatusBadRequest, gin.H{"message": "Invalid request body"})
		return
	}

	u := api.CurrentUser(c)
	secureSessionID := ""
	if json.SecureSession {
		secureSessionID = c.GetHeader("X-Secure-Session-ID")
		if !user.VerifySecureSessionID(secureSessionID, u.ID) {
			c.JSON(http.StatusUnauthorized, gin.H{
				"message": "Secure Session ID is invalid",
			})
			return
		}
	}

	token := middleware.AuthorizationToken(c.GetHeader("Authorization"))
	shortToken, err := user.GenerateShortTokenForSession(u.ID, token, sessionCookie, secureSessionID)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"short_token": shortToken,
	})
}
