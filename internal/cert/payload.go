package cert

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/helper"
	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/internal/notification"
	"github.com/0xJacky/Nginx-UI/internal/translation"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/go-acme/lego/v5/certcrypto"
	"github.com/uozi-tech/cosy"
	"github.com/uozi-tech/cosy/logger"
)

// maxCertificateDirNameLength is the file name limit (NAME_MAX) of common file
// systems. A derived certificate directory name must stay within it.
const maxCertificateDirNameLength = 255

// errCertificateDirIsConfRoot refuses to write certificate files straight into
// the nginx configuration directory. Every certificate would share the same
// fullchain.cer and private.key there and overwrite each other.
var errCertificateDirIsConfRoot = errors.New("certificate directory resolves to the nginx configuration directory")

// certificateTargetGOOS names the operating system nginx runs on. It is a
// variable so tests can follow the Windows naming rules on any host.
var certificateTargetGOOS = nginx.TargetGOOS

type ConfigPayload struct {
	ConfigName      string                     `json:"-"`
	CertID          uint64                     `json:"cert_id"`
	ServerName      []string                   `json:"server_name"`
	ChallengeMethod string                     `json:"challenge_method"`
	Profile         string                     `json:"profile"`
	DNSCredentialID uint64                     `json:"dns_credential_id"`
	ACMEUserID      uint64                     `json:"acme_user_id"`
	KeyType         certcrypto.KeyType         `json:"key_type"`
	Resource        *model.CertificateResource `json:"resource,omitempty"`
	MustStaple      bool                       `json:"must_staple"`
	// ChallengeConfig carries challenge specific options that the core does
	// not interpret.
	ChallengeConfig       map[string]any `json:"challenge_config"`
	EnableCommonName      bool           `json:"enable_common_name"`
	NotBefore             time.Time      `json:"-"`
	CertificateDir        string         `json:"-"`
	SSLCertificatePath    string         `json:"-"`
	SSLCertificateKeyPath string         `json:"-"`
	RevokeOld             bool           `json:"revoke_old"`
	ReplacesCertID        string         `json:"-"`
	// KeepRenewalState issues over an existing record without turning its
	// automatic renewal back on: a renewal that is off or paused stays so.
	// It is set by the reissue that follows an advisory fix, where the user
	// asked for a new certificate and not for a change of the renewal.
	KeepRenewalState bool `json:"keep_renewal_state"`
	// renewalOf is the record an automatic renewal was decided on. IssueCert
	// renews nothing when the record has changed since, see errRenewalObsolete.
	renewalOf *model.Cert
	// recordFailure stores why the issuance failed. IssueCert calls it while it
	// holds the certificate lock.
	recordFailure func(error)
	// filesWritten is set once WriteFile has replaced both files.
	filesWritten bool
	// revokeOldErr is why the certificate this issuance replaced could not be
	// revoked, although RevokeOld asked for it.
	revokeOldErr error
}

func (c *ConfigPayload) GetACMEUser() (user *model.AcmeUser, err error) {
	u := query.AcmeUser
	// if acme_user_id == 0, use default user
	if c.ACMEUserID == 0 {
		return GetDefaultACMEUser()
	}
	// use the acme_user_id to get the acme user
	user, err = u.Where(u.ID.Eq(c.ACMEUserID)).First()
	// if acme_user not exist, use default user
	if err != nil {
		logger.Error(err)
		return GetDefaultACMEUser()
	}
	return
}

func (c *ConfigPayload) GetKeyType() certcrypto.KeyType {
	return helper.GetKeyType(c.KeyType)
}

// mkCertificateDir creates the certificate directory on the nginx target
// filesystem, which is the remote host in host_via_ssh + sftp mode.
func (c *ConfigPayload) mkCertificateDir() (err error) {
	dir := c.getCertificateDirPath()
	if isConfRootCertificateDir(dir) {
		return errCertificateDirIsConfRoot
	}
	exists, err := nginx.Exists(dir)
	if err != nil {
		return err
	}
	if exists {
		return nil
	}
	err = nginx.MkdirAll(dir, 0755)
	if err == nil {
		return nil
	}

	// A target that reports Linux but stores files on a file system without
	// "*" support, such as Docker on NTFS, still needs the "#" name (issue #403).
	c.CertificateDir = strings.ReplaceAll(c.CertificateDir, "*", "#")
	if _, err = nginx.Stat(c.CertificateDir); os.IsNotExist(err) {
		err = nginx.MkdirAll(c.CertificateDir, 0755)
		if err == nil {
			return nil
		}
	}

	return
}

// UseExistingCertificatePaths pins the payload to the certificate files that
// the nginx configuration already references, so a renewal replaces them in
// place.
//
// The default certificate directory is derived from the identifier list and the
// key type. Whenever one of those inputs drifts the derived directory changes,
// the renewed material is written to a brand-new directory, and the database row
// is repointed at it while nginx keeps loading the stale files. Known sources of
// drift are identifier normalization (trimming, de-duplication, IP
// canonicalization), editing the domain list of an existing certificate, and the
// lego v4 -> v5 key type rename ("P256" -> "EC256", "2048" -> "RSA2048").
//
// Paths outside the nginx configuration directory are ignored so a corrupted or
// hand-edited record cannot redirect the write to an arbitrary location.
func (c *ConfigPayload) UseExistingCertificatePaths(certificatePath, certificateKeyPath string) {
	if certificatePath == "" || certificateKeyPath == "" {
		return
	}

	nginxConfPath := nginx.GetConfPath()
	if !nginx.IsUnderDirectory(certificatePath, nginxConfPath) ||
		!nginx.IsUnderDirectory(certificateKeyPath, nginxConfPath) {
		return
	}
	// Files directly in the configuration directory come from a derived name
	// that exceeded the file name limit, so every such certificate shares
	// them. Reusing them would keep the certificates overwriting each other.
	if IsConfRootCertificatePath(certificatePath) || IsConfRootCertificatePath(certificateKeyPath) {
		return
	}

	c.SSLCertificatePath = certificatePath
	c.SSLCertificateKeyPath = certificateKeyPath
	c.CertificateDir = filepath.Dir(certificatePath)
}

func (c *ConfigPayload) WriteFile(l *Logger) error {
	err := c.mkCertificateDir()
	if err != nil {
		return cosy.WrapErrorWithParams(ErrMakeCertificateDir, err.Error())
	}

	// The private key does not necessarily live next to the certificate when the
	// paths are reused from an existing record.
	if err = nginx.MkdirAll(filepath.Dir(c.GetCertificateKeyPath()), 0755); err != nil {
		return cosy.WrapErrorWithParams(ErrMakeCertificateDir, err.Error())
	}

	// Each certificate comes back with the cert bytes, the bytes of the client's
	// private key, and a certificate URL. SAVE THESE TO DISK.
	l.Info(translation.C("[Nginx UI] Writing certificate to disk"))
	err = writeFileWithMode(c.GetCertificatePath(),
		c.Resource.Certificate, 0644)

	if err != nil {
		return cosy.WrapErrorWithParams(ErrWriteFullchainCer, err.Error())
	}

	// New private keys stay owner-only. An existing, explicitly group-readable
	// key keeps its safe ownership and mode for dynamic certificate loading.
	l.Info(translation.C("[Nginx UI] Writing certificate private key to disk"))
	err = writePrivateKey(c.GetCertificateKeyPath(), c.Resource.PrivateKey)

	if err != nil {
		return cosy.WrapErrorWithParams(ErrWritePrivateKey, err.Error())
	}
	c.filesWritten = true

	// update database
	if c.CertID <= 0 {
		return nil
	}

	fingerprint, _ := CertificateFingerprintFromPath(c.GetCertificatePath())
	db := model.UseDB()
	if db == nil {
		return nil
	}

	// Struct + Select, never a map: Resource carries a `serializer:json[aes]`
	// tag that GORM only applies to struct updates. A map hands the struct
	// straight to the SQL driver, which rejects it and aborts the whole
	// statement, so the record would keep describing the previous certificate.
	// Select is what makes the zero values (cleared ARI schedule) actually be
	// written instead of skipped.
	updates := &model.Cert{
		SSLCertificatePath:           c.GetCertificatePath(),
		SSLCertificateKeyPath:        c.GetCertificateKeyPath(),
		Fingerprint:                  fingerprint,
		Resource:                     c.Resource,
		Profile:                      c.Profile,
		NextAutoRenewAt:              nil,
		LastRenewalInfoCheckAt:       nil,
		AutoRenewScheduleFingerprint: "",
	}
	if err = db.Model(&model.Cert{}).Where("id = ?", c.CertID).
		Select(
			"ssl_certificate_path", "ssl_certificate_key_path", "fingerprint", "resource",
			"profile", "next_auto_renew_at", "last_renewal_info_check_at",
			"auto_renew_schedule_fingerprint",
		).
		Updates(updates).Error; err != nil {
		return cosy.WrapErrorWithParams(ErrPersistCertificateRecord, err.Error())
	}

	return nil
}

func (c *ConfigPayload) getCertificateDirPath() string {
	if c.CertificateDir != "" {
		return c.CertificateDir
	}
	// An explicit certificate path wins over the derived directory so a renewal
	// keeps replacing the file the nginx configuration points at.
	if c.SSLCertificatePath != "" {
		c.CertificateDir = filepath.Dir(c.SSLCertificatePath)
		return c.CertificateDir
	}
	name := targetCertificateDirName(certificateDirName(c.ServerName, c.GetKeyType()), certificateTargetGOOS())
	c.CertificateDir = nginx.GetConfPath("ssl", name)
	return c.CertificateDir
}

// targetCertificateDirName adapts a derived certificate directory name to the
// file name rules of the operating system nginx runs on.
//
// Windows does not allow "*" in file names, so the directory of a wildcard
// certificate uses "#" there, the same name the legacy fallback of issue #403
// created. Without it the path check rejected "ssl\*.example.com_EC256", the
// path collapsed to the nginx configuration directory, and the certificate
// could not be saved (issue #2067). Other targets keep the literal "*", which
// existing installations already store their certificates under.
func targetCertificateDirName(name, goos string) string {
	if goos != "windows" {
		return name
	}
	return strings.ReplaceAll(name, "*", "#")
}

// certificateDirName derives the directory name of a certificate from its
// identifiers and key type. A long identifier list would exceed the file name
// limit, which made the path check fail and the certificate land in the nginx
// configuration directory, shared with every other such certificate. Such
// lists keep the first identifier and replace the rest with a digest of the
// whole list, so the name stays unique and keeps the key type suffix that the
// legacy path migration relies on.
func certificateDirName(identifiers []string, keyType certcrypto.KeyType) string {
	suffix := "_" + string(keyType)
	joined := strings.Join(identifiers, "_")
	if len(joined)+len(suffix) <= maxCertificateDirNameLength {
		return joined + suffix
	}

	sum := sha256.Sum256([]byte(joined))
	digest := "_" + hex.EncodeToString(sum[:8])
	prefix := ""
	if len(identifiers) > 0 {
		prefix = identifiers[0]
	}
	if limit := maxCertificateDirNameLength - len(digest) - len(suffix); len(prefix) > limit {
		prefix = strings.ToValidUTF8(prefix[:limit], "")
	}
	return prefix + digest + suffix
}

// isConfRootCertificateDir reports whether dir is the nginx configuration
// directory itself.
func isConfRootCertificateDir(dir string) bool {
	return filepath.Clean(dir) == filepath.Clean(nginx.GetConfPath())
}

// IsConfRootCertificatePath reports whether a certificate or key file sits
// directly in the nginx configuration directory.
func IsConfRootCertificatePath(path string) bool {
	return path != "" && isConfRootCertificateDir(filepath.Dir(path))
}

func (c *ConfigPayload) GetCertificatePath() string {
	if c.SSLCertificatePath != "" {
		return c.SSLCertificatePath
	}
	c.SSLCertificatePath = filepath.Join(c.getCertificateDirPath(), "fullchain.cer")
	return c.SSLCertificatePath
}

func (c *ConfigPayload) GetCertificateKeyPath() string {
	if c.SSLCertificateKeyPath != "" {
		return c.SSLCertificateKeyPath
	}
	c.SSLCertificateKeyPath = filepath.Join(c.getCertificateDirPath(), "private.key")
	return c.SSLCertificateKeyPath
}

// notifyCertificateRelocated warns when a certificate that used the shared files
// in the nginx configuration directory was written to its own directory. The
// sites still load the shared files, which no renewal updates any more, and
// only the user knows which of them belong to this certificate.
func notifyCertificateRelocated(name, previousPath, currentPath string) {
	if !IsConfRootCertificatePath(previousPath) || filepath.Clean(previousPath) == filepath.Clean(currentPath) {
		return
	}
	notification.Warning("Certificate Relocated",
		"Certificate %{name} is now stored in %{path}, point the sites that load %{previous_path} to it",
		map[string]any{"name": name, "path": currentPath, "previous_path": previousPath})
}

// notifyOldCertificateNotRevoked warns when the issuance described by payload
// worked but the certificate it replaced could not be revoked. The record holds
// the new certificate by then, so nothing revokes the old one later.
func notifyOldCertificateNotRevoked(name string, payload *ConfigPayload) {
	if payload.revokeOldErr == nil {
		return
	}
	notification.Warning("Old Certificate Not Revoked",
		"The new certificate %{name} was issued, but the old one could not be revoked and may stay valid until it expires: %{error}",
		buildAutoRenewNotificationDetails(name, payload.revokeOldErr))
}

// ChallengeConfigCredentialID names the credential the core resolved for the
// challenge. Plugins may define more keys.
const ChallengeConfigCredentialID = "credential_id"

// EffectiveChallengeConfig returns a copy of ChallengeConfig with the resolved
// DNS credential added when the map does not already name one. The result is a
// copy, so callers may modify it freely.
func (c *ConfigPayload) EffectiveChallengeConfig() map[string]any {
	out := make(map[string]any, len(c.ChallengeConfig)+1)
	for k, v := range c.ChallengeConfig {
		out[k] = v
	}
	if _, ok := out[ChallengeConfigCredentialID]; !ok && c.DNSCredentialID != 0 {
		out[ChallengeConfigCredentialID] = strconv.FormatUint(c.DNSCredentialID, 10)
	}
	return out
}
