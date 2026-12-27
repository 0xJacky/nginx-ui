package cert

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/translation"
	"github.com/0xJacky/Nginx-UI/internal/transport"
	"github.com/go-acme/lego/v5/acme"
	"github.com/go-acme/lego/v5/certcrypto"
	"github.com/go-acme/lego/v5/lego"
	"github.com/uozi-tech/cosy"
	"github.com/uozi-tech/cosy/logger"
	cSettings "github.com/uozi-tech/cosy/settings"
)

// RevokeCert revokes a certificate. It sends what lego logs to logChan and
// closes it, then sends a failure to errChan and closes that too. A panic is
// logged and sent as ErrRevokeInterrupted. The caller must read both channels
// until they are closed.
func RevokeCert(payload *ConfigPayload, certLogger *Logger, logChan chan<- string, errChan chan<- error) {
	lock()
	defer unlock()
	defer close(errChan)
	if err := revokeWithLog(payload, certLogger, logChan); err != nil {
		errChan <- err
	}
}

func revokeWithLog(payload *ConfigPayload, certLogger *Logger, logChan chan<- string) (err error) {
	defer func() {
		if r := recover(); r != nil {
			logger.Errorf("Revoking a certificate panicked: %v\n%s", r, debug.Stack())
			err = ErrRevokeInterrupted
		}
	}()
	lines := &lineChannel{ch: logChan}
	defer lines.close()
	defer captureLegoLog(lines.send)()

	// Create client for communication with CA server
	certLogger.Info(translation.C("[Nginx UI] Preparing for certificate revocation"))

	// An expired certificate is no longer trusted by anyone, so there is
	// nothing left to revoke and no reason to contact the CA.
	if certificateExpired(payload) {
		certLogger.Info(translation.C("[Nginx UI] Certificate has already expired, no revocation needed"))
		return nil
	}
	if payload.Resource == nil || len(payload.Resource.Certificate) == 0 {
		return ErrNoCertificateToRevoke
	}

	user, err := payload.GetACMEUser()
	if err != nil {
		return fmt.Errorf("get ACME user error: %w", err)
	}

	config := lego.NewConfig(user)
	config.CADirURL = user.CADir

	// Skip TLS check if proxy is configured
	if config.HTTPClient != nil {
		t, err := transport.NewACMETransport(user.Proxy)
		if err != nil {
			return fmt.Errorf("create transport error: %w", err)
		}
		config.HTTPClient.Transport = t
	}

	// Create the client
	client, err := lego.NewClient(config)
	if err != nil {
		return fmt.Errorf("create client error: %w", err)
	}

	if err = revoke(payload, client, certLogger); err != nil {
		return err
	}

	// If the revoked certificate was used for the server itself, reload server TLS certificate
	if payload.GetCertificatePath() == cSettings.ServerSettings.SSLCert &&
		payload.GetCertificateKeyPath() == cSettings.ServerSettings.SSLKey {
		certLogger.Info(translation.C("[Nginx UI] Certificate was used for server, reloading server TLS certificate"))
		ReloadServerTLSCertificate()
	}

	certLogger.Info(translation.C("[Nginx UI] Revocation completed"))
	return nil
}

// revoke implements the internal certificate revocation logic
func revoke(payload *ConfigPayload, client *lego.Client, l *Logger) error {
	l.Info(translation.C("[Nginx UI] Revoking certificate"))
	err := client.Certificate.Revoke(context.Background(), payload.Resource.Certificate)
	// Check the problem type before WrapErrorWithParams flattens the error.
	var problem *acme.ProblemDetails
	if errors.As(err, &problem) && problem.Type == acme.AlreadyRevokedErrorType {
		l.Info(translation.C("[Nginx UI] Certificate was already revoked by the CA"))
		return nil
	}
	if err != nil {
		return cosy.WrapErrorWithParams(ErrRevokeCert, err.Error())
	}

	l.Info(translation.C("[Nginx UI] Certificate successfully revoked"))
	return nil
}

// certificateExpired reports whether the leaf certificate in the payload is
// past its NotAfter date. A certificate that cannot be parsed is left to the
// CA to judge.
func certificateExpired(payload *ConfigPayload) bool {
	if payload.Resource == nil {
		return false
	}
	cert, err := certcrypto.ParsePEMCertificate(payload.Resource.Certificate)
	if err != nil {
		return false
	}
	return time.Now().After(cert.NotAfter)
}
