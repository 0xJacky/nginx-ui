package certadvisory

import (
	"time"

	"github.com/0xJacky/Nginx-UI/internal/site"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
)

// Finding is one rule that applies to one certificate, or to the node when
// CertID is 0.
type Finding struct {
	CertID        uint64     `json:"cert_id"`
	CertName      string     `json:"cert_name"`
	RuleID        string     `json:"rule_id"`
	Severity      Severity   `json:"severity"`
	State         State      `json:"state"`
	EffectiveFrom *time.Time `json:"effective_from"`
	Fix           Fix        `json:"fix"`
	Ignored       bool       `json:"ignored"`
	// IgnoreID is the ignore that covers the finding, 0 when none does.
	IgnoreID uint64         `json:"ignore_id"`
	Details  map[string]any `json:"details"`

	// needsConfirmation holds back the notification until a second health
	// check still reports the finding. See detection.NeedsConfirmation.
	needsConfirmation bool
}

// Counts summarizes the findings of an evaluation.
type Counts struct {
	// NeedsAction counts the findings no ignore covers.
	NeedsAction int `json:"needs_action"`
	// Ignored counts the findings an ignore covers.
	Ignored int `json:"ignored"`
}

// Options selects what an evaluation covers.
type Options struct {
	// Now defaults to the current time.
	Now time.Time
	// Certs limits the evaluation to these certificates and skips the node
	// level rules. Nil evaluates every certificate and the node level rules.
	Certs []*model.Cert
	// UsageIndex reuses a configuration scan the caller already did.
	UsageIndex *site.CertificateUsageIndex
}

// Result holds every finding, ignored ones included, and the ignores.
type Result struct {
	Findings []Finding
	// Ignores lists the ignores that still apply to something: rows of
	// deleted certificates are left out when every certificate was evaluated.
	Ignores []*model.CertAdvisoryIgnore
}

// Evaluate runs every rule against the managed certificates.
func Evaluate(opts Options) (*Result, error) {
	if model.UseDB() == nil {
		return nil, ErrDatabaseNotInitialized
	}
	at := opts.Now
	if at.IsZero() {
		at = now()
	}

	whole := opts.Certs == nil
	certs := opts.Certs
	if whole {
		var err error
		if certs, err = query.Cert.Find(); err != nil {
			return nil, err
		}
	}

	managed := make([]*model.Cert, 0, len(certs))
	for _, c := range certs {
		if c != nil && IsManaged(c) {
			managed = append(managed, c)
		}
	}
	result := &Result{Findings: make([]Finding, 0), Ignores: make([]*model.CertAdvisoryIgnore, 0)}
	if len(managed) == 0 && !whole {
		return result, nil
	}

	ignores, err := query.CertAdvisoryIgnore.Order(query.CertAdvisoryIgnore.ID).Find()
	if err != nil {
		return nil, err
	}
	if whole {
		existing := make(map[uint64]bool, len(certs))
		for _, c := range certs {
			existing[c.ID] = true
		}
		for _, ignore := range ignores {
			if ignore.CertID == 0 || existing[ignore.CertID] {
				result.Ignores = append(result.Ignores, ignore)
			}
		}
	} else {
		result.Ignores = ignores
	}

	ctx, err := newContext(at, managed, opts.UsageIndex)
	if err != nil {
		return nil, err
	}

	for _, c := range managed {
		for _, rule := range registry {
			if rule.detect == nil {
				continue
			}
			if d := rule.detect(ctx, rule, c); d != nil {
				result.Findings = append(result.Findings, newFinding(rule, d, at, c.ID, certName(c)))
			}
		}
	}
	if whole {
		for _, rule := range registry {
			if rule.detectNode == nil {
				continue
			}
			if d := rule.detectNode(ctx, rule); d != nil {
				result.Findings = append(result.Findings, newFinding(rule, d, at, 0, ""))
			}
		}
	}

	applyIgnores(result.Findings, result.Ignores)
	return result, nil
}

func newFinding(rule *Rule, d *detection, at time.Time, certID uint64, name string) Finding {
	effectiveFrom := d.EffectiveFrom
	if effectiveFrom == nil {
		effectiveFrom = rule.EffectiveFrom
	}
	state := StateActive
	if effectiveFrom != nil && at.Before(*effectiveFrom) {
		state = StateUpcoming
	}
	details := d.Details
	if details == nil {
		details = map[string]any{}
	}
	return Finding{
		CertID:        certID,
		CertName:      name,
		RuleID:        rule.ID,
		Severity:      rule.Severity,
		State:         state,
		EffectiveFrom: effectiveFrom,
		Fix:           rule.Fix,
		Details:       details,

		needsConfirmation: d.NeedsConfirmation,
	}
}

type ignoreKey struct {
	certID uint64
	ruleID string
}

// applyIgnores flags the findings an ignore covers. The most specific ignore
// wins: the rule of the certificate, then every rule of the certificate, then
// the rule for every certificate.
func applyIgnores(findings []Finding, ignores []*model.CertAdvisoryIgnore) {
	byKey := make(map[ignoreKey]*model.CertAdvisoryIgnore, len(ignores))
	for _, ignore := range ignores {
		byKey[ignoreKey{ignore.CertID, ignore.RuleID}] = ignore
	}
	for i := range findings {
		finding := &findings[i]
		candidates := []ignoreKey{{0, finding.RuleID}}
		if finding.CertID != 0 {
			candidates = []ignoreKey{
				{finding.CertID, finding.RuleID},
				{finding.CertID, model.CertAdvisoryRuleAll},
				{0, finding.RuleID},
			}
		}
		for _, key := range candidates {
			if ignore, ok := byKey[key]; ok {
				finding.Ignored = true
				finding.IgnoreID = ignore.ID
				break
			}
		}
	}
}

func certName(c *model.Cert) string {
	if c.Name != "" {
		return c.Name
	}
	if len(c.Domains) > 0 {
		return c.Domains[0]
	}
	return ""
}

// Visible returns the findings to show: those no ignore covers, plus the
// ignored ones when asked for.
func (r *Result) Visible(includeIgnored bool) []Finding {
	findings := make([]Finding, 0, len(r.Findings))
	for _, finding := range r.Findings {
		if includeIgnored || !finding.Ignored {
			findings = append(findings, finding)
		}
	}
	return findings
}

// ForCert returns the findings of one certificate that no ignore covers.
func (r *Result) ForCert(certID uint64) []Finding {
	findings := make([]Finding, 0)
	if r == nil {
		return findings
	}
	for _, finding := range r.Findings {
		if finding.CertID == certID && !finding.Ignored {
			findings = append(findings, finding)
		}
	}
	return findings
}

// Find returns the finding of a rule for a certificate, ignored or not.
func (r *Result) Find(certID uint64, ruleID string) (Finding, bool) {
	for _, finding := range r.Findings {
		if finding.CertID == certID && finding.RuleID == ruleID {
			return finding, true
		}
	}
	return Finding{}, false
}

// CertsNeedingAction returns the certificates with at least one finding no
// ignore covers.
func (r *Result) CertsNeedingAction() map[uint64]bool {
	ids := make(map[uint64]bool)
	for _, finding := range r.Findings {
		if finding.CertID != 0 && !finding.Ignored {
			ids[finding.CertID] = true
		}
	}
	return ids
}

// Counts counts the findings with and without an ignore.
func (r *Result) Counts() Counts {
	var counts Counts
	for _, finding := range r.Findings {
		if finding.Ignored {
			counts.Ignored++
		} else {
			counts.NeedsAction++
		}
	}
	return counts
}
