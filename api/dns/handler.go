package dns

import (
	"net/http"
	"slices"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/samber/lo"
	"github.com/spf13/cast"
	"github.com/uozi-tech/cosy"
	cosyModel "github.com/uozi-tech/cosy/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/0xJacky/Nginx-UI/api"
	certdns "github.com/0xJacky/Nginx-UI/internal/cert/dns"
	"github.com/0xJacky/Nginx-UI/internal/cron"
	dnsService "github.com/0xJacky/Nginx-UI/internal/dns"
	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/model"
)

func ListDomains(c *gin.Context) {
	core := cosy.Core[model.DnsDomain](c).
		AllowTrash().
		SetPreloads("DnsCredential").
		SetFussy("description").
		GormScope(domainSearchScope(c))
	if internalmcp.IsReadOnlyServiceTokenRequest(c) {
		core.SetTransformer(redactDomainCredential)
	}
	api.SortableColumns(core, "domain", "created_at", "updated_at").PagingList()
}

// redactDomainCredential hides the preloaded provider credential values from
// read-only service tokens. Both maps are redacted because several providers
// keep secrets such as session tokens among their optional settings. The
// credential's name, provider and the setting keys stay readable. The addresses
// in the last DDNS error are shown in short form.
func redactDomainCredential(domain *model.DnsDomain) model.DnsDomain {
	redacted := *domain
	if domain.DDNSConfig != nil {
		ddns := *domain.DDNSConfig
		ddns.LastError = internalmcp.RedactAddressesInText(ddns.LastError)
		redacted.DDNSConfig = &ddns
	}
	if domain.DnsCredential == nil || domain.DnsCredential.Config == nil ||
		domain.DnsCredential.Config.Configuration == nil {
		return redacted
	}
	credential := *domain.DnsCredential
	providerConfig := *credential.Config
	providerConfig.Configuration = &certdns.Configuration{
		Credentials: internalmcp.RedactValues(providerConfig.Configuration.Credentials),
		Additional:  internalmcp.RedactValues(providerConfig.Configuration.Additional),
	}
	credential.Config = &providerConfig
	redacted.DnsCredential = &credential
	return redacted
}

// domainSearchScope filters the domain column the way cosy's fuzzy search does,
// and additionally matches the punycode spelling of a term entered in Unicode.
// Domains are persisted as punycode, so a search for "例" would otherwise never
// match the stored "xn--fsq.example.com" the list renders as "例.example.com".
//
// The term is read from the request here rather than rewritten before cosy runs
// because authentication middleware has already populated gin's query cache by
// then, which would silently discard an edit to the raw query string.
func domainSearchScope(c *gin.Context) func(tx *gorm.DB) *gorm.DB {
	return func(tx *gorm.DB) *gorm.DB {
		values := c.QueryArray("domain[]")
		if len(values) == 0 {
			if single := c.Query("domain"); single != "" {
				values = []string{single}
			}
		}

		terms := expandDomainSearchTerms(values)
		if len(terms) == 0 {
			return tx
		}

		stmt := tx.Statement
		var column strings.Builder
		stmt.QuoteTo(&column, clause.Column{Table: stmt.Table, Name: "domain"})
		column.WriteString(fuzzyLikeClause())

		// A fresh builder off the same session groups the alternatives into a single
		// parenthesised OR, leaving any other filter on the query untouched.
		db := tx.Session(&gorm.Session{NewDB: true})
		for _, term := range terms {
			db = db.Or(column.String(), "%"+term+"%")
		}

		return tx.Where(db)
	}
}

// expandDomainSearchTerms returns each search term together with its punycode
// spelling, skipping blanks and duplicates. A partial term converts too: "例"
// becomes "xn--fsq", which still matches "xn--fsq.example.com" under a LIKE.
func expandDomainSearchTerms(values []string) []string {
	terms := make([]string, 0, len(values)*2)
	for _, value := range values {
		if value == "" {
			continue
		}
		if !slices.Contains(terms, value) {
			terms = append(terms, value)
		}
		if ascii := dnsService.ToASCIIName(value); ascii != "" && !slices.Contains(terms, ascii) {
			terms = append(terms, ascii)
		}
	}
	return terms
}

// fuzzyLikeClause mirrors the dialect handling of cosy's own fuzzy filter.
func fuzzyLikeClause() string {
	if cosyModel.DialectName() == "postgres" {
		return " ILIKE ?"
	}
	return " LIKE ?"
}

func GetDomain(c *gin.Context) {
	core := cosy.Core[model.DnsDomain](c).SetPreloads("DnsCredential")
	if internalmcp.IsReadOnlyServiceTokenRequest(c) {
		core.SetTransformer(redactDomainCredential)
	}
	core.Get()
}

func CreateDomain(c *gin.Context) {
	cosy.Core[model.DnsDomain](c).
		SetValidRules(gin.H{
			"domain":            "required",
			"description":       "omitempty",
			"dns_credential_id": "required",
		}).
		BeforeExecuteHook(domainMutationHook(dnsService.NewService(), false)).
		Create()
}

func UpdateDomain(c *gin.Context) {
	cosy.Core[model.DnsDomain](c).
		SetValidRules(gin.H{
			"domain":            "required",
			"description":       "omitempty",
			"dns_credential_id": "required",
		}).
		BeforeExecuteHook(domainMutationHook(dnsService.NewService(), true)).
		Modify()
}

func DeleteDomain(c *gin.Context) {
	cosy.Core[model.DnsDomain](c).AllowPermanentDelete().Destroy()
}

// RecoverDomain restores a domain from the trash. The unique index on domain
// and credential covers deleted rows, so no live duplicate can exist.
func RecoverDomain(c *gin.Context) {
	cosy.Core[model.DnsDomain](c).Recover()
}

func ListRecords(c *gin.Context) {
	domainID := cast.ToUint64(c.Param("id"))
	var params recordListQuery
	_ = c.ShouldBindQuery(&params)

	svc := dnsService.NewService()
	records, err := svc.ListRecords(
		c.Request.Context(),
		domainID,
		dnsService.RecordListOptions{
			Filter: dnsService.RecordFilter{
				Type: params.Type,
				Name: params.Name,
			},
		},
	)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	page := lo.If(params.Page < 1, 1).Else(params.Page)
	perPage := lo.If(params.PerPage <= 0, 50).Else(params.PerPage)

	total := len(records)
	start := max((page-1)*perPage, 0)
	end := min(start+perPage, total)

	var pagedRecords []dnsService.Record
	if total == 0 || start >= total {
		pagedRecords = []dnsService.Record{}
	} else {
		pagedRecords = records[start:end]
	}

	c.JSON(http.StatusOK, gin.H{
		"data":       pagedRecords,
		"pagination": buildPagination(page, perPage, int64(total)),
	})
}

func ListRecordLines(c *gin.Context) {
	domainID := cast.ToUint64(c.Param("id"))
	svc := dnsService.NewService()
	lines, err := svc.ListRecordLines(c.Request.Context(), domainID)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{"data": lines})
}

func CreateRecord(c *gin.Context) {
	domainID := cast.ToUint64(c.Param("id"))
	var payload recordRequest
	if !cosy.BindAndValid(c, &payload) {
		return
	}

	svc := dnsService.NewService()
	record, err := svc.CreateRecord(c.Request.Context(), domainID, toRecordInput(payload))
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	c.JSON(http.StatusCreated, record)
}

func UpdateRecord(c *gin.Context) {
	domainID := cast.ToUint64(c.Param("id"))
	recordID := c.Param("record_id")

	var payload recordRequest
	if !cosy.BindAndValid(c, &payload) {
		return
	}

	svc := dnsService.NewService()
	record, err := svc.UpdateRecord(c.Request.Context(), domainID, recordID, toRecordInput(payload))
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	c.JSON(http.StatusOK, record)
}

func DeleteRecord(c *gin.Context) {
	domainID := cast.ToUint64(c.Param("id"))
	recordID := c.Param("record_id")

	svc := dnsService.NewService()
	if err := svc.DeleteRecord(c.Request.Context(), domainID, recordID); err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	c.Status(http.StatusNoContent)
}

// GetDDNSConfig returns the DDNS configuration for a domain.
func GetDDNSConfig(c *gin.Context) {
	domainID := cast.ToUint64(c.Param("id"))
	svc := dnsService.NewService()

	cfg, err := svc.GetDDNSConfig(c.Request.Context(), domainID)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	c.JSON(http.StatusOK, internalmcp.StatusTextsFor(internalmcp.IsReadOnlyServiceTokenRequest(c), toDDNSResponse(cfg)))
}

// ListDDNSConfig returns DDNS overview for all domains.
func ListDDNSConfig(c *gin.Context) {
	ctx := c.Request.Context()
	domains, err := dnsService.ListDDNSDomains(ctx)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	items := make([]ddnsDomainItem, 0, len(domains))
	for _, domain := range domains {
		cfg := domain.DDNSConfig
		if cfg == nil {
			cfg = &model.DDNSConfig{
				Enabled:                   false,
				IntervalSeconds:           dnsService.DefaultDDNSInterval(),
				IPVersion:                 dnsService.DDNSIPVersionIPv4IPv6,
				CleanupConflictingRecords: true,
				Targets:                   []model.DDNSRecordTarget{},
			}
		} else if cfg.IntervalSeconds <= 0 {
			cfg.IntervalSeconds = dnsService.DefaultDDNSInterval()
		}

		credName := ""
		credProvider := ""
		if domain.DnsCredential != nil {
			credName = domain.DnsCredential.Name
			credProvider = domain.DnsCredential.Provider
		}

		item := ddnsDomainItem{
			ID:                 domain.ID,
			Domain:             domain.Domain,
			CredentialName:     credName,
			CredentialProvider: credProvider,
			Config:             toDDNSResponse(cfg),
		}
		items = append(items, item)
	}

	c.JSON(http.StatusOK, internalmcp.StatusTextsFor(internalmcp.IsReadOnlyServiceTokenRequest(c), gin.H{
		"data": items,
	}))
}

// UpdateDDNSConfig updates DDNS settings for a domain and restarts its schedule.
func UpdateDDNSConfig(c *gin.Context) {
	domainID := cast.ToUint64(c.Param("id"))

	var payload ddnsConfigRequest
	if !cosy.BindAndValid(c, &payload) {
		return
	}

	if payload.Enabled && len(payload.RecordIDs) == 0 {
		cosy.ErrHandler(c, dnsService.ErrDDNSTargetRequired)
		return
	}

	svc := dnsService.NewService()
	result, err := svc.UpdateDDNSConfigWithDetails(c.Request.Context(), domainID, dnsService.DDNSUpdateInput{
		Enabled:                   payload.Enabled,
		IntervalSeconds:           payload.IntervalSeconds,
		IPVersion:                 payload.IPVersion,
		CleanupConflictingRecords: payload.CleanupConflictingRecords,
		RecordIDs:                 payload.RecordIDs,
	})
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	cfg := result.Config

	if cfg.Enabled {
		if err := cron.AddOrUpdateDDNSJob(domainID, cfg.IntervalSeconds); err != nil {
			cosy.ErrHandler(c, err)
			return
		}
	} else {
		if err := cron.RemoveDDNSJob(domainID); err != nil {
			cosy.ErrHandler(c, err)
			return
		}
	}

	resp := toDDNSResponse(cfg)
	for _, deleted := range result.DeletedRecords {
		resp.DeletedRecords = append(resp.DeletedRecords, ddnsRecordTarget{
			ID:   deleted.ID,
			Name: deleted.Name,
			Type: deleted.Type,
		})
	}

	c.JSON(http.StatusOK, resp)
}

// DeleteDDNSConfig removes DDNS settings for a domain and stops its schedule.
func DeleteDDNSConfig(c *gin.Context) {
	domainID := cast.ToUint64(c.Param("id"))

	svc := dnsService.NewService()
	if err := svc.DeleteDDNSConfig(c.Request.Context(), domainID); err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	if err := cron.RemoveDDNSJob(domainID); err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	c.Status(http.StatusNoContent)
}

func buildPagination(page, perPage int, total int64) model.Pagination {
	page = lo.If(page < 1, 1).Else(page)
	perPage = lo.If(perPage <= 0, 50).Else(perPage)

	totalPages := total / cast.ToInt64(perPage)
	if total%cast.ToInt64(perPage) != 0 {
		totalPages++
	}

	return model.Pagination{
		Total:       total,
		PerPage:     perPage,
		CurrentPage: page,
		TotalPages:  totalPages,
	}
}

func domainMutationHook(svc *dnsService.Service, isUpdate bool) func(ctx *cosy.Ctx[model.DnsDomain]) {
	return func(ctx *cosy.Ctx[model.DnsDomain]) {
		normalized, err := dnsService.NormalizeDomain(ctx.Model.Domain)
		if err != nil {
			ctx.AbortWithError(err)
			return
		}

		credential, err := dnsService.LoadCredential(ctx.Request.Context(), ctx.Model.DnsCredentialID)
		if err != nil {
			ctx.AbortWithError(err)
			return
		}

		excludeID := uint64(0)
		if isUpdate {
			if ctx.ID == 0 {
				ctx.ID = ctx.GetParamID()
			}
			excludeID = ctx.ID
		}

		if err := dnsService.EnsureDomainUnique(ctx.Request.Context(), normalized, credential.ID, excludeID); err != nil {
			ctx.AbortWithError(err)
			return
		}

		ctx.Model.Domain = normalized
		ctx.Model.Description = strings.TrimSpace(ctx.Model.Description)
		ctx.Model.DnsCredentialID = credential.ID
	}
}
