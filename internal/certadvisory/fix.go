package certadvisory

import (
	"github.com/0xJacky/Nginx-UI/internal/cert"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/uozi-tech/cosy"
)

// FixResult tells what is left to do after an automatic fix.
type FixResult struct {
	// ReissueRequired is set when the certificate must be issued again for
	// the fix to take effect.
	ReissueRequired bool `json:"reissue_required"`
}

// ApplyFix runs the automatic fix of a rule for a certificate, only while the
// certificate has that finding (an ignored finding still counts).
func ApplyFix(certID uint64, ruleID string) (*FixResult, error) {
	rule, ok := RuleByID(ruleID)
	if !ok {
		return nil, cosy.WrapErrorWithParams(ErrUnknownRule, ruleID)
	}
	if rule.Fix != FixAuto {
		return nil, cosy.WrapErrorWithParams(ErrNoAutomaticFix, ruleID)
	}

	certModel, err := query.Cert.FirstByID(certID)
	if err != nil {
		return nil, err
	}
	result, err := Evaluate(Options{Certs: []*model.Cert{certModel}})
	if err != nil {
		return nil, err
	}
	if _, found := result.Find(certModel.ID, ruleID); !found {
		return nil, cosy.WrapErrorWithParams(ErrFindingNotFound, ruleID)
	}

	switch ruleID {
	case RuleMustStapleUnsupported:
		q := query.Cert
		if _, err = q.Where(q.ID.Eq(certModel.ID)).UpdateSimple(q.MustStaple.Value(false)); err != nil {
			return nil, err
		}
		return &FixResult{ReissueRequired: true}, nil
	case RuleAutoRenewalDisabled:
		if err = cert.SetAutoRenewal(certModel, true); err != nil {
			return nil, err
		}
		return &FixResult{}, nil
	default:
		return nil, cosy.WrapErrorWithParams(ErrNoAutomaticFix, ruleID)
	}
}
