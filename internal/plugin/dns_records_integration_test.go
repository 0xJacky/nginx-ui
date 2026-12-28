package plugin

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/plugin/jsonrpc"
	"github.com/0xJacky/Nginx-UI/internal/plugin/protocol"
	"github.com/0xJacky/Nginx-UI/internal/plugin/testdata/dnsrecords/fixture"
	"github.com/0xJacky/Nginx-UI/internal/translation"
	"github.com/stretchr/testify/require"
)

func TestIntegrationDNSRecordsPlugin(t *testing.T) {
	dir := os.Getenv("NGINX_UI_DNS_RECORDS_INTEGRATION_DIR")
	transports := []string{protocol.TransportStdio, protocol.TransportGRPC}
	if dir == "" {
		dir = fixture.Build(t)
		transports = []string{protocol.TransportStdio}
	}

	manifest, err := LoadManifest(dir)
	require.NoError(t, err)
	require.NoError(t, ValidateManifest(manifest))
	argv, err := ResolveExecutable(manifest, dir)
	require.NoError(t, err)

	for _, transport := range transports {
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

			line := "telecom"
			priority, weight := 10, 2
			proxied := true
			input := protocol.DNSRecordInput{
				Type: "A", Name: "www", Content: "192.0.2.1", TTL: 300,
				Line: &line, Priority: &priority, Weight: &weight, Proxied: &proxied,
				Comment: "initial comment",
			}
			config := map[string]string{"DEMO_BASIC_USER": "placeholder", "DEMO_API_URL": "https://example.invalid"}
			for _, field := range manifest.DNSRecords.Providers[0].Form.Fields {
				if field.Key == "DEMO_API_URL" {
					var result protocol.DNSRecordsListResult
					err := caller.Call(ctx, protocol.MethodDNSRecordsList, protocol.DNSRecordsListParams{
						Provider: "example-dns-demo", Config: map[string]string{}, Domain: "example.com",
					}, &result)
					require.ErrorContains(t, err, "DEMO_API_URL is required")
				}
			}
			var created protocol.DNSRecordsResult
			require.NoError(t, caller.Call(ctx, protocol.MethodDNSRecordsCreate, protocol.DNSRecordsCreateParams{
				Provider: "example-dns-demo", Config: config, Domain: "example.com", Record: input,
			}, &created))
			require.NotEmpty(t, created.Record.ID)
			input.Content = "192.0.2.2"
			input.Line = nil
			input.Priority = nil
			input.Weight = nil
			input.Proxied = nil
			input.Comment = ""
			var updated protocol.DNSRecordsResult
			require.NoError(t, caller.Call(ctx, protocol.MethodDNSRecordsUpdate, protocol.DNSRecordsUpdateParams{
				Provider: "example-dns-demo", Config: config, Domain: "example.com", ID: created.Record.ID, Record: input,
			}, &updated))
			require.Equal(t, input.Content, updated.Record.Content)
			require.Equal(t, line, updated.Record.Line)
			require.Equal(t, &priority, updated.Record.Priority)
			require.Equal(t, &weight, updated.Record.Weight)
			require.Equal(t, &proxied, updated.Record.Proxied)
			require.Empty(t, updated.Record.Comment)
			var list protocol.DNSRecordsListResult
			require.NoError(t, caller.Call(ctx, protocol.MethodDNSRecordsList, protocol.DNSRecordsListParams{
				Provider: "example-dns-demo", Config: config, Domain: "example.com", Name: "www",
			}, &list))
			require.Len(t, list.Records, 1)
			require.Equal(t, input.Content, list.Records[0].Content)
			var partialName protocol.DNSRecordsListResult
			require.NoError(t, caller.Call(ctx, protocol.MethodDNSRecordsList, protocol.DNSRecordsListParams{
				Provider: "example-dns-demo", Config: config, Domain: "example.com", Name: "Ww",
			}, &partialName))
			require.Len(t, partialName.Records, 1)
			require.Equal(t, created.Record.ID, partialName.Records[0].ID)
			var noMatch protocol.DNSRecordsListResult
			require.NoError(t, caller.Call(ctx, protocol.MethodDNSRecordsList, protocol.DNSRecordsListParams{
				Provider: "example-dns-demo", Config: config, Domain: "example.com", Name: "xyz",
			}, &noMatch))
			require.Empty(t, noMatch.Records)
			emptyLine, zero := "", 0
			notProxied := false
			input.Line, input.Priority, input.Weight, input.Proxied = &emptyLine, &zero, &zero, &notProxied
			input.Comment = "updated comment"
			updated = protocol.DNSRecordsResult{}
			require.NoError(t, caller.Call(ctx, protocol.MethodDNSRecordsUpdate, protocol.DNSRecordsUpdateParams{
				Provider: "example-dns-demo", Config: config, Domain: "example.com", ID: created.Record.ID, Record: input,
			}, &updated))
			require.Empty(t, updated.Record.Line)
			require.Equal(t, &zero, updated.Record.Priority)
			require.Equal(t, &zero, updated.Record.Weight)
			require.Equal(t, &notProxied, updated.Record.Proxied)
			require.Equal(t, input.Comment, updated.Record.Comment)
			updated = protocol.DNSRecordsResult{}
			require.NoError(t, caller.Call(ctx, protocol.MethodDNSRecordsUpdate, map[string]any{
				"provider": "example-dns-demo", "config": config, "domain": "example.com", "id": created.Record.ID,
				"record": map[string]any{"type": input.Type, "name": input.Name, "content": input.Content, "ttl": input.TTL, "comment": ""},
			}, &updated))
			require.Empty(t, updated.Record.Comment)
			require.Equal(t, &zero, updated.Record.Priority)
			require.Equal(t, &zero, updated.Record.Weight)
			require.Equal(t, &notProxied, updated.Record.Proxied)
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
	expectedID := "com.example.dns-demo"
	if archive == "" {
		dir := fixture.Build(t)
		archive = filepath.Join(t.TempDir(), "fixture.tar.gz")
		require.NoError(t, BuildPackage(dir, archive))
		expectedID = "com.example.dns-fixture"
	}
	manager := newTestManager(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	info, err := manager.Install(ctx, archive, InstallOptions{Enable: true, ApprovePermissions: true})
	require.NoError(t, err)
	require.Equal(t, expectedID, info.ID)
	owner, ok := manager.OwnerOf(protocol.CapabilityDNSRecords, "example-dns-demo")
	require.True(t, ok)
	require.Equal(t, info.ID, owner)
	caller, release, err := manager.Acquire(ctx, info.ID)
	require.NoError(t, err)
	defer release()
	var result protocol.DNSRecordsListResult
	require.NoError(t, caller.Call(ctx, protocol.MethodDNSRecordsList, protocol.DNSRecordsListParams{
		Provider: "example-dns-demo", Config: map[string]string{"DEMO_BASIC_USER": "placeholder", "DEMO_API_URL": "https://example.invalid"}, Domain: "example.com",
	}, &result))
	require.Empty(t, result.Records)
}

func TestIntegrationDNSRecordsPackageTranslationUpgrade(t *testing.T) {
	oldArchive := os.Getenv("NGINX_UI_DNS_RECORDS_PREVIOUS_PACKAGE")
	newArchive := os.Getenv("NGINX_UI_DNS_RECORDS_INTEGRATION_PACKAGE")
	fixtureMode := oldArchive == "" && newArchive == ""
	if fixtureMode {
		dir := fixture.Build(t)
		oldArchive = filepath.Join(t.TempDir(), "old.tar.gz")
		require.NoError(t, BuildPackage(dir, oldArchive))

		manifest, err := LoadManifest(dir)
		require.NoError(t, err)
		manifest.Version = "0.2.0"
		manifest.Content = &protocol.ManifestContent{Locales: "locales"}
		data, err := json.Marshal(manifest)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(dir, ManifestFileName), data, 0o600))
		require.NoError(t, os.Mkdir(filepath.Join(dir, "locales"), 0o755))
		po := "msgid \"\"\nmsgstr \"\"\n\"Content-Type: text/plain; charset=UTF-8\\n\"\n\nmsgid \"API URL\"\nmsgstr \"接口地址\"\n"
		require.NoError(t, os.WriteFile(filepath.Join(dir, "locales", "zh_CN.po"), []byte(po), 0o600))
		newArchive = filepath.Join(t.TempDir(), "new.tar.gz")
		require.NoError(t, BuildPackage(dir, newArchive))
	} else if oldArchive == "" || newArchive == "" {
		t.Fatal("both DNS records integration packages must be set")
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
		Provider: "example-dns-demo", Config: map[string]string{"DEMO_BASIC_USER": "placeholder", "DEMO_API_URL": "https://example.invalid"},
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
	translation.SetPluginCatalogs(map[string]translation.Catalog{info.ID: catalogs})
	t.Cleanup(func() { translation.SetPluginCatalogs(nil) })
	chinese := translation.GetTranslation("zh_CN")
	manifest, ok := manager.Manifest(info.ID)
	require.True(t, ok)
	if fixtureMode {
		require.Equal(t, "接口地址", chinese["API URL"])
	} else {
		require.Equal(t, "OIDC 客户端 ID（占位）", chinese["OIDC client ID (placeholder)"])
		require.Equal(t, "OIDC 客户端密钥（占位）", chinese["OIDC client secret (placeholder)"])
		messages := []string{
			"DNS Demo (simulated)", "OIDC client ID (placeholder)", "OIDC client secret (placeholder)",
			"Basic username (placeholder)", "Basic password (placeholder)", "OIDC (simulated)", "Basic (simulated)",
		}
		for _, field := range manifest.DNSRecords.Providers[0].Form.Fields {
			if field.Key == "DEMO_API_URL" {
				require.False(t, field.Optional)
				for _, method := range manifest.DNSRecords.Providers[0].Form.Methods {
					require.Contains(t, method.Fields, field.Key)
				}
				messages = append(messages, "API URL (simulated)")
			}
		}
		for _, lang := range translation.Languages() {
			if lang == "en" {
				continue
			}
			require.NotEmpty(t, manifest.I18n[lang].Name, lang)
			require.NotEmpty(t, manifest.I18n[lang].Description, lang)
			for _, message := range messages {
				require.NotEmpty(t, catalogs[lang][message], "%s: %s", lang, message)
			}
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
