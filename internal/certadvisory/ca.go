package certadvisory

import (
	"net/url"
	"strings"
)

// CA names a certificate authority the rules know about.
type CA string

const (
	CALetsEncrypt         CA = "letsencrypt"
	CAZeroSSL             CA = "zerossl"
	CAGoogleTrustServices CA = "google_trust_services"
	CABuypass             CA = "buypass"
	CAOther               CA = "other"
)

var (
	letsEncryptHosts = map[string]bool{
		"acme-v02.api.letsencrypt.org":         true,
		"acme-staging-v02.api.letsencrypt.org": true,
	}
	buypassHosts = map[string]bool{
		"api.buypass.com":      true,
		"api.test4.buypass.no": true,
	}
)

// identifyCA matches an ACME directory URL by its host.
func identifyCA(caDir string) CA {
	host := directoryHost(caDir)
	switch {
	case letsEncryptHosts[host]:
		return CALetsEncrypt
	case buypassHosts[host]:
		return CABuypass
	case host == "acme.zerossl.com":
		return CAZeroSSL
	case strings.HasSuffix(host, ".pki.goog"):
		return CAGoogleTrustServices
	default:
		return CAOther
	}
}

func directoryHost(caDir string) string {
	u, err := url.Parse(strings.TrimSpace(caDir))
	if err != nil {
		return ""
	}
	return strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
}
