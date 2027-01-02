package middleware

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httputil"
	"strings"
	"testing"

	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newProxyTestResponse(body string) *http.Response {
	response := &http.Response{
		StatusCode:    http.StatusOK,
		Header:        make(http.Header),
		Body:          io.NopCloser(strings.NewReader(body)),
		ContentLength: int64(len(body)),
	}
	response.Header.Set("ETag", "stale-etag")
	return response
}

// newConfirmedChildResponse is a child response that confirms the child
// withheld its own secret files, as an up-to-date child does for a relayed
// read-only caller.
func newConfirmedChildResponse(body string) *http.Response {
	response := newProxyTestResponse(body)
	response.Header.Set(secretFilesWithheldHeader, "?1")
	return response
}

const proxyTestPrivateKey = "-----BEGIN PRIVATE KEY-----\\nMIGH\\n-----END PRIVATE KEY-----\\n"

var readOnlyProxyRedactionCases = []struct {
	name    string
	route   string
	body    string
	secrets []string
	keep    []string
}{
	{
		name:    "notifier list",
		route:   "/api/external_notifies",
		body:    `{"data":[{"id":1,"type":"telegram","config":{"bot_token":"notify-secret"}}],"pagination":{"total":1}}`,
		secrets: []string{"notify-secret"},
		keep:    []string{`"bot_token"`, `"telegram"`},
	},
	{
		name:    "notifier detail",
		route:   "/api/external_notifies/:id",
		body:    `{"id":1,"type":"telegram","config":{"bot_token":"notify-secret"}}`,
		secrets: []string{"notify-secret"},
		keep:    []string{`"bot_token"`},
	},
	{
		name:    "certificate list",
		route:   "/api/certs",
		body:    `{"data":[{"id":1,"challenge_config":{"credential_id":"7","disable_cname":true,"pin":"option-secret","list":[{"x":"option-secret"}]}},{"id":2,"challenge_config":null}]}`,
		secrets: []string{"option-secret"},
		keep:    []string{`"credential_id":"7"`, `"disable_cname":true`, `"pin"`, `"challenge_config":null`},
	},
	{
		name:    "certificate detail",
		route:   "/api/certs/:id",
		body:    `{"id":1,"challenge_config":{"credential_id":"7","disable_cname":true,"key":"` + proxyTestPrivateKey + `"}}`,
		secrets: []string{"PRIVATE KEY"},
		keep:    []string{`"credential_id":"7"`, `"disable_cname":true`, `"key"`},
	},
	{
		name:    "site navigation",
		route:   "/api/site_navigation",
		body:    `{"data":[{"id":1,"name":"example.com","health_check_config":{"path":"/health","headers":{"Authorization":"Bearer probe-secret"}}}]}`,
		secrets: []string{"probe-secret"},
		keep:    []string{`"Authorization"`, `"/health"`},
	},
	{
		name:    "site health check",
		route:   "/api/site_navigation/health_check/:id",
		body:    `{"id":1,"host":"example.com:443","health_check_config":{"headers":{"Authorization":"Bearer probe-secret"}}}`,
		secrets: []string{"probe-secret"},
		keep:    []string{`"Authorization"`, `"example.com:443"`},
	},
	{
		name:    "site health check request secrets",
		route:   "/api/site_navigation/health_check/:id",
		body:    `{"id":1,"host":"example.com:443","health_check_config":{"method":"POST","body":"{\"password\":\"body-secret\"}","target_url":"https://probe:url-secret@example.com/health?token=query-secret","click_url":"https://example.com/status?key=click-secret"}}`,
		secrets: []string{"body-secret", "url-secret", "query-secret", "click-secret"},
		keep:    []string{`"POST"`, "example.com/health", "example.com/status", `token=`, `key=`},
	},
	{
		name:  "monitor URL in the list",
		route: "/api/site_navigation",
		body: `{"data":[{"id":1,"external":true,"display_url":"https://status.example.com/up?token=url-secret","title":"https://status.example.com/up?token=url-secret","favicon_url":"https://status.example.com/icon?t=url-secret",` +
			`"error":"Get \"https://status.example.com/up?token=url-secret\": connection refused"},` +
			`{"id":2,"display_url":"https://example.com","title":"Example? = yes","error":"Get \"https://probe.example.com/?key=target-secret\": EOF",` +
			`"health_check_config":{"path":"/health?sig=path-secret","target_url":"https://probe.example.com/?key=target-secret"}}]}`,
		secrets: []string{"url-secret", "target-secret", "path-secret"},
		keep:    []string{"status.example.com/up?token=", "connection refused", `"https://example.com"`, `"Example? = yes"`, ": EOF", "/health?sig="},
	},
	{
		name:    "monitor URL",
		route:   "/api/site_navigation/health_check/:id",
		body:    `{"id":1,"external":true,"display_url":"https://status.example.com/up?token=url-secret","health_check_config":null}`,
		secrets: []string{"url-secret"},
		keep:    []string{"status.example.com/up?token="},
	},
	{
		name:  "notification list",
		route: "/api/notifications",
		body: `{"data":[{"id":1,"title":"Site Health Check Failed","details":{"site":"Status","target":"https://status.example.com/up?token=url-secret",` +
			`"error":"Get \"https://status.example.com/up?token=url-secret\": EOF"}},{"id":2,"title":"Other","details":null},{"id":3,"title":"Text","details":"plain"}]}`,
		secrets: []string{"url-secret"},
		keep:    []string{"status.example.com/up?token=", ": EOF", `"Status"`, `"plain"`},
	},
	{
		name:    "notification",
		route:   "/api/notifications/:id",
		body:    `{"id":1,"title":"Site Health Check Recovered","details":{"target":"https://status.example.com/up?token=url-secret","error":""}}`,
		secrets: []string{"url-secret"},
		keep:    []string{"status.example.com/up?token="},
	},
	{
		name:    "config history password file",
		route:   "/api/config_histories",
		body:    `{"data":[{"id":1,"name":".htpasswd","filepath":"/etc/nginx/auth/.htpasswd","content":"admin:htpasswd-secret"},{"id":2,"name":"signing.asc","filepath":"/etc/nginx/signing.asc","content":"-----BEGIN PGP PRIVATE KEY BLOCK-----\\npgp-secret"},{"id":3,"name":"nginx.conf","filepath":"/etc/nginx/nginx.conf","content":"events {}"}]}`,
		secrets: []string{"htpasswd-secret", "pgp-secret"},
		keep:    []string{"events {}"},
	},
	{
		name:    "certificate detail",
		route:   "/api/certs/:id",
		body:    `{"id":1,"name":"example","ssl_certificate":"` + proxyTestPrivateKey + `","ssl_certificate_key":"` + proxyTestPrivateKey + `","ssl_certificate_key_path":"/etc/nginx/ssl/example.key"}`,
		secrets: []string{"PRIVATE KEY"},
		keep:    []string{`"ssl_certificate_key_path"`},
	},
	{
		name:    "config history",
		route:   "/api/config_histories",
		body:    `{"data":[{"id":1,"name":"example.key","filepath":"/etc/nginx/ssl/example.key","content":"` + proxyTestPrivateKey + `"},{"id":2,"name":"nginx.conf","filepath":"/etc/nginx/nginx.conf","content":"events {}"}]}`,
		secrets: []string{"PRIVATE KEY"},
		keep:    []string{"events {}"},
	},
	{
		name:    "DNS domain list",
		route:   "/api/dns/domains",
		body:    `{"data":[{"id":1,"domain":"example.com","dns_credential":{"name":"DNS","config":{"configuration":{"credentials":{"TOKEN":"dns-secret"},"additional":{"SESSION":"dns-session-secret"}}}}}]}`,
		secrets: []string{"dns-secret", "dns-session-secret"},
		keep:    []string{`"TOKEN"`, `"example.com"`},
	},
	{
		name:    "DNS domain detail",
		route:   "/api/dns/domains/:id",
		body:    `{"id":1,"domain":"example.com","dns_credential":{"name":"DNS","config":{"configuration":{"credentials":{"TOKEN":"dns-secret"}}}}}`,
		secrets: []string{"dns-secret"},
		keep:    []string{`"TOKEN"`},
	},
}

func TestConfigureProxyResponseRedactsStoredSecretsForReadOnlyTokens(t *testing.T) {
	for _, tt := range readOnlyProxyRedactionCases {
		t.Run(tt.name, func(t *testing.T) {
			proxy := &httputil.ReverseProxy{}
			configureProxyResponse(proxy, 42, tt.route, true, true, nil)
			response := newConfirmedChildResponse(tt.body)

			require.NoError(t, proxy.ModifyResponse(response))
			body, err := io.ReadAll(response.Body)
			require.NoError(t, err)
			for _, secret := range tt.secrets {
				assert.NotContains(t, string(body), secret)
			}
			for _, kept := range tt.keep {
				assert.Contains(t, string(body), kept)
			}
			assert.Contains(t, string(body), settings.RedactedSensitiveValue)
			assert.Equal(t, int64(len(body)), response.ContentLength)
			assert.Equal(t, fmt.Sprint(len(body)), response.Header.Get("Content-Length"))
			assert.Empty(t, response.Header.Get("ETag"))
		})
	}
}

// serviceTokenProxyPlaceholderCases are relayed values hidden from every
// service token, api:write included: the form values of a plugin probe kind.
var serviceTokenProxyPlaceholderCases = []struct {
	name    string
	route   string
	body    string
	secrets []string
	keep    []string
}{
	{
		name:    "site health check plugin probe",
		route:   "/api/site_navigation/health_check/:id",
		body:    `{"id":1,"host":"example.com:443","probe_kind":"plugin:redis","probe_config":{"password":"probe-form-secret"},"health_check_config":{"headers":{"Authorization":"Bearer probe-secret"}}}`,
		secrets: []string{"probe-form-secret"},
		keep:    []string{`"password"`, `"plugin:redis"`},
	},
	{
		// Every released child leaves probe values out of the site list; the
		// controller hides them anyway rather than rely on the child.
		name:    "site navigation plugin probe",
		route:   "/api/site_navigation",
		body:    `{"data":[{"id":1,"name":"example.com","probe_kind":"plugin:redis","probe_config":{"password":"probe-form-secret"}}]}`,
		secrets: []string{"probe-form-secret"},
		keep:    []string{`"password"`, `"plugin:redis"`},
	},
}

// A relayed certificate whose private key shows up in a field the controller
// does not know is refused, and so is one it cannot read.
func TestConfigureProxyResponseRefusesUnexpectedCertificateAnswers(t *testing.T) {
	newProxy := func() *httputil.ReverseProxy {
		proxy := &httputil.ReverseProxy{}
		configureProxyResponse(proxy, 42, "/api/certs/:id", true, true, nil)
		return proxy
	}

	for _, body := range []string{
		`{"id":1,"bundle":"` + proxyTestPrivateKey + `"}`,
		`{"id":1,"resource":{"files":["` + proxyTestPrivateKey + `"]}}`,
	} {
		response := newProxyTestResponse(body)
		require.NoError(t, newProxy().ModifyResponse(response))
		relayed, err := io.ReadAll(response.Body)
		require.NoError(t, err)
		assert.Equal(t, http.StatusForbidden, response.StatusCode)
		assert.NotContains(t, string(relayed), "PRIVATE KEY")
		assert.Contains(t, string(relayed), "40019")
	}

	response := newProxyTestResponse(`{"id":1,"ssl_certificate":["` + proxyTestPrivateKey + `"]}`)
	require.ErrorIs(t, newProxy().ModifyResponse(response), errProxyRedactionShape)

	key := newProxyTestResponse(`{"id":1,"ssl_certificate_key":["key-text"]}`)
	require.NoError(t, newProxy().ModifyResponse(key))
	relayed, err := io.ReadAll(key.Body)
	require.NoError(t, err)
	assert.NotContains(t, string(relayed), "key-text")
}

func TestConfigureProxyResponseRedactsProbeConfigForEveryServiceToken(t *testing.T) {
	for _, tt := range serviceTokenProxyPlaceholderCases {
		for _, caller := range []struct {
			name     string
			readOnly bool
		}{
			{"api:read token", true},
			{"api:write token", false},
		} {
			t.Run(tt.name+"/"+caller.name, func(t *testing.T) {
				assert.True(t, proxyRequiresIdentityEncoding(tt.route, true, caller.readOnly))
				proxy := &httputil.ReverseProxy{}
				configureProxyResponse(proxy, 42, tt.route, true, caller.readOnly, nil)
				response := newConfirmedChildResponse(tt.body)

				require.NoError(t, proxy.ModifyResponse(response))
				body, err := io.ReadAll(response.Body)
				require.NoError(t, err)
				for _, secret := range tt.secrets {
					assert.NotContains(t, string(body), secret)
				}
				for _, kept := range tt.keep {
					assert.Contains(t, string(body), kept)
				}
				assert.Contains(t, string(body), settings.RedactedSensitiveValue)
				assert.Equal(t, int64(len(body)), response.ContentLength)
				if strings.Contains(tt.body, "Bearer probe-secret") {
					assert.Equal(t, !caller.readOnly, strings.Contains(string(body), "Bearer probe-secret"),
						"api:write keeps reading the header values, api:read does not")
				}
			})
		}

		t.Run(tt.name+"/interactive administrator", func(t *testing.T) {
			proxy := &httputil.ReverseProxy{}
			configureProxyResponse(proxy, 42, tt.route, false, false, nil)
			response := newProxyTestResponse(tt.body)

			require.NoError(t, proxy.ModifyResponse(response))
			body, err := io.ReadAll(response.Body)
			require.NoError(t, err)
			assert.JSONEq(t, tt.body, string(body))
		})
	}
}

func TestConfigureProxyResponseKeepsStoredSecretsForManagementCallers(t *testing.T) {
	for _, tt := range readOnlyProxyRedactionCases {
		for _, caller := range []struct {
			name           string
			isServiceToken bool
		}{
			{"api:write token", true},
			{"interactive administrator", false},
		} {
			t.Run(tt.name+"/"+caller.name, func(t *testing.T) {
				proxy := &httputil.ReverseProxy{}
				configureProxyResponse(proxy, 42, tt.route, caller.isServiceToken, false, nil)
				response := newProxyTestResponse(tt.body)

				require.NoError(t, proxy.ModifyResponse(response))
				body, err := io.ReadAll(response.Body)
				require.NoError(t, err)
				assert.JSONEq(t, tt.body, string(body))
			})
		}
	}
}

func TestConfigureProxyResponseRefusesPrivateKeyFilesForReadOnlyTokens(t *testing.T) {
	for _, tt := range []struct {
		name string
		body string
	}{
		{"key extension", `{"name":"example.key","filepath":"/etc/nginx/ssl/example.key","content":"not-pem"}`},
		{"log of a child that predates the rule for logs", `{"name":"access.log","filepath":"/etc/nginx/logs/access.log","content":"not-pem"}`},
		{"PEM private key content", `{"name":"bundle.pem","filepath":"/etc/nginx/ssl/bundle.pem","content":"` + proxyTestPrivateKey + `"}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			proxy := &httputil.ReverseProxy{}
			configureProxyResponse(proxy, 42, "/api/config", true, true, nil)
			response := newConfirmedChildResponse(tt.body)

			require.NoError(t, proxy.ModifyResponse(response))
			body, err := io.ReadAll(response.Body)
			require.NoError(t, err)
			assert.Equal(t, http.StatusForbidden, response.StatusCode)
			assert.NotContains(t, string(body), "PRIVATE KEY")
			assert.NotContains(t, string(body), "not-pem")
			var payload map[string]any
			require.NoError(t, json.Unmarshal(body, &payload))
			assert.Equal(t, "config", payload["scope"])
			assert.EqualValues(t, 40019, payload["code"])
			assert.Equal(t, int64(len(body)), response.ContentLength)
		})
	}

	proxy := &httputil.ReverseProxy{}
	configureProxyResponse(proxy, 42, "/api/config", true, true, nil)
	plain := `{"name":"nginx.conf","filepath":"/etc/nginx/nginx.conf","content":"events {}"}`
	response := newConfirmedChildResponse(plain)
	require.NoError(t, proxy.ModifyResponse(response))
	body, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, response.StatusCode)
	assert.JSONEq(t, plain, string(body))
}

func TestConfigureProxyDirectorRequestsIdentityEncodingForReadOnlyRedaction(t *testing.T) {
	for _, route := range []string{"/api/certs/:id", "/api/external_notifies"} {
		assert.True(t, proxyRequiresIdentityEncoding(route, true, true), route)
		assert.False(t, proxyRequiresIdentityEncoding(route, true, false), route)
	}
	assert.True(t, proxyRequiresIdentityEncoding("/api/config", true, true))
	assert.True(t, proxyRequiresIdentityEncoding("/api/config", true, false))
	assert.False(t, proxyRequiresIdentityEncoding("/api/config", false, false))
	assert.True(t, proxyRequiresIdentityEncoding("/api/acme_users", true, false))
	assert.False(t, proxyRequiresIdentityEncoding("/api/sites", true, true))
}

func TestConfigureProxyResponseFailsClosedOnInvalidReadOnlyPayload(t *testing.T) {
	proxy := &httputil.ReverseProxy{}
	configureProxyResponse(proxy, 42, "/api/certs/:id", true, true, nil)
	response := newProxyTestResponse("not-json")
	require.Error(t, proxy.ModifyResponse(response))
}
