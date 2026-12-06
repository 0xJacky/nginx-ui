package certadvisory

import (
	"testing"

	"github.com/0xJacky/Nginx-UI/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestApplyFix(t *testing.T) {
	env := setupTest(t)
	stapled := env.create(t, stapledManualCert("a.example.com"))
	clean := env.create(t, managedCert("b.example.com"))
	buypass := managedCert("c.example.com")
	buypass.ACMEUserID = env.user("buypass")
	env.create(t, buypass)

	// An ignored finding can still be fixed.
	_, err := AddIgnore(IgnoreRequest{CertID: stapled.ID, RuleID: model.CertAdvisoryRuleAll}, 0)
	require.NoError(t, err)

	result, err := ApplyFix(stapled.ID, RuleMustStapleUnsupported)
	require.NoError(t, err)
	assert.True(t, result.ReissueRequired)

	result, err = ApplyFix(stapled.ID, RuleAutoRenewalDisabled)
	require.NoError(t, err)
	assert.False(t, result.ReissueRequired)

	var stored model.Cert
	require.NoError(t, env.db.First(&stored, stapled.ID).Error)
	assert.False(t, stored.MustStaple)
	assert.Equal(t, model.AutoCertEnabled, stored.AutoCert)
	assert.Empty(t, findingsOf(evaluateAll(t), stapled.ID))

	tests := []struct {
		name    string
		certID  uint64
		ruleID  string
		wantErr error
	}{
		{"fixed already", stapled.ID, RuleMustStapleUnsupported, ErrFindingNotFound},
		{"no such finding", clean.ID, RuleAutoRenewalDisabled, ErrFindingNotFound},
		{"guided rule", buypass.ID, RuleCADiscontinued, ErrNoAutomaticFix},
		{"manual rule", buypass.ID, RuleClientAuthEKURemoved, ErrNoAutomaticFix},
		{"node rule", buypass.ID, RuleRenewalIntervalTooLong, ErrNoAutomaticFix},
		{"unknown rule", buypass.ID, "bogus", ErrUnknownRule},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ApplyFix(tt.certID, tt.ruleID)
			require.Error(t, err)
			assert.Equal(t, codeOf(t, tt.wantErr), codeOf(t, err))
		})
	}

	_, err = ApplyFix(9999, RuleAutoRenewalDisabled)
	assert.ErrorIs(t, err, gorm.ErrRecordNotFound)
}
