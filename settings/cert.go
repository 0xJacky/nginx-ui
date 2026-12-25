package settings

import (
	"strconv"
	"strings"
	"sync"

	"github.com/go-acme/lego/v5/lego"
	"github.com/uozi-tech/cosy/logger"
)

// DefaultHTTPChallengePort is the port the HTTP-01 challenge server listens
// on when none is configured, or when the configured one is not a TCP port.
const DefaultHTTPChallengePort = "9180"

type Cert struct {
	Email           string `json:"email" protected:"true"`
	CADir           string `json:"ca_dir" binding:"omitempty,url"`
	RenewalInterval int    `json:"renewal_interval" binding:"min=1,max=90"`
	// RenewAfterIssuanceDays also renews a certificate this many days after
	// it was issued, 0 turns it off. One day is the shortest: it outlasts the
	// 12 hours a failed renewal waits and the hour or so by which CAs usually
	// backdate a certificate. Read it through GetRenewAfterIssuanceDays.
	RenewAfterIssuanceDays int `json:"renew_after_issuance_days" binding:"min=0,max=365"`
	// RecursiveNameservers is deprecated: the DNS-01 propagation check moved
	// into the dns01 plugin, which has a setting of its own. The value is kept
	// so it can be migrated into the plugin settings on its first install, and
	// the form item is gone from the UI.
	RecursiveNameservers []string `json:"recursive_nameservers" binding:"omitempty,dive,hostname_port"`
	// HTTPChallengePort is written into generated Nginx configuration, so
	// only a TCP port is accepted. Read it through GetHTTPChallengePort.
	HTTPChallengePort string `json:"http_challenge_port" binding:"http_challenge_port"`
}

var CertSettings = &Cert{
	Email:                "",
	CADir:                "",
	RenewalInterval:      30,
	RecursiveNameservers: []string{},
	HTTPChallengePort:    DefaultHTTPChallengePort,
}

func (s *Cert) GetCADir() string {
	if s.CADir != "" {
		return s.CADir
	}
	return lego.DirectoryURLLetsEncrypt
}

// GetCertRenewalInterval returns the configured remaining-validity threshold in days.
func (s *Cert) GetCertRenewalInterval() int {
	if s.RenewalInterval < 1 {
		return 1
	}
	if s.RenewalInterval > 90 {
		return 90
	}
	return s.RenewalInterval
}

// MaxRenewAfterIssuanceDays is the longest time after issuance that can be
// set. It covers certificates of a private CA and self-signed ones, which are
// often valid for a year or longer.
const MaxRenewAfterIssuanceDays = 365

// GetRenewAfterIssuanceDays returns after how many days since its issuance a
// certificate is renewed, 0 when only the remaining validity decides.
func (s *Cert) GetRenewAfterIssuanceDays() int {
	return min(max(s.RenewAfterIssuanceDays, 0), MaxRenewAfterIssuanceDays)
}

// NormalizeHTTPChallengePort returns raw as a decimal TCP port between 1 and
// 65535, DefaultHTTPChallengePort for an empty value, and false when raw is
// anything else. The result is built from the parsed number, so it holds
// nothing Nginx reads as syntax.
func NormalizeHTTPChallengePort(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return DefaultHTTPChallengePort, true
	}
	if len(raw) > 5 {
		return "", false
	}
	for _, r := range raw {
		if r < '0' || r > '9' {
			return "", false
		}
	}
	port, err := strconv.Atoi(raw)
	if err != nil || port < 1 || port > 65535 {
		return "", false
	}
	return strconv.Itoa(port), true
}

var (
	invalidChallengePortMu     sync.Mutex
	invalidChallengePortWarned string
)

// GetHTTPChallengePort returns the HTTP-01 challenge port to listen on and to
// write into generated Nginx configuration. A stored value that is not a TCP
// port, from app.ini, the environment or an older version that did not check
// it, falls back to DefaultHTTPChallengePort, so it can never add statements
// to a generated configuration.
func (s *Cert) GetHTTPChallengePort() string {
	if port, ok := NormalizeHTTPChallengePort(s.HTTPChallengePort); ok {
		return port
	}

	invalidChallengePortMu.Lock()
	defer invalidChallengePortMu.Unlock()
	if invalidChallengePortWarned != s.HTTPChallengePort {
		invalidChallengePortWarned = s.HTTPChallengePort
		logger.Warnf("cert.HTTPChallengePort %q is not a TCP port, using %s instead", s.HTTPChallengePort, DefaultHTTPChallengePort)
	}
	return DefaultHTTPChallengePort
}
