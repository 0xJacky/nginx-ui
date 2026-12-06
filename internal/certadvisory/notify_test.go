package certadvisory

import (
	"strconv"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type sentNotification struct {
	severity Severity
	title    string
	content  string
	details  map[string]any
}

func captureNotifications(t *testing.T) *[]sentNotification {
	t.Helper()
	var sent []sentNotification
	previous := send
	send = func(severity Severity, n *model.Notification) {
		details, _ := n.Details.(map[string]any)
		sent = append(sent, sentNotification{severity: severity, title: n.Title, content: n.Content, details: details})
	}
	t.Cleanup(func() { send = previous })
	return &sent
}

func TestNotifyOncePerFinding(t *testing.T) {
	env := setupTest(t)
	sent := captureNotifications(t)

	manual := managedCert("manual.example.com")
	manual.AutoCert = model.AutoCertDisabled
	env.create(t, manual)
	stapled := managedCert("staple.example.com")
	stapled.MustStaple = true
	env.create(t, stapled)
	ignored := managedCert("ignored.example.com")
	ignored.AutoCert = model.AutoCertDisabled
	env.create(t, ignored)
	_, err := AddIgnore(IgnoreRequest{CertID: ignored.ID, RuleID: RuleAutoRenewalDisabled}, 0)
	require.NoError(t, err)

	Notify()
	require.Len(t, *sent, 2)
	byName := map[string]sentNotification{}
	for _, n := range *sent {
		byName[n.details["name"].(string)] = n
	}
	assert.Equal(t, SeverityWarning, byName["manual.example.com"].severity)
	assert.Equal(t, "Certificate Auto Renewal Disabled", byName["manual.example.com"].title)
	assert.Contains(t, byName["manual.example.com"].content, "%{name}")
	assert.Equal(t, SeverityError, byName["staple.example.com"].severity)
	assert.Equal(t, "#/certificates/"+strconv.FormatUint(stapled.ID, 10), byName["staple.example.com"].details["url"])

	// A finding that persists is not announced again.
	Notify()
	assert.Len(t, *sent, 2)

	// A resolved finding forgets its notice, so a returning one is announced.
	require.NoError(t, env.db.Model(manual).Update("auto_cert", model.AutoCertEnabled).Error)
	Notify()
	assert.Len(t, *sent, 2)
	var count int64
	require.NoError(t, env.db.Model(&model.CertAdvisoryNotice{}).Where("cert_id = ?", manual.ID).Count(&count).Error)
	assert.Zero(t, count)

	require.NoError(t, env.db.Model(manual).Update("auto_cert", model.AutoCertDisabled).Error)
	Notify()
	require.Len(t, *sent, 3)
	assert.Equal(t, "manual.example.com", (*sent)[2].details["name"])

	// Ignoring a finding keeps it quiet, and lifting the ignore of a finding
	// that was announced before does not announce it again.
	ignore, err := AddIgnore(IgnoreRequest{CertID: stapled.ID, RuleID: model.CertAdvisoryRuleAll}, 0)
	require.NoError(t, err)
	Notify()
	require.NoError(t, RemoveIgnore(ignore.ID))
	Notify()
	assert.Len(t, *sent, 3)

	// Deleted certificates leave no notice behind.
	require.NoError(t, env.db.Delete(&model.Cert{}, stapled.ID).Error)
	Notify()
	require.NoError(t, env.db.Model(&model.CertAdvisoryNotice{}).Where("cert_id = ?", stapled.ID).Count(&count).Error)
	assert.Zero(t, count)
}

// dnsProviderCert creates a DNS-01 certificate whose provider no enabled
// plugin offers, so it reports validation_unavailable with the
// dns_provider_unavailable reason.
func (env *testEnv) dnsProviderCert(t *testing.T, name string) *model.Cert {
	t.Helper()
	credential := &model.DnsCredential{Name: name, ProviderCode: "alidns"}
	require.NoError(t, env.db.Create(credential).Error)
	c := managedCert(name)
	c.ChallengeMethod, c.DnsCredentialID = model.CertChallengeMethodDNS01, credential.ID
	return env.create(t, c)
}

// setClock makes the checks run at the given time. setupTest restores the
// clock.
func setClock(at time.Time) {
	now = func() time.Time { return at }
}

func noticeOf(t *testing.T, env *testEnv, certID uint64, ruleID string) *model.CertAdvisoryNotice {
	t.Helper()
	var notices []*model.CertAdvisoryNotice
	require.NoError(t, env.db.Where("cert_id = ? AND rule_id = ?", certID, ruleID).Find(&notices).Error)
	if len(notices) == 0 {
		return nil
	}
	return notices[0]
}

func TestNotifyConfirmsProviderUnavailable(t *testing.T) {
	env := setupTest(t)
	sent := captureNotifications(t)
	c := env.dnsProviderCert(t, "dns.example.com")

	// The first check only records the finding.
	Notify()
	assert.Empty(t, *sent)
	notice := noticeOf(t, env, c.ID, RuleValidationUnavailable)
	require.NotNil(t, notice)
	assert.False(t, notice.Announced())
	assert.Equal(t, testNow, notice.FirstSeenAt.UTC())

	// The next check that still sees it announces it once.
	setClock(testNow.Add(confirmationAge))
	Notify()
	require.Len(t, *sent, 1)
	n := (*sent)[0]
	assert.Equal(t, "Certificate Validation Unavailable", n.title)
	assert.Equal(t, "alidns", n.details["provider"])
	notice = noticeOf(t, env, c.ID, RuleValidationUnavailable)
	require.NotNil(t, notice)
	assert.True(t, notice.Announced())

	setClock(testNow.Add(6 * time.Hour))
	Notify()
	assert.Len(t, *sent, 1)
}

func TestNotifyConfirmsProviderUnavailableAfterMinimumAge(t *testing.T) {
	env := setupTest(t)
	sent := captureNotifications(t)
	c := env.dnsProviderCert(t, "dns.example.com")

	Notify()
	assert.Empty(t, *sent)

	// A restart shortly after the first check does not confirm the finding
	// and leaves the pending row as it was.
	setClock(testNow.Add(5 * time.Minute))
	Notify()
	assert.Empty(t, *sent)
	notice := noticeOf(t, env, c.ID, RuleValidationUnavailable)
	require.NotNil(t, notice)
	assert.False(t, notice.Announced())
	assert.Equal(t, testNow, notice.FirstSeenAt.UTC())

	// A check past the minimum age announces it once.
	setClock(testNow.Add(61 * time.Minute))
	Notify()
	require.Len(t, *sent, 1)
	assert.Equal(t, "Certificate Validation Unavailable", (*sent)[0].title)
	notice = noticeOf(t, env, c.ID, RuleValidationUnavailable)
	require.NotNil(t, notice)
	assert.True(t, notice.Announced())

	setClock(testNow.Add(62 * time.Minute))
	Notify()
	assert.Len(t, *sent, 1)
}

func TestNotifyForgetsUnconfirmedProviderUnavailable(t *testing.T) {
	env := setupTest(t)
	sent := captureNotifications(t)
	c := env.dnsProviderCert(t, "dns.example.com")

	Notify()
	require.NotNil(t, noticeOf(t, env, c.ID, RuleValidationUnavailable))

	// The plugin providing alidns came up before the next check.
	dns01ProviderCodes = func() map[string]bool { return map[string]bool{"cloudflare": true, "alidns": true} }
	setClock(testNow.Add(time.Hour))
	Notify()
	assert.Empty(t, *sent)
	assert.Nil(t, noticeOf(t, env, c.ID, RuleValidationUnavailable))

	// Gone again: the confirmation starts over from the new first sight.
	dns01ProviderCodes = func() map[string]bool { return map[string]bool{"cloudflare": true} }
	returned := testNow.Add(2 * time.Hour)
	setClock(returned)
	Notify()
	assert.Empty(t, *sent)
	setClock(returned.Add(5 * time.Minute))
	Notify()
	assert.Empty(t, *sent)
	setClock(returned.Add(confirmationAge))
	Notify()
	assert.Len(t, *sent, 1)
}

func TestNotifyAnnouncesOtherFindingsAtOnce(t *testing.T) {
	env := setupTest(t)
	sent := captureNotifications(t)
	stapled := managedCert("staple.example.com")
	stapled.MustStaple = true
	env.create(t, stapled)
	missing := managedCert("missing.example.com")
	missing.ChallengeMethod = model.CertChallengeMethodDNS01
	env.create(t, missing)

	Notify()
	require.Len(t, *sent, 2)
	staple := noticeOf(t, env, stapled.ID, RuleMustStapleUnsupported)
	require.NotNil(t, staple)
	assert.True(t, staple.Announced())
	credential := noticeOf(t, env, missing.ID, RuleValidationUnavailable)
	require.NotNil(t, credential)
	assert.True(t, credential.Announced())
}

func TestNotifyPendingFindingTurnsConfirmedByAnotherReason(t *testing.T) {
	env := setupTest(t)
	sent := captureNotifications(t)
	c := env.dnsProviderCert(t, "dns.example.com")

	Notify()
	assert.Empty(t, *sent)

	// The credential is deleted: the rule still applies, now for a reason
	// that needs no confirmation, and the pending row is announced at once,
	// before the minimum age of a confirmation.
	setClock(testNow.Add(time.Minute))
	require.NoError(t, env.db.Delete(&model.DnsCredential{}, c.DnsCredentialID).Error)
	Notify()
	require.Len(t, *sent, 1)
	assert.Contains(t, (*sent)[0].content, "DNS credential")
}

func TestNotifyIgnoredProviderUnavailable(t *testing.T) {
	env := setupTest(t)
	sent := captureNotifications(t)
	c := env.dnsProviderCert(t, "dns.example.com")
	_, err := AddIgnore(IgnoreRequest{CertID: c.ID, RuleID: RuleValidationUnavailable}, 0)
	require.NoError(t, err)

	for _, after := range []time.Duration{0, confirmationAge, 6 * time.Hour} {
		setClock(testNow.Add(after))
		Notify()
	}
	assert.Empty(t, *sent)
	assert.Nil(t, noticeOf(t, env, c.ID, RuleValidationUnavailable))
}

func TestNotifyNodeFinding(t *testing.T) {
	env := setupTest(t)
	sent := captureNotifications(t)
	settingsRenewalInterval(t, 40)
	env.create(t, managedCert("le.example.com"))

	Notify()
	require.Len(t, *sent, 1)
	n := (*sent)[0]
	assert.Equal(t, "Certificate Renewal Interval Too Long", n.title)
	assert.Equal(t, 40, n.details["days"])
	assert.Equal(t, 64, n.details["validity"])
	assert.Equal(t, "2027-02-10", n.details["date"])
	assert.Equal(t, "#/certificates/list", n.details["url"])
}

func TestNotificationForEveryRule(t *testing.T) {
	for _, rule := range Rules() {
		finding := Finding{CertID: 1, CertName: "a", RuleID: rule.ID, Details: map[string]any{}}
		assert.NotNil(t, notificationFor(finding), rule.ID)
	}
	finding := Finding{CertID: 1, RuleID: RuleValidationUnavailable,
		Details: map[string]any{"reason": ReasonDNSProviderUnavailable, "provider_code": "alidns"}}
	n := notificationFor(finding)
	assert.Equal(t, "alidns", n.Details.(map[string]any)["provider"])
}
