package cert

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestUpstreamClientCertificatePaths(t *testing.T) {
	withSyncDB(t)
	confDir := withSyncConfDir(t, map[string]string{
		"snippets/grpc.conf": "grpc_ssl_certificate ssl/grpc/fullchain.cer;\n",
	})

	content := "server { listen 443 ssl; ssl_certificate ssl/served/fullchain.cer;\n" +
		"location / { proxy_ssl_certificate /etc/client.pem; proxy_ssl_certificate_key /etc/client.key; }\n" +
		"location /g { include snippets/grpc.conf; }\n" +
		"location /u { uwsgi_ssl_certificate \"ssl/uwsgi.pem\"; uwsgi_ssl_certificate $client_cert; }\n" +
		"location /d { proxy_ssl_certificate /etc/client.pem; } }"
	got := UpstreamClientCertificatePaths(content)
	want := []string{"/etc/client.pem", filepath.Join(confDir, "ssl/grpc/fullchain.cer"), filepath.Join(confDir, "ssl/uwsgi.pem")}
	if !slices.Equal(got, want) {
		t.Fatalf("upstream client paths = %v, want %v", got, want)
	}
	if got := UsedCertificatePaths(content); !slices.Equal(got, []string{filepath.Join(confDir, "ssl/served/fullchain.cer")}) {
		t.Fatalf("used certificate paths must not include upstream client certificates, got %v", got)
	}
	used, upstreamClient := CertificateUsagePaths(content)
	if !slices.Equal(used, UsedCertificatePaths(content)) || !slices.Equal(upstreamClient, want) {
		t.Fatalf("certificate usage paths = %v, %v", used, upstreamClient)
	}
}

func TestHasClientAuthUsage(t *testing.T) {
	confDir := withSyncConfDir(t, nil)
	write := func(name string, usages []x509.ExtKeyUsage) string {
		t.Helper()
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		template := &x509.Certificate{
			SerialNumber: big.NewInt(1),
			Subject:      pkix.Name{CommonName: name},
			NotBefore:    time.Now().Add(-time.Hour),
			NotAfter:     time.Now().Add(time.Hour),
			ExtKeyUsage:  usages,
		}
		der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(confDir, name+".pem")
		if err = os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}

	tests := []struct {
		name   string
		usages []x509.ExtKeyUsage
		want   bool
	}{
		{"server only", []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, false},
		{"server and client", []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth}, true},
		{"any", []x509.ExtKeyUsage{x509.ExtKeyUsageAny}, true},
		{"unrestricted", nil, true},
	}
	for _, tt := range tests {
		got, err := HasClientAuthUsage(write(tt.name, tt.usages))
		if err != nil {
			t.Fatalf("%s: %v", tt.name, err)
		}
		if got != tt.want {
			t.Fatalf("%s: client auth = %v, want %v", tt.name, got, tt.want)
		}
	}

	if _, err := HasClientAuthUsage(filepath.Join(confDir, "missing.pem")); err == nil {
		t.Fatal("a missing file must be reported")
	}
}

func TestAdvisoryListFilter(t *testing.T) {
	if ParseListFilter("advisory") != FilterAdvisory {
		t.Fatal("advisory is a list filter")
	}
	if (Overview{}).MatchesFilter(FilterAdvisory, nil, time.Now()) {
		t.Fatal("advisory membership is decided by the caller")
	}
}
