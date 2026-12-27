package cert

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/translation"
	"github.com/0xJacky/Nginx-UI/internal/transport"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/go-acme/lego/v5/acme"
	"github.com/go-acme/lego/v5/certcrypto"
	"github.com/go-acme/lego/v5/lego"
	"github.com/uozi-tech/cosy"
	"github.com/uozi-tech/cosy/logger"
	cSettings "github.com/uozi-tech/cosy/settings"
)

// RevokeOptions controls what RevokeAndRemove deletes.
type RevokeOptions struct {
	// DeleteOnFailure removes the record even if the certificate could not be
	// revoked.
	DeleteOnFailure bool
	// RemoveRemote also deletes the files of a certificate issued for a node
	// from that node.
	RemoveRemote bool
}

// RevokeResult tells what RevokeAndRemove did. Without any of its fields set,
// the certificate is revoked and its record deleted.
type RevokeResult struct {
	// LoadErr means that the record could not be read. Nothing was done.
	LoadErr error
	// IsReplaced means that the record holds another certificate than the one
	// the user asked to revoke, or is about to. Nothing was done.
	IsReplaced bool
	// RevokeErr means that the certificate was not revoked. The record is
	// deleted nevertheless with DeleteOnFailure.
	RevokeErr error
	// IsReissued means that an issuance of the certificate started during the
	// revocation. The record is kept for it.
	IsReissued bool
	// RemoveErr means that the record could not be deleted.
	RemoveErr error
}

// RevokeAndRemove revokes the certificate of asked, the record as it was when
// the user asked for it, and deletes the record. An issuance or a renewal can
// finish while this waits for the certificate lock, so what happens is decided
// on the record as it is then, and the lock is held until the record is gone.
//
// What lego logs is sent to logChan, which is closed at the end. The caller must
// read it until then. A panic of the revocation is logged and becomes
// ErrRevokeInterrupted.
func RevokeAndRemove(ctx context.Context, asked *model.Cert, options RevokeOptions, certLogger *Logger,
	logChan chan<- string) (result RevokeResult) {
	lock()
	defer unlock()
	lines := &lineChannel{ch: logChan}
	defer lines.close()

	current, err := query.Cert.FirstByID(asked.ID)
	if err != nil {
		result.LoadErr = err
		return result
	}
	if isReplacedSince(asked, current) {
		result.IsReplaced = true
		return result
	}

	result.RevokeErr = revokeWithLog(&ConfigPayload{
		CertID:          current.ID,
		ServerName:      current.Domains,
		ChallengeMethod: current.ChallengeMethod,
		DNSCredentialID: current.DnsCredentialID,
		ACMEUserID:      current.ACMEUserID,
		KeyType:         current.KeyType,
		Resource:        current.Resource,
	}, certLogger, lines)
	if result.RevokeErr != nil && !options.DeleteOnFailure {
		return result
	}

	// The CA can take long to answer. An issuance that started meanwhile waits
	// for the certificate lock and needs the record. A record that cannot be
	// read fails to be deleted below.
	if latest, err := query.Cert.FirstByID(current.ID); err == nil && isReplacedSince(current, latest) {
		result.IsReissued = true
		return result
	}

	// A certificate issued for a node keeps its files there unless asked.
	if current.IsDelegated() {
		result.RemoveErr = RemoveDelegated(ctx, current, options.RemoveRemote)
	} else {
		result.RemoveErr = current.Remove()
	}
	return result
}

// isReplacedSince reports whether current holds another certificate than asked,
// an earlier state of the same record, or whether an issuance started since then
// that waits for the certificate lock.
func isReplacedSince(asked, current *model.Cert) bool {
	if holdsOtherCertificate(asked, current) {
		return true
	}
	return current.Status == model.CertStatusPending && current.LastAttemptAt != nil &&
		(asked.LastAttemptAt == nil || !current.LastAttemptAt.Equal(*asked.LastAttemptAt))
}

func holdsOtherCertificate(before, current *model.Cert) bool {
	return before.Fingerprint != current.Fingerprint ||
		!bytes.Equal(storedCertificate(before), storedCertificate(current))
}

func storedCertificate(c *model.Cert) []byte {
	if c.Resource == nil {
		return nil
	}
	return c.Resource.Certificate
}

func revokeWithLog(payload *ConfigPayload, certLogger *Logger, lines *lineChannel) (err error) {
	defer func() {
		if r := recover(); r != nil {
			logger.Errorf("Revoking a certificate panicked: %v\n%s", r, debug.Stack())
			err = ErrRevokeInterrupted
		}
	}()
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
