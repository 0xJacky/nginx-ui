package site

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/model"
)

func TestCertificateUsageIndexKeepsUpstreamClientCertificatesApart(t *testing.T) {
	env := setupCertificateMigrationTest(t)
	if err := env.db.AutoMigrate(&model.Stream{}); err != nil {
		t.Fatalf("migrate streams: %v", err)
	}

	servedPath := filepath.Join(env.confDir, "ssl", "served", "fullchain.cer")
	clientPath := filepath.Join(env.confDir, "ssl", "client", "fullchain.cer")
	for _, path := range []string{servedPath, clientPath} {
		writeUsageTestFile(t, path, "certificate")
	}
	aliasDir := filepath.Join(env.confDir, "ssl", "client_alias")
	if err := os.Symlink(filepath.Dir(clientPath), aliasDir); err != nil {
		t.Fatalf("symlink alias dir: %v", err)
	}

	available := filepath.Join(env.confDir, "sites-available")
	// Served and presented to an upstream by the same site, the latter
	// through a snippet with a relative path.
	writeUsageTestFile(t, filepath.Join(env.confDir, "snippets", "upstream.conf"),
		"proxy_ssl_certificate ssl/client/fullchain.cer;\nproxy_ssl_certificate_key ssl/client/private.key;\n")
	writeUsageTestFile(t, filepath.Join(available, "proxy.conf"),
		usageServerBlock(servedPath)+"server { location / { include snippets/upstream.conf; proxy_pass https://up; } }\n")
	if err := os.Symlink(filepath.Join(available, "proxy.conf"),
		filepath.Join(env.confDir, "sites-enabled", "proxy.conf")); err != nil {
		t.Fatalf("enable site: %v", err)
	}
	writeUsageTestFile(t, filepath.Join(available, "grpc.conf"),
		"server { location / { grpc_ssl_certificate "+clientPath+"; uwsgi_ssl_certificate "+clientPath+"; } }\n")
	writeUsageTestFile(t, filepath.Join(env.confDir, "streams-available", "upstream.conf"),
		"server { listen 9000; proxy_ssl_certificate "+filepath.Join(aliasDir, "fullchain.cer")+"; }\n")

	index := BuildCertificateUsageIndex()

	got := index.LookupUpstreamClient(clientPath)
	want := []CertificateUsage{
		{Kind: CertificateUsageSite, Name: "proxy.conf", Status: config.StatusEnabled},
		{Kind: CertificateUsageSite, Name: "grpc.conf", Status: config.StatusDisabled},
		{Kind: CertificateUsageStream, Name: "upstream.conf", Status: config.StatusDisabled},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("upstream usages of client certificate = %#v, want %#v", got, want)
	}
	// used_by keeps reporting only served and trusted certificates.
	if got = index.Lookup(clientPath); len(got) != 0 {
		t.Fatalf("usages of client certificate = %#v, want none", got)
	}
	if got = index.LookupUpstreamClient(servedPath); len(got) != 0 {
		t.Fatalf("upstream usages of served certificate = %#v, want none", got)
	}
	want = []CertificateUsage{{Kind: CertificateUsageSite, Name: "proxy.conf", Status: config.StatusEnabled}}
	if got = index.Lookup(servedPath); !reflect.DeepEqual(got, want) {
		t.Fatalf("usages of served certificate = %#v, want %#v", got, want)
	}

	var nilIndex *CertificateUsageIndex
	if got = nilIndex.LookupUpstreamClient(clientPath); len(got) != 0 {
		t.Fatalf("upstream usages from nil index = %#v, want none", got)
	}
}
