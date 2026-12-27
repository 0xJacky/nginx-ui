package cert

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/event"
	"github.com/0xJacky/Nginx-UI/internal/notification"
	"github.com/0xJacky/Nginx-UI/internal/translation"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/uozi-tech/cosy"
	"github.com/uozi-tech/cosy/logger"
)

const (
	autoRenewFailureRetryCooldown = 12 * time.Hour
	// dns01PluginNotifyInterval throttles the "install the plugin" reminder.
	// Nothing changes until the user acts on it, so one reminder a day is
	// enough no matter how often the renewal worker runs.
	dns01PluginNotifyInterval = 24 * time.Hour
)

var (
	dns01PluginNotifyMu sync.Mutex
	dns01PluginNotified = make(map[uint64]time.Time)
)

// autoCertMu keeps the scheduled pass and the one a newly installed DNS-01
// plugin starts from renewing the same certificates at the same time.
var autoCertMu sync.Mutex

func AutoCert() {
	defer func() {
		if err := recover(); err != nil {
			buf := make([]byte, 1024)
			runtime.Stack(buf, false)
			logger.Errorf("%s\n%s", err, buf)
		}
	}()
	autoCertMu.Lock()
	defer autoCertMu.Unlock()

	logger.Info("AutoCert Worker Started")
	autoCertList := model.GetAutoCertList()
	for _, certModel := range autoCertList {
		runRenewalStep(certModel, func() { autoCert(certModel) })
	}
	logger.Info("AutoCert Worker End")
}

// runRenewalStep runs a part of the renewal of certModel. A panic in it is
// logged and ends only this part.
func runRenewalStep(certModel *model.Cert, step func()) {
	defer func() {
		if r := recover(); r != nil {
			logger.Errorf("Renewing certificate %d panicked: %v\n%s", certModel.ID, r, debug.Stack())
		}
	}()
	step()
}

func autoCert(certModel *model.Cert) {
	log := NewLogger()
	log.SetCertModel(certModel)
	defer log.Close()

	targetName := getAutoRenewTargetName(certModel)
	now := time.Now()

	isRenewed, err := renewIfDue(certModel, log, targetName, now)
	if err != nil {
		handleAutoRenewFailure(certModel, log, targetName, err)
		return
	}
	if isRenewed {
		completeAutoRenew(certModel, targetName, now)
	}
}

// renewIfDue renews certModel when it is due, or finishes an interrupted
// issuance of it. It reports whether a certificate is ready to be recorded and
// announced. A panic is an error only as long as there is none.
func renewIfDue(certModel *model.Cert, log *Logger, targetName string, now time.Time) (isRenewed bool, err error) {
	defer func() {
		if r := recover(); r != nil {
			logger.Errorf("Renewing certificate %d panicked: %v\n%s", certModel.ID, r, debug.Stack())
			if !isRenewed && err == nil {
				err = interruptedRenewalError(certModel)
			}
		}
	}()

	if shouldSkipAutoCertByStatus(certModel) {
		logger.Infof("Skip auto cert for %s due to status %s", targetName, certModel.Status)
		return false, nil
	}

	if shouldSkipAutoRenew(certModel, now) {
		logger.Infof("Skip auto renew for %s until %s after previous failure", targetName,
			autoRenewRetryAt(certModel).Format(time.DateTime))
		return false, nil
	}

	if len(certModel.Filename) == 0 {
		return false, ErrCertModelFilenameEmpty
	}

	if len(certModel.Domains) == 0 {
		return false, errors.New("domains list is empty, try to reopen auto-cert for this config:" + certModel.Filename)
	}

	if certModel.SSLCertificatePath == "" {
		return false, errors.New("ssl certificate path is empty, try to reopen auto-cert for this config:" + certModel.Filename)
	}

	certificate, err := getCertificate(certModel.SSLCertificatePath)
	if err != nil {
		err = fmt.Errorf("get certificate info error: %w", err)
		if wasInterruptedAfterWrite(certModel) {
			// Keep the reason in front, so the next try still finishes the issuance.
			err = fmt.Errorf("%w (%w)", ErrIssueInterruptedAfterWrite, err)
		}
		return false, err
	}
	certInfo := certificateInfo(certificate)

	scheduleDecision := getRenewalScheduleDecision(certModel, certificate, now)
	due := scheduleDecision.Due
	if !scheduleDecision.UsesARI {
		due = shouldRenewACMECertificate(certModel, certInfo, now, CurrentRenewalPolicy())
	}
	if !due {
		if wasInterruptedAfterWrite(certModel) {
			return finishInterruptedIssue(certModel, log)
		}
		return false, nil
	}

	payload := newAutoRenewPayload(certModel, certInfo, scheduleDecision.ReplacesCertID)

	// Renew in place. The nginx configuration keeps referencing the paths that
	// were recorded when the certificate was first issued, and nothing rewrites
	// those directives afterwards, so the renewed material has to overwrite the
	// very same files. Without this the renewal silently lands in a directory
	// derived from the current identifiers and key type and nginx goes on
	// serving the expiring certificate.
	payload.UseExistingCertificatePaths(certModel.SSLCertificatePath, certModel.SSLCertificateKeyPath)

	if certModel.Resource != nil {
		payload.Resource = &model.CertificateResource{
			Resource:          certModel.Resource.Resource,
			PrivateKey:        certModel.Resource.PrivateKey,
			Certificate:       certModel.Resource.Certificate,
			IssuerCertificate: certModel.Resource.IssuerCertificate,
			CSR:               certModel.Resource.CSR,
		}
	}

	payload.renewalOf = certModel
	err = IssueCert(payload, log)
	isRenewed = err == nil
	if errors.Is(err, errRenewalObsolete) {
		logger.Infof("Skip auto renew for %s: %v", targetName, err)
		return false, nil
	}
	notifyOldCertificateNotRevoked(targetName, payload)
	if err == nil || errors.Is(err, ErrIssueInterruptedAfterWrite) {
		notifyCertificateRelocated(targetName, certModel.SSLCertificatePath, payload.GetCertificatePath())
	}
	if err != nil {
		if waitForDNS01Plugin(certModel, targetName, err) {
			return false, nil
		}
		// The challenge route does not explain an internal error.
		if isHTTP01ChallengeMethod(payload.ChallengeMethod) && !isIssueInterrupted(err) {
			err = appendHTTP01ProbeSummary(err, certModel.Domains, certModel.Filename, log)
		}
		return false, err
	}
	return true, nil
}

// interruptedRenewalError is the failure of a renewal that panicked before
// there was a new certificate. An earlier issuance that only has to be finished
// stays one.
func interruptedRenewalError(certModel *model.Cert) error {
	if wasInterruptedAfterWrite(certModel) {
		return ErrIssueInterruptedAfterWrite
	}
	return ErrRenewalInterrupted
}

// completeAutoRenew records and announces a renewal and sends the certificate
// to the nodes that serve it. The renewal is finished, so a panic in one of
// these steps does not keep the others from running.
func completeAutoRenew(certModel *model.Cert, targetName string, at time.Time) {
	// An issuance that was interrupted after its files were written has not
	// been announced yet. Other failed records are renewals of a certificate
	// that was, and IssueCert has cleared their failure.
	firstSuccess := IsRecordInterruptedAfterWrite(certModel)
	runRenewalStep(certModel, func() {
		updateAutoRenewStatus(certModel, at, "")
		if firstSuccess {
			clearCertFailure(certModel)
		}
	})
	runRenewalStep(certModel, func() { notifyRenewed(targetName) })
	runRenewalStep(certModel, func() {
		event.PublishCertIssued(certModel.ID, targetName, certModel.Domains, !firstSuccess)
	})
	runRenewalStep(certModel, func() { syncRenewedCertificate(certModel) })
}

func notifyRenewed(targetName string) {
	notification.Success("Renew Certificate Success", "Certificate %{name} renewed successfully", map[string]any{
		"name": targetName,
	})
}

// syncRenewedCertificate sends a renewed certificate to the nodes that serve
// it and tells the user when that fails, because nothing repeats it.
func syncRenewedCertificate(certModel *model.Cert) {
	err := ErrCertificateSyncInterrupted
	defer func() {
		if err != nil {
			notification.Error("Sync Certificate Error", err.Error(), nil)
		}
	}()
	err = SyncToRemoteServer(certModel)
}

// wasInterruptedAfterWrite reports whether the latest attempt of certModel
// stopped with ErrIssueInterruptedAfterWrite.
func wasInterruptedAfterWrite(certModel *model.Cert) bool {
	_, lastError, failed := lastRenewal(certModel)
	return failed && strings.HasPrefix(lastError, ErrIssueInterruptedAfterWrite.Error())
}

// finishInterruptedIssue loads the files of an issuance that was interrupted
// after they were written. The certificate is not due for renewal, so another
// order would only count against the rate limits of the CA. It reports false
// when the record changed since it was loaded, because the user issues the
// certificate again: that issuance decides about the record.
func finishInterruptedIssue(certModel *model.Cert, log *Logger) (finished bool, err error) {
	lock()
	defer unlock()
	defer func() {
		if r := recover(); r != nil {
			logger.Errorf("Finishing the issuance of certificate %d panicked: %v\n%s", certModel.ID, r, debug.Stack())
			finished, err = false, ErrIssueInterruptedAfterWrite
		}
	}()
	log.Info(translation.C("[Nginx UI] Reloading nginx"))
	loadFiles(certModel.SSLCertificatePath, certModel.SSLCertificateKeyPath)

	// Records from before these columns existed hold NULL in them.
	result := model.UseDB().Model(&model.Cert{}).
		Where("id = ? AND COALESCE(status, '') = ? AND COALESCE(last_error, '') = ? AND last_auto_renew_error = ?",
			certModel.ID, certModel.Status, certModel.LastError, certModel.LastAutoRenewError).
		Updates(map[string]any{
			"status":                model.CertStatusSuccess,
			"last_error":            "",
			"last_auto_renew_error": "",
		})
	if result.Error != nil {
		return false, fmt.Errorf("%w (%w)", ErrIssueInterruptedAfterWrite, result.Error)
	}
	if result.RowsAffected == 0 {
		return false, nil
	}
	log.Info(translation.C("[Nginx UI] Finished"))
	return true, nil
}

// loadFiles is a seam for tests.
var loadFiles = loadIssuedFiles

// clearCertFailure turns the failed record of an interrupted issuance into an
// issued one, unless the user has issued the certificate again meanwhile.
func clearCertFailure(certModel *model.Cert) {
	db := model.UseDB()
	if db == nil || certModel.ID == 0 {
		return
	}
	if err := db.Model(&model.Cert{}).Where("id = ? AND status = ? AND last_error = ?",
		certModel.ID, model.CertStatusFailure, certModel.LastError).Updates(map[string]any{
		"status":     model.CertStatusSuccess,
		"last_error": "",
	}).Error; err != nil {
		logger.Error(err)
	}
}

// newAutoRenewPayload deliberately leaves ConfigName empty, so IssueCert runs
// no pre-issuance route check for renewals: the check never blocks issuance
// anyway, and unattended renewals do not need its log. The route is probed
// only after a failed renewal, to explain the failure.
func newAutoRenewPayload(certModel *model.Cert, certInfo *Info, replacesCertID string) *ConfigPayload {
	return &ConfigPayload{
		CertID:           certModel.ID,
		ServerName:       certModel.Domains,
		ChallengeMethod:  certModel.ChallengeMethod,
		Profile:          certModel.Profile,
		DNSCredentialID:  certModel.DnsCredentialID,
		KeyType:          certModel.GetKeyType(),
		ACMEUserID:       certModel.ACMEUserID,
		NotBefore:        certInfo.NotBefore,
		MustStaple:       certModel.MustStaple,
		ChallengeConfig:  certModel.ChallengeConfig,
		EnableCommonName: certModel.EnableCommonName,
		RevokeOld:        certModel.RevokeOld,
		ReplacesCertID:   replacesCertID,
	}
}

// appendHTTP01ProbeSummary probes the HTTP-01 route after a failed renewal
// (IssueCert has released the lock and the challenge port by then) and
// appends a short summary to the error, so the notification and the stored
// last renewal error say whether the challenge route itself is broken.
// The probe is best effort and never replaces the original error. Like
// every probe run, it discovers the endpoints of each domain from the
// effective configuration; configName (the certificate file name) is only a
// fallback source of listen addresses when nginx -T cannot be read.
func appendHTTP01ProbeSummary(err error, domains []string, configName string, log *Logger) error {
	if err == nil || len(domains) == 0 {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), http01ProbeOverallTimeout)
	defer cancel()

	var summary string
	// No reload happened just before this probe, so there is nothing to
	// wait for: a single round (plus the confirmation of a success) suffices.
	results, probeErr := autoRenewHTTP01Probe(ctx, domains,
		WithHTTP01ProbeConfigName(configName), WithHTTP01ProbeSettleTimeout(0))
	if probeErr != nil {
		summary = "not run: " + probeErr.Error()
	} else {
		summary = SummarizeHTTP01ProbeResults(results)
	}
	if log != nil {
		log.Info(translation.C("[Nginx UI] HTTP01 challenge route check after renewal failure: %{summary}", map[string]any{
			"summary": summary,
		}))
	}
	return fmt.Errorf("%w (HTTP-01 route check: %s)", err, summary)
}

// autoRenewHTTP01Probe is a test seam for the post-failure route probe.
var autoRenewHTTP01Probe = ProbeHTTP01Routes

func shouldRenewACMECertificate(certModel *model.Cert, info *Info, now time.Time, policy RenewalPolicy) bool {
	return shouldRenewCertificate(certModel, info, now, policy)
}

func shouldSkipAutoRenew(certModel *model.Cert, now time.Time) bool {
	return now.Before(autoRenewRetryAt(certModel))
}

// autoRenewRetryAt returns when the cooldown after the last failed order of
// certModel ends, or the zero time when there is none. A failed issuance by
// the user counts like a failed renewal, so that renewal does not order again
// right after it.
func autoRenewRetryAt(certModel *model.Cert) time.Time {
	var failedAt time.Time
	if certModel == nil {
		return failedAt
	}
	if certModel.LastAutoRenewAt != nil && certModel.LastAutoRenewError != "" {
		failedAt = *certModel.LastAutoRenewAt
	}
	// An interrupted issuance has recorded a failed renewal of its own.
	if certModel.Status == model.CertStatusFailure && !IsRecordInterruptedAfterWrite(certModel) &&
		certModel.LastAttemptAt != nil && certModel.LastAttemptAt.After(failedAt) {
		failedAt = *certModel.LastAttemptAt
	}
	if failedAt.IsZero() {
		return failedAt
	}
	return failedAt.Add(autoRenewFailureRetryCooldown)
}

// shouldSkipAutoCertByStatus reports whether auto-renew must not touch a
// certificate because of its issuance status. A pending one is being issued. A
// failed one waits for the user when it has no usable certificate, so that a
// first issuance that fails is not ordered again and again. Otherwise the
// failure was a new issuance of a certificate that is still there, and renewal
// keeps it from expiring. An issuance interrupted after its files were written
// is finished by auto-renew.
func shouldSkipAutoCertByStatus(certModel *model.Cert) bool {
	if certModel == nil {
		return false
	}
	switch certModel.Status {
	case model.CertStatusPending:
		return true
	case model.CertStatusFailure:
		return !IsRecordInterruptedAfterWrite(certModel) && !hasUsableCertificate(certModel, time.Now())
	}
	return false
}

// expiredFailedRenewalWindow is how long after its expiry the certificate of a
// failed record is still renewed. That covers an instance that was down and
// retries that ran past the expiry. A certificate expired for longer has been
// reported as expired and is more likely abandoned: ordering it again every 12
// hours would only count against the rate limits of the CA.
const expiredFailedRenewalWindow = 30 * 24 * time.Hour

func isLongExpired(info *Info, now time.Time) bool {
	return info != nil && !info.NotAfter.IsZero() && now.Sub(info.NotAfter) > expiredFailedRenewalWindow
}

// hasUsableCertificate reports whether the files of certModel hold a
// certificate with its key, the one the record was issued or imported with,
// that has not expired for long.
func hasUsableCertificate(certModel *model.Cert, now time.Time) bool {
	pair, err := LoadCertificatePair(certModel.SSLCertificatePath, certModel.SSLCertificateKeyPath)
	if err != nil || isLongExpired(pair.Info, now) {
		return false
	}

	// Files that someone else has replaced must not be overwritten. Records of
	// older versions may have neither a fingerprint nor a copy to compare with.
	stored := storedCertificate(certModel)
	if certModel.Fingerprint == "" && len(stored) == 0 {
		return true
	}
	if certModel.Fingerprint == certificateFingerprint(pair.Leaf) {
		return true
	}
	leaf, err := parseCertificatePEM(stored)
	return err == nil && leaf.Equal(pair.Leaf)
}

// IsRecordInterruptedAfterWrite reports whether the last issuance of certModel
// failed with ErrIssueInterruptedAfterWrite and is not finished yet. Its files
// can be used.
func IsRecordInterruptedAfterWrite(certModel *model.Cert) bool {
	return certModel.Status == model.CertStatusFailure &&
		certModel.LastError == ErrIssueInterruptedAfterWrite.Error()
}

func handleAutoRenewFailure(certModel *model.Cert, log *Logger, name string, err error) {
	log.Error(err)
	updateAutoRenewStatus(certModel, time.Now(), err.Error())
	notification.Error("Renew Certificate Error", "Certificate %{name} renewal failed: %{error}",
		buildAutoRenewNotificationDetails(name, err))
}

// waitForDNS01Plugin handles a renewal that failed only because no enabled
// plugin provides the DNS-01 challenge, typically right after an upgrade while
// the DNS-01 plugin is still being installed. No failure is recorded, so the
// retry cooldown does not hold the certificate back: the plugin manager renews
// again as soon as the plugin is installed, and every later check retries.
func waitForDNS01Plugin(certModel *model.Cert, name string, err error) bool {
	if !isNoDNS01ProviderError(err) {
		return false
	}
	logger.Warnf("Renewal of %s waits for a DNS-01 plugin: %v", name, err)
	notifyWaitingForDNS01Plugin(certModel, name, err)
	return true
}

// notifyWaitingForDNS01Plugin is a seam for tests.
var notifyWaitingForDNS01Plugin = notifyDNS01PluginUnavailable

// notifyDNS01PluginUnavailable tells the user that the renewal needs a plugin
// nothing provides, once a day per certificate.
func notifyDNS01PluginUnavailable(certModel *model.Cert, name string, err error) {
	if certModel == nil || !isNoDNS01ProviderError(err) {
		return
	}

	now := time.Now()
	dns01PluginNotifyMu.Lock()
	last, ok := dns01PluginNotified[certModel.ID]
	if ok && now.Sub(last) < dns01PluginNotifyInterval {
		dns01PluginNotifyMu.Unlock()
		return
	}
	dns01PluginNotified[certModel.ID] = now
	dns01PluginNotifyMu.Unlock()

	notification.Error("DNS-01 plugin unavailable",
		"Certificate %{name} cannot be renewed because no enabled plugin provides the DNS-01 challenge",
		map[string]any{"name": name})
}

// isNoDNS01ProviderError matches ErrNoDNS01Provider. Parameterising a cosy
// error produces a new value rather than wrapping the sentinel, so the scope
// and the code are what identify it.
func isNoDNS01ProviderError(err error) bool {
	var actual, expected *cosy.Error
	if !errors.As(err, &actual) || !errors.As(ErrNoDNS01Provider, &expected) {
		return false
	}
	return actual.Scope == expected.Scope && actual.Code == expected.Code
}

func updateAutoRenewStatus(certModel *model.Cert, at time.Time, renewalError string) {
	if certModel == nil {
		return
	}

	certModel.LastAutoRenewAt = &at
	certModel.LastAutoRenewError = renewalError

	db := model.UseDB()
	if db == nil || certModel.ID == 0 {
		return
	}

	err := db.Model(&model.Cert{}).
		Where("id = ?", certModel.ID).
		Updates(map[string]any{
			"last_auto_renew_at":    at,
			"last_auto_renew_error": renewalError,
		}).Error
	if err != nil {
		logger.Error(err)
	}
}

func buildAutoRenewNotificationDetails(name string, err error) map[string]any {
	details := map[string]any{
		"name": name,
	}

	if err == nil {
		return details
	}

	details["error"] = strings.TrimSpace(err.Error())
	details["response"] = getAutoRenewNotificationResponse(err)

	return details
}

func getAutoRenewNotificationResponse(err error) any {
	if err == nil {
		return nil
	}

	var cosyErr *cosy.Error
	if errors.As(err, &cosyErr) {
		return cosyErr
	}

	return strings.TrimSpace(err.Error())
}

func getAutoRenewTargetName(certModel *model.Cert) string {
	if certModel == nil {
		return "unknown certificate"
	}

	if len(certModel.Domains) > 0 {
		return strings.Join(certModel.Domains, ", ")
	}

	if certModel.Filename != "" {
		return certModel.Filename
	}

	if certModel.Name != "" {
		return certModel.Name
	}

	if certModel.SelfSignedConfig != nil && len(certModel.SelfSignedConfig.IPAddresses) > 0 {
		return strings.Join(certModel.SelfSignedConfig.IPAddresses, ", ")
	}

	return "unknown certificate"
}
