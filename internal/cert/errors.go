package cert

import (
	"net/http"

	"github.com/uozi-tech/cosy"
)

var (
	e                                    = cosy.NewErrorScope("cert")
	ErrCertModelFilenameEmpty            = e.New(50001, "filename is empty")
	ErrCertPathIsNotUnderTheNginxConfDir = e.New(50002, "cert path is not under the nginx conf dir")
	ErrCertDecode                        = e.New(50003, "certificate decode error")
	ErrCertParse                         = e.New(50004, "certificate parse error")
	ErrPayloadResourceIsNil              = e.New(50005, "payload resource is nil")
	ErrPathIsNotUnderTheNginxConfDir     = e.New(50006, "path: {0} is not under the nginx conf dir: {1}")
	ErrCertPathIsEmpty                   = e.New(50007, "certificate path is empty")
	ErrGetACMEUser                       = e.New(50008, "get acme user error: {0}")
	ErrNewTransport                      = e.New(50009, "new transport error: {0}")
	ErrNewLegoClient                     = e.New(50010, "new lego client error: {0}")
	ErrGetDNSCredential                  = e.New(50011, "get dns credential error: {0}")
	ErrNewDNSChallengeProvider           = e.New(50014, "new dns challenge provider error: {0}")
	ErrEnvironmentConfigurationIsEmpty   = e.New(50015, "environment configuration is empty")
	ErrChallengeError                    = e.New(50016, "challenge error: {0}")
	ErrRenewCert                         = e.New(50018, "renew cert error: {0}")
	ErrMakeCertificateDir                = e.New(50019, "make certificate dir error: {0}")
	ErrWriteFullchainCer                 = e.New(50020, "write fullchain.cer error: {0}")
	ErrWritePrivateKey                   = e.New(50021, "write private.key error: {0}")
	ErrObtainCert                        = e.New(50022, "obtain cert error: {0}")
	ErrRevokeCert                        = e.New(50023, "revoke cert error: {0}")
	ErrNoCertificateAvailable            = e.New(50031, "no certificate available")
	ErrSelfSignedGenerateKey             = e.New(50032, "generate self-signed private key error: {0}")
	ErrSelfSignedCreateCert              = e.New(50033, "create self-signed certificate error: {0}")
	ErrSelfSignedNoSAN                   = e.New(50034, "at least one domain or IP address is required")
	ErrSelfSignedInvalidIP               = e.New(50035, "invalid IP address: {0}")
	ErrCertIsNotSelfSigned               = e.New(50036, "certificate is not a self-signed certificate")
	ErrCertificateNameRequired           = e.New(50037, "certificate name is required")
	ErrDatabaseNotInitialized            = e.New(50038, "database is not initialized")
	ErrInvalidKeyType                    = e.New(50039, "invalid key type: {0}")
	ErrReadCertificateDirectory          = e.New(50040, "read certificate directory {0}: {1}")
	ErrCertificateDirectoryNotDirectory  = e.New(50041, "certificate directory {0} is not a directory")
	ErrNoCertificateOrKeyCandidates      = e.New(50042, "no certificate or private key candidates found in {0}")
	ErrNoValidCertificateCandidates      = e.New(50043, "no valid certificate candidates found in {0}")
	ErrNoValidPrivateKeyCandidates       = e.New(50044, "no valid private key candidates found in {0}")
	ErrReadCertificate                   = e.New(50045, "read certificate {0}: {1}")
	ErrInvalidCertificate                = e.New(50046, "invalid certificate {0}: {1}")
	ErrReadPrivateKey                    = e.New(50047, "read private key {0}: {1}")
	ErrInvalidPrivateKey                 = e.New(50048, "invalid private key {0}")
	ErrCertificateKeyMismatch            = e.New(50049, "certificate and private key do not match: {0}")
	ErrCertificateFieldRequired          = e.New(50050, "{0} is required")
	ErrCertificatePathsRequired          = e.New(50051, "provide both --cert and --key")
	ErrInvalidCertificateIdentifier      = e.New(50052, "invalid certificate identifier: {0}")
	ErrIPCertificateRequiresHTTP01       = e.New(50053, "IP address certificates require the HTTP-01 challenge")
	ErrCertificateProfileUnavailable     = e.New(50054, "certificate profile is not available from the selected ACME server: {0}")
	ErrWildcardIPCertificateConflict     = e.New(50055, "wildcard domains and IP addresses cannot be requested in the same certificate")
	ErrPersistCertificateRecord          = e.New(50056, "persist certificate record error: {0}")
	ErrHTTP01ChallengePreflight          = e.New(50057, "HTTP-01 challenge preflight failed: {0}")
	ErrHTTP01ChallengeRouteCheck         = e.New(50058, "HTTP-01 challenge route check failed for {0}: {1}")
	ErrHTTP01ChallengePortUnavailable    = e.New(50059, "HTTP-01 challenge port {0} is unavailable: {1}")
	ErrInvalidCertificateArchive         = e.New(50060, "invalid certificate archive: {0}")
	ErrCertificateArchiveTooLarge        = e.New(50061, "certificate archive is too large")
	ErrCertificateArchiveNoCertificate   = e.New(50062, "no certificate found in the archive")
	ErrCertificateArchiveNoPrivateKey    = e.New(50063, "no private key found in the archive")
	ErrCertificateArchiveKeyMismatch     = e.New(50064, "no certificate in the archive matches its private key")
	ErrNoDNS01Provider                   = e.New(50065, "no DNS-01 provider for {0}: install and enable the DNS-01 plugin")
	ErrAutoRenewalNotSupported           = e.New(50066, "automatic renewal can only be switched for certificates issued by Nginx UI")
	ErrDelegationRequiresDNS01           = e.New(50067, "only a DNS-01 certificate can be issued for another node")
	ErrDelegationNodeNotFound            = e.New(50068, "node not found")
	ErrNodeCannotReceiveCertificates     = e.New(50069, "node {0} cannot receive certificates issued for it, upgrade it first")
	ErrNodeRequestFailed                 = e.New(50070, "node {0} answered {1}: {2}")
	ErrCertificateStillLoaded            = e.New(50071, "the Nginx configuration still loads the certificate: {0}")
	ErrPushCertificateToNode             = e.New(50072, "the certificate was issued, but sending it to node {0} failed: {1}")
	ErrNodeUnreachable                   = e.New(50073, "node {0} cannot be reached: {1}")
	ErrChallengeConfigMasked             = e.New(50074, "the challenge options contain masked values, reload the certificate and try again")
	ErrIssueInterrupted                  = e.New(50075, "the issuance stopped because of an internal error, see the log of Nginx UI; check the certificate before trying again, the CA may have counted the order")
	// The text marks records that automatic renewal has to finish, see
	// IsRecordInterruptedAfterWrite. Do not change it.
	ErrIssueInterruptedAfterWrite = e.New(50076, "the certificate was issued and saved, but an internal error stopped the steps after that, see the log of Nginx UI")
	ErrRevokeInterrupted          = e.New(50077, "the revocation stopped because of an internal error, see the log of Nginx UI; the certificate may still be valid")
	ErrNoCertificateToRevoke      = e.New(50078, "the database of Nginx UI holds no copy of the certificate, so it cannot be revoked")
	ErrRenewalInterrupted         = e.New(50079, "the renewal stopped because of an internal error, see the log of Nginx UI")
	ErrCertificateSyncInterrupted = e.New(50080, "sending the certificate to the nodes stopped because of an internal error, see the log of Nginx UI")
	ErrEABCredentialsRequired     = cosy.WithHTTPStatus(e.New(40001, "Enter the EAB credentials again, or clear both of them, to use a different CA directory"), http.StatusBadRequest)
	ErrACMEUserChanged            = cosy.WithHTTPStatus(e.New(40901, "The ACME user was changed while it was being registered, so the new account was not saved; try again"), http.StatusConflict)
)

func NewInvalidKeyTypeError(keyType string) error {
	return e.NewWithParams(50039, ErrInvalidKeyType.Error(), keyType)
}

func NewHTTP01ChallengePreflightError(reason string) error {
	return e.NewWithParams(50057, ErrHTTP01ChallengePreflight.Error(), reason)
}

// NewHTTP01ChallengeRouteCheckError reports that the active loopback probe
// could not fetch the challenge token for identifier through Nginx.
func NewHTTP01ChallengeRouteCheckError(identifier, reason string) error {
	return e.NewWithParams(50058, ErrHTTP01ChallengeRouteCheck.Error(), identifier, reason)
}

// NewHTTP01ChallengePortUnavailableError reports that nginx-ui could not bind
// the HTTP-01 challenge port, which is an environment problem rather than a
// routing problem in the site configuration.
func NewHTTP01ChallengePortUnavailableError(port, reason string) error {
	return e.NewWithParams(50059, ErrHTTP01ChallengePortUnavailable.Error(), port, reason)
}

func NewInvalidCertificateIdentifierError(identifier string) error {
	return e.NewWithParams(50052, ErrInvalidCertificateIdentifier.Error(), identifier)
}

func NewCertificateProfileUnavailableError(profile string) error {
	return e.NewWithParams(50054, ErrCertificateProfileUnavailable.Error(), profile)
}
