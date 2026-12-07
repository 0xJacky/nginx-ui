package certadvisory

import (
	"errors"
	"testing"

	"github.com/0xJacky/Nginx-UI/model"
	"github.com/go-acme/lego/v5/certcrypto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uozi-tech/cosy"
	"gorm.io/gorm"
)

// stapledManualCert has two findings: must_staple_unsupported and
// auto_renewal_disabled.
func stapledManualCert(name string) *model.Cert {
	c := managedCert(name)
	c.MustStaple, c.AutoCert = true, model.AutoCertDisabled
	return c
}

func findingOf(t *testing.T, result *Result, certID uint64, ruleID string) Finding {
	t.Helper()
	finding, ok := result.Find(certID, ruleID)
	require.True(t, ok, "cert %d has no %s finding", certID, ruleID)
	return finding
}

func TestIgnoreGranularities(t *testing.T) {
	env := setupTest(t)
	settingsRenewalInterval(t, 40)
	a := env.create(t, stapledManualCert("a.example.com"))
	b := env.create(t, stapledManualCert("b.example.com"))
	c := env.create(t, stapledManualCert("c.example.com"))

	result := evaluateAll(t)
	assert.Equal(t, Counts{NeedsAction: 7}, result.Counts(), "two findings per certificate and the node finding")
	assert.Len(t, result.CertsNeedingAction(), 3)

	// One rule of one certificate.
	single, err := AddIgnore(IgnoreRequest{CertID: a.ID, RuleID: RuleMustStapleUnsupported, Reason: " known "}, 5)
	require.NoError(t, err)
	assert.Equal(t, "known", single.Reason)
	assert.Equal(t, uint64(5), single.UserID)
	// Every rule of one certificate.
	whole, err := AddIgnore(IgnoreRequest{CertID: b.ID, RuleID: model.CertAdvisoryRuleAll}, 5)
	require.NoError(t, err)
	// One rule for every certificate, and the node level rule.
	global, err := AddIgnore(IgnoreRequest{RuleID: RuleAutoRenewalDisabled}, 5)
	require.NoError(t, err)
	node, err := AddIgnore(IgnoreRequest{RuleID: RuleRenewalIntervalTooLong}, 5)
	require.NoError(t, err)

	result = evaluateAll(t)
	assert.Equal(t, single.ID, findingOf(t, result, a.ID, RuleMustStapleUnsupported).IgnoreID)
	assert.Equal(t, global.ID, findingOf(t, result, a.ID, RuleAutoRenewalDisabled).IgnoreID)
	// The certificate ignore wins over the rule ignore.
	assert.Equal(t, whole.ID, findingOf(t, result, b.ID, RuleMustStapleUnsupported).IgnoreID)
	assert.Equal(t, whole.ID, findingOf(t, result, b.ID, RuleAutoRenewalDisabled).IgnoreID)
	assert.False(t, findingOf(t, result, c.ID, RuleMustStapleUnsupported).Ignored)
	assert.Equal(t, global.ID, findingOf(t, result, c.ID, RuleAutoRenewalDisabled).IgnoreID)
	assert.Equal(t, node.ID, findingOf(t, result, 0, RuleRenewalIntervalTooLong).IgnoreID)

	assert.Equal(t, Counts{NeedsAction: 1, Ignored: 6}, result.Counts())
	assert.Equal(t, map[uint64]bool{c.ID: true}, result.CertsNeedingAction())
	assert.Empty(t, result.ForCert(a.ID))
	assert.Equal(t, []string{RuleMustStapleUnsupported}, ruleIDs(result.ForCert(c.ID)))
	assert.Len(t, result.Visible(false), 1)
	assert.Len(t, result.Visible(true), 7)
	assert.Len(t, result.Ignores, 4)

	// Ignoring the same pair twice keeps the first ignore.
	again, err := AddIgnore(IgnoreRequest{CertID: a.ID, RuleID: RuleMustStapleUnsupported, Reason: "other"}, 6)
	require.NoError(t, err)
	assert.Equal(t, single.ID, again.ID)
	assert.Equal(t, "known", again.Reason)
	assert.Len(t, evaluateAll(t).Ignores, 4)

	// Removing an ignore brings the finding back.
	require.NoError(t, RemoveIgnore(global.ID))
	result = evaluateAll(t)
	assert.False(t, findingOf(t, result, c.ID, RuleAutoRenewalDisabled).Ignored)
	assert.Equal(t, whole.ID, findingOf(t, result, b.ID, RuleAutoRenewalDisabled).IgnoreID)
	assert.ErrorIs(t, RemoveIgnore(global.ID), gorm.ErrRecordNotFound)

	// Ignores survive changes to the record, such as a renewal.
	require.NoError(t, env.db.Model(a).Update("fingerprint", "renewed").Error)
	assert.True(t, findingOf(t, evaluateAll(t), a.ID, RuleMustStapleUnsupported).Ignored)

	// Deleting the certificate deletes its ignores and keeps the others.
	require.NoError(t, b.Remove())
	var rows []*model.CertAdvisoryIgnore
	require.NoError(t, env.db.Order("id").Find(&rows).Error)
	require.Len(t, rows, 2)
	assert.Equal(t, single.ID, rows[0].ID)
	assert.Equal(t, node.ID, rows[1].ID)
}

func TestAddIgnoreValidation(t *testing.T) {
	env := setupTest(t)
	c := env.create(t, managedCert("a.example.com"))

	tests := []struct {
		name    string
		request IgnoreRequest
		wantErr error
	}{
		{"every rule of every certificate", IgnoreRequest{RuleID: model.CertAdvisoryRuleAll}, ErrIgnoreNeedsTarget},
		{"unknown rule", IgnoreRequest{CertID: c.ID, RuleID: "bogus"}, ErrUnknownRule},
		{"node rule for a certificate", IgnoreRequest{CertID: c.ID, RuleID: RuleRenewalIntervalTooLong}, ErrNodeRuleNeedsNoCert},
		{"missing certificate", IgnoreRequest{CertID: 9999, RuleID: RuleCADiscontinued}, gorm.ErrRecordNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := AddIgnore(tt.request, 0)
			require.Error(t, err)
			if tt.wantErr == gorm.ErrRecordNotFound {
				assert.ErrorIs(t, err, gorm.ErrRecordNotFound)
				return
			}
			assert.Equal(t, codeOf(t, tt.wantErr), codeOf(t, err))
		})
	}

	// An ignore may cover a certificate without findings yet.
	_, err := AddIgnore(IgnoreRequest{CertID: c.ID, RuleID: RuleCADiscontinued}, 0)
	assert.NoError(t, err)
}

// codeOf returns the code of a cosy error, wrapped with parameters or not.
func codeOf(t *testing.T, err error) int32 {
	t.Helper()
	var cosyErr *cosy.Error
	require.True(t, errors.As(err, &cosyErr), "%v is not a cosy error", err)
	return cosyErr.Code
}

// The certificates of one configuration (one per key type) share Filename.
// Revoking one removes a loaded record, which deletes only that record, so
// the ignores and notices of the other one must stay.
func TestRemoveKeepsAdvisoryRecordsOfSiblingCerts(t *testing.T) {
	env := setupTest(t)
	pair := func(keyType certcrypto.KeyType) *model.Cert {
		c := managedCert("pair.example.com")
		c.Filename = "pair.example.com"
		c.KeyType = keyType
		c.AutoCert = model.AutoCertDisabled
		return env.create(t, c)
	}
	rsa, ec := pair(certcrypto.RSA2048), pair(certcrypto.EC256)

	for _, c := range []*model.Cert{rsa, ec} {
		_, err := AddIgnore(IgnoreRequest{CertID: c.ID, RuleID: RuleAutoRenewalDisabled, Reason: "renewed elsewhere"}, 1)
		require.NoError(t, err)
		require.NoError(t, env.db.Create(&model.CertAdvisoryNotice{
			CertID: c.ID, RuleID: RuleAutoRenewalDisabled, FirstSeenAt: testNow,
		}).Error)
	}

	require.NoError(t, rsa.Remove())

	var certs []*model.Cert
	require.NoError(t, env.db.Find(&certs).Error)
	require.Len(t, certs, 1, "only the removed record is gone")
	assert.Equal(t, ec.ID, certs[0].ID)

	var ignores []*model.CertAdvisoryIgnore
	require.NoError(t, env.db.Find(&ignores).Error)
	require.Len(t, ignores, 1, "the ignore of the surviving certificate stays")
	assert.Equal(t, ec.ID, ignores[0].CertID)
	var notices []*model.CertAdvisoryNotice
	require.NoError(t, env.db.Find(&notices).Error)
	require.Len(t, notices, 1, "the notice of the surviving certificate stays")
	assert.Equal(t, ec.ID, notices[0].CertID)
	assert.True(t, findingOf(t, evaluateAll(t), ec.ID, RuleAutoRenewalDisabled).Ignored)

	// Deleting a configuration removes every certificate of it by Filename,
	// and their advisory records with them.
	other := env.create(t, stapledManualCert("other.example.com"))
	_, err := AddIgnore(IgnoreRequest{CertID: other.ID, RuleID: RuleMustStapleUnsupported}, 1)
	require.NoError(t, err)
	third := pair(certcrypto.RSA2048)
	_, err = AddIgnore(IgnoreRequest{CertID: third.ID, RuleID: model.CertAdvisoryRuleAll}, 1)
	require.NoError(t, err)

	require.NoError(t, (&model.Cert{Filename: "pair.example.com"}).Remove())

	require.NoError(t, env.db.Find(&certs).Error)
	require.Len(t, certs, 1)
	assert.Equal(t, other.ID, certs[0].ID)
	require.NoError(t, env.db.Find(&ignores).Error)
	require.Len(t, ignores, 1, "only the ignore of the other configuration stays")
	assert.Equal(t, other.ID, ignores[0].CertID)
	require.NoError(t, env.db.Find(&notices).Error)
	assert.Empty(t, notices)
}
