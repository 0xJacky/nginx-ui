package plugin

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/plugin/jsonrpc"
	"github.com/0xJacky/Nginx-UI/internal/plugin/protocol"
	"github.com/0xJacky/Nginx-UI/internal/translation"
	"github.com/stretchr/testify/require"
)

func TestIntegrationDNSRecordsPlugin(t *testing.T) {
	dir := os.Getenv("NGINX_UI_DNS_RECORDS_INTEGRATION_DIR")
	if dir == "" {
		t.Skip("NGINX_UI_DNS_RECORDS_INTEGRATION_DIR is not set")
	}

	manifest, err := LoadManifest(dir)
	require.NoError(t, err)
	require.NoError(t, ValidateManifest(manifest))
	argv, err := ResolveExecutable(manifest, dir)
	require.NoError(t, err)

	for _, transport := range []string{protocol.TransportStdio, protocol.TransportGRPC} {
		t.Run(transport, func(t *testing.T) {
			sup := NewSupervisor(SupervisorConfig{
				PluginID: manifest.ID, Dir: dir, DataDir: t.TempDir(), Manifest: manifest,
				Argv: argv, HostVersion: "3.0.0", Locale: "en", Settings: map[string]any{},
				Permissions: manifest.Permissions, Lifecycle: protocol.LifecycleOnDemand,
				IdleTimeout: time.Minute,
				HostHandlers: func(conn *jsonrpc.Conn) {
					RegisterHostHandlers(conn, manifest.ID, manifest.Permissions, integrationBackend{})
				},
			})
			if transport == protocol.TransportStdio {
				sup.extraEnv = []string{"NGINX_UI_PLUGIN_DISABLE_GRPC=1"}
			}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			caller, release, err := sup.Acquire(ctx)
			require.NoError(t, err)
			defer func() { require.NoError(t, sup.Stop(context.Background())) }()
			defer release()
			require.Equal(t, transport, sup.Transport())

			input := protocol.DNSRecordInput{Type: "A", Name: "www", Content: "192.0.2.1", TTL: 300}
			config := map[string]string{"DEMO_BASIC_USER": "placeholder"}
			var created protocol.DNSRecordsResult
			require.NoError(t, caller.Call(ctx, protocol.MethodDNSRecordsCreate, protocol.DNSRecordsCreateParams{
				Provider: "example-dns-demo", Config: config, Domain: "example.com", Record: input,
			}, &created))
			require.NotEmpty(t, created.Record.ID)
			input.Content = "192.0.2.2"
			var updated protocol.DNSRecordsResult
			require.NoError(t, caller.Call(ctx, protocol.MethodDNSRecordsUpdate, protocol.DNSRecordsUpdateParams{
				Provider: "example-dns-demo", Config: config, Domain: "example.com", ID: created.Record.ID, Record: input,
			}, &updated))
			require.Equal(t, input.Content, updated.Record.Content)
			var list protocol.DNSRecordsListResult
			require.NoError(t, caller.Call(ctx, protocol.MethodDNSRecordsList, protocol.DNSRecordsListParams{
				Provider: "example-dns-demo", Config: config, Domain: "example.com",
			}, &list))
			require.Len(t, list.Records, 1)
			require.Equal(t, input.Content, list.Records[0].Content)
			require.NoError(t, caller.Call(ctx, protocol.MethodDNSRecordsDelete, protocol.DNSRecordsDeleteParams{
				Provider: "example-dns-demo", Config: config, Domain: "example.com", ID: created.Record.ID,
			}, nil))
			list = protocol.DNSRecordsListResult{}
			require.NoError(t, caller.Call(ctx, protocol.MethodDNSRecordsList, protocol.DNSRecordsListParams{
				Provider: "example-dns-demo", Config: config, Domain: "example.com",
			}, &list))
			require.Empty(t, list.Records)
		})
	}
}

func TestIntegrationDNSRecordsPackageInstall(t *testing.T) {
	archive := os.Getenv("NGINX_UI_DNS_RECORDS_INTEGRATION_PACKAGE")
	if archive == "" {
		t.Skip("NGINX_UI_DNS_RECORDS_INTEGRATION_PACKAGE is not set")
	}
	manager := newTestManager(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	info, err := manager.Install(ctx, archive, InstallOptions{Enable: true, ApprovePermissions: true})
	require.NoError(t, err)
	require.Equal(t, "com.example.dns-demo", info.ID)
	owner, ok := manager.OwnerOf(protocol.CapabilityDNSRecords, "example-dns-demo")
	require.True(t, ok)
	require.Equal(t, info.ID, owner)
	caller, release, err := manager.Acquire(ctx, info.ID)
	require.NoError(t, err)
	defer release()
	var result protocol.DNSRecordsListResult
	require.NoError(t, caller.Call(ctx, protocol.MethodDNSRecordsList, protocol.DNSRecordsListParams{
		Provider: "example-dns-demo", Config: map[string]string{"DEMO_BASIC_USER": "placeholder"}, Domain: "example.com",
	}, &result))
	require.Empty(t, result.Records)
}

func TestIntegrationDNSRecordsPackageTranslationUpgrade(t *testing.T) {
	oldArchive := os.Getenv("NGINX_UI_DNS_RECORDS_PREVIOUS_PACKAGE")
	newArchive := os.Getenv("NGINX_UI_DNS_RECORDS_INTEGRATION_PACKAGE")
	if oldArchive == "" || newArchive == "" {
		t.Skip("DNS records integration packages are not set")
	}
	manager := newTestManager(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	opts := InstallOptions{Enable: true, ApprovePermissions: true}
	info, err := manager.Install(ctx, oldArchive, opts)
	require.NoError(t, err)
	caller, release, err := manager.Acquire(ctx, info.ID)
	require.NoError(t, err)
	input := protocol.DNSRecordsCreateParams{
		Provider: "example-dns-demo", Config: map[string]string{"DEMO_BASIC_USER": "placeholder"},
		Domain: "example.com", Record: protocol.DNSRecordInput{Type: "A", Name: "www", Content: "192.0.2.1", TTL: 300},
	}
	var created protocol.DNSRecordsResult
	require.NoError(t, caller.Call(ctx, protocol.MethodDNSRecordsCreate, input, &created))
	release()

	_, err = manager.Install(ctx, newArchive, opts)
	require.NoError(t, err)
	entries := manager.ContentEntries()
	require.Len(t, entries, 1)
	catalogs, errors := LoadLocales(entries[0].LocalesDir)
	require.Empty(t, errors)
	manifest, ok := manager.Manifest(info.ID)
	require.True(t, ok)
	for _, lang := range translation.Languages() {
		if lang == "en" {
			continue
		}
		require.NotEmpty(t, manifest.I18n[lang].Name, lang)
		require.NotEmpty(t, manifest.I18n[lang].Description, lang)
		for _, message := range []string{
			"DNS Demo (simulated)", "OIDC client ID (placeholder)", "OIDC client secret (placeholder)",
			"Basic username (placeholder)", "Basic password (placeholder)", "OIDC (simulated)", "Basic (simulated)",
		} {
			require.NotEmpty(t, catalogs[lang][message], "%s: %s", lang, message)
		}
	}
	caller, release, err = manager.Acquire(ctx, info.ID)
	require.NoError(t, err)
	defer release()
	var records protocol.DNSRecordsListResult
	require.NoError(t, caller.Call(ctx, protocol.MethodDNSRecordsList, protocol.DNSRecordsListParams{
		Provider: input.Provider, Config: input.Config, Domain: input.Domain,
	}, &records))
	require.Len(t, records.Records, 1)
	require.Equal(t, created.Record.ID, records.Records[0].ID)
}
