package certificate

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/cert/dns"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/stretchr/testify/require"
)

func TestEditDnsCredentialOwner(t *testing.T) {
	form := &dns.Form{Fields: []dns.FormField{{Key: "TOKEN", Group: dns.FieldGroupCredential, Secret: true}}}
	registerSource(t,
		dns.ProviderInfo{Code: "owner-current", Name: "Current", PluginID: "com.example.current", Form: form},
		dns.ProviderInfo{Code: "owner-next", Name: "Next", PluginID: "com.example.next", Form: form},
		dns.ProviderInfo{Code: "owner-builtin", Name: "Builtin", Form: form},
	)
	router, session := newDnsCredentialRecoverRouter(t)
	db, err := model.UseDB().DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	credential := &model.DnsCredential{
		Name: "account", Provider: "Current", ProviderCode: "owner-current",
		Config: &dns.Config{
			Name: "Current", Code: "owner-current", PluginID: "com.example.previous",
			Configuration: &dns.Configuration{Credentials: map[string]string{"TOKEN": "secret"}},
		},
	}
	require.NoError(t, model.UseDB().Create(credential).Error)
	path := dnsCredentialPath(credential.ID)

	edit := func(code, confirmation string, expectedStatus int) {
		t.Helper()
		body := fmt.Sprintf(`{"name":"account","provider":"Vendor","provider_code":%q,"configuration":{"credentials":{"TOKEN":"secret"}}%s}`, code, confirmation)
		response := dnsCredentialRequest(router, http.MethodPost, path, body, session)
		require.Equal(t, expectedStatus, response.Code, response.Body.String())
	}
	owner := func(expected string) {
		t.Helper()
		stored, err := query.DnsCredential.FirstByID(credential.ID)
		require.NoError(t, err)
		require.Equal(t, expected, stored.Config.PluginID)
		require.Equal(t, "secret", stored.Config.Configuration.Credentials["TOKEN"])
	}

	edit("owner-current", "", http.StatusOK)
	owner("com.example.previous")
	edit("owner-current", `,"confirmed_plugin_id":"com.example.stale"`, http.StatusConflict)
	owner("com.example.previous")
	edit("owner-current", `,"confirmed_plugin_id":"com.example.current"`, http.StatusOK)
	owner("com.example.current")
	edit("owner-missing", "", http.StatusConflict)
	owner("com.example.current")
	edit("owner-next", "", http.StatusOK)
	owner("com.example.next")
	edit("owner-builtin", "", http.StatusOK)
	owner("")
}

func readDnsCredential(t *testing.T, id uint64) *dns.Config {
	t.Helper()
	stored, err := query.DnsCredential.FirstByID(id)
	require.NoError(t, err)
	return stored.Config
}

func createDnsCredentialViaAPI(t *testing.T, router http.Handler, session, body string) uint64 {
	t.Helper()
	response := dnsCredentialRequest(router, http.MethodPost, "/api/dns_credentials", body, session)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var created struct {
		ID uint64 `json:"id"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &created))
	return created.ID
}

func switchTestProviders() []dns.ProviderInfo {
	return []dns.ProviderInfo{
		{Code: "switch-old", Name: "Old", PluginID: "com.example.old", Form: &dns.Form{Fields: []dns.FormField{
			{Key: "OLD_TOKEN", Group: dns.FieldGroupCredential, Secret: true},
			{Key: "OLD_TTL", Group: dns.FieldGroupSetting},
		}}},
		{Code: "switch-new", Name: "New", PluginID: "com.example.new", Form: &dns.Form{
			Fields: []dns.FormField{
				{Key: "NEW_TOKEN", Group: dns.FieldGroupCredential, Secret: true},
				{Key: "NEW_TTL", Group: dns.FieldGroupSetting},
			},
			Methods: []dns.FormMethod{
				{Name: "Token", Fields: []string{"NEW_TOKEN"}},
				{Name: "Role", Values: map[string]string{"NEW_AUTH_MODE": "role"}},
			},
		}},
	}
}

func TestEditDnsCredentialProviderSwitchKeepsOnlyTheNewProvidersValues(t *testing.T) {
	registerSource(t, switchTestProviders()...)
	router, session := newDnsCredentialRecoverRouter(t)
	id := createDnsCredentialViaAPI(t, router, session, `{"name":"account","provider":"Old","provider_code":"switch-old",
		"configuration":{"credentials":{"OLD_TOKEN":"old-secret"},"additional":{"OLD_TTL":"60"}}}`)

	response := dnsCredentialRequest(router, http.MethodPost, dnsCredentialPath(id), `{"name":"account","provider":"New","provider_code":"switch-new",
		"configuration":{"credentials":{"OLD_TOKEN":"old-secret","NEW_TOKEN":"new-secret","NEW_AUTH_MODE":"role"},"additional":{"OLD_TTL":"60","NEW_TTL":"120"}}}`, session)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	require.NotContains(t, response.Body.String(), "old-secret")

	stored := readDnsCredential(t, id)
	require.Equal(t, "com.example.new", stored.PluginID)
	require.Equal(t, map[string]string{"NEW_TOKEN": "new-secret", "NEW_AUTH_MODE": "role"}, stored.Configuration.Credentials)
	require.Equal(t, map[string]string{"NEW_TTL": "120"}, stored.Configuration.Additional)
}

// A provider without a form names no values of its own, so only what the
// previous provider had stored can be told apart.
func TestEditDnsCredentialProviderSwitchWithoutForm(t *testing.T) {
	registerSource(t, append(switchTestProviders(), dns.ProviderInfo{Code: "switch-formless", Name: "Formless"})...)
	router, session := newDnsCredentialRecoverRouter(t)
	id := createDnsCredentialViaAPI(t, router, session, `{"name":"account","provider":"Old","provider_code":"switch-old",
		"configuration":{"credentials":{"OLD_TOKEN":"old-secret"}}}`)

	response := dnsCredentialRequest(router, http.MethodPost, dnsCredentialPath(id), `{"name":"account","provider":"Formless","provider_code":"switch-formless",
		"configuration":{"credentials":{"OLD_TOKEN":"old-secret","TOKEN":"typed"}}}`, session)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	require.Equal(t, map[string]string{"TOKEN": "typed"}, readDnsCredential(t, id).Configuration.Credentials)
}

// Values the form does not name survive every edit that stays with the
// provider, however the request or the stored row spells it.
func TestEditDnsCredentialWithoutProviderSwitchKeepsValues(t *testing.T) {
	registerSource(t, switchTestProviders()...)
	router, session := newDnsCredentialRecoverRouter(t)

	for name, test := range map[string]struct {
		row  model.DnsCredential
		body string
	}{
		"renamed provider": {
			row:  model.DnsCredential{Provider: "Former name", ProviderCode: "switch-old", Config: &dns.Config{Code: "switch-old"}},
			body: `"provider":"Old","provider_code":"switch-old"`,
		},
		"code in another case": {
			row:  model.DnsCredential{Provider: "Old", ProviderCode: "Switch-Old", Config: &dns.Config{Code: "Switch-Old"}},
			body: `"provider":"Old","provider_code":" SWITCH-OLD "`,
		},
		"code only in the configuration": {
			row:  model.DnsCredential{Provider: "Old", Config: &dns.Config{Code: "switch-old"}},
			body: `"provider":"Old","code":"switch-old"`,
		},
		"column backfilled from the name": {
			row:  model.DnsCredential{Provider: "Old", ProviderCode: "old", Config: &dns.Config{Code: "switch-old"}},
			body: `"provider":"Old","provider_code":"switch-old"`,
		},
		"code resolved from the provider": {
			row:  model.DnsCredential{Provider: "switch-old", Config: &dns.Config{}},
			body: `"provider":"switch-old"`,
		},
		"row that only has the display name": {
			row:  model.DnsCredential{Provider: "Old", Config: &dns.Config{}},
			body: `"provider":"Old","provider_code":"switch-old"`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			row := test.row
			row.Name = "account"
			row.Config.Configuration = &dns.Configuration{Credentials: map[string]string{"OLD_TOKEN": "secret", "UNLISTED": "kept"}}
			require.NoError(t, model.UseDB().Create(&row).Error)

			response := dnsCredentialRequest(router, http.MethodPost, dnsCredentialPath(row.ID), `{"name":"renamed",`+test.body+`,
				"configuration":{"credentials":{"OLD_TOKEN":"secret","UNLISTED":"kept"},"additional":{"SHARED":"1"}}}`, session)
			require.Equal(t, http.StatusOK, response.Code, response.Body.String())
			stored := readDnsCredential(t, row.ID)
			require.Equal(t, map[string]string{"OLD_TOKEN": "secret", "UNLISTED": "kept"}, stored.Configuration.Credentials)
			require.Equal(t, map[string]string{"SHARED": "1"}, stored.Configuration.Additional)
			// Such a row stays as the older version left it.
			require.Empty(t, stored.PluginID)
			require.False(t, stored.OwnerRecorded)
		})
	}
}

func TestEditDnsCredentialOwnerChangeKeepsWhatTheOwnerDeclares(t *testing.T) {
	registerSource(t, dns.ProviderInfo{Code: "handover", Name: "Vendor", PluginID: "com.example.current", Form: &dns.Form{
		Fields: []dns.FormField{{Key: "TOKEN", Group: dns.FieldGroupCredential}},
	}})
	router, session := newDnsCredentialRecoverRouter(t)

	for name, test := range map[string]struct {
		pluginID string
		recorded bool
		kept     map[string]string
	}{
		"from another plugin":        {pluginID: "com.example.previous", recorded: true, kept: map[string]string{"TOKEN": "secret"}},
		"from the built-in provider": {recorded: true, kept: map[string]string{"TOKEN": "secret"}},
		"from an older version":      {kept: map[string]string{"TOKEN": "secret", "EXTRA": "1"}},
	} {
		t.Run(name, func(t *testing.T) {
			row := model.DnsCredential{Name: "account", Provider: "Vendor", ProviderCode: "handover", Config: &dns.Config{
				Code: "handover", PluginID: test.pluginID, OwnerRecorded: test.recorded,
				Configuration: &dns.Configuration{Credentials: map[string]string{"TOKEN": "secret", "EXTRA": "1"}},
			}}
			require.NoError(t, model.UseDB().Create(&row).Error)
			response := dnsCredentialRequest(router, http.MethodPost, dnsCredentialPath(row.ID), `{"name":"account","provider":"Vendor","provider_code":"handover",
				"confirmed_plugin_id":"com.example.current","configuration":{"credentials":{"TOKEN":"secret","EXTRA":"1"}}}`, session)
			require.Equal(t, http.StatusOK, response.Code, response.Body.String())
			stored := readDnsCredential(t, row.ID)
			require.Equal(t, "com.example.current", stored.PluginID)
			require.True(t, stored.OwnerRecorded)
			require.Equal(t, test.kept, stored.Configuration.Credentials)
		})
	}
}

// The built-in record management keeps using a credential confirmed for a
// plugin, so the values it declares stay although the plugin does not name them.
func TestEditDnsCredentialHandoverKeepsBuiltinValues(t *testing.T) {
	registerSource(t, dns.ProviderInfo{Code: "azuredns", Name: "Azure DNS", PluginID: "com.example.azure", Form: &dns.Form{
		Fields: []dns.FormField{{Key: "AZURE_CLIENT_ID", Group: dns.FieldGroupCredential}},
	}})
	router, session := newDnsCredentialRecoverRouter(t)
	row := model.DnsCredential{Name: "account", Provider: "Azure DNS", ProviderCode: "azuredns", Config: &dns.Config{Code: "azuredns", OwnerRecorded: true}}
	require.NoError(t, model.UseDB().Create(&row).Error)

	response := dnsCredentialRequest(router, http.MethodPost, dnsCredentialPath(row.ID), `{"name":"account","provider":"Azure DNS","provider_code":"azuredns",
		"confirmed_plugin_id":"com.example.azure","configuration":{"credentials":{"AZURE_CLIENT_ID":"id","OTHER":"1"},"additional":{"AZURE_AUTH_METHOD":"msi"}}}`, session)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	stored := readDnsCredential(t, row.ID)
	require.Equal(t, "com.example.azure", stored.PluginID)
	require.Equal(t, map[string]string{"AZURE_CLIENT_ID": "id"}, stored.Configuration.Credentials)
	require.Equal(t, map[string]string{"AZURE_AUTH_METHOD": "msi"}, stored.Configuration.Additional)
}

// A row that names no provider at all is not saved for the requested one.
func TestEditDnsCredentialWithoutStoredProvider(t *testing.T) {
	registerSource(t, switchTestProviders()...)
	router, session := newDnsCredentialRecoverRouter(t)
	row := model.DnsCredential{Name: "account"}
	require.NoError(t, model.UseDB().Create(&row).Error)

	response := dnsCredentialRequest(router, http.MethodPost, dnsCredentialPath(row.ID), `{"name":"account","provider_code":"switch-missing"}`, session)
	require.Equal(t, http.StatusConflict, response.Code, response.Body.String())
	response = dnsCredentialRequest(router, http.MethodPost, dnsCredentialPath(row.ID), `{"name":"account","provider":"New","provider_code":"switch-new"}`, session)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	require.Equal(t, "com.example.new", readDnsCredential(t, row.ID).PluginID)
}

func TestDnsCredentialRecordsItsOwner(t *testing.T) {
	registerSource(t,
		dns.ProviderInfo{Code: "record-plugin", Name: "Plugin", PluginID: "com.example.plugin"},
		dns.ProviderInfo{Code: "record-builtin", Name: "Builtin"},
	)
	router, session := newDnsCredentialRecoverRouter(t)
	create := func(code string) uint64 {
		// The client cannot choose the owner or leave it open.
		return createDnsCredentialViaAPI(t, router, session, fmt.Sprintf(`{"name":"account","provider":"Vendor","provider_code":%q,
			"plugin_id":"com.example.chosen","owner_recorded":false}`, code))
	}

	for code, pluginID := range map[string]string{
		"record-plugin":  "com.example.plugin",
		"record-builtin": "",
		"record-unknown": "",
	} {
		stored := readDnsCredential(t, create(code))
		require.Equal(t, pluginID, stored.PluginID, code)
		require.True(t, stored.OwnerRecorded, code)
	}

	id := create("record-builtin")
	edit := func(confirmation string) {
		t.Helper()
		response := dnsCredentialRequest(router, http.MethodPost, dnsCredentialPath(id), `{"name":"account","provider":"Vendor","provider_code":"record-builtin","owner_recorded":false`+confirmation+`}`, session)
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	}
	edit("")
	require.True(t, readDnsCredential(t, id).OwnerRecorded)

	// A row of an older version stays open until its owner is confirmed.
	legacy := readDnsCredential(t, id)
	legacy.OwnerRecorded = false
	require.NoError(t, model.UseDB().Model(&model.DnsCredential{Model: model.Model{ID: id}}).Updates(&model.DnsCredential{Config: legacy}).Error)
	edit("")
	require.False(t, readDnsCredential(t, id).OwnerRecorded)
	edit(`,"confirmed_plugin_id":""`)
	require.True(t, readDnsCredential(t, id).OwnerRecorded)
	require.Empty(t, readDnsCredential(t, id).PluginID)
}
