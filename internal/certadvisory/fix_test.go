package certadvisory

import (
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/cert"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/go-acme/lego/v5/certcrypto"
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

// "Turn off and reissue" issues the certificate again right after the fix.
// That reissue must not turn automatic renewal back on for a certificate
// whose renewal the user switched off, or that is paused with its site.
func TestMustStapleFixReissueKeepsTheRenewalState(t *testing.T) {
	states := map[string]int{"off": model.AutoCertDisabled, "paused": model.AutoCertPaused}
	for name, state := range states {
		t.Run(name, func(t *testing.T) {
			env := setupTest(t)
			stapled := managedCert("a.example.com")
			stapled.Filename = "a.example.com"
			stapled.KeyType = certcrypto.EC256
			stapled.MustStaple = true
			stapled.AutoCert = state
			env.create(t, stapled)

			result, err := ApplyFix(stapled.ID, RuleMustStapleUnsupported)
			require.NoError(t, err)
			require.True(t, result.ReissueRequired)

			var stored model.Cert
			require.NoError(t, env.db.First(&stored, stapled.ID).Error)
			require.Equal(t, state, stored.AutoCert)

			// The record step of the issuance the guide starts next, with the
			// options it sends (reissueOptions in certAdvisory.ts).
			draft, err := cert.PersistCertDraft(stored.Filename, &cert.ConfigPayload{
				ServerName:       stored.Domains,
				ChallengeMethod:  stored.ChallengeMethod,
				KeyType:          stored.KeyType,
				ACMEUserID:       stored.ACMEUserID,
				MustStaple:       false,
				KeepRenewalState: true,
			})
			require.NoError(t, err)
			assert.Equal(t, stapled.ID, draft.ID)
			assert.False(t, draft.MustStaple)
			assert.Equal(t, state, draft.AutoCert, "the reissue must keep the renewal state")

			require.NoError(t, env.db.First(&stored, stapled.ID).Error)
			assert.Equal(t, state, stored.AutoCert)
			// Nothing was turned on, so no renewal is due for the record.
			for _, c := range model.GetAutoCertList() {
				assert.NotEqual(t, stapled.ID, c.ID)
			}
		})
	}
}
