package capability

import (
	"context"
	"os"
	"testing"
	"time"

	dns "github.com/0xJacky/Nginx-UI/internal/dns"
	"github.com/0xJacky/Nginx-UI/internal/plugin"
	"github.com/0xJacky/Nginx-UI/internal/plugin/jsonrpc"
	"github.com/0xJacky/Nginx-UI/internal/plugin/protocol"
	"github.com/0xJacky/Nginx-UI/internal/plugin/testdata/dnsrecords/fixture"
	"github.com/stretchr/testify/require"
)

type integrationRecordsHost struct {
	supervisor *plugin.Supervisor
	manifest   *protocol.Manifest
}

func (h *integrationRecordsHost) OwnerOf(capability, code string) (string, bool) {
	if capability == protocol.CapabilityDNSRecords && code == h.manifest.DNSRecords.Providers[0].Code {
		return h.manifest.ID, true
	}
	return "", false
}

func (h *integrationRecordsHost) DNSRecordProviders() []plugin.DNS01ProviderEntry {
	return []plugin.DNS01ProviderEntry{{PluginID: h.manifest.ID, Provider: h.manifest.DNSRecords.Providers[0]}}
}

func (h *integrationRecordsHost) Acquire(ctx context.Context, id string) (jsonrpc.Caller, func(), error) {
	if id != h.manifest.ID {
		return nil, nil, dns.ErrProviderNotRegistered
	}
	return h.supervisor.Acquire(ctx)
}

func TestIntegrationDNSRecordsAdapter(t *testing.T) {
	dir := os.Getenv("NGINX_UI_DNS_RECORDS_INTEGRATION_DIR")
	if dir == "" {
		dir = fixture.Build(t)
	}
	manifest, err := plugin.LoadManifest(dir)
	require.NoError(t, err)
	require.NoError(t, plugin.ValidateManifest(manifest))
	argv, err := plugin.ResolveExecutable(manifest, dir)
	require.NoError(t, err)
	supervisor := plugin.NewSupervisor(plugin.SupervisorConfig{
		PluginID: manifest.ID, Dir: dir, DataDir: t.TempDir(), Manifest: manifest,
		Argv: argv, HostVersion: "3.0.0", Locale: "en", Settings: map[string]any{},
		Lifecycle: protocol.LifecycleOnDemand, IdleTimeout: time.Minute,
	})
	t.Cleanup(func() { require.NoError(t, supervisor.Stop(context.Background())) })
	source := &dnsRecordsSource{host: &integrationRecordsHost{supervisor: supervisor, manifest: manifest}}
	require.Len(t, source.Providers(), 1)
	provider, err := source.NewProvider("example-dns-demo", &dns.Credential{
		PluginID: manifest.ID, Values: map[string]string{"DEMO_BASIC_USER": "placeholder", "DEMO_API_URL": "https://example.invalid"},
	})
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	input := dns.RecordInput{Type: "A", Name: "www", Content: "192.0.2.1", TTL: 300}
	created, err := provider.CreateRecord(ctx, "example.com", input)
	require.NoError(t, err)
	input.Content = "192.0.2.2"
	_, err = provider.UpdateRecord(ctx, "example.com", created.ID, input)
	require.NoError(t, err)
	records, err := provider.ListRecords(ctx, "example.com", dns.RecordFilter{})
	require.NoError(t, err)
	require.Len(t, records, 1)
	require.Equal(t, input.Content, records[0].Content)
	require.NoError(t, provider.DeleteRecord(ctx, "example.com", created.ID))
	records, err = provider.ListRecords(ctx, "example.com", dns.RecordFilter{})
	require.NoError(t, err)
	require.Empty(t, records)
}
