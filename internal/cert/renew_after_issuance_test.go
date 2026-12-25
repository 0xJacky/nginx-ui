package cert

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/go-acme/lego/v5/certcrypto"
	"github.com/go-acme/lego/v5/certificate"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var policyTestNotBefore = time.Date(2026, time.July, 1, 0, 0, 0, 0, time.UTC)

func infoValidFrom(notBefore time.Time, lifetime time.Duration) *Info {
	return &Info{NotBefore: notBefore, NotAfter: notBefore.Add(lifetime)}
}

func setRenewalPolicy(t *testing.T, policy RenewalPolicy) {
	t.Helper()
	threshold, after := settings.CertSettings.RenewalInterval, settings.CertSettings.RenewAfterIssuanceDays
	t.Cleanup(func() {
		settings.CertSettings.RenewalInterval, settings.CertSettings.RenewAfterIssuanceDays = threshold, after
	})
	settings.CertSettings.RenewalInterval = policy.ThresholdDays
	settings.CertSettings.RenewAfterIssuanceDays = policy.AfterIssuanceDays
}

func TestRenewalPolicyRenewalTime(t *testing.T) {
	tests := []struct {
		name      string
		lifetime  time.Duration
		threshold int
		after     int
		// want is the age at which the certificate renews.
		want time.Duration
	}{
		{name: "90 days, off", lifetime: 90 * day, threshold: 30, want: 60 * day},
		{name: "64 days, off", lifetime: 64 * day, threshold: 30, want: 34 * day},
		{name: "45 days, off", lifetime: 45 * day, threshold: 30, want: 15 * day},
		{name: "45 days, off, long threshold", lifetime: 45 * day, threshold: 60, want: 45 * day / 2},
		{name: "6 days, off", lifetime: 6 * day, threshold: 30, want: 3 * day},

		{name: "90 days", lifetime: 90 * day, threshold: 30, after: 15, want: 15 * day},
		{name: "64 days", lifetime: 64 * day, threshold: 30, after: 15, want: 15 * day},
		{name: "45 days", lifetime: 45 * day, threshold: 22, after: 15, want: 15 * day},
		{name: "1 year", lifetime: 365 * day, threshold: 30, after: 180, want: 180 * day},
		{name: "one day", lifetime: 90 * day, threshold: 30, after: 1, want: day},
		{name: "before the midpoint of a long threshold", lifetime: 64 * day, threshold: 75, after: 15, want: 15 * day},

		{name: "the threshold comes first", lifetime: 90 * day, threshold: 80, after: 15, want: 10 * day},
		{name: "both at the same time", lifetime: 45 * day, threshold: 30, after: 15, want: 15 * day},
		{name: "the midpoint comes first", lifetime: 20 * day, threshold: 30, after: 15, want: 10 * day},
		{name: "equal to the lifetime", lifetime: 45 * day, threshold: 7, after: 45, want: 38 * day},
		{name: "longer than the lifetime", lifetime: 45 * day, threshold: 7, after: 365, want: 38 * day},

		{name: "6 days keep their own schedule", lifetime: 6 * day, threshold: 30, after: 1, want: 3 * day},
		{name: "10 days keep their own schedule", lifetime: 10 * day, threshold: 30, after: 2, want: 5 * day},
		{name: "just over 10 days", lifetime: 10*day + time.Hour, threshold: 30, after: 2, want: 2 * day},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			info := infoValidFrom(policyTestNotBefore, tt.lifetime)
			policy := RenewalPolicy{ThresholdDays: tt.threshold, AfterIssuanceDays: tt.after}
			want := policyTestNotBefore.Add(tt.want)

			assert.Equal(t, want, policy.renewalTime(&model.Cert{}, info, policyTestNotBefore))
			if tt.after == 0 {
				assert.Equal(t, certificateRenewalTime(info, tt.threshold), want)
			}

			// The scheduler, the list and the MCP tools agree at any time.
			for _, autoCert := range []int{model.AutoCertEnabled, model.AutoCertSelfSigned} {
				c := &model.Cert{AutoCert: autoCert}
				for _, age := range []time.Duration{0, tt.want - time.Second, tt.want, tt.want + day} {
					now := policyTestNotBefore.Add(age)
					overview := BuildOverview(c, info, now, policy)
					require.NotNil(t, overview.RenewAt)
					assert.Equal(t, want, *overview.RenewAt)
					due := age >= tt.want
					assert.Equal(t, due, shouldRenewACMECertificate(c, info, now, policy), "age %s", age)
					assert.Equal(t, due, shouldRenewSelfSignedCert(c, info, now, policy), "age %s", age)
				}
			}
		})
	}

	assert.True(t, RenewalPolicy{ThresholdDays: 30, AfterIssuanceDays: 15}.renewalTime(nil, nil, policyTestNotBefore).IsZero())
}

// While the setting is off, what Nginx UI recorded about a certificate never
// moves its renewal.
func TestRenewalPolicyOffIgnoresTheRecord(t *testing.T) {
	info := infoValidFrom(policyTestNotBefore, 90*day)
	at := policyTestNotBefore.Add(10 * day)
	c := &model.Cert{AutoCert: model.AutoCertEnabled, Status: model.CertStatusSuccess, LastAttemptAt: &at, LastAutoRenewAt: &at}
	got := RenewalPolicy{ThresholdDays: 30}.renewalTime(c, info, at)
	assert.Equal(t, info.NotAfter.Add(-30*day), got)
}

func TestRenewalPolicyCountsFromTheLastIssuance(t *testing.T) {
	now := policyTestNotBefore.Add(20 * day)
	info := infoValidFrom(policyTestNotBefore, 90*day)
	at := func(d time.Duration) *time.Time { v := policyTestNotBefore.Add(d); return &v }
	fromStart, renewed := policyTestNotBefore.Add(15*day), policyTestNotBefore.Add(33*day)

	tests := []struct {
		name string
		cert *model.Cert
		want time.Time
	}{
		{"no record", nil, fromStart},
		{"never attempted", &model.Cert{}, fromStart},
		{"an attempt before the start of the validity", &model.Cert{Status: model.CertStatusSuccess, LastAttemptAt: at(-day)}, fromStart},
		{"backdated issuance", &model.Cert{Status: model.CertStatusSuccess, LastAttemptAt: at(18 * day)}, renewed},
		{"backdated renewal", &model.Cert{Status: model.CertStatusSuccess, LastAttemptAt: at(-60 * day), LastAutoRenewAt: at(18 * day)}, renewed},
		{"failed renewal", &model.Cert{LastAutoRenewAt: at(18 * day), LastAutoRenewError: "dns"}, fromStart},
		{"failed issuance", &model.Cert{Status: model.CertStatusFailure, LastError: "dns", LastAttemptAt: at(18 * day)}, fromStart},
		{"running issuance", &model.Cert{Status: model.CertStatusPending, LastAttemptAt: at(18 * day)}, fromStart},
		{"renewal interrupted after the files were written", &model.Cert{
			LastAutoRenewAt: at(18 * day), LastAutoRenewError: ErrIssueInterruptedAfterWrite.Error()}, renewed},
		{"recorded while the clock was ahead", &model.Cert{Status: model.CertStatusSuccess, LastAttemptAt: at(40 * day)}, fromStart},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, RenewalPolicy{ThresholdDays: 30, AfterIssuanceDays: 15}.renewalTime(tt.cert, info, now))
		})
	}
}

// Certificates Nginx UI does not renew have no renewal time, and their state
// does not depend on the setting.
func TestRenewAfterIssuanceLeavesOtherCertificatesAlone(t *testing.T) {
	info := infoValidFrom(policyTestNotBefore, 45*day)
	for _, autoCert := range []int{0, model.AutoCertDisabled, model.AutoCertSync, model.AutoCertPaused} {
		for age := time.Duration(0); age < 46*day; age += 12 * time.Hour {
			now := policyTestNotBefore.Add(age)
			c := &model.Cert{AutoCert: autoCert}
			off := BuildOverview(c, info, now, RenewalPolicy{ThresholdDays: 30})
			on := BuildOverview(c, info, now, RenewalPolicy{ThresholdDays: 30, AfterIssuanceDays: 5})
			assert.Nil(t, on.RenewAt)
			assert.Equal(t, off, on)
		}
	}
}

func TestExpiringStateFollowsRenewAfterIssuance(t *testing.T) {
	c := &model.Cert{AutoCert: model.AutoCertEnabled}
	policy := RenewalPolicy{ThresholdDays: 7, AfterIssuanceDays: 20}

	info := infoValidFrom(policyTestNotBefore, 45*day)
	assert.Equal(t, StateValid, BuildOverview(c, info, policyTestNotBefore.Add(20*day), policy).State)
	assert.Equal(t, StateExpiring, BuildOverview(c, info, policyTestNotBefore.Add(20*day+2*time.Hour), policy).State,
		"an overdue renewal needs attention")

	info = infoValidFrom(policyTestNotBefore, 90*day)
	assert.Equal(t, StateValid, BuildOverview(c, info, policyTestNotBefore.Add(25*day), policy).State,
		"plenty of validity is left")
}

func TestExpiryNotificationWithRenewAfterIssuance(t *testing.T) {
	tests := []struct {
		name  string
		after int
		age   time.Duration
		stage expiryNotificationStage
	}{
		{name: "before the renewal", after: 15, age: 14 * day},
		{name: "an early renewal is no expiry notice", after: 15, age: 16 * day},
		{name: "past the threshold", after: 15, age: 61 * day, stage: expiryStageNotice},
		{name: "keeps escalating", after: 15, age: 88 * day, stage: expiryStageUrgent},
		{name: "off, before the threshold", age: 59 * day},
		{name: "off, past the threshold", age: 61 * day, stage: expiryStageNotice},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setRenewalPolicy(t, RenewalPolicy{ThresholdDays: 30, AfterIssuanceDays: tt.after})
			c := &model.Cert{Name: "example.com", AutoCert: model.AutoCertEnabled}
			info := infoValidFrom(policyTestNotBefore, 90*day)
			notice := buildExpiryNotification(c, info, policyTestNotBefore.Add(tt.age))
			if tt.stage == "" {
				assert.Nil(t, notice)
				return
			}
			require.NotNil(t, notice)
			assert.Equal(t, tt.stage, notice.Stage)
		})
	}

	// The renewal job gets time to pick up a certificate that just became due.
	setRenewalPolicy(t, RenewalPolicy{ThresholdDays: 7, AfterIssuanceDays: 35})
	late := infoValidFrom(policyTestNotBefore, 45*day)
	enabled := &model.Cert{Name: "example.com", AutoCert: model.AutoCertEnabled}
	assert.Nil(t, buildExpiryNotification(enabled, late, policyTestNotBefore.Add(35*day+30*time.Minute)))
	assert.NotNil(t, buildExpiryNotification(enabled, late, policyTestNotBefore.Add(35*day+2*time.Hour)))

	// With a low threshold, the fixed stages report a renewal that is overdue.
	setRenewalPolicy(t, RenewalPolicy{ThresholdDays: 1, AfterIssuanceDays: 15})
	c := &model.Cert{Name: "example.com", AutoCert: model.AutoCertEnabled}
	info := infoValidFrom(policyTestNotBefore, 90*day)
	notice := buildExpiryNotification(c, info, info.NotAfter.Add(-6*day))
	require.NotNil(t, notice)
	assert.Equal(t, expiryStageWarning, notice.Stage)
}

// aged stores a 90-day certificate that was issued age ago.
func (pt *panicTest) aged(t *testing.T, age time.Duration) *model.Cert {
	t.Helper()
	record := pt.expiring(t)
	issued := time.Now().Add(-age)
	require.NoError(t, os.WriteFile(record.SSLCertificatePath, selfSignedLeafPEM(t, issued, issued.Add(90*day)), 0o644))
	require.NoError(t, pt.db.Model(record).Update("last_attempt_at", issued).Error)
	return record
}

func TestAutoCertRenewsAfterIssuance(t *testing.T) {
	pt := newPanicTest(t)
	record := pt.aged(t, 16*day)
	// The CA backdates the start of the validity further than the setting.
	runIssue = func(payload *ConfigPayload, _ *Logger) error {
		pt.orders++
		issued := time.Now().Add(-16 * day)
		return os.WriteFile(payload.GetCertificatePath(), selfSignedLeafPEM(t, issued, issued.Add(90*day)), 0o644)
	}

	setRenewalPolicy(t, RenewalPolicy{ThresholdDays: 30})
	AutoCert()
	assert.Zero(t, pt.orders, "off")

	setRenewalPolicy(t, RenewalPolicy{ThresholdDays: 30, AfterIssuanceDays: 15})
	AutoCert()
	assert.Equal(t, 1, pt.orders)
	assert.Equal(t, 1, pt.notifications(t, "Renew Certificate Success"))

	AutoCert()
	AutoCert()
	assert.Equal(t, 1, pt.orders, "the new certificate is not due at once")
	assert.Equal(t, StateValid, pt.state(pt.record(t, record.ID)))
}

func TestAutoCertKeepsTheCooldownAfterIssuance(t *testing.T) {
	pt := newPanicTest(t)
	setRenewalPolicy(t, RenewalPolicy{ThresholdDays: 30, AfterIssuanceDays: 15})
	record := pt.aged(t, 16*day)
	record.ChallengeMethod = DNS01
	require.NoError(t, pt.db.Model(record).Update("challenge_method", DNS01).Error)
	runIssue = func(*ConfigPayload, *Logger) error {
		pt.orders++
		return errors.New("rate limited")
	}

	AutoCert()
	AutoCert()
	assert.Equal(t, 1, pt.orders, "the cooldown holds the next order back")
	pt.passCooldown(t, record.ID)
	AutoCert()
	assert.Equal(t, 2, pt.orders)
}

// An issuance interrupted after its files were written is finished without
// another order, even when the CA backdates the certificate past the setting.
func TestAutoCertFinishesAnInterruptedRenewalAfterIssuance(t *testing.T) {
	pt := newPanicTest(t)
	setRenewalPolicy(t, RenewalPolicy{ThresholdDays: 30, AfterIssuanceDays: 15})
	record := pt.aged(t, 16*day)
	runIssue = func(payload *ConfigPayload, log *Logger) error {
		pt.orders++
		issued := time.Now().Add(-16 * day)
		_, keyPEM := pt.pair(t, payload.ServerName[0])
		payload.Resource = &model.CertificateResource{Resource: &certificate.Resource{},
			Certificate: selfSignedLeafPEM(t, issued, issued.Add(90*day)), PrivateKey: keyPEM}
		require.NoError(t, payload.WriteFile(log))
		panic("internal detail")
	}

	AutoCert()
	assert.Equal(t, ErrIssueInterruptedAfterWrite.Error(), pt.record(t, record.ID).LastAutoRenewError)
	pt.passCooldown(t, record.ID)
	AutoCert()
	assert.Empty(t, pt.record(t, record.ID).LastAutoRenewError)
	AutoCert()
	assert.Equal(t, 1, pt.orders)
	assert.Equal(t, 1, pt.loads)
}

func TestSelfSignedCertificateRenewsAfterIssuance(t *testing.T) {
	pt := newPanicTest(t)
	setRenewalPolicy(t, RenewalPolicy{ThresholdDays: 30, AfterIssuanceDays: 1})
	originalNginx := *settings.NginxSettings
	t.Cleanup(func() { *settings.NginxSettings = originalNginx })
	settings.NginxSettings.ReloadCmd = "true"
	settings.NginxSettings.RestartCmd = "true"

	dir := filepath.Join(pt.dir, "ssl", "self")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	issued := time.Now().Add(-2 * day)
	c := &model.Cert{
		Name: "self", Domains: []string{"self.example.com"}, KeyType: certcrypto.EC256, AutoCert: model.AutoCertSelfSigned,
		SelfSignedConfig:   &model.SelfSignedCertConfig{ValidityDays: 365},
		SSLCertificatePath: filepath.Join(dir, "fullchain.cer"), SSLCertificateKeyPath: filepath.Join(dir, "private.key"),
	}
	require.NoError(t, os.WriteFile(c.SSLCertificatePath, selfSignedLeafPEM(t, issued, issued.Add(365*day)), 0o644))
	require.NoError(t, pt.db.Create(c).Error)

	RenewSelfSignedCerts()
	renewed, err := os.ReadFile(c.SSLCertificatePath)
	require.NoError(t, err)
	info, err := GetCertInfo(c.SSLCertificatePath)
	require.NoError(t, err)
	assert.True(t, info.NotBefore.After(issued.Add(day)), "renewed")
	assert.Equal(t, 1, pt.notifications(t, "Renew Certificate Success"))

	RenewSelfSignedCerts()
	again, err := os.ReadFile(c.SSLCertificatePath)
	require.NoError(t, err)
	assert.Equal(t, renewed, again, "the new certificate is not due at once")
}
