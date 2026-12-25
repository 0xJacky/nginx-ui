package certificate

import (
	"net/http"
	"strings"

	"github.com/0xJacky/Nginx-UI/api"
	"github.com/0xJacky/Nginx-UI/internal/cert/dns"
	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/gin-gonic/gin"
	"github.com/spf13/cast"
	"github.com/uozi-tech/cosy"
)

type redactedDnsCredential struct {
	model.Model
	Name         string `json:"name"`
	Provider     string `json:"provider"`
	ProviderCode string `json:"provider_code"`
}

func redactDnsCredential(credential *model.DnsCredential) redactedDnsCredential {
	return redactedDnsCredential{
		Model:        credential.Model,
		Name:         credential.Name,
		Provider:     credential.Provider,
		ProviderCode: credential.ProviderCode,
	}
}

func GetDnsCredential(c *gin.Context) {
	id := cast.ToUint64(c.Param("id"))

	d := query.DnsCredential

	dnsCredential, err := d.FirstByID(id)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	if internalmcp.IsServiceTokenRequest(c) {
		c.JSON(http.StatusOK, redactDnsCredential(dnsCredential))
		return
	}
	type apiDnsCredential struct {
		model.Model
		Name         string `json:"name"`
		Provider     string `json:"provider"`
		ProviderCode string `json:"provider_code"`
		dns.Config
	}
	c.JSON(http.StatusOK, apiDnsCredential{
		Model:        dnsCredential.Model,
		Name:         dnsCredential.Name,
		Provider:     dnsCredential.Provider,
		ProviderCode: dnsCredential.ProviderCode,
		Config:       *dnsCredential.Config,
	})
}

func GetDnsCredentialList(c *gin.Context) {
	core := cosy.Core[model.DnsCredential](c).
		AllowTrash().
		SetEqual("provider_code").
		SetEqual("provider").
		SetFussy("name")
	if internalmcp.IsServiceTokenRequest(c) {
		core.SetTransformer(redactDnsCredential)
	}
	api.SortableColumns(core, "name", "provider_code", "created_at", "updated_at").PagingList()
}

type DnsCredentialManageJson struct {
	Name              string  `json:"name" binding:"required"`
	Provider          string  `json:"provider"`
	ProviderCode      string  `json:"provider_code"`
	ConfirmedPluginID *string `json:"confirmed_plugin_id"`
	dns.Config
}

func AddDnsCredential(c *gin.Context) {
	var json DnsCredentialManageJson
	if !cosy.BindAndValid(c, &json) {
		return
	}

	providerCode := resolveProviderCode(json)
	json.Config.Code = providerCode
	json.Config.Name = json.Provider
	json.Config.PluginID = ""
	if provider, ok := dns.GetProvider(providerCode); ok {
		json.Config.PluginID = provider.PluginID
	}
	dnsCredential := model.DnsCredential{
		Name:         json.Name,
		Config:       &json.Config,
		Provider:     json.Provider,
		ProviderCode: providerCode,
	}

	d := query.DnsCredential

	err := d.Create(&dnsCredential)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	c.JSON(http.StatusOK, dnsCredential)
}

func EditDnsCredential(c *gin.Context) {
	id := cast.ToUint64(c.Param("id"))

	var json DnsCredentialManageJson
	if !cosy.BindAndValid(c, &json) {
		return
	}

	d := query.DnsCredential

	dnsCredential, err := d.FirstByID(id)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	json.Config.Name = json.Provider
	json.Config.Code = resolveProviderCode(json)
	oldCode := normalizeProviderCode(dnsCredential.ProviderCode)
	if oldCode == "" && dnsCredential.Config != nil {
		oldCode = normalizeProviderCode(dnsCredential.Config.Code)
	}
	json.Config.PluginID = ""
	if dnsCredential.Config != nil {
		json.Config.PluginID = dnsCredential.Config.PluginID
	}
	if json.Config.Code != oldCode || json.ConfirmedPluginID != nil {
		provider, ok := dns.GetProvider(json.Config.Code)
		if !ok {
			c.JSON(http.StatusConflict, gin.H{"message": "DNS provider is no longer available"})
			return
		}
		if json.ConfirmedPluginID != nil && *json.ConfirmedPluginID != provider.PluginID {
			c.JSON(http.StatusConflict, gin.H{"message": "DNS provider ownership changed; review and confirm again"})
			return
		}
		json.Config.PluginID = provider.PluginID
	}
	_, err = d.Where(d.ID.Eq(dnsCredential.ID)).Updates(&model.DnsCredential{
		Name:         json.Name,
		Config:       &json.Config,
		Provider:     json.Provider,
		ProviderCode: json.Config.Code,
	})

	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	GetDnsCredential(c)
}

func DeleteDnsCredential(c *gin.Context) {
	cosy.Core[model.DnsCredential](c).AllowPermanentDelete().Destroy()
}

// RecoverDnsCredential restores a credential from the trash. Deleting one
// leaves the certificates and DNS domains that reference it untouched, so
// recovering it makes those references resolve again.
func RecoverDnsCredential(c *gin.Context) {
	cosy.Core[model.DnsCredential](c).Recover()
}

func resolveProviderCode(payload DnsCredentialManageJson) string {
	if trimmed := normalizeProviderCode(payload.ProviderCode); trimmed != "" {
		return trimmed
	}
	if trimmed := normalizeProviderCode(payload.Code); trimmed != "" {
		return trimmed
	}
	return normalizeProviderCode(payload.Provider)
}

func normalizeProviderCode(value string) string {
	return strings.TrimSpace(strings.ToLower(value))
}
