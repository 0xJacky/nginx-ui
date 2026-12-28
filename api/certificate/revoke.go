package certificate

import (
	"github.com/0xJacky/Nginx-UI/internal/cert"
	"github.com/0xJacky/Nginx-UI/internal/helper"
	"github.com/0xJacky/Nginx-UI/internal/middleware"
	"github.com/0xJacky/Nginx-UI/internal/translation"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/spf13/cast"
	"github.com/uozi-tech/cosy/logger"
)

type RevokeCertResponse struct {
	Status string `json:"status"`
	*translation.Container
}

// revokeCert is a seam for tests.
var revokeCert = cert.RevokeAndRemove

// handleRevokeCertLogChan writes the log lines to the client. It reads logChan
// until it is closed even when the client is gone, because the revocation waits
// for its reader.
func handleRevokeCertLogChan(writer *helper.SafeWebSocketWriter, logChan <-chan string) {
	defer func() {
		if err := recover(); err != nil {
			logger.Error(err)
		}
		for range logChan {
		}
	}()

	for logString := range logChan {
		err := writer.WriteJSON(RevokeCertResponse{
			Status:    Info,
			Container: translation.C(logString),
		})
		if err != nil {
			logger.Error(err)
			return
		}
	}
}

// RevokeCert handles certificate revocation through websocket connection.
// With delete_on_failure=true the record is removed even if the CA did not
// revoke the certificate, and the outcome is reported as a warning.
func RevokeCert(c *gin.Context) {
	id := cast.ToUint64(c.Param("id"))
	deleteOnFailure := cast.ToBool(c.Query("delete_on_failure"))

	var upGrader = websocket.Upgrader{
		CheckOrigin: middleware.CheckWebSocketOrigin,
	}

	// upgrade http to websocket
	ws, err := upGrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		logger.Error(err)
		return
	}

	defer func(ws *websocket.Conn) {
		_ = ws.Close()
	}(ws)

	wsWriter := helper.NewSafeWebSocketWriter(ws)

	respond := func(status string, message *translation.Container) {
		if err := wsWriter.WriteJSON(RevokeCertResponse{Status: status, Container: message}); err != nil {
			logger.Error(err)
		}
	}

	// The certificate the user asks to revoke. A renewal can replace it while
	// the revocation waits for its turn.
	certModel, err := query.Cert.FirstByID(id)
	if err != nil {
		logger.Error(err)
		respond(Error, translation.C("Certificate not found: %{error}", map[string]any{
			"error": err.Error(),
		}))
		return
	}

	logChan := make(chan string, 1)
	logDone := make(chan struct{})
	go func() {
		defer close(logDone)
		handleRevokeCertLogChan(wsWriter, logChan)
	}()

	certLogger := cert.NewLogger()
	certLogger.SetWebSocket(wsWriter)
	defer certLogger.Close()

	result := revokeCert(c.Request.Context(), certModel, cert.RevokeOptions{
		DeleteOnFailure: deleteOnFailure,
		RemoveRemote:    cast.ToBool(c.Query("remove_remote")),
	}, certLogger, logChan)
	for _, err := range []error{result.LoadErr, result.RevokeErr, result.RemoveErr} {
		if err != nil {
			logger.Error(err)
		}
	}
	// The outcome is the last message, after the whole log.
	<-logDone
	certLogger.Close()

	switch {
	case result.LoadErr != nil:
		respond(Error, translation.C("Certificate not found: %{error}", map[string]any{
			"error": result.LoadErr.Error(),
		}))
	case result.IsReplaced:
		respond(Error, translation.C("The certificate was renewed or issued again after you asked to revoke it, so nothing was revoked or deleted. Check the certificate before you try again."))
	case result.RevokeErr != nil && (!deleteOnFailure || result.IsReissued):
		respond(Error, translation.C("Failed to revoke certificate: %{error}", map[string]any{
			"error": result.RevokeErr.Error(),
		}))
	case result.IsReissued:
		respond(Warning, translation.C("The certificate was revoked, but it is being issued again, so its record was kept"))
	case result.RemoveErr != nil:
		respond(Error, translation.C("Failed to delete certificate from database: %{error}", map[string]any{
			"error": result.RemoveErr.Error(),
		}))
	case result.RevokeErr != nil:
		respond(Warning, translation.C("Certificate deleted, but revocation failed: %{error}", map[string]any{
			"error": result.RevokeErr.Error(),
		}))
	default:
		respond(Success, translation.C("Certificate revoked successfully"))
	}
}
