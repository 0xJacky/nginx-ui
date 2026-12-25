package certadvisory

import (
	"strings"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/cert"
	"github.com/0xJacky/Nginx-UI/internal/cert/dns"
	"github.com/0xJacky/Nginx-UI/internal/site"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/0xJacky/Nginx-UI/settings"
)

// Test seams.
var (
	now = time.Now
	// dns01ProviderCodes lists the DNS provider codes an installed and
	// enabled plugin can solve DNS-01 with.
	dns01ProviderCodes = func() map[string]bool {
		codes := make(map[string]bool)
		for _, provider := range dns.GetProvidersList() {
			if provider.DNS01 {
				codes[provider.Code] = true
			}
		}
		return codes
	}
	buildUsageIndex = site.BuildCertificateUsageIndex
	clientAuthUsage = cert.HasClientAuthUsage
)

// Context is built once per evaluation and shared by every rule, so a list of
// certificates costs a fixed number of queries and one configuration scan.
type Context struct {
	Now             time.Time
	RenewalInterval int
	// RenewAfterIssuanceDays is 0 when certificates renew by their remaining
	// validity alone.
	RenewAfterIssuanceDays int
	DefaultCADir           string

	// certs are the managed certificates under evaluation.
	certs     []*model.Cert
	acmeUsers map[uint64]*model.AcmeUser
	// dnsCredentials maps the credential ids of the DNS-01 certificates to
	// their provider codes. Deleted credentials are absent.
	dnsCredentials map[uint64]string

	dns01Codes map[string]bool
	usage      *site.CertificateUsageIndex
}

func newContext(at time.Time, certs []*model.Cert, usage *site.CertificateUsageIndex) (*Context, error) {
	ctx := &Context{
		Now:                    at,
		RenewalInterval:        settings.CertSettings.GetCertRenewalInterval(),
		RenewAfterIssuanceDays: settings.CertSettings.GetRenewAfterIssuanceDays(),
		DefaultCADir:           settings.CertSettings.GetCADir(),
		certs:                  certs,
		acmeUsers:              make(map[uint64]*model.AcmeUser),
		dnsCredentials:         make(map[uint64]string),
		usage:                  usage,
	}

	var userIDs, credentialIDs []uint64
	for _, c := range certs {
		if c.ACMEUserID != 0 {
			userIDs = append(userIDs, c.ACMEUserID)
		}
		if isDNS01(c) && c.DnsCredentialID != 0 {
			credentialIDs = append(credentialIDs, c.DnsCredentialID)
		}
	}

	if len(userIDs) > 0 {
		u := query.AcmeUser
		users, err := u.Select(u.ID, u.CADir).Where(u.ID.In(userIDs...)).Find()
		if err != nil {
			return nil, err
		}
		for _, user := range users {
			ctx.acmeUsers[user.ID] = user
		}
	}

	if len(credentialIDs) > 0 {
		d := query.DnsCredential
		credentials, err := d.Select(d.ID, d.ProviderCode).Where(d.ID.In(credentialIDs...)).Find()
		if err != nil {
			return nil, err
		}
		for _, credential := range credentials {
			ctx.dnsCredentials[credential.ID] = credential.ProviderCode
		}
	}

	return ctx, nil
}

// caDir returns the ACME directory a renewal of c would use: the one of its
// ACME user, or the default directory when it has none or the user is gone,
// which is what issuance falls back to.
func (ctx *Context) caDir(c *model.Cert) string {
	if user, ok := ctx.acmeUsers[c.ACMEUserID]; ok && strings.TrimSpace(user.CADir) != "" {
		return user.CADir
	}
	return ctx.DefaultCADir
}

func (ctx *Context) ca(c *model.Cert) CA {
	return identifyCA(ctx.caDir(c))
}

func (ctx *Context) hasDNS01Provider(code string) bool {
	if ctx.dns01Codes == nil {
		ctx.dns01Codes = dns01ProviderCodes()
	}
	return code != "" && ctx.dns01Codes[code]
}

// usageIndex scans the configurations on first use, so evaluations that never
// ask about upstream client certificates do not read them.
func (ctx *Context) usageIndex() *site.CertificateUsageIndex {
	if ctx.usage == nil {
		ctx.usage = buildUsageIndex()
	}
	return ctx.usage
}

func isDNS01(c *model.Cert) bool {
	return strings.EqualFold(c.ChallengeMethod, cert.DNS01)
}

// IsManaged reports whether c is in scope: a certificate issued through ACME
// by Nginx UI. Uploaded, self-signed and synced certificates never are.
func IsManaged(c *model.Cert) bool {
	return cert.CanSwitchAutoRenewal(c)
}
