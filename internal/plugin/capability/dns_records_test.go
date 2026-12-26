package capability

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	recorddns "github.com/0xJacky/Nginx-UI/internal/dns"
	"github.com/0xJacky/Nginx-UI/internal/plugin"
	"github.com/0xJacky/Nginx-UI/internal/plugin/protocol"
)

type recordHost struct {
	*capabilityHost
	providers []plugin.DNS01ProviderEntry
}

func (h *recordHost) DNSRecordProviders() []plugin.DNS01ProviderEntry { return h.providers }

func TestDNSRecordsDispatchAndOwnership(t *testing.T) {
	const id, code = "com.example.bosch", "bosch"
	caller := newFakeCaller()
	caller.results[protocol.MethodDNSRecordsList] = protocol.DNSRecordsListResult{
		Records: []protocol.DNSRecord{{ID: "one", Name: "www"}},
	}
	caller.results[protocol.MethodDNSRecordsCreate] = protocol.DNSRecordsResult{Record: protocol.DNSRecord{ID: "new"}}
	caller.results[protocol.MethodDNSRecordsUpdate] = protocol.DNSRecordsResult{Record: protocol.DNSRecord{ID: "one", Content: "changed"}}
	host := &recordHost{capabilityHost: newCapabilityHost(), providers: []plugin.DNS01ProviderEntry{
		{PluginID: id, Provider: protocol.DNS01Provider{Code: code, Name: "Bosch"}},
	}}
	host.callers[id] = caller
	host.own(protocol.CapabilityDNSRecords, code, id)
	host.own(protocol.CapabilityDNS01, code, id)
	source := &dnsRecordsSource{host: host}
	if list := source.Providers(); len(list) != 1 || !list[0].RecordManagement || list[0].DNS01 {
		t.Fatalf("providers = %+v", list)
	}
	provider, err := source.NewProvider(code, &recorddns.Credential{
		PluginID: id, Values: map[string]string{"token": "secret"}, Additional: map[string]string{"region": "test"},
	})
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	records, err := provider.ListRecords(ctx, "example.com", recorddns.RecordFilter{Name: "www"})
	if err != nil || len(records) != 1 || records[0].ID != "one" {
		t.Fatalf("records = %+v, error = %v", records, err)
	}
	input := recorddns.RecordInput{Name: "www", Type: "A", Content: "192.0.2.1", TTL: 300}
	if record, err := provider.CreateRecord(ctx, "example.com", input); err != nil || record.ID != "new" {
		t.Fatalf("create = %+v, error = %v", record, err)
	}
	if record, err := provider.UpdateRecord(ctx, "example.com", "one", input); err != nil || record.Content != "changed" {
		t.Fatalf("update = %+v, error = %v", record, err)
	}
	if err := provider.DeleteRecord(ctx, "example.com", "one"); err != nil {
		t.Fatal(err)
	}
	if host.releaseCount() != 4 {
		t.Fatalf("releases = %d, want 4", host.releaseCount())
	}
	var listParams protocol.DNSRecordsListParams
	if err := json.Unmarshal(caller.methodCalls(protocol.MethodDNSRecordsList)[0].Params, &listParams); err != nil {
		t.Fatal(err)
	}
	if listParams.Config["token"] != "secret" || listParams.Config["region"] != "test" || listParams.Name != "www" {
		t.Fatalf("params = %+v", listParams)
	}

	host.own(protocol.CapabilityDNS01, code, "com.example.other")
	if len(source.Providers()) != 0 {
		t.Fatal("provider with a different DNS-01 owner must be hidden")
	}
	if err := provider.DeleteRecord(ctx, "example.com", "one"); !errors.Is(err, recorddns.ErrProviderNotRegistered) {
		t.Fatalf("ownership change error = %v", err)
	}
}

func TestDNSRecordsRequiresOwnedCredential(t *testing.T) {
	host := &recordHost{capabilityHost: newCapabilityHost()}
	host.own(protocol.CapabilityDNSRecords, "demo", "com.example.demo")
	source := &dnsRecordsSource{host: host}
	for _, owner := range []string{"", "com.example.other"} {
		_, err := source.NewProvider("demo", &recorddns.Credential{PluginID: owner})
		if !errors.Is(err, ErrDNSRecordsCredentialOwner) {
			t.Fatalf("owner %q: error = %v", owner, err)
		}
	}
}
