package certadvisory

import (
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/cert"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/go-acme/lego/v5/certcrypto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func disabledCert(name, disabledBy string) *model.Cert {
	c := managedCert(name)
	c.AutoCert = model.AutoCertDisabled
	c.AutoCertDisabledBy = disabledBy
	return c
}

func TestAutoRenewalDisabledReportsOnlyTheUsersChoice(t *testing.T) {
	env := setupTest(t)
	user := env.create(t, disabledCert("user.example.com", model.AutoCertDisabledByUser))
	ingress := env.create(t, disabledCert("ingress.example.com", model.AutoCertDisabledByIngress))
	imported := env.create(t, disabledCert("import.example.com", model.AutoCertDisabledByImport))
	// A value a later version wrote is not the user's choice either.
	unknown := env.create(t, disabledCert("later.example.com", "something-new"))
	// A record from before the column: nothing tells who switched it off.
	legacy := env.create(t, disabledCert("legacy.example.com", ""))
	require.NoError(t, env.db.Exec("UPDATE certs SET auto_cert_disabled_by = NULL WHERE id = ?", legacy.ID).Error)
	// The value only counts while the renewal is off.
	stale := managedCert("stale.example.com")
	stale.AutoCertDisabledBy = model.AutoCertDisabledByIngress
	env.create(t, stale)

	result := evaluateAll(t)
	assert.Equal(t, []string{RuleAutoRenewalDisabled}, ruleIDs(findingsOf(result, user.ID)))
	assert.Equal(t, []string{RuleAutoRenewalDisabled}, ruleIDs(findingsOf(result, legacy.ID)))
	assert.Empty(t, findingsOf(result, ingress.ID))
	assert.Empty(t, findingsOf(result, imported.ID))
	assert.Empty(t, findingsOf(result, unknown.ID))
	assert.Empty(t, findingsOf(result, stale.ID))
	assert.Equal(t, map[uint64]bool{user.ID: true, legacy.ID: true}, result.CertsNeedingAction())
}

func TestSelfDisabledRecordsAreNotAnnouncedOrFixed(t *testing.T) {
	for _, disabledBy := range []string{model.AutoCertDisabledByIngress, model.AutoCertDisabledByImport} {
		t.Run(disabledBy, func(t *testing.T) {
			env := setupTest(t)
			sent := captureNotifications(t)
			c := env.create(t, disabledCert("a.example.com", disabledBy))

			assertRenewalOffNotReported(t, env, sent, c.ID)

			var stored model.Cert
			require.NoError(t, env.db.First(&stored, c.ID).Error)
			assert.Equal(t, disabledBy, stored.AutoCertDisabledBy)
		})
	}
}

// A finding that was announced before the upgrade, for a record that is now
// known to be switched off by Nginx UI, forgets its notice like any resolved
// finding.
func TestNoticeOfSelfDisabledRecordIsForgotten(t *testing.T) {
	env := setupTest(t)
	sent := captureNotifications(t)
	c := env.create(t, disabledCert("a.example.com", model.AutoCertDisabledByUser))
	Notify()
	require.Len(t, *sent, 1)

	require.NoError(t, env.db.Model(c).Update("auto_cert_disabled_by", model.AutoCertDisabledByIngress).Error)
	Notify()
	assert.Len(t, *sent, 1)
	var notices int64
	require.NoError(t, env.db.Model(&model.CertAdvisoryNotice{}).Where("cert_id = ?", c.ID).Count(&notices).Error)
	assert.Zero(t, notices)
}

// The user's switch, in either direction, makes the state the user's own.
func TestUserSwitchClearsWhoSwitchedTheRenewalOff(t *testing.T) {
	for _, disabledBy := range []string{model.AutoCertDisabledByIngress, model.AutoCertDisabledByImport} {
		t.Run(disabledBy+" on and off again", func(t *testing.T) {
			env := setupTest(t)
			sent := captureNotifications(t)
			c := env.create(t, disabledCert("a.example.com", disabledBy))

			require.NoError(t, cert.SetAutoRenewal(c, true))
			var stored model.Cert
			require.NoError(t, env.db.First(&stored, c.ID).Error)
			assert.Equal(t, model.AutoCertEnabled, stored.AutoCert)
			assert.Equal(t, model.AutoCertDisabledByUser, stored.AutoCertDisabledBy)
			assert.Empty(t, findingsOf(evaluateAll(t), c.ID))

			require.NoError(t, cert.SetAutoRenewal(c, false))
			require.NoError(t, env.db.First(&stored, c.ID).Error)
			assert.Equal(t, model.AutoCertDisabledByUser, stored.AutoCertDisabledBy)
			assertRenewalOffReported(t, env, sent, c.ID)
		})
		t.Run(disabledBy+" switched off by the user", func(t *testing.T) {
			env := setupTest(t)
			sent := captureNotifications(t)
			c := env.create(t, disabledCert("a.example.com", disabledBy))

			// The API accepts the switch for a renewal that is off already.
			require.NoError(t, cert.SetAutoRenewal(c, false))
			assert.Equal(t, model.AutoCertDisabledByUser, c.AutoCertDisabledBy)
			assertRenewalOffReported(t, env, sent, c.ID)
		})
	}
}

// The one-click fix of a renewal the user switched off keeps working and
// leaves a clean record.
func TestRenewalOffFixOfUserChoice(t *testing.T) {
	env := setupTest(t)
	sent := captureNotifications(t)
	c := env.create(t, disabledCert("a.example.com", model.AutoCertDisabledByUser))

	assertRenewalOffReported(t, env, sent, c.ID)

	var stored model.Cert
	require.NoError(t, env.db.First(&stored, c.ID).Error)
	assert.Equal(t, model.AutoCertDisabledByUser, stored.AutoCertDisabledBy)
}

// "Turn off and reissue" keeps the renewal off, and with it who switched it
// off, so the reissue of a record Nginx UI switched off does not start a
// renewal-off finding. An ordinary issuance turns the renewal on and forgets
// it.
func TestIssuanceOverSelfDisabledRecord(t *testing.T) {
	tests := []struct {
		name           string
		keep           bool
		wantAutoCert   int
		wantDisabledBy string
		wantFindings   []string
	}{
		{"reissue of the Must-Staple fix", true, model.AutoCertDisabled, model.AutoCertDisabledByIngress, []string{}},
		{"ordinary issuance", false, model.AutoCertEnabled, model.AutoCertDisabledByUser, []string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := setupTest(t)
			stapled := disabledCert("a.example.com", model.AutoCertDisabledByIngress)
			stapled.Filename = "ingress-a"
			stapled.KeyType = certcrypto.EC256
			stapled.MustStaple = true
			env.create(t, stapled)
			assert.Equal(t, []string{RuleMustStapleUnsupported}, ruleIDs(findingsOf(evaluateAll(t), stapled.ID)))

			result, err := ApplyFix(stapled.ID, RuleMustStapleUnsupported)
			require.NoError(t, err)
			require.True(t, result.ReissueRequired)

			draft, err := cert.PersistCertDraft(stapled.Filename, &cert.ConfigPayload{
				ServerName:       stapled.Domains,
				ChallengeMethod:  stapled.ChallengeMethod,
				KeyType:          stapled.KeyType,
				KeepRenewalState: tt.keep,
			})
			require.NoError(t, err)
			require.Equal(t, stapled.ID, draft.ID)

			var stored model.Cert
			require.NoError(t, env.db.First(&stored, stapled.ID).Error)
			assert.Equal(t, tt.wantAutoCert, stored.AutoCert)
			assert.Equal(t, tt.wantDisabledBy, stored.AutoCertDisabledBy)
			assert.Equal(t, tt.wantFindings, ruleIDs(findingsOf(evaluateAll(t), stapled.ID)))
		})
	}
}
