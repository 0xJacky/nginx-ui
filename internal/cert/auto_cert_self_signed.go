package cert

import (
	"errors"
	"fmt"
	"runtime"
	"runtime/debug"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/event"
	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/uozi-tech/cosy/logger"
)

// RenewSelfSignedCerts renews every self-signed certificate that is close to
// expiry. It is invoked by a dedicated cron job.
func RenewSelfSignedCerts() {
	defer func() {
		if err := recover(); err != nil {
			buf := make([]byte, 1024)
			runtime.Stack(buf, false)
			logger.Errorf("%s\n%s", err, buf)
		}
	}()
	logger.Info("RenewSelfSignedCerts Worker Started")

	db := model.UseDB()
	if db == nil {
		return
	}

	var certs []*model.Cert
	db.Where("auto_cert = ?", model.AutoCertSelfSigned).Find(&certs)

	now := time.Now()
	policy := CurrentRenewalPolicy()
	for _, certModel := range certs {
		runRenewalStep(certModel, func() { renewSelfSignedCert(certModel, now, policy) })
	}
	logger.Info("RenewSelfSignedCerts Worker End")
}

// renewSelfSignedCert renews a single self-signed certificate when it is due.
func renewSelfSignedCert(certModel *model.Cert, now time.Time, policy RenewalPolicy) {
	targetName := getAutoRenewTargetName(certModel)

	if shouldSkipAutoRenew(certModel, now) {
		logger.Infof("Skip auto renew for %s until %s after previous failure", targetName,
			autoRenewRetryAt(certModel).Format(time.DateTime))
		return
	}

	due, err := selfSignedRenewalDue(certModel, now, policy)
	if err == nil && !due && !wasInterruptedAfterWrite(certModel) {
		return
	}

	// A Logger is allocated only once renewal is actually attempted or has
	// failed; non-due certificates skip it to avoid a per-tick goroutine and
	// an empty-log database write.
	log := NewLogger()
	log.SetCertModel(certModel)
	defer log.Close()

	if err == nil {
		err = writeSelfSignedRenewal(certModel, due)
	} else if wasInterruptedAfterWrite(certModel) && !errors.Is(err, ErrIssueInterruptedAfterWrite) {
		// Keep the reason in front, so the next try still loads the files.
		err = fmt.Errorf("%w (%w)", ErrIssueInterruptedAfterWrite, err)
	}
	if err != nil {
		handleAutoRenewFailure(certModel, log, targetName, err)
		return
	}

	runRenewalStep(certModel, func() { updateAutoRenewStatus(certModel, now, "") })
	runRenewalStep(certModel, func() { notifyRenewed(targetName) })
	// Deploy targets and plugins follow this event.
	runRenewalStep(certModel, func() {
		event.PublishCertIssued(certModel.ID, targetName, certModel.Domains, true)
	})
	runRenewalStep(certModel, func() { syncRenewedCertificate(certModel) })
}

// Seams for tests.
var (
	regenerateSelfSigned = RegenerateSelfSigned
	selfSignedCertInfo   = GetCertInfo
)

// writeSelfSignedRenewal writes a new certificate when certModel is due and
// makes nginx load the files. A certificate that is not due only needs the
// latter, because a panic stopped its last renewal after the write.
func writeSelfSignedRenewal(certModel *model.Cert, due bool) (err error) {
	written := !due
	defer func() {
		if r := recover(); r != nil {
			logger.Errorf("Renewing certificate %d panicked: %v\n%s", certModel.ID, r, debug.Stack())
			err = interruptedRenewalError(certModel)
			if written {
				err = ErrIssueInterruptedAfterWrite
			}
		}
	}()

	if due {
		certPEM, keyPEM, err := regenerateSelfSigned(certModel)
		if err != nil {
			return err
		}
		content := &Content{
			SSLCertificatePath:    certModel.SSLCertificatePath,
			SSLCertificateKeyPath: certModel.SSLCertificateKeyPath,
			SSLCertificate:        string(certPEM),
			SSLCertificateKey:     string(keyPEM),
		}
		if err = content.WriteFile(); err != nil {
			return err
		}
		written = true
	}

	nginx.Reload()
	return nil
}

// selfSignedRenewalDue reports whether a self-signed certificate is due for
// renewal. It returns an error when the certificate cannot be inspected.
func selfSignedRenewalDue(certModel *model.Cert, now time.Time, policy RenewalPolicy) (due bool, err error) {
	defer func() {
		if r := recover(); r != nil {
			logger.Errorf("Checking certificate %d panicked: %v\n%s", certModel.ID, r, debug.Stack())
			due, err = false, interruptedRenewalError(certModel)
		}
	}()

	if certModel.SelfSignedConfig == nil {
		return false, errors.New("self-signed certificate config is empty")
	}

	if certModel.SSLCertificatePath == "" {
		return false, errors.New("ssl certificate path is empty for self-signed certificate")
	}

	info, err := selfSignedCertInfo(certModel.SSLCertificatePath)
	if err != nil {
		return false, fmt.Errorf("get self-signed certificate info error: %w", err)
	}

	return shouldRenewSelfSignedCert(certModel, info, now, policy), nil
}

// shouldRenewSelfSignedCert reports whether a self-signed certificate with the
// given info should be renewed now. It mirrors the renewal logic of the ACME
// auto-renewal job.
func shouldRenewSelfSignedCert(certModel *model.Cert, info *Info, now time.Time, policy RenewalPolicy) bool {
	return shouldRenewCertificate(certModel, info, now, policy)
}
