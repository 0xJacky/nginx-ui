package certreplace

import (
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"path/filepath"
	"strings"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/cert"
	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/uozi-tech/cosy"
)

// maxCertificateFileBytes bounds the certificate files read for display.
const maxCertificateFileBytes = 1 << 20

// Certificate is the certificate from the certificate list that replaces the
// ones a site or stream loads.
type Certificate struct {
	ID                uint64    `json:"id"`
	Name              string    `json:"name"`
	SSLCertificate    string    `json:"ssl_certificate"`
	SSLCertificateKey string    `json:"ssl_certificate_key"`
	KeyAlgorithm      string    `json:"key_algorithm"`
	NotAfter          time.Time `json:"not_after"`

	leaf        *x509.Certificate
	fingerprint string
}

// loadCertificate reads a certificate record and its files, and refuses a
// certificate no site of this node could serve.
func loadCertificate(id uint64) (*Certificate, error) {
	c := query.Cert
	record, err := c.Where(c.ID.Eq(id)).First()
	if err != nil {
		return nil, err
	}
	if record.IsDelegated() {
		return nil, ErrCertDelegated
	}

	certPath, keyPath := strings.TrimSpace(record.SSLCertificatePath), strings.TrimSpace(record.SSLCertificateKeyPath)
	for _, path := range []string{certPath, keyPath} {
		// Nginx reads a "$" as a variable, so such a path would name another file.
		if !filepath.IsAbs(path) || strings.ContainsAny(path, "$\r\n\x00") {
			return nil, cosy.WrapErrorWithParams(ErrCertUnusable, cert.ErrCertPathIsEmpty.Error())
		}
	}
	certPath, keyPath = filepath.Clean(certPath), filepath.Clean(keyPath)

	pair, err := cert.LoadCertificatePair(certPath, keyPath)
	if err != nil {
		return nil, cosy.WrapErrorWithParams(ErrCertUnusable, err.Error())
	}
	if now := time.Now(); now.Before(pair.Leaf.NotBefore) || !now.Before(pair.Leaf.NotAfter) {
		return nil, ErrCertNotValid
	}

	name := strings.TrimSpace(record.Name)
	if name == "" {
		name = cert.CertificateName(filepath.Base(filepath.Dir(certPath)), record.Domains)
	}
	sum := sha256.Sum256(pair.Leaf.Raw)
	return &Certificate{
		ID:                id,
		Name:              name,
		SSLCertificate:    certPath,
		SSLCertificateKey: keyPath,
		KeyAlgorithm:      pair.Leaf.PublicKeyAlgorithm.String(),
		NotAfter:          pair.Leaf.NotAfter,
		leaf:              pair.Leaf,
		fingerprint:       hex.EncodeToString(sum[:]),
	}, nil
}

// checkNames splits the names of a server block the certificate is not valid
// for from the ones that cannot be compared with it: regular expressions,
// names ending in a wildcard and names built from variables. The catch-all
// names "_" and "" stand for no host and are left out.
func (c *Certificate) checkNames(names []string) (uncovered, unchecked []string) {
	seen := make(map[string]bool, len(names))
	for _, name := range names {
		if name == "" || name == "_" || seen[name] {
			continue
		}
		seen[name] = true
		switch {
		case strings.HasPrefix(name, "~"), strings.HasSuffix(name, ".*"), strings.Contains(name, "$"):
			unchecked = append(unchecked, name)
		case strings.HasPrefix(name, "."):
			// ".example.com" stands for the domain and every name below it.
			if !cert.CertificateCoversIdentifier(c.leaf, name[1:]) || !cert.CertificateCoversIdentifier(c.leaf, "*"+name) {
				uncovered = append(uncovered, name)
			}
		case !cert.CertificateCoversIdentifier(c.leaf, name):
			uncovered = append(uncovered, name)
		}
	}
	return uncovered, unchecked
}

// readLeaf returns the first certificate of a file below the Nginx
// configuration directory.
func readLeaf(path string) (*x509.Certificate, error) {
	if !nginx.IsUnderDirectory(path, nginx.GetConfPath()) {
		return nil, cert.ErrCertPathIsNotUnderTheNginxConfDir
	}
	content, err := nginx.ReadRegularFile(path, maxCertificateFileBytes)
	if err != nil {
		return nil, err
	}
	for {
		var block *pem.Block
		if block, content = pem.Decode(content); block == nil {
			return nil, errors.New("no certificate found")
		}
		if block.Type == "CERTIFICATE" {
			return x509.ParseCertificate(block.Bytes)
		}
	}
}
