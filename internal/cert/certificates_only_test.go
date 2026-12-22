package cert

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCertificatesOnly(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	newCertificate := func(name string) *pem.Block {
		template := &x509.Certificate{
			SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: name},
			NotBefore: time.Now(), NotAfter: time.Now().Add(time.Hour),
		}
		der, err := x509.CreateCertificate(rand.Reader, template, template, key.Public(), key)
		require.NoError(t, err)
		return &pem.Block{Type: "CERTIFICATE", Bytes: der}
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	require.NoError(t, err)
	leaf, issuer := newCertificate("leaf"), newCertificate("issuer")
	leafPEM, issuerPEM := string(pem.EncodeToMemory(leaf)), string(pem.EncodeToMemory(issuer))
	keyPEM := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}))
	mislabeled := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: keyDER}))
	withHeader := string(pem.EncodeToMemory(&pem.Block{
		Type: "CERTIFICATE", Headers: map[string]string{"Note": "text"}, Bytes: leaf.Bytes,
	}))
	oldLabel := string(pem.EncodeToMemory(&pem.Block{Type: "X509 CERTIFICATE", Bytes: leaf.Bytes}))

	for _, tt := range []struct{ name, content, want string }{
		{"empty", "", ""},
		{"no PEM", "ssl_certificate ssl/example.crt;", ""},
		{"one certificate", leafPEM, leafPEM},
		{"chain keeps its order", leafPEM + issuerPEM, leafPEM + issuerPEM},
		{"blank lines and CRLF", strings.ReplaceAll(leafPEM+"\n"+issuerPEM, "\n", "\r\n"), leafPEM + issuerPEM},
		{"key last", leafPEM + issuerPEM + keyPEM, leafPEM + issuerPEM},
		{"key between", leafPEM + keyPEM + issuerPEM, leafPEM + issuerPEM},
		{"key first", keyPEM + leafPEM, leafPEM},
		{"key only", keyPEM, ""},
		{"key labeled as a certificate", leafPEM + mislabeled, leafPEM},
		{"text and headers", "text\n" + withHeader + "text", leafPEM},
		{"older certificate label", oldLabel, leafPEM},
	} {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, CertificatesOnly(tt.content))
		})
	}
}
