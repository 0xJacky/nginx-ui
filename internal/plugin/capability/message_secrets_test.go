package capability

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/cert/deploy"
	"github.com/0xJacky/Nginx-UI/internal/cert/dns"
	recorddns "github.com/0xJacky/Nginx-UI/internal/dns"
	"github.com/0xJacky/Nginx-UI/internal/notification"
	"github.com/0xJacky/Nginx-UI/internal/plugin"
	"github.com/0xJacky/Nginx-UI/internal/plugin/jsonrpc"
	"github.com/0xJacky/Nginx-UI/internal/plugin/protocol"
	"github.com/0xJacky/Nginx-UI/internal/redact"
	"github.com/0xJacky/Nginx-UI/internal/sitecheck"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/stretchr/testify/require"
	"github.com/uozi-tech/cosy"
)

const (
	messageSecret = "s3cr3t+t0ken/part"
	// messageWebhook is not marked as a secret, but has a key in its path.
	messageWebhook = "https://hooks.example.com/services/T0k3nInPath42"
	redactedText   = "__NGINX_UI_REDACTED__"
)

// messageFeature is one call of a feature to its plugin.
type messageFeature struct {
	method string
	call   func(caller *fakeCaller) error
}

func messageFeatures(t *testing.T) map[string]messageFeature {
	t.Helper()
	schema := &protocol.ConfigurationSchema{Fields: []protocol.ConfigurationField{
		{Key: "region", DisplayName: "Region"},
		{Key: "hook", DisplayName: "Hook"},
		{Key: "token", DisplayName: "Token", Secret: true},
	}}
	config := map[string]string{"region": "eu", "hook": messageWebhook, "token": messageSecret}
	const id = "io.github.example.leaky"

	hostWith := func(caller *fakeCaller) *capabilityHost {
		host := newCapabilityHost()
		host.callers[id] = caller
		host.dataDirs = map[string]string{id: t.TempDir()}
		host.backends = []plugin.StorageBackendEntry{{PluginID: id, Backend: protocol.StorageBackend{Code: "x", Configuration: schema}}}
		host.targets = []plugin.DeployTargetEntry{{PluginID: id, Target: protocol.DeployTarget{Code: "x", Configuration: schema}}}
		host.sources = []plugin.BlocklistSourceEntry{{PluginID: id, Source: protocol.BlocklistSource{Code: "x", Configuration: schema}}}
		host.providers = []plugin.DiscoveryProviderEntry{{PluginID: id, Provider: protocol.DiscoveryProvider{Code: "x", Configuration: schema}}}
		host.kinds = []plugin.ProbeKindEntry{{PluginID: id, Kind: protocol.ProbeKind{Code: "x", Configuration: schema}}}
		for _, capability := range []string{
			protocol.CapabilityStorage, protocol.CapabilityCertDeploy, protocol.CapabilitySecurityBlocklist,
			protocol.CapabilityUpstreamDiscovery, protocol.CapabilityProbe, protocol.CapabilityDNSRecords, protocol.CapabilityDNS01,
		} {
			host.own(capability, "x", id)
		}
		return host
	}
	provider := protocol.DNS01Provider{Code: "x", Name: "X", Form: &protocol.DNS01ProviderForm{Fields: []protocol.DNS01ProviderField{
		{Key: "region", Group: protocol.DNS01FieldGroupSetting}, {Key: "hook", Group: protocol.DNS01FieldGroupSetting},
		{Key: "token", Group: protocol.DNS01FieldGroupCredential, Secret: true},
	}}}
	storage := func(call func(source *storageSource) error) func(*fakeCaller) error {
		return func(caller *fakeCaller) error { return call(&storageSource{host: hostWith(caller)}) }
	}

	return map[string]messageFeature{
		"storage validate": {protocol.MethodStorageValidate, storage(func(s *storageSource) error {
			return s.Validate(t.Context(), "plugin:x", config)
		})},
		"storage put": {protocol.MethodStoragePut, storage(func(s *storageSource) error {
			_, err := s.Put(t.Context(), "plugin:x", config, "a", "message_secrets_test.go")
			return err
		})},
		"storage get": {protocol.MethodStorageGet, storage(func(s *storageSource) error {
			_, err := s.Get(t.Context(), "plugin:x", config, "a", t.TempDir()+"/a")
			return err
		})},
		"storage list": {protocol.MethodStorageList, storage(func(s *storageSource) error {
			_, err := s.List(t.Context(), "plugin:x", config, "")
			return err
		})},
		"storage delete": {protocol.MethodStorageDelete, storage(func(s *storageSource) error {
			return s.Delete(t.Context(), "plugin:x", config, "a")
		})},
		"deploy validate": {protocol.MethodDeployValidate, func(caller *fakeCaller) error {
			return NewDeploySource(hostWith(caller)).Validate(t.Context(), "plugin:x", config, nil)
		}},
		"deploy push": {protocol.MethodDeployPush, func(caller *fakeCaller) error {
			_, err := NewDeploySource(hostWith(caller)).Push(t.Context(), "plugin:x", config, deploy.Certificate{}, false)
			return err
		}},
		"blocklist fetch": {protocol.MethodBlocklistFetch, func(caller *fakeCaller) error {
			_, err := NewBlocklistSource(hostWith(caller)).Fetch(t.Context(), "plugin:x", config)
			return err
		}},
		"discovery resolve": {protocol.MethodDiscoveryResolve, func(caller *fakeCaller) error {
			_, err := NewDiscoverySource(hostWith(caller)).Resolve(t.Context(), "plugin:x", config, "api")
			return err
		}},
		"probe check": {protocol.MethodProbeCheck, func(caller *fakeCaller) error {
			_, err := NewProbeSource(hostWith(caller)).Probe(t.Context(), "plugin:x", sitecheck.ProbeRequest{Config: config})
			return err
		}},
		"dns records list": {protocol.MethodDNSRecordsList, func(caller *fakeCaller) error {
			host := &recordHost{capabilityHost: hostWith(caller), providers: []plugin.DNS01ProviderEntry{{PluginID: id, Provider: provider}}}
			records, err := (&dnsRecordsSource{host: host}).NewProvider("x", &recorddns.Credential{PluginID: id, Values: config})
			require.NoError(t, err)
			_, err = records.ListRecords(t.Context(), "example.com", recorddns.RecordFilter{})
			return err
		}},
		"dns01 present": {protocol.MethodDNS01Present, func(caller *fakeCaller) error {
			host := &fakeHost{
				owner: id, providers: []DNS01ProviderEntry{{PluginID: id, Provider: provider}},
				manifests: map[string]*protocol.Manifest{id: {ID: id, DNS01: &protocol.ManifestDNS01{Providers: []protocol.DNS01Provider{provider}}}},
				callers:   map[string]*fakeCaller{id: caller},
			}
			challenges, _, release, err := NewDNS01Source(host).NewChallengeProvider(t.Context(), "x", dns.Configuration{Credentials: config}, nil)
			require.NoError(t, err)
			defer release()
			return challengeProviderOf(t, challenges).solve(t.Context(), protocol.MethodDNS01Present, "example.com", "token", "key")
		}},
	}
}

// Every way to print an error that a caller has.
func errorTexts(err error) string {
	texts := []string{err.Error()}
	if coded, ok := errors.AsType[*cosy.Error](err); ok {
		texts = append(texts, coded.Message)
		texts = append(texts, coded.Params...)
	}
	if rpc, ok := jsonrpc.AsProtocolError(err); ok {
		texts = append(texts, rpc.Message)
		if data, isMap := rpc.Data.(map[string]any); isMap {
			for _, value := range data {
				text, _ := value.(string)
				texts = append(texts, text)
			}
		}
	}
	return strings.Join(texts, "\n")
}

func requireNoSecret(t *testing.T, text string) {
	t.Helper()
	for _, secret := range []string{messageSecret, url.QueryEscape(messageSecret), "T0k3nInPath42"} {
		require.NotContains(t, text, secret)
	}
}

// The message of a plugin is stored, logged and shown, also to people who
// cannot read the configuration.
func TestPluginErrorsHoldNoSecrets(t *testing.T) {
	const message = "POST " + messageWebhook + ": 403 for key " + messageSecret + " (retry later)"
	for name, feature := range messageFeatures(t) {
		t.Run(name, func(t *testing.T) {
			caller := newFakeCaller()
			for code, data := range map[int]any{
				protocol.CodeInternalError: nil,
				protocol.CodeInvalidConfig: map[string]any{"field": "token"},
			} {
				caller.errs[feature.method] = &protocol.Error{Code: code, Message: message, Data: data}
				err := feature.call(caller)
				if code == protocol.CodeInternalError && strings.HasSuffix(name, "validate") {
					require.NoError(t, err, "a plugin that fails has no opinion")
					continue
				}
				require.Error(t, err)
				texts := errorTexts(err)
				requireNoSecret(t, texts)
				for _, useful := range []string{"POST https://hooks.example.com", "403 for key " + redactedText + " (retry later)"} {
					require.Contains(t, texts, useful)
				}
				if code == protocol.CodeInvalidConfig && !strings.HasPrefix(name, "dns") {
					require.Contains(t, texts, "token", "the field stays named")
				}
			}
		})
	}
}

// A plugin can repeat a credential in the text of a result as well.
func TestPluginResultMessagesHoldNoSecrets(t *testing.T) {
	const wrapped = "-----BEGIN EC PRIVATE KEY-----\nAAAABBBBCCCC\nDDDD\n-----END EC PRIVATE KEY-----"
	config := map[string]string{"zone_id": "zone_123", "api_token": messageSecret, "port": "8443"}

	caller := newFakeCaller()
	caller.results[protocol.MethodDeployPush] = protocol.DeployPushResult{
		Message: "bound to zone_123 on port 8443 with " + messageSecret + " and " + wrapped + " (HTTP 200)",
	}
	message, err := NewDeploySource(deployHost(caller)).Push(t.Context(), "plugin:mycdn", config, deploy.Certificate{}, false)
	require.NoError(t, err)
	require.Equal(t, "bound to zone_123 on port "+redactedText+" with "+redactedText+" and "+redactedText+" (HTTP 200)",
		message, "a value the form does not declare can be a secret")

	caller.results[protocol.MethodDeployPush] = protocol.DeployPushResult{Message: `rejected {"key":"-----BEGIN PRIVATE KEY-----\nAAAA`}
	message, err = NewDeploySource(deployHost(caller)).Push(t.Context(), "plugin:mycdn", config, deploy.Certificate{}, false)
	require.NoError(t, err)
	require.Equal(t, `rejected {"key":"`+redactedText, message)

	caller.results[protocol.MethodProbeCheck] = protocol.ProbeCheckResult{Status: protocol.ProbeStatusDown, Message: "login " + messageSecret + " refused on port 22"}
	outcome, err := NewProbeSource(probeHost(caller)).Probe(t.Context(), "plugin:tcp-banner", sitecheck.ProbeRequest{
		Config: map[string]string{"port": "22", "password": messageSecret},
	})
	require.NoError(t, err)
	require.Equal(t, "login "+redactedText+" refused on port 22", outcome.Message)
}

// The name of a field that no form has can be anything.
func TestPluginErrorFieldIsNoSecret(t *testing.T) {
	caller := newFakeCaller()
	for field, want := range map[string]string{"zone_id": "zone_id", "extra": "extra", messageSecret: redactedText} {
		caller.errs[protocol.MethodDeployPush] = &protocol.Error{
			Code: protocol.CodeInvalidConfig, Message: "is wrong", Data: map[string]any{"field": field, "hint": messageSecret},
		}
		_, err := NewDeploySource(deployHost(caller)).Push(t.Context(), "plugin:mycdn",
			map[string]string{"api_token": messageSecret}, deploy.Certificate{}, false)
		coded, ok := errors.AsType[*cosy.Error](err)
		require.True(t, ok)
		require.Equal(t, []string{want, "is wrong"}, coded.Params)
	}
}

// The values a manifest sets for a way to sign in are public.
func TestCredentialRedactorKeepsPublicValues(t *testing.T) {
	form := &protocol.DNS01ProviderForm{
		Fields:  []protocol.DNS01ProviderField{{Key: "TOKEN", Secret: true}, {Key: "TTL"}},
		Methods: []protocol.DNS01ProviderMethod{{Name: "Role", Values: map[string]string{"MODE": "instance-role"}}},
	}
	redactor := credentialRedactor(form, map[string]string{"TOKEN": messageSecret, "TTL": "120", "MODE": "instance-role"})
	require.Equal(t, "instance-role: ttl 120 with "+redactedText, redactor.text(nil, "instance-role: ttl 120 with "+messageSecret))
}

// settingsCaller answers like the caller of a real plugin: its errors hold no
// secret of the call or of the settings.
type settingsCaller struct {
	*fakeCaller
	settings redact.Secrets
}

func (c settingsCaller) SettingsSecrets() redact.Secrets { return c.settings }

func (c settingsCaller) Call(ctx context.Context, method string, params, result any) error {
	err := c.fakeCaller.Call(ctx, method, params, result)
	if perr, ok := jsonrpc.AsProtocolError(err); ok {
		return &protocol.Error{Code: perr.Code, Message: redact.Join(c.settings, redact.FromContext(ctx)).Cut(perr.Message, "")}
	}
	return err
}

// A credential can start with a secret of the plugin settings.
func TestOverlappingSecretsAreCutTogether(t *testing.T) {
	const short, long = "abcd1234", "abcd1234-prod-9f8e7d6c"
	settings := redact.OfConfig([]redact.Field{{Key: "key", Secret: true}}, map[string]string{"key": short})
	fake := newFakeCaller()
	caller := settingsCaller{fakeCaller: fake, settings: settings}
	const want = "401 for " + redactedText + " and " + redactedText
	fake.errs[protocol.MethodDeployPush] = &protocol.Error{Code: 1, Message: "401 for " + long + " and " + short}
	fake.errs[protocol.MethodNotifySend] = fake.errs[protocol.MethodDeployPush]

	host := deployHost(nil)
	host.handlers[deployPluginID] = caller
	push := func() (string, error) {
		return NewDeploySource(host).Push(t.Context(), "plugin:mycdn", map[string]string{"api_token": long}, deploy.Certificate{}, false)
	}
	_, err := push()
	require.EqualError(t, err, "plugin rpc error: "+want)
	delete(fake.errs, protocol.MethodDeployPush)
	fake.results[protocol.MethodDeployPush] = protocol.DeployPushResult{Message: "401 for " + long + " and " + short}
	message, err := push()
	require.NoError(t, err)
	require.Equal(t, want, message)

	host.channels = []plugin.NotifyChannelEntry{{PluginID: deployPluginID, Channel: protocol.NotifyChannel{
		Code: "sms", Configuration: &protocol.ConfigurationSchema{Fields: []protocol.ConfigurationField{{Key: "token", Secret: true}}},
	}}}
	host.own(protocol.CapabilityNotify, "sms", deployPluginID)
	source := &notifySource{host: host}
	err = source.send(t.Context(), "sms", &model.ExternalNotify{Config: map[string]string{"token": long}},
		&notification.ExternalMessage{Notification: &model.Notification{}})
	require.EqualError(t, err, "plugin rpc error: "+want)
}

func TestMCPErrorResultHoldsNoSecret(t *testing.T) {
	secrets := redact.OfConfig([]redact.Field{{Key: "key", Secret: true}}, map[string]string{"key": messageSecret})
	fake := newFakeCaller()
	host := newCapabilityHost()
	host.handlers["x"] = settingsCaller{fakeCaller: fake, settings: secrets}
	handler := (&MCPBridge{host: host}).handler("x", "tool")
	for isError, want := range map[bool]string{true: "401 for " + redactedText, false: "401 for " + messageSecret} {
		fake.results[protocol.MethodMCPCall] = protocol.MCPCallResult{IsError: isError, Content: []protocol.MCPContent{{Type: protocol.MCPContentTypeText, Text: "401 for " + messageSecret}}}
		result, err := handler(t.Context(), mcp.CallToolRequest{})
		require.NoError(t, err)
		require.Equal(t, want, result.Content[0].(mcp.TextContent).Text)
	}
}
