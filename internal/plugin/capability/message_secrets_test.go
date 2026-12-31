package capability

import (
	"errors"
	"net/url"
	"strings"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/cert/deploy"
	"github.com/0xJacky/Nginx-UI/internal/cert/dns"
	recorddns "github.com/0xJacky/Nginx-UI/internal/dns"
	"github.com/0xJacky/Nginx-UI/internal/plugin"
	"github.com/0xJacky/Nginx-UI/internal/plugin/jsonrpc"
	"github.com/0xJacky/Nginx-UI/internal/plugin/protocol"
	"github.com/0xJacky/Nginx-UI/internal/sitecheck"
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
