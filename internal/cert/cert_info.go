package cert

import (
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"net"
	"slices"
	"strings"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/nginx"
)

func CertificateCoversNames(sslCertificatePath string, names []string) error {
	parsedCertificate, err := getCertificate(sslCertificatePath)
	if err != nil {
		return err
	}

	for _, name := range names {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		if name == "_" || name == "localhost" || strings.Contains(name, "$") ||
			strings.HasPrefix(name, "~") || strings.HasPrefix(name, ".") {
			return fmt.Errorf("server name %q cannot be matched safely", name)
		}
		if strings.HasPrefix(name, "*.") {
			matched := false
			for _, dnsName := range parsedCertificate.DNSNames {
				if strings.EqualFold(dnsName, name) {
					matched = true
					break
				}
			}
			if !matched {
				return fmt.Errorf("certificate does not cover server name %q", name)
			}
			continue
		}
		if err = parsedCertificate.VerifyHostname(name); err != nil {
			return fmt.Errorf("certificate does not cover server name %q: %w", name, err)
		}
	}

	return nil
}

type Info struct {
	SubjectName string `json:"subject_name"`
	IssuerName  string `json:"issuer_name"`
	// IssuerOrganization is the organization of the issuing CA, e.g. "Let's Encrypt".
	IssuerOrganization string    `json:"issuer_organization,omitempty"`
	NotAfter           time.Time `json:"not_after"`
	NotBefore          time.Time `json:"not_before"`
	SubjectAltNames    []string  `json:"subject_alt_names,omitempty"`
}

func GetCertInfo(sslCertificatePath string) (info *Info, err error) {
	cert, err := getCertificate(sslCertificatePath)
	if err != nil {
		return nil, err
	}

	return certificateInfo(cert), nil
}

// HasClientAuthUsage reports whether the leaf certificate of the file carries
// the TLS client authentication extended key usage, which a certificate needs
// to be presented to an upstream that verifies clients.
func HasClientAuthUsage(sslCertificatePath string) (bool, error) {
	leaf, err := getCertificate(sslCertificatePath)
	if err != nil {
		return false, err
	}
	// Without the extension the certificate is not restricted to any usage.
	if len(leaf.ExtKeyUsage) == 0 && len(leaf.UnknownExtKeyUsage) == 0 {
		return true, nil
	}
	return slices.Contains(leaf.ExtKeyUsage, x509.ExtKeyUsageClientAuth) ||
		slices.Contains(leaf.ExtKeyUsage, x509.ExtKeyUsageAny), nil
}

func getCertificate(sslCertificatePath string) (*x509.Certificate, error) {
	if !nginx.IsUnderDirectory(sslCertificatePath, nginx.GetConfPath()) {
		return nil, ErrCertPathIsNotUnderTheNginxConfDir
	}

	certData, err := nginx.ReadFile(sslCertificatePath)
	if err != nil {
		return nil, err
	}

	block, _ := pem.Decode(certData)
	if block == nil || block.Type != "CERTIFICATE" {
		return nil, ErrCertDecode
	}

	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, ErrCertParse
	}
	return cert, nil
}

func certificateInfo(cert *x509.Certificate) *Info {
	if cert == nil {
		return nil
	}

	return &Info{
		SubjectName:        certificateSubjectName(cert),
		IssuerName:         cert.Issuer.CommonName,
		IssuerOrganization: firstNonEmpty(cert.Issuer.Organization),
		NotAfter:           cert.NotAfter,
		NotBefore:          cert.NotBefore,
		SubjectAltNames:    certificateSubjectAltNames(cert),
	}
}

func certificateSubjectAltNames(cert *x509.Certificate) []string {
	if cert == nil {
		return nil
	}

	subject := certificateSubjectName(cert)
	seen := map[string]struct{}{}
	result := make([]string, 0, len(cert.DNSNames)+len(cert.IPAddresses))

	appendIfAlias := func(name string) {
		trimmed := strings.TrimSpace(name)
		if trimmed == "" || strings.EqualFold(trimmed, subject) {
			return
		}

		key := strings.ToLower(trimmed)
		if ip := net.ParseIP(trimmed); ip != nil {
			key = ip.String()
		}

		if _, exists := seen[key]; exists {
			return
		}

		seen[key] = struct{}{}
		result = append(result, trimmed)
	}

	for _, dnsName := range cert.DNSNames {
		appendIfAlias(dnsName)
	}

	for _, ip := range cert.IPAddresses {
		if ip != nil {
			appendIfAlias(ip.String())
		}
	}

	return result
}

func certificateSubjectName(cert *x509.Certificate) string {
	if cert == nil {
		return ""
	}
	if cert.Subject.CommonName != "" {
		return cert.Subject.CommonName
	}
	for _, name := range cert.DNSNames {
		if name != "" {
			return name
		}
	}
	for _, ip := range cert.IPAddresses {
		if ip != nil {
			return ip.String()
		}
	}
	return ""
}

func firstNonEmpty(values []string) string {
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			return value
		}
	}
	return ""
}
