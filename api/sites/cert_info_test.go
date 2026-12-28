package sites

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
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/settings"
)

// TestServerCertificateInfoReadsQuotedPaths checks that a certificate whose
// path holds a space, which the configuration has to quote, is still shown.
func TestServerCertificateInfoReadsQuotedPaths(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "example.com"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}

	confDir := filepath.Join(t.TempDir(), "my nginx")
	if err := os.MkdirAll(confDir, 0o755); err != nil {
		t.Fatal(err)
	}
	originalConfigDir := settings.NginxSettings.ConfigDir
	settings.NginxSettings.ConfigDir = confDir
	t.Cleanup(func() { settings.NginxSettings.ConfigDir = originalConfigDir })

	certPath := filepath.Join(confDir, "fullchain.cer")
	if err := os.WriteFile(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o644); err != nil {
		t.Fatal(err)
	}

	slashed := filepath.ToSlash(certPath)
	servers := make([]*nginx.NgxServer, 0, 5)
	for _, params := range []string{certPath, `"` + slashed + `"`, `'` + slashed + `'`, `"data:$cert"`} {
		server := nginx.NewNgxServer()
		server.Directives = append(server.Directives, &nginx.NgxDirective{Directive: "ssl_certificate", Params: params})
		servers = append(servers, server)
	}

	infos := serverCertificateInfo(servers)
	for i := range 3 {
		if len(infos[i]) != 1 || infos[i][0].SubjectName != "example.com" {
			t.Errorf("certificate info of %q = %v, want example.com", servers[i].Directives[0].Params, infos[i])
		}
	}
	if len(infos[3]) != 0 {
		t.Errorf("certificate info of an inline value = %v, want none", infos[3])
	}
}
