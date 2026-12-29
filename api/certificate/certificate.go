package certificate

import (
	"errors"
	"io/fs"
	"maps"
	"net/http"
	"path/filepath"
	"slices"
	"strings"

	"github.com/0xJacky/Nginx-UI/api"
	"github.com/0xJacky/Nginx-UI/internal/cert"
	"github.com/0xJacky/Nginx-UI/internal/certadvisory"
	"github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/internal/helper"
	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/internal/notification"
	"github.com/0xJacky/Nginx-UI/internal/site"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/go-acme/lego/v5/certcrypto"
	"github.com/spf13/cast"
	"github.com/uozi-tech/cosy"
	"github.com/uozi-tech/cosy/logger"
	cosyModel "github.com/uozi-tech/cosy/model"
	"gorm.io/gorm"
)

type APICertificate struct {
	*model.Cert
	SSLCertificate    string                           `json:"ssl_certificate,omitempty"`
	SSLCertificateKey string                           `json:"ssl_certificate_key,omitempty"`
	CertificateInfo   *cert.Info                       `json:"certificate_info,omitempty"`
	DeploymentStatus  site.CertificateDeploymentStatus `json:"deployment_status"`
	UsedBy            []site.CertificateUsage          `json:"used_by,omitempty"`
	cert.Overview
	// DNSProvider is the provider name of the DNS credential used for DNS-01.
	DNSProvider string `json:"dns_provider,omitempty"`
	// DelegatedNodeName names the node a delegated certificate was issued for.
	DelegatedNodeName string `json:"delegated_node_name,omitempty"`
	// Advisories lists the advisories of the certificate no ignore covers.
	Advisories []certadvisory.Finding `json:"advisories"`
}

// delegatedNodeNames maps the ids of the nodes certificates were issued for
// to their names.
func delegatedNodeNames(models []*model.Cert) map[uint64]string {
	ids := make([]uint64, 0)
	for _, m := range models {
		if m.IsDelegated() {
			ids = append(ids, m.DelegatedNodeID)
		}
	}
	names := map[uint64]string{}
	if len(ids) == 0 {
		return names
	}
	nodes, err := query.Node.Where(query.Node.ID.In(ids...)).Find()
	if err != nil {
		return names
	}
	for _, node := range nodes {
		names[node.ID] = node.Name
	}
	return names
}

func Transformer(certModel *model.Cert) (certificate *APICertificate) {
	var sslCertificationBytes, sslCertificationKeyBytes []byte
	var certificateInfo *cert.Info
	if certModel.SSLCertificatePath != "" &&
		nginx.IsUnderDirectory(certModel.SSLCertificatePath, nginx.GetConfPath()) {
		if _, err := nginx.Stat(certModel.SSLCertificatePath); err == nil {
			sslCertificationBytes, _ = nginx.ReadFile(certModel.SSLCertificatePath)
			if !cert.IsCertificate(string(sslCertificationBytes)) {
				sslCertificationBytes = []byte{}
			}
		}

		certificateInfo, _ = cert.GetCertInfo(certModel.SSLCertificatePath)
	}

	if certModel.SSLCertificateKeyPath != "" &&
		nginx.IsUnderDirectory(certModel.SSLCertificateKeyPath, nginx.GetConfPath()) {
		if _, err := nginx.Stat(certModel.SSLCertificateKeyPath); err == nil {
			sslCertificationKeyBytes, _ = nginx.ReadFile(certModel.SSLCertificateKeyPath)
			if !cert.IsPrivateKey(string(sslCertificationKeyBytes)) {
				sslCertificationKeyBytes = []byte{}
			}
		}
	}

	return &APICertificate{
		Advisories:        evaluateAdvisories([]*model.Cert{certModel}, nil).ForCert(certModel.ID),
		Cert:              certModel,
		SSLCertificate:    string(sslCertificationBytes),
		SSLCertificateKey: string(sslCertificationKeyBytes),
		CertificateInfo:   certificateInfo,
		DeploymentStatus:  site.InspectCertificateDeployment(certModel),
		Overview:          buildOverview(certModel, certificateInfo),
		DNSProvider:       dnsProviderNames([]*model.Cert{certModel})[certModel.DnsCredentialID],
		DelegatedNodeName: delegatedNodeNames([]*model.Cert{certModel})[certModel.DelegatedNodeID],
	}
}

func GetCertList(c *gin.Context) {
	s := logger.NewSessionLogger(c)
	s.Info("GetCertList")

	usageIndex := site.BuildCertificateUsageIndex()
	keyword := strings.TrimSpace(c.Query("keyword"))
	filter := cert.ParseListFilter(c.Query("state"))
	withCounts := cast.ToBool(c.Query("with_counts"))

	var summary *certListSummary
	if filter != cert.FilterAll || withCounts {
		var err error
		summary, err = summarizeCertList(keyword, filter, usageIndex)
		if err != nil {
			cosy.ErrHandler(c, err)
			return
		}
	}

	var providers map[uint64]string
	core := cosy.Core[model.Cert](c).SetFussy("name", "domain").
		GormScope(func(tx *gorm.DB) *gorm.DB {
			return applyCertKeyword(tx, keyword)
		}).
		SetScan(func(tx *gorm.DB) any {
			models := make([]*model.Cert, 0)
			tx.Find(&models)
			providers = dnsProviderNames(models)
			nodeNames := delegatedNodeNames(models)
			var advisories *certadvisory.Result
			if summary != nil {
				advisories = summary.advisories
			} else {
				advisories = evaluateAdvisories(models, usageIndex)
			}

			readOnly := internalmcp.IsReadOnlyServiceTokenRequest(c)
			rows := make([]any, 0, len(models))
			for _, m := range models {
				var info *cert.Info
				if summary != nil {
					info = summary.infos[m.ID]
				} else {
					info, _ = cert.GetCertInfo(m.SSLCertificatePath)
				}
				if readOnly {
					hideCertSecrets(m)
				}
				findings := advisories.ForCert(m.ID)
				if readOnly {
					findings = hideAdvisorySecrets(findings)
				}
				rows = append(rows, APICertificate{
					Cert:              m,
					CertificateInfo:   info,
					DeploymentStatus:  site.InspectCertificateDeployment(m),
					UsedBy:            usageIndex.Lookup(m.SSLCertificatePath),
					Overview:          buildOverview(m, info),
					DNSProvider:       providers[m.DnsCredentialID],
					DelegatedNodeName: nodeNames[m.DelegatedNodeID],
					Advisories:        findings,
				})
			}
			return rows
		})

	if summary != nil {
		core.GormScope(func(tx *gorm.DB) *gorm.DB {
			if filter == cert.FilterAll {
				return tx
			}
			if len(summary.matched) == 0 {
				return tx.Where("1 = 0")
			}
			return tx.Where("certs.id IN ?", summary.matched)
		})
		if withCounts {
			core.SetResponseBuilder(func(ctx *cosy.Ctx[model.Cert]) {
				list, _ := ctx.GetDefaultResponseData().(cosyModel.DataList)
				ctx.JSON(http.StatusOK, certListResponse{DataList: list, Counts: summary.counts})
			})
		}
	}

	api.SortableColumns(core, "name", "auto_cert", "key_type", "created_at", "updated_at").PagingList()
}

// hideCertSecrets masks what a read-only caller may not see in a certificate
// record: the challenge options, and the credentials of the URLs an issuance
// error quotes, such as the address of the CA.
func hideCertSecrets(record *model.Cert) {
	record.ChallengeConfig = cert.MaskChallengeConfig(record.ChallengeConfig)
	record.LastError = internalmcp.RedactAddressesInText(record.LastError)
	record.LastAutoRenewError = internalmcp.RedactAddressesInText(record.LastAutoRenewError)
	record.Log = internalmcp.RedactCertificateLog(record.Log)
}

// hideAdvisorySecrets returns findings without the credentials the CA address in
// their details can hold.
func hideAdvisorySecrets(findings []certadvisory.Finding) []certadvisory.Finding {
	hidden := slices.Clone(findings)
	for i := range hidden {
		hidden[i].Details = maps.Clone(hidden[i].Details)
		internalmcp.RedactAdvisories(hidden[i].Details)
	}
	return hidden
}

func GetCert(c *gin.Context) {
	q := query.Cert

	id := cast.ToUint64(c.Param("id"))
	if contextId, ok := c.Get("id"); ok {
		id = cast.ToUint64(contextId)
	}

	certModel, err := q.FirstByID(id)

	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	certificate := Transformer(certModel)
	// The private key is a stored secret. Read-only service tokens keep the
	// certificate, its metadata and the key path, while api:write tokens keep
	// the key for export and administrators keep it for the editor. The
	// certificate file can hold more than certificates, such as the key. The
	// challenge options belong to a plugin and are masked.
	if internalmcp.IsReadOnlyServiceTokenRequest(c) {
		hideCertSecrets(certificate.Cert)
		certificate.Overview.LastRenewalError = internalmcp.RedactAddressesInText(certificate.Overview.LastRenewalError)
		certificate.Advisories = hideAdvisorySecrets(certificate.Advisories)
		certificate.SSLCertificate = cert.CertificatesOnly(certificate.SSLCertificate)
		if certificate.SSLCertificateKey != "" {
			certificate.SSLCertificateKey = settings.RedactedSensitiveValue
		}
	}

	c.JSON(http.StatusOK, certificate)
}

func normalizeCertKeyType(ctx *cosy.Ctx[model.Cert]) {
	payloadKeyType := cast.ToString(ctx.Payload["key_type"])
	if payloadKeyType != "" {
		ctx.Model.KeyType = helper.GetKeyType(certcrypto.KeyType(payloadKeyType))
	}

	sslCertificate := cast.ToString(ctx.Payload["ssl_certificate"])
	if sslCertificate == "" {
		return
	}

	keyType, err := cert.GetKeyType(sslCertificate)
	if err == nil && keyType != "" {
		ctx.Model.KeyType = helper.GetKeyType(certcrypto.KeyType(keyType))
	}
}

func AddCert(c *gin.Context) {
	cosy.Core[model.Cert](c).
		SetValidRules(gin.H{
			"name":                     "omitempty",
			"ssl_certificate_path":     "required,certificate_path",
			"ssl_certificate_key_path": "required,privatekey_path",
			"ssl_certificate":          "omitempty,certificate,notrim",
			"ssl_certificate_key":      "omitempty,privatekey,notrim",
			"key_type":                 "omitempty,auto_cert_key_type",
			"challenge_method":         "omitempty,oneof=http01 dns01",
			"profile":                  "omitempty",
			"dns_credential_id":        "omitempty",
			"acme_user_id":             "omitempty",
			"sync_node_ids":            "omitempty",
			"must_staple":              "omitempty",
			"enable_common_name":       "omitempty",
			"revoke_old":               "omitempty",
		}).
		BeforeExecuteHook(func(ctx *cosy.Ctx[model.Cert]) {
			normalizeCertKeyType(ctx)
		}).
		ExecutedHook(func(ctx *cosy.Ctx[model.Cert]) {
			sslCertificate := cast.ToString(ctx.Payload["ssl_certificate"])
			sslCertificateKey := cast.ToString(ctx.Payload["ssl_certificate_key"])
			if sslCertificate != "" && sslCertificateKey != "" {
				content := &cert.Content{
					SSLCertificatePath:    ctx.Model.SSLCertificatePath,
					SSLCertificateKeyPath: ctx.Model.SSLCertificateKeyPath,
					SSLCertificate:        sslCertificate,
					SSLCertificateKey:     sslCertificateKey,
				}
				err := applyCertificateContent(content)
				if err != nil {
					ctx.AbortWithError(err)
					return
				}
			}
			persistCertificateFingerprint(&ctx.Model)
			err := cert.SyncToRemoteServer(&ctx.Model)
			if err != nil {
				notification.Error("Sync Certificate Error", err.Error(), nil)
				return
			}
			ctx.Context.Set("id", ctx.Model.ID)
		}).
		SetNextHandler(GetCert).
		Create()
}

func ModifyCert(c *gin.Context) {
	cosy.Core[model.Cert](c).
		SetValidRules(gin.H{
			"name":                     "omitempty",
			"ssl_certificate_path":     "required,certificate_path",
			"ssl_certificate_key_path": "required,privatekey_path",
			"ssl_certificate":          "omitempty,certificate,notrim",
			"ssl_certificate_key":      "omitempty,privatekey,notrim",
			"key_type":                 "omitempty,auto_cert_key_type",
			"challenge_method":         "omitempty,oneof=http01 dns01",
			"profile":                  "omitempty",
			"dns_credential_id":        "omitempty",
			"acme_user_id":             "omitempty",
			"sync_node_ids":            "omitempty",
			"must_staple":              "omitempty",
			"enable_common_name":       "omitempty",
			"revoke_old":               "omitempty",
		}).
		BeforeExecuteHook(func(ctx *cosy.Ctx[model.Cert]) {
			normalizeCertKeyType(ctx)
		}).
		ExecutedHook(func(ctx *cosy.Ctx[model.Cert]) {
			sslCertificate := cast.ToString(ctx.Payload["ssl_certificate"])
			sslCertificateKey := cast.ToString(ctx.Payload["ssl_certificate_key"])

			content := &cert.Content{
				SSLCertificatePath:    ctx.Model.SSLCertificatePath,
				SSLCertificateKeyPath: ctx.Model.SSLCertificateKeyPath,
				SSLCertificate:        sslCertificate,
				SSLCertificateKey:     sslCertificateKey,
			}
			err := applyCertificateContent(content)
			if err != nil {
				ctx.AbortWithError(err)
				return
			}
			persistCertificateFingerprint(&ctx.Model)
			err = cert.SyncToRemoteServer(&ctx.Model)
			if err != nil {
				notification.Error("Sync Certificate Error", err.Error(), nil)
				return
			}
		}).
		SetNextHandler(GetCert).
		Modify()
}

func RemoveCert(c *gin.Context) {
	id := cast.ToUint64(c.Param("id"))
	certModel, err := query.Cert.FirstByID(id)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	// A certificate issued for a node keeps its files there unless asked.
	if certModel.IsDelegated() {
		if err = cert.RemoveDelegated(c.Request.Context(), certModel, cast.ToBool(c.Query("remove_remote"))); err != nil {
			cosy.ErrHandler(c, err)
		}
		return
	}

	if err = query.Cert.DeleteByID(id); err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	if err = model.DeleteCertAdvisoryRecords(model.UseDB(), id); err != nil {
		logger.Warnf("Removing the advisory records of certificate %d failed: %v", id, err)
	}

	cleanupSelfSignedCertFiles(certModel)
}

// SyncCertificatePaths tells another instance where this node keeps the
// certificate of one of its configurations.
func SyncCertificatePaths(c *gin.Context) {
	var json cert.SyncPathsRequest
	if !cosy.BindAndValid(c, &json) {
		return
	}
	c.JSON(http.StatusOK, cert.SyncPathsFor(json))
}

// RemoveSyncedCertificate deletes certificate files another instance sent to
// this node, unless the Nginx configuration still loads them.
func RemoveSyncedCertificate(c *gin.Context) {
	var json cert.SyncPaths
	if !cosy.BindAndValid(c, &json) {
		return
	}
	if err := cert.RemoveSynced(json); err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "ok"})
}

func ImportExistingCert(c *gin.Context) {
	var json cert.ImportCertificateOptions

	if !cosy.BindAndValid(c, &json) {
		return
	}

	certModel, err := cert.ImportExistingCertificate(json)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	response := Transformer(certModel)
	if info, err := cert.ValidateCertificateAndKey(certModel.SSLCertificatePath, certModel.SSLCertificateKeyPath); err == nil {
		response.CertificateInfo = info
	}

	c.JSON(http.StatusOK, response)
}

func DiscoverNewCerts(c *gin.Context) {
	var json struct {
		NewOnly *bool `json:"new_only"`
	}

	if !cosy.BindAndValid(c, &json) {
		return
	}

	newOnly := true
	if json.NewOnly != nil {
		newOnly = *json.NewOnly
	}

	pairs, err := cert.ScanCertificateSSLDirectory(newOnly)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"candidates": pairs,
	})
}

func persistCertificateFingerprint(certModel *model.Cert) {
	if certModel == nil || certModel.SSLCertificatePath == "" {
		return
	}

	fingerprint, err := cert.CertificateFingerprintFromPath(certModel.SSLCertificatePath)
	if err != nil {
		logger.Debug("certificate fingerprint unavailable", "path", certModel.SSLCertificatePath, "error", err)
		return
	}

	certModel.Fingerprint = fingerprint
	if certModel.ID == 0 {
		return
	}

	if err = model.UseDB().Model(certModel).Update("fingerprint", fingerprint).Error; err != nil {
		logger.Debug("persist certificate fingerprint failed", "id", certModel.ID, "error", err)
	}
}

// cleanupSelfSignedCertFiles removes the certificate and key files of a
// deleted self-signed record from the nginx target filesystem, so it works the
// same in local, container, mounted and SFTP modes. Only files strictly inside
// the ssl directory are removed. Their directory goes too only when nginx-ui
// generated it for this record and nothing else is left in it, so the ssl
// directory itself and directories shared with other certificates stay.
func cleanupSelfSignedCertFiles(certModel *model.Cert) {
	if certModel.AutoCert != model.AutoCertSelfSigned {
		return
	}

	certPath := certModel.SSLCertificatePath
	keyPath := certModel.SSLCertificateKeyPath
	sslDir := filepath.Clean(nginx.GetConfPath("ssl"))
	if !isSelfSignedFileInSSLDir(certPath, sslDir) || !isSelfSignedFileInSSLDir(keyPath, sslDir) {
		return
	}

	for _, path := range []string{certPath, keyPath} {
		if err := nginx.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			logger.Errorf("self-signed cert file cleanup failed for id %d at %s: %v", certModel.ID, path, err)
		}
	}

	certDir := filepath.Dir(filepath.Clean(certPath))
	if certDir != filepath.Dir(filepath.Clean(keyPath)) || !isGeneratedSelfSignedDir(certModel.ID, certDir, sslDir) {
		return
	}
	// Remove deletes only an empty directory, so anything else kept there stays.
	if err := nginx.Remove(certDir); err != nil && !errors.Is(err, fs.ErrNotExist) {
		logger.Warnf("self-signed cert directory %s for id %d was kept: %v", certDir, certModel.ID, err)
	}
}

// isSelfSignedFileInSSLDir reports whether path names an entry strictly
// inside sslDir on the nginx target filesystem that is not a directory. A
// path that no longer exists also counts, so a record whose other file is
// already gone is still cleaned up.
func isSelfSignedFileInSSLDir(path, sslDir string) bool {
	if path == "" || !filepath.IsAbs(path) {
		return false
	}
	path = filepath.Clean(path)
	if path == sslDir || !nginx.IsUnderDirectory(path, sslDir) {
		return false
	}
	info, err := nginx.Lstat(path)
	if err != nil {
		return errors.Is(err, fs.ErrNotExist)
	}
	return !info.IsDir()
}

// isGeneratedSelfSignedDir reports whether dir is the directory that
// GenerateSelfSignedCert created for the record id: a real directory directly
// inside sslDir whose name ends with "_<id>".
func isGeneratedSelfSignedDir(id uint64, dir, sslDir string) bool {
	if id == 0 || filepath.Dir(dir) != sslDir {
		return false
	}
	suffix := "_" + cast.ToString(id)
	if name := filepath.Base(dir); len(name) <= len(suffix) || !strings.HasSuffix(name, suffix) {
		return false
	}
	info, err := nginx.Lstat(dir)
	return err == nil && info.IsDir()
}

func SyncCertificate(c *gin.Context) {
	var json cert.SyncCertificatePayload
	if !cosy.BindAndValid(c, &json) {
		return
	}
	content := &cert.Content{
		SSLCertificatePath:    json.SSLCertificatePath,
		SSLCertificateKeyPath: json.SSLCertificateKeyPath,
		SSLCertificate:        json.SSLCertificate,
		SSLCertificateKey:     json.SSLCertificateKey,
	}
	// Serialize target validation and replacement with ordinary config saves.
	release := config.LockApply()
	defer release()
	if err := content.ValidateSync(); err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	normalizedKeyType := helper.GetKeyType(json.KeyType)

	// The sender keeps renewing a certificate it issued for this node.
	if json.Delegated {
		if err := cert.StopRenewingDelegated(json.SSLCertificatePath, json.SSLCertificateKeyPath); err != nil {
			cosy.ErrHandler(c, err)
			return
		}
	}

	certModel := &model.Cert{
		Name: json.Name, SSLCertificatePath: json.SSLCertificatePath,
		SSLCertificateKeyPath: json.SSLCertificateKeyPath,
		KeyType:               normalizedKeyType, AutoCert: model.AutoCertSync,
	}
	db := model.UseDB()
	tx := db.Begin()
	if tx.Error != nil {
		cosy.ErrHandler(c, tx.Error)
		return
	}
	defer tx.Rollback()
	err := tx.Where("name = ? AND ssl_certificate_path = ? AND ssl_certificate_key_path = ? AND key_type IN ?",
		json.Name, json.SSLCertificatePath, json.SSLCertificateKeyPath,
		helper.GetKeyTypeAliasStrings(normalizedKeyType)).
		Assign(&model.Cert{KeyType: normalizedKeyType}).FirstOrCreate(certModel).Error
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	// Every save of a site replicates its certificates. Unchanged pairs retain
	// the existing no-write/no-reload behavior, after validating the input.
	if content.MatchesFiles() {
		if err = tx.Commit().Error; err != nil {
			cosy.ErrHandler(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"message": "ok", "id": certModel.ID})
		return
	}
	snapshots := make(map[string]config.FileSnapshot, 2)
	for _, path := range []string{content.SSLCertificatePath, content.SSLCertificateKeyPath} {
		snapshot, captureErr := config.CaptureFile(path)
		if captureErr != nil {
			cosy.ErrHandler(c, captureErr)
			return
		}
		snapshots[path] = snapshot
	}
	rollback := func() error {
		var failures []error
		for path, snapshot := range snapshots {
			if restoreErr := snapshot.Restore(path); restoreErr != nil {
				failures = append(failures, restoreErr)
			}
		}
		return errors.Join(failures...)
	}
	// Commit metadata only for accepted file state. Fingerprint persistence
	// uses the shared database and must run after the transaction releases locks.
	finish := func(reloadPending, reloaded bool) {
		if commitErr := tx.Commit().Error; commitErr != nil {
			cosy.ErrHandler(c, config.RollbackError(commitErr, func() error {
				if restoreErr := rollback(); restoreErr != nil {
					return restoreErr
				}
				if reloaded {
					if restored := nginx.Control(nginx.TestConfig); restored.IsError() {
						return restored.GetError()
					}
					if restored := nginx.Control(nginx.Reload); restored.IsError() {
						return restored.GetError()
					}
				}
				return nil
			}))
			return
		}
		persistCertificateFingerprint(certModel)
		result := gin.H{"message": "ok", "id": certModel.ID}
		if reloadPending {
			result["reload_pending"] = true
		}
		c.JSON(http.StatusOK, result)
	}
	wasHealthy := !nginx.Control(nginx.TestConfig).IsError()
	if err = content.WriteFile(); err != nil {
		cosy.ErrHandler(c, config.RollbackError(err, rollback))
		return
	}
	// Certificates are also staged ahead of site/config deployments. An
	// already broken configuration may reference several missing pairs; rolling
	// back each valid pair would prevent that node from ever recovering.
	// Previously healthy configurations still get transactional rollback.
	if result := nginx.Control(nginx.TestConfig); result.IsError() {
		if wasHealthy {
			cosy.ErrHandler(c, config.RollbackError(result.GetError(), rollback))
			return
		}
		logger.Warnf("Certificate sync stored a valid pair; nginx reload deferred until configuration is healthy: %v", result.GetError())
		finish(true, false)
		return
	}
	if result := nginx.Control(nginx.Reload); result.IsError() {
		if !wasHealthy {
			logger.Warnf("Certificate sync stored a valid pair; nginx reload is pending: %v", result.GetError())
			finish(true, false)
			return
		}
		cosy.ErrHandler(c, config.RollbackError(result.GetError(), func() error {
			if restoreErr := rollback(); restoreErr != nil {
				return restoreErr
			}
			if restored := nginx.Control(nginx.TestConfig); restored.IsError() {
				return restored.GetError()
			}
			if restored := nginx.Control(nginx.Reload); restored.IsError() {
				return restored.GetError()
			}
			return nil
		}))
		return
	}
	finish(false, true)
}

// SetCertAutoRenewal switches automatic renewal of an ACME certificate.
func SetCertAutoRenewal(c *gin.Context) {
	var json struct {
		Enabled *bool `json:"enabled" binding:"required"`
	}
	if !cosy.BindAndValid(c, &json) {
		return
	}

	certModel, err := query.Cert.FirstByID(cast.ToUint64(c.Param("id")))
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	if err = cert.SetAutoRenewal(certModel, *json.Enabled); err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	c.JSON(http.StatusOK, Transformer(certModel))
}
