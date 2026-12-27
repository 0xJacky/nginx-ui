package cert

import (
	"context"
	"errors"
	"os"
	"reflect"
	"runtime/debug"
	"slices"
	"strings"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/cert/dns"
	"github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/internal/translation"
	"github.com/0xJacky/Nginx-UI/internal/transport"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/go-acme/lego/v5/certcrypto"
	"github.com/go-acme/lego/v5/challenge/http01"
	"github.com/go-acme/lego/v5/lego"
	"github.com/uozi-tech/cosy"
	"github.com/uozi-tech/cosy/logger"
	cSettings "github.com/uozi-tech/cosy/settings"
	"gorm.io/gorm"
)

const (
	HTTP01 = "http01"
	DNS01  = "dns01"

	// http01ProbeOverallTimeout bounds the whole HTTP-01 route probe; each
	// request is bounded separately by http01ProbeRequestTimeout.
	http01ProbeOverallTimeout = 30 * time.Second

	// envDisableCNAMESupport tells lego not to follow the CNAME of the
	// challenge record while deriving the challenge name.
	envDisableCNAMESupport = "LEGO_DISABLE_CNAME_SUPPORT"

	// envNotFoundRetry tells lego to retry ACME requests answered with 404.
	envNotFoundRetry = "LEGO_EXPERIMENTAL_NOT_FOUND_RETRY"
)

// InitChallengeEnv pins the lego challenge environment for the whole process.
//
// CNAME delegation for DNS-01 is resolved by the plugin that owns the
// provider, per certificate and with the user's own resolvers, so the core
// must not resolve it a second time while deriving the challenge name.
// dns01.GetChallengeInfo reads the variable on every call, and the plugin
// supervisor strips it from the environment plugin processes inherit.
//
// Let's Encrypt may answer the download of a certificate it has just issued
// with 404, because the replica that serves the request does not have it yet.
// Without a retry the renewal fails although the certificate exists, and it
// still counts towards the rate limit. A value set by the user is kept.
func InitChallengeEnv() {
	if err := os.Setenv(envDisableCNAMESupport, "true"); err != nil {
		logger.Error(err)
	}
	if _, ok := os.LookupEnv(envNotFoundRetry); ok {
		return
	}
	if err := os.Setenv(envNotFoundRetry, "true"); err != nil {
		logger.Error(err)
	}
}

// IssueCert issues or renews the certificate described by payload and writes
// its files. A panic is logged and returned as ErrIssueInterrupted, or as
// ErrIssueInterruptedAfterWrite when the new files are already in place. An old
// certificate that could not be revoked is no failure, the caller reports it
// with notifyOldCertificateNotRevoked.
func IssueCert(payload *ConfigPayload, certLogger *Logger) (err error) {
	lock()
	defer unlock()
	defer func() {
		if r := recover(); r != nil {
			logger.Errorf("Issuing a certificate panicked: %v\n%s", r, debug.Stack())
			err = ErrIssueInterrupted
			if payload != nil && payload.filesWritten {
				err = ErrIssueInterruptedAfterWrite
			}
		}
	}()
	if isRenewalObsolete(payload.renewalOf) {
		return errRenewalObsolete
	}
	payload.filesWritten = false
	payload.revokeOldErr = nil
	err = runIssue(payload, certLogger)
	if err == nil && payload.renewalOf != nil {
		clearFailureOfRenewed(payload.renewalOf)
	}
	return err
}

// clearFailureOfRenewed marks the record of a renewed certificate as issued
// again. The failure was recorded before this success, either before the
// renewal was decided on or while it ran. It stays when the user asked for
// something else than what was renewed meanwhile. The caller holds the
// certificate lock, so an issuance that waits records its result afterwards.
func clearFailureOfRenewed(renewed *model.Cert) {
	db := model.UseDB()
	if db == nil || renewed.ID == 0 {
		return
	}
	var current model.Cert
	if err := db.First(&current, renewed.ID).Error; err != nil {
		logger.Error(err)
		return
	}
	if current.Status != model.CertStatusFailure || !slices.Equal(current.Domains, renewed.Domains) ||
		current.ChallengeMethod != renewed.ChallengeMethod || current.DnsCredentialID != renewed.DnsCredentialID ||
		current.ACMEUserID != renewed.ACMEUserID || current.MustStaple != renewed.MustStaple ||
		current.EnableCommonName != renewed.EnableCommonName ||
		!reflect.DeepEqual(current.ChallengeConfig, renewed.ChallengeConfig) {
		return
	}
	clearCertFailure(&current)
}

// errRenewalObsolete ends an automatic renewal without an order: since it was
// decided on, the certificate was issued again or deleted, or an issuance of it
// failed.
var errRenewalObsolete = errors.New("the certificate was issued again or deleted, or an issuance of it failed")

// isRenewalObsolete reports whether, since decidedOn was loaded, the record is
// gone, holds another certificate, or an issuance of it failed, after which
// renewal waits for the cooldown. An issuance that only waits for its turn does
// not count: it may succeed or fail.
func isRenewalObsolete(decidedOn *model.Cert) bool {
	db := model.UseDB()
	if decidedOn == nil || decidedOn.ID == 0 || db == nil {
		return false
	}
	var current model.Cert
	if err := db.First(&current, decidedOn.ID).Error; err != nil {
		return errors.Is(err, gorm.ErrRecordNotFound)
	}
	if holdsOtherCertificate(decidedOn, &current) {
		return true
	}
	return current.Status == model.CertStatusFailure && current.LastAttemptAt != nil &&
		(decidedOn.LastAttemptAt == nil || !current.LastAttemptAt.Equal(*decidedOn.LastAttemptAt))
}

// isIssueInterrupted reports whether err stands for a panic in IssueCert.
func isIssueInterrupted(err error) bool {
	return errors.Is(err, ErrIssueInterrupted) || errors.Is(err, ErrIssueInterruptedAfterWrite)
}

// runIssue is a seam for tests.
var runIssue = issue

func issue(payload *ConfigPayload, certLogger *Logger) error {
	ctx := context.Background()
	payload.KeyType = payload.GetKeyType()
	if err := NormalizeAndValidateIdentifiers(payload); err != nil {
		return err
	}
	if isHTTP01ChallengeMethod(payload.ChallengeMethod) && payload.ConfigName != "" {
		if err := verifyHTTP01ChallengeRoute(payload, certLogger); err != nil {
			return err
		}
	}

	// The issuance log includes what lego logs. Restore the original logger
	// afterwards, fix #876.
	defer captureLegoLog(func(line string) {
		certLogger.Info(translation.C(line))
	})()

	certLogger.Info(translation.C("[Nginx UI] Preparing lego configurations"))
	user, err := payload.GetACMEUser()
	if err != nil {
		return cosy.WrapErrorWithParams(ErrGetACMEUser, err.Error())
	}

	certLogger.Info(translation.C("[Nginx UI] ACME User: %{name}, Email: %{email}, CA Dir: %{caDir}", map[string]any{
		"name":  user.Name,
		"email": user.Email,
		"caDir": user.CADir,
	}))

	config := lego.NewConfig(user)

	config.CADirURL = user.CADir

	// Skip TLS check
	if config.HTTPClient != nil {
		t, err := transport.NewACMETransport(user.Proxy)
		if err != nil {
			return cosy.WrapErrorWithParams(ErrNewTransport, err.Error())
		}
		config.HTTPClient.Transport = t
	}

	certLogger.Info(translation.C("[Nginx UI] Creating client facilitates communication with the CA server"))
	// A client facilitates communication with the CA server.
	client, err := lego.NewClient(config)
	if err != nil {
		return cosy.WrapErrorWithParams(ErrNewLegoClient, err.Error())
	}
	if err = resolveCertificateProfile(payload, client.GetServerMetadata().Profiles); err != nil {
		return err
	}

	switch payload.ChallengeMethod {
	default:
		fallthrough
	case HTTP01:
		certLogger.Info(translation.C("[Nginx UI] Setting HTTP01 challenge provider"))
		err = client.Challenge.SetHTTP01Provider(
			http01.NewProviderServer("",
				settings.CertSettings.GetHTTPChallengePort(),
			),
		)
	case DNS01:
		credential, credentialErr := query.DnsCredential.FirstByID(payload.DNSCredentialID)
		if credentialErr != nil {
			return cosy.WrapErrorWithParams(ErrGetDNSCredential, credentialErr.Error())
		}
		if credential.Config == nil || credential.Config.Configuration == nil {
			return ErrEnvironmentConfigurationIsEmpty
		}

		code := credential.ProviderCode

		certLogger.Info(translation.C("[Nginx UI] Setting DNS01 challenge provider"))
		// Every vendor call, the propagation check and the CNAME delegation
		// happen inside the plugin process that owns the provider code.
		provider, options, release, providerErr := dns.NewChallengeProvider(ctx, code,
			*credential.Config.Configuration, payload.EffectiveChallengeConfig())
		if errors.Is(providerErr, dns.ErrProviderNotFound) {
			return cosy.WrapErrorWithParams(ErrNoDNS01Provider, code)
		}
		defer release()
		if providerErr != nil {
			return cosy.WrapErrorWithParams(ErrNewDNSChallengeProvider, providerErr.Error())
		}

		err = client.Challenge.SetDNS01Provider(provider, options...)
	}

	if err != nil {
		return cosy.WrapErrorWithParams(ErrChallengeError, err.Error())
	}

	// Backup current certificate and key if RevokeOld is true
	var oldResource *model.CertificateResource

	if payload.RevokeOld && payload.Resource != nil && payload.Resource.Certificate != nil {
		certLogger.Info(translation.C("[Nginx UI] Backing up current certificate for later revocation"))

		// Save a copy of the old certificate and key
		oldResource = &model.CertificateResource{
			Resource:    payload.Resource.Resource,
			Certificate: payload.Resource.Certificate,
			PrivateKey:  payload.Resource.PrivateKey,
		}
	}

	if canUseLegoRenew(payload) &&
		time.Since(payload.NotBefore).Hours()/24 <= 21 &&
		payload.Resource != nil && payload.Resource.Certificate != nil &&
		renewKeepsIdentifiers(payload) {
		err = renew(payload, client, certLogger)
		if err != nil {
			return err
		}
	} else {
		err = obtain(payload, client, certLogger)
		if err != nil {
			return err
		}
	}

	certLogger.Info(translation.C("[Nginx UI] Reloading nginx"))

	loadIssuedFiles(payload.GetCertificatePath(), payload.GetCertificateKeyPath())

	certLogger.Info(translation.C("[Nginx UI] Finished"))

	// The new certificate is in place by now, so a failure below is no failure of
	// the issuance. See notifyOldCertificateNotRevoked.
	if oldResource != nil && len(oldResource.Certificate) > 0 {
		payload.revokeOldErr = revokeOld(oldResource, client, certLogger)
	}

	return nil
}

// revokeOld revokes the certificate that an issuance has replaced.
func revokeOld(old *model.CertificateResource, client *lego.Client, certLogger *Logger) (err error) {
	defer func() {
		if r := recover(); r != nil {
			logger.Errorf("Revoking the old certificate panicked: %v\n%s", r, debug.Stack())
			err = ErrRevokeInterrupted
		}
		if err != nil {
			certLogger.Info(translation.C("[Nginx UI] The new certificate was issued, but the old one could not be revoked and may stay valid until it expires: %{error}", map[string]any{
				"error": err.Error(),
			}))
		}
	}()

	certLogger.Info(translation.C("[Nginx UI] Revoking old certificate"))
	payload := &ConfigPayload{Resource: old}
	if certificateExpired(payload) {
		certLogger.Info(translation.C("[Nginx UI] Certificate has already expired, no revocation needed"))
		return nil
	}
	return revoke(payload, client, certLogger)
}

// isHTTP01ChallengeMethod reports whether method selects HTTP-01, which is
// also the default when no method is recorded.
func isHTTP01ChallengeMethod(method string) bool {
	return method == "" || method == HTTP01
}

// verifyHTTP01ChallengeRoute runs the active loopback probe while IssueCert
// holds the certificate lock and logs one line per domain. It never blocks
// issuance on a route result: the probe can only see the local Nginx, while
// the CA verifies the route itself. The only error it returns is an
// unbindable challenge port (50059), because lego would fail the same way.
func verifyHTTP01ChallengeRoute(payload *ConfigPayload, certLogger *Logger) error {
	certLogger.Info(translation.C("[Nginx UI] Checking HTTP01 challenge route for %{domains}", map[string]any{
		"domains": strings.Join(payload.ServerName, ", "),
	}))

	ctx, cancel := context.WithTimeout(context.Background(), http01ProbeOverallTimeout)
	defer cancel()
	results, err := probeHTTP01Routes(ctx, payload.ServerName, WithHTTP01ProbeConfigName(payload.ConfigName))
	if err != nil {
		if isHTTP01ChallengePortUnavailable(err) {
			return err
		}
		certLogger.Info(translation.C("[Nginx UI] HTTP01 challenge route check could not run: %{error}", map[string]any{
			"error": err.Error(),
		}))
		return nil
	}
	if HTTP01ProbeSkipped(results) {
		certLogger.Info(translation.C("[Nginx UI] HTTP01 challenge route check skipped: %{reason}", map[string]any{
			"reason": results[0].SkipReason,
		}))
		return nil
	}
	for _, result := range results {
		switch result.Status {
		case HTTP01ProbeStatusSuccess:
			certLogger.Info(translation.C("[Nginx UI] HTTP01 challenge route reachable for %{domain} via %{target}", map[string]any{
				"domain": result.Domain,
				"target": result.Target,
			}))
		case HTTP01ProbeStatusWarning:
			certLogger.Info(translation.C("[Nginx UI] HTTP01 challenge route cannot be verified locally for %{domain}: %{reason}", map[string]any{
				"domain": result.Domain,
				"reason": describeHTTP01ProbeFailure(result),
			}))
		default:
			certLogger.Info(translation.C("[Nginx UI] HTTP01 challenge route check failed for %{domain}: %{error}. Issuance continues; the certificate authority will verify the route itself", map[string]any{
				"domain": result.Domain,
				"error":  describeHTTP01ProbeFailureWithCause(result),
			}))
		}
	}
	return nil
}

// isHTTP01ChallengePortUnavailable reports whether err is the 50059 error of
// a challenge port the probe could not bind.
func isHTTP01ChallengePortUnavailable(err error) bool {
	var got, want *cosy.Error
	if !errors.As(err, &got) || !errors.As(ErrHTTP01ChallengePortUnavailable, &want) {
		return false
	}
	return got.Scope == want.Scope && got.Code == want.Code
}

// renewKeepsIdentifiers reports whether the certificate in payload.Resource
// was issued for exactly the identifiers of payload.ServerName. lego's Renew
// requests the identifiers of the old certificate (or of its CSR), so a
// reissue after a domain was added or removed must obtain instead.
func renewKeepsIdentifiers(payload *ConfigPayload) bool {
	if payload == nil || payload.Resource == nil || len(payload.Resource.Certificate) == 0 {
		return false
	}
	leaf, err := certcrypto.ParsePEMCertificate(payload.Resource.Certificate)
	if err != nil {
		return false
	}
	issued, err := normalizeCertificateIdentifiers(certcrypto.ExtractDomains(leaf))
	if err != nil {
		return false
	}
	wanted, err := normalizeCertificateIdentifiers(payload.ServerName)
	if err != nil {
		return false
	}
	return SameIdentifiers(issued.Values, wanted.Values)
}

// SameIdentifiers compares two identifier lists as case-insensitive sets.
func SameIdentifiers(a, b []string) bool {
	set := make(map[string]bool, len(a))
	for _, value := range a {
		set[strings.ToLower(value)] = false
	}
	for _, value := range b {
		value = strings.ToLower(value)
		if _, ok := set[value]; !ok {
			return false
		}
		set[value] = true
	}
	for _, seen := range set {
		if !seen {
			return false
		}
	}
	return true
}

func canUseLegoRenew(payload *ConfigPayload) bool {
	if payload == nil {
		return true
	}

	// lego.RenewOptions does not expose EnableCommonName or ReplacesCertID,
	// so use the obtain flow when either option is required.
	return !payload.EnableCommonName && payload.ReplacesCertID == ""
}

// loadIssuedFiles makes nginx, and Nginx UI itself when it serves the
// certificate, load files that were just written.
func loadIssuedFiles(certificatePath, keyPath string) {
	reloadAfterIssue()

	if certificatePath == cSettings.ServerSettings.SSLCert &&
		keyPath == cSettings.ServerSettings.SSLKey {
		if err := ReloadServerTLSCertificate(); err != nil {
			logger.Error(err)
		}
	}
}

// reloadAfterIssue reloads nginx under the configuration apply lock. A
// mutation that holds the lock may have files on disk that are not meant to
// be loaded yet: an ingress dry run writes, tests and rolls back under it,
// and a save writes before its own test. Callers of IssueCert never hold the
// lock, so this cannot deadlock.
func reloadAfterIssue() {
	release := config.LockApply()
	defer release()
	nginx.Reload()
}
