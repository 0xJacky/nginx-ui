package capability

import (
	"context"
	"maps"

	certdns "github.com/0xJacky/Nginx-UI/internal/cert/dns"
	recorddns "github.com/0xJacky/Nginx-UI/internal/dns"
	"github.com/0xJacky/Nginx-UI/internal/plugin"
	"github.com/0xJacky/Nginx-UI/internal/plugin/jsonrpc"
	"github.com/0xJacky/Nginx-UI/internal/plugin/protocol"
	"github.com/go-acme/lego/v5/challenge"
	"github.com/go-acme/lego/v5/challenge/dns01"
)

type DNSRecordsHost interface {
	OwnerOf(capability, code string) (string, bool)
	Acquire(context.Context, string) (jsonrpc.Caller, func(), error)
	DNSRecordProviders() []plugin.DNS01ProviderEntry
}

func RegisterDNSRecords(host DNSRecordsHost) {
	source := &dnsRecordsSource{host: host}
	certdns.RegisterSource(source)
	recorddns.RegisterSource(source)
}

type dnsRecordsSource struct {
	host DNSRecordsHost
}

func (s *dnsRecordsSource) owns(pluginID, code string) bool {
	if recorddns.HasBuiltinProvider(code) {
		return false
	}
	owner, ok := s.host.OwnerOf(protocol.CapabilityDNSRecords, code)
	if !ok || owner != pluginID {
		return false
	}
	if owner, ok := s.host.OwnerOf(protocol.CapabilityDNS01, code); ok && owner != pluginID {
		return false
	}
	return true
}

func (s *dnsRecordsSource) Providers() []certdns.ProviderInfo {
	var providers []certdns.ProviderInfo
	for _, entry := range s.host.DNSRecordProviders() {
		if !s.owns(entry.PluginID, entry.Provider.Code) {
			continue
		}
		providers = append(providers, certdns.ProviderInfo{
			Name: entry.Provider.Name, Code: entry.Provider.Code,
			Links: toLinks(entry.Provider.Links), Form: toForm(entry.Provider.Form),
			PluginID: entry.PluginID, RecordManagement: true,
		})
	}
	return providers
}

func (s *dnsRecordsSource) NewChallengeProvider(context.Context, string, certdns.Configuration, map[string]any) (challenge.Provider, []dns01.ChallengeOption, func(), error) {
	return nil, nil, func() {}, certdns.ErrProviderNotFound
}

func (s *dnsRecordsSource) NewProvider(code string, credential *recorddns.Credential) (recorddns.Provider, error) {
	owner, ok := s.host.OwnerOf(protocol.CapabilityDNSRecords, code)
	if !ok || !s.owns(owner, code) {
		return nil, recorddns.ErrProviderNotRegistered
	}
	if credential == nil || credential.PluginID != owner {
		return nil, plugin.ErrDNSRecordsCredentialOwner
	}
	config := maps.Clone(credential.Values)
	if config == nil {
		config = make(map[string]string)
	}
	maps.Copy(config, credential.Additional)
	provider := &dnsRecordsProvider{source: s, pluginID: owner, code: code, config: config, redactor: credentialRedactor(nil, config)}
	for _, entry := range s.host.DNSRecordProviders() {
		if entry.PluginID == owner && entry.Provider.Code == code {
			provider.redactor = credentialRedactor(entry.Provider.Form, config)
		}
	}
	return provider, nil
}

type dnsRecordsProvider struct {
	source   *dnsRecordsSource
	pluginID string
	code     string
	config   map[string]string
	redactor redactor
}

func (p *dnsRecordsProvider) call(ctx context.Context, method string, params, result any) error {
	if !p.source.owns(p.pluginID, p.code) {
		return recorddns.ErrProviderNotRegistered
	}
	caller, release, err := p.source.host.Acquire(ctx, p.pluginID)
	if release != nil {
		defer release()
	}
	if err != nil {
		return plugin.WrapRPCError(err)
	}
	return plugin.WrapRPCError(p.redactor.error(caller, caller.Call(ctx, method, params, result)))
}

func (p *dnsRecordsProvider) ListRecords(ctx context.Context, domain string, filter recorddns.RecordFilter) ([]recorddns.Record, error) {
	var result protocol.DNSRecordsListResult
	err := p.call(ctx, protocol.MethodDNSRecordsList, protocol.DNSRecordsListParams{
		Provider: p.code, Config: p.config, Domain: domain, Type: filter.Type, Name: recorddns.ToASCIIName(filter.Name),
	}, &result)
	if err != nil {
		return nil, err
	}
	records := make([]recorddns.Record, 0, len(result.Records))
	for _, record := range result.Records {
		records = append(records, recorddns.Record(record))
	}
	return records, nil
}

func (p *dnsRecordsProvider) CreateRecord(ctx context.Context, domain string, input recorddns.RecordInput) (recorddns.Record, error) {
	var result protocol.DNSRecordsResult
	input.Name = recorddns.ToASCIIName(input.Name)
	err := p.call(ctx, protocol.MethodDNSRecordsCreate, protocol.DNSRecordsCreateParams{
		Provider: p.code, Config: p.config, Domain: domain, Record: protocol.DNSRecordInput(input),
	}, &result)
	return recorddns.Record(result.Record), err
}

func (p *dnsRecordsProvider) UpdateRecord(ctx context.Context, domain, id string, input recorddns.RecordInput) (recorddns.Record, error) {
	var result protocol.DNSRecordsResult
	input.Name = recorddns.ToASCIIName(input.Name)
	err := p.call(ctx, protocol.MethodDNSRecordsUpdate, protocol.DNSRecordsUpdateParams{
		Provider: p.code, Config: p.config, Domain: domain, ID: id, Record: protocol.DNSRecordInput(input),
	}, &result)
	return recorddns.Record(result.Record), err
}

func (p *dnsRecordsProvider) DeleteRecord(ctx context.Context, domain, id string) error {
	return p.call(ctx, protocol.MethodDNSRecordsDelete, protocol.DNSRecordsDeleteParams{
		Provider: p.code, Config: p.config, Domain: domain, ID: id,
	}, nil)
}
