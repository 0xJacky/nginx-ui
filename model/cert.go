package model

import (
	"os"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/helper"
	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/go-acme/lego/v5/certcrypto"
	"github.com/go-acme/lego/v5/certificate"
	"github.com/uozi-tech/cosy/logger"
	"gorm.io/gorm/clause"
)

const (
	AutoCertSync              = 2
	AutoCertEnabled           = 1
	AutoCertDisabled          = -1
	AutoCertSelfSigned        = 3
	CertChallengeMethodHTTP01 = "http01"
	CertChallengeMethodDNS01  = "dns01"

	// CertStatus values track the most recent issuance attempt outcome.
	// Empty string represents pre-migration / imported certificates.
	CertStatusPending = "pending"
	CertStatusSuccess = "success"
	CertStatusFailure = "failure"
)

// AutoCertPaused marks a certificate whose renewal was switched off because its
// configuration was disabled; enabling the configuration resumes it.
const AutoCertPaused = -2

// AutoCertDisabledBy values tell who set AutoCert to AutoCertDisabled. They
// mean nothing in any other renewal state.
const (
	// AutoCertDisabledByUser is a renewal the user switched off. Records that
	// were switched off before the column existed carry it too, because
	// nothing tells who switched those off.
	AutoCertDisabledByUser = ""
	// AutoCertDisabledByIngress is a renewal the ingress controller switched
	// off: the record of a superseded key type or of a deleted ingress.
	AutoCertDisabledByIngress = "ingress"
	// AutoCertDisabledByImport is a renewal an import of existing files over
	// the record switched off.
	AutoCertDisabledByImport = "import"
)

type CertDomains []string

type CertificateResource struct {
	*certificate.Resource
	Domain            string `json:"domain,omitempty"`
	PrivateKey        []byte `json:"private_key"`
	Certificate       []byte `json:"certificate"`
	IssuerCertificate []byte `json:"issuerCertificate"`
	CSR               []byte `json:"csr"`
}

// SelfSignedCertConfig stores self-signed-specific generation parameters so the
// auto-renewal job can regenerate a certificate with the same settings.
type SelfSignedCertConfig struct {
	IPAddresses  []string `json:"ip_addresses"`
	ValidityDays int      `json:"validity_days"`
}

type Cert struct {
	Model
	Name                  string               `json:"name"`
	Domains               []string             `json:"domains" gorm:"serializer:json"`
	Filename              string               `json:"filename"`
	SSLCertificatePath    string               `json:"ssl_certificate_path"`
	SSLCertificateKeyPath string               `json:"ssl_certificate_key_path"`
	Fingerprint           string               `json:"fingerprint" gorm:"index"`
	AutoCert              int                  `json:"auto_cert"`
	ChallengeMethod       string               `json:"challenge_method"`
	Profile               string               `json:"profile"`
	DnsCredentialID       uint64               `json:"dns_credential_id"`
	DnsCredential         *DnsCredential       `json:"dns_credential,omitempty"`
	ACMEUserID            uint64               `json:"acme_user_id"`
	ACMEUser              *AcmeUser            `json:"acme_user,omitempty"`
	KeyType               certcrypto.KeyType   `json:"key_type"`
	Log                   string               `json:"log"`
	Resource              *CertificateResource `json:"-" gorm:"serializer:json[aes]"`
	SyncNodeIds           []uint64             `json:"sync_node_ids" gorm:"serializer:json"`
	MustStaple            bool                 `json:"must_staple"`
	// ChallengeConfig holds challenge specific options produced by the plugin
	// that owns the challenge method. Opaque to the core.
	ChallengeConfig              map[string]any        `json:"challenge_config" gorm:"serializer:json"`
	EnableCommonName             bool                  `json:"enable_common_name"`
	RevokeOld                    bool                  `json:"revoke_old"`
	SelfSignedConfig             *SelfSignedCertConfig `json:"self_signed_config,omitempty" gorm:"serializer:json"`
	LastAutoRenewAt              *time.Time            `json:"-"`
	LastAutoRenewError           string                `json:"-"`
	NextAutoRenewAt              *time.Time            `json:"-"`
	LastRenewalInfoCheckAt       *time.Time            `json:"-"`
	AutoRenewScheduleFingerprint string                `json:"-"`
	LastExpiryNotifyAt           *time.Time            `json:"-"`
	LastExpiryNotifyNotAfter     *time.Time            `json:"-"`
	LastExpiryNotifyStage        string                `json:"-"`
	LastDeploymentIssueHash      string                `json:"-"`
	LastDeploymentIssueNotifyAt  *time.Time            `json:"-"`
	Status                       string                `json:"status"`
	LastError                    string                `json:"last_error"`
	LastAttemptAt                *time.Time            `json:"last_attempt_at"`
	// DelegatedNodeID is the node this certificate was issued for. The node
	// receives the files at the remote paths and this instance renews them.
	DelegatedNodeID uint64 `json:"delegated_node_id" gorm:"index"`
	// DelegatedConfigName is the configuration on that node the certificate
	// was issued for.
	DelegatedConfigName         string `json:"delegated_config_name"`
	RemoteSSLCertificatePath    string `json:"remote_ssl_certificate_path"`
	RemoteSSLCertificateKeyPath string `json:"remote_ssl_certificate_key_path"`
	// AutoCertDisabledBy records who set AutoCert to AutoCertDisabled, one of
	// the AutoCertDisabledBy values. Every write that sets AutoCert to
	// AutoCertDisabled or to AutoCertEnabled maintains it: Nginx UI sets its
	// own value when it switches the renewal off itself, and a switch by the
	// user, in either direction, clears it. Pausing, resuming and handing a
	// record over to another node start from AutoCertEnabled, where it is
	// empty already.
	AutoCertDisabledBy string `json:"-"`
}

// IsDelegated reports whether the certificate was issued for another node.
func (c *Cert) IsDelegated() bool {
	return c.DelegatedNodeID != 0
}

// AutoRenewalDisabledBySystem reports whether Nginx UI switched the renewal
// of the certificate off itself, as opposed to the user.
func (c *Cert) AutoRenewalDisabledBySystem() bool {
	return c.AutoCert == AutoCertDisabled && c.AutoCertDisabledBy != AutoCertDisabledByUser
}

func FirstCert(confName string) (c Cert, err error) {
	err = db.Limit(1).Where(&Cert{
		Filename: confName,
	}).Find(&c).Error

	return
}

func FirstOrCreateCert(confName string, keyType certcrypto.KeyType) (c Cert, err error) {
	normalizedKeyType := helper.GetKeyType(keyType)

	// Filename is used to check whether this site is enabled
	err = db.Where("filename = ? AND key_type IN ?", confName,
		helper.GetKeyTypeAliasStrings(normalizedKeyType)).
		Attrs(&Cert{Name: confName, Filename: confName, KeyType: normalizedKeyType}).
		Assign(&Cert{KeyType: normalizedKeyType}).
		FirstOrCreate(&c).Error
	return
}

func FirstOrInit(confName string, keyType certcrypto.KeyType) (c Cert, err error) {
	normalizedKeyType := helper.GetKeyType(keyType)
	err = db.Where("name = ? AND filename = ? AND key_type IN ?", confName, confName,
		helper.GetKeyTypeAliasStrings(normalizedKeyType)).
		FirstOrInit(&c, &Cert{Name: confName, Filename: confName, KeyType: normalizedKeyType}).Error
	c.KeyType = normalizedKeyType
	return
}

func (c *Cert) Insert() error {
	return db.Create(c).Error
}

func GetAutoCertList() (c []*Cert) {
	var t []*Cert
	if db == nil {
		return
	}
	db.Where("auto_cert", AutoCertEnabled).Find(&t)

	// Locally disabled sites live in sites-available without an entry in
	// sites-enabled, so skip HTTP-01 renewal for them. Standalone certificates
	// (such as IP or custom-domain HTTP-01 certs not backed by sites-available)
	// and DNS-01 certificates still renew.
	enabledConfigMap := readDirNames(nginx.GetConfPath("sites-enabled"))
	availableConfigMap := readDirNames(nginx.GetConfPath("sites-available"))

	for _, v := range t {
		if v.ChallengeMethod == CertChallengeMethodDNS01 ||
			enabledConfigMap[v.Filename] ||
			!availableConfigMap[v.Filename] {
			c = append(c, v)
		}
	}

	return
}

func readDirNames(dir string) map[string]bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}

	names := make(map[string]bool, len(entries))
	for _, entry := range entries {
		names[entry.Name()] = true
	}
	return names
}

func (c *Cert) Updates(n *Cert) error {
	return db.Model(c).Clauses(clause.Returning{}).
		Where("id", c.ID).Updates(n).Error
}

func (c *Cert) Remove() error {
	ids := []uint64{c.ID}
	if c.Filename == "" {
		if err := db.Delete(c).Error; err != nil {
			return err
		}
		forgetCertAdvisoryRecords(ids)
		return nil
	}

	// A loaded record deletes only itself: GORM adds its primary key to the
	// conditions below. The records of another key type share the Filename
	// and stay, so their advisory records must stay too. Only a record that
	// just names a configuration (ID 0) deletes all of them.
	if c.ID == 0 {
		if err := db.Model(&Cert{}).Where("filename", c.Filename).Pluck("id", &ids).Error; err != nil {
			return err
		}
	}
	if err := db.Where("filename", c.Filename).Delete(c).Error; err != nil {
		return err
	}
	forgetCertAdvisoryRecords(ids)
	return nil
}

// forgetCertAdvisoryRecords removes the advisory records of deleted
// certificates. The certificates are gone either way, and the daily advisory
// check purges what is left, so a failure is only logged.
func forgetCertAdvisoryRecords(ids []uint64) {
	if err := DeleteCertAdvisoryRecords(db, ids...); err != nil {
		logger.Warnf("Removing the advisory records of deleted certificates failed: %v", err)
	}
}

// PauseAutoCert stops auto-renewal for the certificates of a configuration
// that is being disabled. Only renewing records are paused, so a renewal the
// user switched off stays off when the configuration is enabled again.
func PauseAutoCert(filename string) error {
	return switchAutoCert(filename, AutoCertEnabled, AutoCertPaused)
}

// ResumeAutoCert turns auto-renewal back on for the certificates paused by
// PauseAutoCert when their configuration is enabled again.
func ResumeAutoCert(filename string) error {
	return switchAutoCert(filename, AutoCertPaused, AutoCertEnabled)
}

func switchAutoCert(filename string, from, to int) error {
	if db == nil || filename == "" {
		return nil
	}

	return db.Model(&Cert{}).
		Where("filename = ? AND auto_cert = ?", filename, from).
		Update("auto_cert", to).Error
}

func (c *Cert) GetKeyType() certcrypto.KeyType {
	return helper.GetKeyType(c.KeyType)
}

func (c *CertificateResource) GetResource() certificate.Resource {
	domains := c.Resource.Domains
	if len(domains) == 0 && c.Domain != "" {
		domains = []string{c.Domain}
	}

	return certificate.Resource{
		ID:                c.Resource.ID,
		Domains:           domains,
		KeyType:           c.Resource.KeyType,
		PreferredChain:    c.Resource.PreferredChain,
		Profile:           c.Resource.Profile,
		CertURL:           c.Resource.CertURL,
		CertStableURL:     c.Resource.CertStableURL,
		PrivateKey:        c.PrivateKey,
		Certificate:       c.Certificate,
		IssuerCertificate: c.IssuerCertificate,
		CSR:               c.CSR,
	}
}

// GetCertList returns all certificates
func GetCertList() (c []*Cert) {
	if db == nil {
		return
	}
	db.Find(&c)
	return
}
