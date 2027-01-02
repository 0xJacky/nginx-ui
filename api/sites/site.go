package sites

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/0xJacky/Nginx-UI/api"
	"github.com/0xJacky/Nginx-UI/internal/cert"
	"github.com/0xJacky/Nginx-UI/internal/clustersync"
	"github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/internal/dns"
	"github.com/0xJacky/Nginx-UI/internal/helper"
	"github.com/0xJacky/Nginx-UI/internal/middleware"
	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/internal/nodeauth"
	"github.com/0xJacky/Nginx-UI/internal/site"
	"github.com/0xJacky/Nginx-UI/internal/sitecheck"
	"github.com/0xJacky/Nginx-UI/internal/upstream"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/gin-gonic/gin"
	"github.com/samber/lo"
	"github.com/uozi-tech/cosy"
	"github.com/uozi-tech/cosy/logger"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// buildProxyTargets processes proxy targets similar to list.go logic
func buildProxyTargets(fileName string) []site.ProxyTarget {
	indexedSite := site.GetIndexedSite(fileName)

	// Convert proxy targets, expanding upstream references
	var proxyTargets []site.ProxyTarget
	upstreamService := upstream.GetUpstreamService()

	for _, target := range indexedSite.ProxyTargets {
		// Check if target.Host is an upstream name
		if upstreamDef, exists := upstreamService.GetUpstreamDefinition(target.Host); exists {
			// Replace with upstream servers
			for _, server := range upstreamDef.Servers {
				proxyTargets = append(proxyTargets, site.ProxyTarget{
					Host: server.Host,
					Port: server.Port,
					Type: server.Type,
				})
			}
		} else {
			// Regular proxy target
			proxyTargets = append(proxyTargets, site.ProxyTarget{
				Host: target.Host,
				Port: target.Port,
				Type: target.Type,
			})
		}
	}

	return proxyTargets
}

// checkDNSRecordsExist verifies all linked records with a single provider request.
func checkDNSRecordsExist(domainID int, records []model.SiteDNSRecord) []model.SiteDNSRecord {
	checkedRecords := append([]model.SiteDNSRecord(nil), records...)
	if domainID == 0 || len(checkedRecords) == 0 {
		return checkedRecords
	}

	svc := dns.NewService()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	providerRecords, err := svc.ListRecords(ctx, uint64(domainID), dns.RecordListOptions{})
	if err != nil {
		logger.Warn("Failed to list DNS records:", err)
		return checkedRecords
	}

	existingRecordIDs := make(map[string]struct{}, len(providerRecords))
	for _, record := range providerRecords {
		existingRecordIDs[record.ID] = struct{}{}
	}
	for i := range checkedRecords {
		_, checkedRecords[i].Exists = existingRecordIDs[checkedRecords[i].ID]
	}

	return checkedRecords
}

func normalizeDNSRecords(records []model.SiteDNSRecord) []model.SiteDNSRecord {
	normalizedRecords := make([]model.SiteDNSRecord, 0, len(records))
	seenRecordIDs := make(map[string]struct{}, len(records))
	for _, record := range records {
		record.ID = strings.TrimSpace(record.ID)
		if record.ID == "" {
			continue
		}
		if _, exists := seenRecordIDs[record.ID]; exists {
			continue
		}
		seenRecordIDs[record.ID] = struct{}{}
		normalizedRecords = append(normalizedRecords, record)
	}
	return normalizedRecords
}

func getSiteDNSRecords(siteModel *model.Site) []model.SiteDNSRecord {
	if len(siteModel.DNSRecords) > 0 {
		return normalizeDNSRecords(siteModel.DNSRecords)
	}
	if siteModel.DNSRecordID == nil || *siteModel.DNSRecordID == "" {
		return nil
	}

	record := model.SiteDNSRecord{ID: *siteModel.DNSRecordID}
	if siteModel.DNSRecordName != nil {
		record.Name = *siteModel.DNSRecordName
	}
	if siteModel.DNSRecordType != nil {
		record.Type = *siteModel.DNSRecordType
	}
	if siteModel.DNSRecordExists != nil {
		record.Exists = *siteModel.DNSRecordExists
	}
	return []model.SiteDNSRecord{record}
}

func setSiteDNSRecords(siteModel *model.Site, domainID *int, records []model.SiteDNSRecord) {
	records = normalizeDNSRecords(records)
	if domainID == nil || len(records) == 0 {
		siteModel.DNSRecords = nil
		siteModel.DNSDomainID = nil
		siteModel.DNSRecordID = nil
		siteModel.DNSRecordName = nil
		siteModel.DNSRecordType = nil
		siteModel.DNSRecordExists = nil
		return
	}

	siteModel.DNSRecords = records
	siteModel.DNSDomainID = domainID
	firstRecord := records[0]
	siteModel.DNSRecordID = &firstRecord.ID
	siteModel.DNSRecordName = &firstRecord.Name
	siteModel.DNSRecordType = &firstRecord.Type
	siteModel.DNSRecordExists = &firstRecord.Exists
}

func refreshSiteNavigationIfRunning() {
	sitecheck.ReconcileSiteConfigSiteIDsIfDirty()

	service := sitecheck.GetService()
	if service != nil && service.IsRunning() {
		service.RefreshSites()
	}
}

func GetSite(c *gin.Context) {
	respondSite(c, "")
}

// respondSite answers with the site named in the path. A save passes what
// became of the file in the running Nginx.
func respondSite(c *gin.Context, applyState config.ApplyState) {
	name := helper.UnescapeURL(c.Param("name"))
	if rejectInvalidSiteName(c, name) {
		return
	}

	path, err := site.ResolveAvailablePath(name)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	file, err := nginx.Stat(path)
	if os.IsNotExist(err) {
		c.JSON(http.StatusNotFound, gin.H{
			"message": "file not found",
		})
		return
	}

	// sites-available can hold the secret files a site uses, such as its
	// password list. A caller that may not read them through GET /api/config
	// may not read them here either. The check runs on the content the
	// response is built from, before a record is created or DNS is queried.
	content, err := nginx.ReadFile(path)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	guard := config.CallerReadGuard(middleware.WithholdSecretFiles(c), middleware.WithholdDataFiles(c))
	if api.RespondSecretFileRefusal(c, guard.Check(path, content)) {
		return
	}

	s := query.Site
	siteModel, err := s.Where(s.Path.Eq(path)).FirstOrCreate()
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	certModel, err := model.FirstCert(name)
	if err != nil {
		logger.Warn(err)
	}

	// Check all DNS record links and migrate legacy single-record links on read.
	linkedRecords := getSiteDNSRecords(siteModel)
	if siteModel.DNSDomainID != nil && len(linkedRecords) > 0 {
		linkedRecords = checkDNSRecordsExist(*siteModel.DNSDomainID, linkedRecords)
		setSiteDNSRecords(siteModel, siteModel.DNSDomainID, linkedRecords)
		// Update in database
		if err := query.Site.Save(siteModel); err != nil {
			logger.Warn("Failed to update DNS record exists status:", err)
		}
	}

	if siteModel.Advanced {
		c.JSON(http.StatusOK, site.Site{
			ModifiedAt:   file.ModTime(),
			Site:         siteModel,
			Name:         name,
			Config:       string(content),
			AutoCert:     certModel.AutoCert == model.AutoCertEnabled,
			Filepath:     path,
			Status:       site.GetSiteStatus(name),
			ProxyTargets: buildProxyTargets(name),
			ApplyState:   applyState,
		})
		return
	}

	nginxConfig, err := nginx.ParseNgxConfigContent(path, content)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	c.JSON(http.StatusOK, site.Site{
		Site:         siteModel,
		ModifiedAt:   file.ModTime(),
		Name:         name,
		Config:       nginxConfig.FmtCode(),
		Tokenized:    nginxConfig,
		AutoCert:     certModel.AutoCert == model.AutoCertEnabled,
		CertInfo:     serverCertificateInfo(nginxConfig.Servers),
		Filepath:     path,
		Status:       site.GetSiteStatus(name),
		ProxyTargets: buildProxyTargets(name),
		ApplyState:   applyState,
	})
}

// serverCertificateInfo returns the information of the certificates each server
// loads, keyed by the index of the server.
func serverCertificateInfo(servers []*nginx.NgxServer) map[int][]*cert.Info {
	certInfoMap := make(map[int][]*cert.Info)
	for serverIdx, server := range servers {
		for _, directive := range server.Directives {
			if directive.Directive != "ssl_certificate" {
				continue
			}
			// The parameter is quoted when the path holds a space.
			info, err := cert.GetCertInfo(nginx.ParamPath(directive.Params))
			if err != nil {
				logger.Error("Failed to get certificate information", err)
				continue
			}
			certInfoMap[serverIdx] = append(certInfoMap[serverIdx], info)
		}
	}
	return certInfoMap
}

func SaveSite(c *gin.Context) {
	name := helper.UnescapeURL(c.Param("name"))
	if rejectInvalidSiteName(c, name) {
		return
	}

	var json struct {
		Content       string                 `json:"content" binding:"required,notrim"`
		NamespaceID   uint64                 `json:"namespace_id"`
		Namespace     string                 `json:"namespace"`
		SyncNodeIDs   []uint64               `json:"sync_node_ids"`
		Overwrite     bool                   `json:"overwrite"`
		PostAction    string                 `json:"post_action"`
		DNSDomainID   *int                   `json:"dns_domain_id"`
		DNSRecordID   *string                `json:"dns_record_id"`
		DNSRecordName *string                `json:"dns_record_name"`
		DNSRecordType *string                `json:"dns_record_type"`
		DNSRecords    *[]model.SiteDNSRecord `json:"dns_records"`
		Description   *string                `json:"description" binding:"omitempty,max=500"`
		// Force changes a site generated by an ingress anyway.
		Force bool `json:"force"`
		// AllowRestrictedDirectives asks to keep the restricted js_*, perl*
		// and load_module statements in the content. It is honoured only for
		// an interactive administrator with a verified two-factor session.
		AllowRestrictedDirectives bool `json:"allow_restricted_directives"`
	}

	if !cosy.BindAndValid(c, &json) {
		return
	}

	// A sync from another node identifies the namespace by name so both sides
	// group the site the same way even though their ids differ.
	namespaceID := json.NamespaceID
	if json.Namespace != "" {
		namespaceID = clustersync.ResolveNamespaceIDByName(json.Namespace)
	}

	// The path is resolved before the save so a rejection can name the file
	// the restricted directives were found in, and reused for the DNS link
	// update afterwards.
	path, err := site.ResolveAvailablePath(name)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	allowRestricted := api.AllowRestrictedDirectives(c, json.AllowRestrictedDirectives)
	refuseDataDirServe := middleware.ActsForServiceToken(c)

	// A user or API client states the complete settings, so a field left out
	// clears the stored value. Another node replicates the content without its
	// own settings: whatever it did not send stays as this node has it.
	isReplicated := nodeauth.IsReplicated(c.Request.Context())

	var applyState config.ApplyState
	err = site.Save(c.Request.Context(), name, json.Content, json.Overwrite, namespaceID, json.SyncNodeIDs, json.PostAction,
		site.Force(json.Force), site.AllowRestrictedDirectives(allowRestricted),
		site.RefuseDataDirServe(refuseDataDirServe),
		site.KeepNamespace(isReplicated && namespaceID == 0),
		site.KeepSyncNodes(isReplicated && json.SyncNodeIDs == nil),
		site.ReportApplyState(&applyState))
	if err != nil {
		if api.RespondRestrictedDirectiveError(c, path, json.Content, err) {
			return
		}
		respondSiteError(c, err)
		return
	}

	api.RecordRestrictedDirectiveSave(c, path, json.Content, allowRestricted)

	s := query.Site
	siteModel, err := s.Where(s.Path.Eq(path)).FirstOrCreate()
	if err != nil {
		logger.Warn("Failed to find or create site for DNS update:", err)
	} else {
		if json.Description != nil || !isReplicated {
			siteModel.Description = strings.TrimSpace(lo.FromPtr(json.Description))
		}

		hasDNSLink := json.DNSDomainID != nil || json.DNSRecordID != nil || json.DNSRecords != nil
		var linkedRecords []model.SiteDNSRecord
		if json.DNSRecords != nil {
			linkedRecords = normalizeDNSRecords(*json.DNSRecords)
		} else if json.DNSRecordID != nil {
			legacyRecord := model.SiteDNSRecord{ID: *json.DNSRecordID}
			if json.DNSRecordName != nil {
				legacyRecord.Name = *json.DNSRecordName
			}
			if json.DNSRecordType != nil {
				legacyRecord.Type = *json.DNSRecordType
			}
			linkedRecords = []model.SiteDNSRecord{legacyRecord}
		}

		if json.DNSDomainID != nil {
			linkedRecords = checkDNSRecordsExist(*json.DNSDomainID, linkedRecords)
		}
		if hasDNSLink || !isReplicated {
			setSiteDNSRecords(siteModel, json.DNSDomainID, linkedRecords)
		}

		if err := s.Save(siteModel); err != nil {
			logger.Warn("Failed to save DNS link information:", err)
		}
	}

	refreshSiteNavigationIfRunning()

	respondSite(c, applyState)
}

func RenameSite(c *gin.Context) {
	oldName := helper.UnescapeURL(c.Param("name"))
	if rejectInvalidSiteName(c, oldName) {
		return
	}

	var json struct {
		NewName string `json:"new_name"`
	}
	if !cosy.BindAndValid(c, &json) {
		return
	}
	if rejectInvalidSiteName(c, json.NewName) {
		return
	}

	if middleware.ActsForServiceToken(c) {
		oldPath, pathErr := site.ResolveAvailablePath(oldName)
		if pathErr != nil {
			cosy.ErrHandler(c, pathErr)
			return
		}
		if err := config.ValidateConfigPathDataDirServe(oldPath); err != nil {
			respondSiteError(c, err)
			return
		}
	}

	err := site.Rename(c.Request.Context(), oldName, json.NewName, forceOption(c))
	if err != nil {
		respondSiteError(c, err)
		return
	}

	refreshSiteNavigationIfRunning()

	c.JSON(http.StatusOK, gin.H{
		"message": "ok",
	})
}

func disableMaintenanceIfExists(ctx context.Context, name string, opts ...site.MutateOption) error {
	// Check if the site is in maintenance mode, if yes, disable maintenance mode first
	maintenanceConfigPath, err := site.ResolveEnabledMaintenancePath(name)
	if err != nil {
		return err
	}

	maintenanceExists, err := nginx.Exists(maintenanceConfigPath)
	if err != nil {
		return err
	}
	if maintenanceExists {
		// Site is in maintenance mode, disable it first
		err := site.DisableMaintenance(ctx, name, opts...)
		if err != nil {
			return err
		}
	}

	return nil
}

func enableSiteByName(ctx context.Context, name string, opts ...site.MutateOption) error {
	if err := disableMaintenanceIfExists(ctx, name, opts...); err != nil {
		return err
	}

	return site.Enable(ctx, name, opts...)
}

func disableSiteByName(ctx context.Context, name string, opts ...site.MutateOption) error {
	if err := disableMaintenanceIfExists(ctx, name, opts...); err != nil {
		return err
	}

	return site.Disable(ctx, name, opts...)
}

// enableMaintenanceByName switches a site to its maintenance config. It does
// not disable the site first: EnableMaintenanceWithPayload swaps the two
// configs in one tested step, so nginx never runs with neither of them (an
// upstream the site defines may be used by other sites) and a failed switch
// leaves the site enabled.
func enableMaintenanceByName(ctx context.Context, name string, payload *site.MaintenancePayload, opts ...site.MutateOption) error {
	return site.EnableMaintenanceWithPayload(ctx, name, payload, opts...)
}

func EnableSite(c *gin.Context) {
	name := helper.UnescapeURL(c.Param("name"))
	if rejectInvalidSiteName(c, name) {
		return
	}

	err := enableSiteByName(c.Request.Context(), name, forceOption(c), site.RefuseDataDirServe(middleware.ActsForServiceToken(c)))
	if err != nil {
		respondSiteError(c, err)
		return
	}

	refreshSiteNavigationIfRunning()

	c.JSON(http.StatusOK, gin.H{
		"message": "ok",
	})
}

func DisableSite(c *gin.Context) {
	name := helper.UnescapeURL(c.Param("name"))
	if rejectInvalidSiteName(c, name) {
		return
	}

	err := disableSiteByName(c.Request.Context(), name, forceOption(c), site.RefuseDataDirServe(middleware.ActsForServiceToken(c)))
	if err != nil {
		respondSiteError(c, err)
		return
	}

	refreshSiteNavigationIfRunning()

	c.JSON(http.StatusOK, gin.H{
		"message": "ok",
	})
}

type batchSiteNamesRequest struct {
	Names []string `json:"names" binding:"required,min=1"`
}

func BatchEnableSites(c *gin.Context) {
	var json batchSiteNamesRequest
	if !cosy.BindAndValid(c, &json) {
		return
	}

	force := forceOption(c)
	refuseDataDirServe := site.RefuseDataDirServe(middleware.ActsForServiceToken(c))
	if rejectManagedSites(c, json.Names, force) {
		return
	}

	for _, name := range json.Names {
		if rejectInvalidSiteName(c, name) {
			return
		}
		if err := enableSiteByName(c.Request.Context(), name, force, refuseDataDirServe); err != nil {
			respondSiteError(c, err)
			return
		}
	}

	refreshSiteNavigationIfRunning()

	c.JSON(http.StatusOK, gin.H{
		"message": "ok",
	})
}

func BatchDisableSites(c *gin.Context) {
	var json batchSiteNamesRequest
	if !cosy.BindAndValid(c, &json) {
		return
	}

	force := forceOption(c)
	refuseDataDirServe := site.RefuseDataDirServe(middleware.ActsForServiceToken(c))
	if rejectManagedSites(c, json.Names, force) {
		return
	}

	for _, name := range json.Names {
		if rejectInvalidSiteName(c, name) {
			return
		}
		if err := disableSiteByName(c.Request.Context(), name, force, refuseDataDirServe); err != nil {
			respondSiteError(c, err)
			return
		}
	}

	refreshSiteNavigationIfRunning()

	c.JSON(http.StatusOK, gin.H{
		"message": "ok",
	})
}

func BatchEnableMaintenanceSites(c *gin.Context) {
	type batchEnableMaintenanceRequest struct {
		Names                 []string `json:"names" binding:"required,min=1"`
		StartTime             string   `json:"start_time"`
		EndTime               string   `json:"end_time"`
		Contact               string   `json:"contact"`
		AdditionalInformation string   `json:"additioninfomation"`
	}

	var json batchEnableMaintenanceRequest
	if !cosy.BindAndValid(c, &json) {
		return
	}

	payload := &site.MaintenancePayload{
		StartTime:           json.StartTime,
		EndTime:             json.EndTime,
		Contact:             json.Contact,
		AdditionInformation: json.AdditionalInformation,
	}

	force := forceOption(c)
	refuseDataDirServe := site.RefuseDataDirServe(middleware.ActsForServiceToken(c))
	if rejectManagedSites(c, json.Names, force) {
		return
	}

	for _, name := range json.Names {
		if rejectInvalidSiteName(c, name) {
			return
		}
		if err := enableMaintenanceByName(c.Request.Context(), name, payload, force, refuseDataDirServe); err != nil {
			respondSiteError(c, err)
			return
		}
	}

	refreshSiteNavigationIfRunning()

	c.JSON(http.StatusOK, gin.H{
		"message": "ok",
	})
}

func DeleteSite(c *gin.Context) {
	name := helper.UnescapeURL(c.Param("name"))
	if rejectInvalidSiteName(c, name) {
		return
	}

	err := site.Delete(c.Request.Context(), name, forceOption(c))
	if err != nil {
		respondSiteError(c, err)
		return
	}

	refreshSiteNavigationIfRunning()

	c.JSON(http.StatusOK, gin.H{
		"message": "ok",
	})
}

func BatchUpdateSites(c *gin.Context) {
	cosy.Core[model.Site](c).SetValidRules(gin.H{
		"namespace_id": "required",
	}).
		// The client picks sites by name, but cosy only takes primary keys as ids
		// and refuses others when it decodes the payload, so the names are
		// replaced by the ids of the rows before that.
		BeforeDecodeHook(func(ctx *cosy.Ctx[model.Site]) {
			names := api.BatchIDs(ctx.Payload)
			effectedPath := make([]string, len(names))
			var sites []*model.Site
			for i, name := range names {
				path, err := site.ResolveAvailablePath(name)
				if err != nil {
					ctx.AbortWithError(err)
					return
				}

				effectedPath[i] = path
				sites = append(sites, &model.Site{
					Path: path,
				})
			}
			s := query.Site
			err := s.Clauses(clause.OnConflict{
				DoNothing: true,
			}).Create(sites...)
			if err != nil {
				ctx.AbortWithError(err)
				return
			}

			rows, err := s.Select(s.ID).Where(s.Path.In(effectedPath...)).Find()
			if err != nil {
				ctx.AbortWithError(err)
				return
			}
			ids := make([]string, len(rows))
			for i, row := range rows {
				ids[i] = strconv.FormatUint(row.ID, 10)
			}
			ctx.Payload["ids"] = ids

			// The ingress controller sets the namespace of the sites it
			// generates; moving one is refused unless forced.
			if !isForced(c) {
				managed, err := s.Select(s.ManagedBy).
					Where(s.Path.In(effectedPath...), s.ManagedBy.Neq("")).First()
				if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
					ctx.AbortWithError(err)
					return
				}
				if managed != nil {
					respondSiteError(c, site.ManagedError(managed.ManagedBy))
					ctx.Abort()
					return
				}
			}
		}).BatchModify()

	refreshSiteNavigationIfRunning()
}

func isInvalidSiteName(name string) bool {
	return name == "" || name == "." ||
		strings.ContainsAny(name, `/\`) || strings.Contains(name, "..")
}

// rejectInvalidSiteName responds with 400 and reports whether name failed
// validation, so callers can bail out before it reaches any path expression.
func rejectInvalidSiteName(c *gin.Context, name string) bool {
	if !isInvalidSiteName(name) {
		return false
	}
	c.JSON(http.StatusBadRequest, gin.H{
		"message": "invalid site name",
	})
	return true
}

func EnableMaintenanceSite(c *gin.Context) {
	name := helper.UnescapeURL(c.Param("name"))
	if rejectInvalidSiteName(c, name) {
		return
	}

	var req site.MaintenancePayload
	err := c.ShouldBindJSON(&req)
	if err != nil && !errors.Is(err, io.EOF) {
		cosy.ErrHandler(c, err)
		return
	}

	err = enableMaintenanceByName(c.Request.Context(), name, &req, forceOption(c), site.RefuseDataDirServe(middleware.ActsForServiceToken(c)))
	if err != nil {
		respondSiteError(c, err)
		return
	}

	refreshSiteNavigationIfRunning()

	c.JSON(http.StatusOK, gin.H{
		"message": "ok",
	})
}
