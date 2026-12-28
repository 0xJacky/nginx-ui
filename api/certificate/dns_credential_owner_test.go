package certificate

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/cert/dns"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/stretchr/testify/require"
)

func TestEditDnsCredentialOwner(t *testing.T) {
	registerSource(t,
		dns.ProviderInfo{Code: "owner-current", Name: "Current", PluginID: "com.example.current"},
		dns.ProviderInfo{Code: "owner-next", Name: "Next", PluginID: "com.example.next"},
		dns.ProviderInfo{Code: "owner-builtin", Name: "Builtin"},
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
