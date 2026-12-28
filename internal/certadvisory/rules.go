// Package certadvisory finds managed certificates that an industry policy
// change keeps from renewing, or that need attention before a change takes
// effect.
//
// Rules are data plus a detect function, all registered in registry. One
// evaluation builds a shared Context (ACME users, DNS credentials, the
// upstream usage index and the settings) once, so a list of certificates
// costs a fixed number of queries and a single configuration scan.
package certadvisory

import (
	"slices"
	"time"

	"github.com/0xJacky/Nginx-UI/model"
)

// Severity tells how urgent a finding is.
type Severity string

const (
	SeverityError   Severity = "error"
	SeverityWarning Severity = "warning"
)

// Fix tells how a finding is resolved.
type Fix string

const (
	// FixAuto findings are fixed by POST /certs/:id/advisories/:rule_id/fix.
	FixAuto Fix = "auto"
	// FixGuided findings need a choice from the user, such as another ACME
	// account, which the UI walks them through.
	FixGuided Fix = "guided"
	// FixManual findings need a change outside Nginx UI.
	FixManual Fix = "manual"
)

// Scope tells what a rule is evaluated against.
type Scope string

const (
	ScopeCertificate Scope = "certificate"
	// ScopeNode rules describe the node and report findings with cert id 0.
	ScopeNode Scope = "node"
)

// State tells whether a finding already applies.
type State string

const (
	StateUpcoming State = "upcoming"
	StateActive   State = "active"
)

// Rule ids. They are stored in ignores and notices, so they must stay stable.
const (
	RuleMustStapleUnsupported      = "must_staple_unsupported"
	RuleCADiscontinued             = "ca_discontinued"
	RuleAutoRenewalDisabled        = "auto_renewal_disabled"
	RuleClientAuthEKURemoved       = "client_auth_eku_removed"
	RuleValidationUnavailable      = "validation_unavailable"
	RuleRenewalIntervalTooLong     = "renewal_interval_too_long"
	RuleRenewAfterIssuanceTooShort = "renew_after_issuance_too_short"
)

// Stage is one step of a change that takes effect in several steps.
type Stage struct {
	// ValidityDays is the certificate lifetime from this stage on.
	ValidityDays  int       `json:"validity_days"`
	EffectiveFrom time.Time `json:"effective_from"`
}

// CAChange dates a change per certificate authority.
type CAChange struct {
	CA            CA        `json:"ca"`
	EffectiveFrom time.Time `json:"effective_from"`
}

// Rule describes one advisory.
type Rule struct {
	ID       string   `json:"id"`
	Scope    Scope    `json:"scope"`
	Severity Severity `json:"severity"`
	Fix      Fix      `json:"fix"`
	// EffectiveFrom is when the change took or takes effect, nil for rules
	// that do not depend on a date.
	EffectiveFrom *time.Time `json:"effective_from"`
	// Stages lists the steps of a staged change.
	Stages []Stage `json:"stages"`
	// CAs dates the change per certificate authority when they differ.
	CAs []CAChange `json:"cas,omitempty"`

	detect     func(ctx *Context, rule *Rule, c *model.Cert) *detection
	detectNode func(ctx *Context, rule *Rule) *detection
}

// detection is what a detect function reports. A nil EffectiveFrom falls
// back to the rule's date.
type detection struct {
	EffectiveFrom *time.Time
	Details       map[string]any
	// NeedsConfirmation marks a detection that depends on state which comes
	// and goes on its own, such as a plugin being installed or restarted. It
	// is announced only after two consecutive health checks report it.
	NeedsConfirmation bool
}

func date(year int, month time.Month, day int) time.Time {
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

func datePtr(year int, month time.Month, day int) *time.Time {
	t := date(year, month, day)
	return &t
}

// stageNoticeWindow is how long before a lifetime stage the node level rule
// starts to report it.
const stageNoticeWindow = 90 * 24 * time.Hour

// minRenewAfterIssuanceDays is the shortest time between two renewals that
// raises no advisory. Let's Encrypt issues at most 5 certificates for the same
// identifiers in 7 days, so with a shorter time several renewals share one
// window and leave less room for retries, for a manual reissue and for other
// nodes that request the same certificate.
const minRenewAfterIssuanceDays = 7

// registry holds every rule in the order findings are reported.
var registry = []*Rule{
	{
		// Let's Encrypt rejects every order whose CSR asks for OCSP
		// Must-Staple: "OCSP must-staple extension is no longer available".
		ID:            RuleMustStapleUnsupported,
		Scope:         ScopeCertificate,
		Severity:      SeverityError,
		Fix:           FixAuto,
		EffectiveFrom: datePtr(2025, time.May, 7),
		detect:        detectMustStaple,
	},
	{
		// Buypass stopped issuing; its ACME directories answer 404.
		ID:            RuleCADiscontinued,
		Scope:         ScopeCertificate,
		Severity:      SeverityError,
		Fix:           FixGuided,
		EffectiveFrom: datePtr(2025, time.October, 31),
		detect:        detectCADiscontinued,
	},
	{
		ID:       RuleAutoRenewalDisabled,
		Scope:    ScopeCertificate,
		Severity: SeverityWarning,
		Fix:      FixAuto,
		detect:   detectAutoRenewalDisabled,
	},
	{
		// The TLS client authentication usage is no longer issued.
		ID:            RuleClientAuthEKURemoved,
		Scope:         ScopeCertificate,
		Severity:      SeverityWarning,
		Fix:           FixManual,
		EffectiveFrom: datePtr(2025, time.October, 14),
		CAs: []CAChange{
			{CA: CAZeroSSL, EffectiveFrom: date(2025, time.October, 14)},
			{CA: CALetsEncrypt, EffectiveFrom: date(2026, time.February, 11)},
			{CA: CAGoogleTrustServices, EffectiveFrom: date(2026, time.April, 13)},
		},
		detect: detectClientAuthEKU,
	},
	{
		ID:       RuleValidationUnavailable,
		Scope:    ScopeCertificate,
		Severity: SeverityWarning,
		Fix:      FixGuided,
		detect:   detectValidationUnavailable,
	},
	{
		// The default (classic) Let's Encrypt lifetime shrinks from 90 days.
		ID:            RuleRenewalIntervalTooLong,
		Scope:         ScopeNode,
		Severity:      SeverityWarning,
		Fix:           FixGuided,
		EffectiveFrom: datePtr(2027, time.February, 10),
		Stages: []Stage{
			{ValidityDays: 64, EffectiveFrom: date(2027, time.February, 10)},
			{ValidityDays: 45, EffectiveFrom: date(2028, time.February, 16)},
		},
		detectNode: detectRenewalInterval,
	},
	{
		// Frequent renewals run into the rate limits of Let's Encrypt.
		ID:         RuleRenewAfterIssuanceTooShort,
		Scope:      ScopeNode,
		Severity:   SeverityWarning,
		Fix:        FixGuided,
		detectNode: detectRenewAfterIssuance,
	},
}

// Rules returns the registry, in report order.
func Rules() []Rule {
	rules := make([]Rule, 0, len(registry))
	for _, rule := range registry {
		copied := *rule
		if copied.Stages == nil {
			copied.Stages = []Stage{}
		} else {
			copied.Stages = slices.Clone(copied.Stages)
		}
		copied.CAs = slices.Clone(copied.CAs)
		rules = append(rules, copied)
	}
	return rules
}

// RuleByID returns the rule with the id.
func RuleByID(id string) (*Rule, bool) {
	for _, rule := range registry {
		if rule.ID == id {
			return rule, true
		}
	}
	return nil, false
}

// caChange returns the date a rule took effect for a CA.
func (r *Rule) caChange(ca CA) (time.Time, bool) {
	for _, change := range r.CAs {
		if change.CA == ca {
			return change.EffectiveFrom, true
		}
	}
	return time.Time{}, false
}
