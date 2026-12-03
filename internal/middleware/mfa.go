package middleware

import (
	"bufio"
	"net"

	"github.com/0xJacky/Nginx-UI/internal/user"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/gin-gonic/gin"
)

// RequireMFAManagement never accepts a service token or node principal.
func RequireMFAManagement(c *gin.Context) bool {
	RequireInteractiveUser()(c)
	if c.IsAborted() {
		return false
	}
	return VerifiedSecureSession(c, "MFA verification is required to manage MFA")
}

type mfaResponseWriter struct {
	gin.ResponseWriter
	user *model.User
}

func (w *mfaResponseWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	conn, rw, err := w.ResponseWriter.Hijack()
	if err != nil {
		return nil, rw, err
	}

	// MFA connection tracking is only necessary for users who
	// have an active MFA method configured.
	//
	// If checking MFA fails, keep tracking the connection to
	// preserve the existing security behavior.
	hasMFA, err := user.HasUsableMFA(w.user)
	if err == nil && !hasMFA {
		return conn, rw, nil
	}

	return user.TrackMFAConnection(conn, w.user.ID, w.user.MFAVersion), rw, nil
}
