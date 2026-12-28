package certadvisory

import (
	"strings"
	"time"

	"github.com/0xJacky/Nginx-UI/model"
)

// Reasons of validation_unavailable findings.
const (
	ReasonDNSCredentialMissing   = "dns_credential_missing"
	ReasonDNSProviderUnavailable = "dns_provider_unavailable"
)

func detectMustStaple(ctx *Context, _ *Rule, c *model.Cert) *detection {
	if !c.MustStaple || ctx.ca(c) != CALetsEncrypt {
		return nil
	}
	return &detection{Details: map[string]any{"ca": CALetsEncrypt, "ca_dir": ctx.caDir(c)}}
}

func detectCADiscontinued(ctx *Context, _ *Rule, c *model.Cert) *detection {
	if ctx.ca(c) != CABuypass {
		return nil
	}
	return &detection{Details: map[string]any{"ca": CABuypass, "ca_dir": ctx.caDir(c)}}
}

// detectAutoRenewalDisabled reports renewals the user switched off. Paused
// renewals belong to a disabled configuration and resume with it. Renewals
// Nginx UI switched off itself are not the user's choice and turning them
// back on would renew a superseded, orphaned or imported certificate.
func detectAutoRenewalDisabled(_ *Context, _ *Rule, c *model.Cert) *detection {
	if c.AutoCert != model.AutoCertDisabled || c.AutoRenewalDisabledBySystem() {
		return nil
	}
	return &detection{Details: map[string]any{}}
}

// detectClientAuthEKU reports certificates presented to upstreams as client
// certificates by a CA that no longer issues the client authentication usage:
// the next renewal leaves those upstream connections without a usable
// certificate.
func detectClientAuthEKU(ctx *Context, rule *Rule, c *model.Cert) *detection {
	ca := ctx.ca(c)
	effectiveFrom, ok := rule.caChange(ca)
	if !ok || c.SSLCertificatePath == "" {
		return nil
	}
	usedBy := ctx.usageIndex().LookupUpstreamClient(c.SSLCertificatePath)
	if len(usedBy) == 0 {
		return nil
	}

	details := map[string]any{
		"ca":      ca,
		"ca_dir":  ctx.caDir(c),
		"used_by": usedBy,
		// nil when the certificate file cannot be read.
		"leaf_has_client_auth": nil,
	}
	if hasClientAuth, err := clientAuthUsage(c.SSLCertificatePath); err == nil {
		details["leaf_has_client_auth"] = hasClientAuth
	}
	return &detection{EffectiveFrom: &effectiveFrom, Details: details}
}

// detectValidationUnavailable reports certificates whose challenge cannot be
// set up. Only local data is checked, never the network.
//
// HTTP-01 is not checked: its only static check runs nginx -T on the control
// target (local, container or SSH) on every call, which is too slow for a list
// request, and it cannot follow upstream names, so it would report working
// routes.
func detectValidationUnavailable(ctx *Context, _ *Rule, c *model.Cert) *detection {
	if !isDNS01(c) {
		return nil
	}

	details := map[string]any{
		"challenge_method":  model.CertChallengeMethodDNS01,
		"dns_credential_id": c.DnsCredentialID,
	}
	code, ok := ctx.dnsCredentials[c.DnsCredentialID]
	if c.DnsCredentialID == 0 || !ok {
		details["reason"] = ReasonDNSCredentialMissing
		return &detection{Details: details}
	}
	if !ctx.hasDNS01Provider(code) {
		details["reason"] = ReasonDNSProviderUnavailable
		details["provider_code"] = code
		// The provider plugin may be installing, starting or restarting.
		return &detection{Details: details, NeedsConfirmation: true}
	}
	return nil
}

// detectRenewalInterval reports a renewal interval longer than half of the
// lifetime of a shorter Let's Encrypt lifetime stage. The interval is the
// remaining validity at which renewal starts, so such an interval renews the
// certificates of that stage before half of their lifetime has passed. A
// stage is reported from stageNoticeWindow before its date; once a stage is
// in effect the latest such stage is reported instead.
func detectRenewalInterval(ctx *Context, rule *Rule) *detection {
	var certIDs []uint64
	for _, c := range ctx.certs {
		if usesClassicLetsEncryptProfile(ctx, c) {
			certIDs = append(certIDs, c.ID)
		}
	}
	if len(certIDs) == 0 {
		return nil
	}

	interval := ctx.RenewalInterval
	var reported *Stage
	for i := range rule.Stages {
		stage := &rule.Stages[i]
		if interval*2 <= stage.ValidityDays {
			continue
		}
		if !ctx.Now.Before(stage.EffectiveFrom) {
			// In effect: a later stage in effect replaces it.
			reported = stage
			continue
		}
		if reported == nil && !ctx.Now.Before(stage.EffectiveFrom.Add(-stageNoticeWindow)) {
			reported = stage
		}
		break
	}
	if reported == nil {
		return nil
	}

	effectiveFrom := reported.EffectiveFrom
	return &detection{
		EffectiveFrom: &effectiveFrom,
		Details: map[string]any{
			"threshold_days":     interval,
			"max_threshold_days": reported.ValidityDays / 2,
			"validity_days":      reported.ValidityDays,
			"stage_date":         reported.EffectiveFrom.Format(time.DateOnly),
			"cert_ids":           certIDs,
		},
	}
}

// detectRenewAfterIssuance reports a time from issuance to renewal so short
// that Let's Encrypt certificates run into its rate limits. Short-lived
// certificates do not follow that setting.
func detectRenewAfterIssuance(ctx *Context, _ *Rule) *detection {
	days := ctx.RenewAfterIssuanceDays
	if days == 0 || days >= minRenewAfterIssuanceDays {
		return nil
	}

	var certIDs []uint64
	for _, c := range ctx.certs {
		if c.AutoCert == model.AutoCertEnabled && ctx.ca(c) == CALetsEncrypt &&
			!strings.EqualFold(strings.TrimSpace(c.Profile), "shortlived") {
			certIDs = append(certIDs, c.ID)
		}
	}
	if len(certIDs) == 0 {
		return nil
	}

	return &detection{Details: map[string]any{
		"renew_after_days":     days,
		"min_renew_after_days": minRenewAfterIssuanceDays,
		"cert_ids":             certIDs,
	}}
}

func usesClassicLetsEncryptProfile(ctx *Context, c *model.Cert) bool {
	profile := strings.ToLower(strings.TrimSpace(c.Profile))
	return (profile == "" || profile == "classic") && ctx.ca(c) == CALetsEncrypt
}
