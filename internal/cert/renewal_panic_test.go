package cert

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/event"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/go-acme/lego/v5/certcrypto"
	"github.com/go-acme/lego/v5/certificate"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// due stores a certificate called name that is due for renewal. Its lifetime
// decides whether the renewal asks the CA for its schedule first.
func (pt *panicTest) due(t *testing.T, name string, lifetime time.Duration) *model.Cert {
	t.Helper()
	dir := filepath.Join(pt.dir, "ssl", name)
	require.NoError(t, os.MkdirAll(dir, 0o755))
	issued := time.Now().Add(-lifetime * 9 / 10)
	record := &model.Cert{
		Name: name, Filename: name, Domains: []string{name}, KeyType: certcrypto.EC256,
		ChallengeMethod: HTTP01, AutoCert: model.AutoCertEnabled, Status: model.CertStatusSuccess, LastAttemptAt: &issued,
		SSLCertificatePath: filepath.Join(dir, "fullchain.cer"), SSLCertificateKeyPath: filepath.Join(dir, "private.key"),
	}
	require.NoError(t, os.WriteFile(record.SSLCertificatePath, selfSignedLeafPEM(t, issued, issued.Add(lifetime)), 0o644))
	require.NoError(t, os.WriteFile(record.SSLCertificateKeyPath, []byte("old key"), 0o600))
	require.NoError(t, pt.db.Create(record).Error)
	return record
}

// issues makes every order succeed. The CA backdates the certificates by age.
func (pt *panicTest) issues(t *testing.T, age time.Duration) {
	runIssue = func(payload *ConfigPayload, log *Logger) error {
		pt.orders++
		issued := time.Now().Add(-age)
		_, keyPEM := pt.pair(t, payload.ServerName[0])
		payload.Resource = &model.CertificateResource{Resource: &certificate.Resource{},
			Certificate: selfSignedLeafPEM(t, issued, issued.Add(90*day)), PrivateKey: keyPEM}
		return payload.WriteFile(log)
	}
}

// panicOnQuery makes every read of table panic.
func (pt *panicTest) panicOnQuery(t *testing.T, table string) {
	t.Helper()
	require.NoError(t, pt.db.Callback().Query().Before("gorm:query").Register("test:panic", func(tx *gorm.DB) {
		if tx.Statement.Table == table {
			panic("internal detail")
		}
	}))
}

// panicOnNotification makes every notification with title panic and counts them.
func (pt *panicTest) panicOnNotification(t *testing.T, title string) *int {
	t.Helper()
	panicked := 0
	require.NoError(t, pt.db.Callback().Create().Before("gorm:create").Register("test:panic", func(tx *gorm.DB) {
		if n, ok := tx.Statement.Dest.([]*model.Notification); ok && len(n) == 1 && n[0].Title == title {
			panicked++
			panic("internal detail")
		}
	}))
	return &panicked
}

// panicOnEvent makes the first event of the given type panic.
func panicOnEvent(t *testing.T, eventType event.Type) {
	t.Helper()
	done := false
	t.Cleanup(event.Subscribe(func(e event.Event) {
		if e.Type == eventType && !done {
			done = true
			panic("internal detail")
		}
	}))
}

func (pt *panicTest) assertFailedRenewal(t *testing.T, id uint64, reason string) {
	t.Helper()
	got := pt.record(t, id)
	assert.Equal(t, reason, got.LastAutoRenewError)
	assert.Equal(t, StateFailed, pt.state(got))
	assert.Contains(t, got.Log, reason)
	assert.NotContains(t, got.LastAutoRenewError, "internal detail")
	assert.Equal(t, 1, pt.notifications(t, "Renew Certificate Error"))
}

func (pt *panicTest) assertRenewed(t *testing.T, id uint64) {
	t.Helper()
	got := pt.record(t, id)
	assert.Empty(t, got.LastAutoRenewError)
	assert.Equal(t, StateValid, pt.state(got))
}

func TestAutoCertRenewsTheOthersAfterAPanicBeforeTheOrder(t *testing.T) {
	pt := newPanicTest(t)
	pt.issues(t, 0)
	broken := pt.due(t, "broken.example.com", 5*day)
	other := pt.due(t, "other.example.com", 90*day)
	// Only the short-lived certificate needs the ACME account at this point.
	pt.panicOnQuery(t, "acme_users")

	AutoCert()
	pt.assertFailedRenewal(t, broken.ID, ErrRenewalInterrupted.Error())
	pt.assertRenewed(t, other.ID)
	assert.Equal(t, 1, pt.orders)
	assert.Equal(t, 1, pt.notifications(t, "Renew Certificate Success"))

	AutoCert()
	assert.Equal(t, 1, pt.notifications(t, "Renew Certificate Error"), "the cooldown holds the next try back")
}

func TestAutoCertKeepsTheErrorOfTheOrderWhenALaterStepPanics(t *testing.T) {
	pt := newPanicTest(t)
	broken := pt.due(t, "broken.example.com", 90*day)
	other := pt.due(t, "other.example.com", 90*day)
	pt.issues(t, 0)
	issue := runIssue
	runIssue = func(payload *ConfigPayload, log *Logger) error {
		if payload.CertID == broken.ID {
			pt.orders++
			return errors.New("unauthorized")
		}
		return issue(payload, log)
	}
	autoRenewHTTP01Probe = func(context.Context, []string, ...HTTP01ProbeOption) ([]HTTP01ProbeResult, error) {
		panic("internal detail")
	}

	AutoCert()
	pt.assertFailedRenewal(t, broken.ID, "unauthorized")
	pt.assertRenewed(t, other.ID)

	AutoCert()
	assert.Equal(t, 2, pt.orders)
}

// The certificate is in place and only a later step panics, so the renewal is
// not a failure, the nodes get the certificate, and it is not ordered again,
// although the CA backdates it so far that its age alone makes it due.
func TestAutoCertKeepsAFinishedRenewalWhenALaterStepPanics(t *testing.T) {
	pt := newPanicTest(t)
	setRenewalPolicy(t, RenewalPolicy{ThresholdDays: 30, AfterIssuanceDays: 15})
	fake, node := newFakeNode(t, pt.db, nil)
	broken := pt.due(t, "broken.example.com", 90*day)
	require.NoError(t, pt.db.Model(broken).Updates(&model.Cert{
		DelegatedNodeID: node.ID, RemoteSSLCertificatePath: "/etc/nginx/c.cer", RemoteSSLCertificateKeyPath: "/etc/nginx/c.key",
	}).Error)
	other := pt.due(t, "other.example.com", 90*day)
	pt.issues(t, 16*day)
	panicOnEvent(t, event.TypeCertRenewed)

	AutoCert()
	for _, id := range []uint64{broken.ID, other.ID} {
		pt.assertRenewed(t, id)
	}
	assert.Len(t, fake.requests, 1, "the node gets the new certificate")
	assert.Equal(t, 2, pt.notifications(t, "Renew Certificate Success"))
	assert.Zero(t, pt.notifications(t, "Renew Certificate Error"))

	AutoCert()
	assert.Equal(t, 2, pt.orders)
}

func TestAutoCertReportsAPanicInTheSync(t *testing.T) {
	pt := newPanicTest(t)
	_, node := newFakeNode(t, pt.db, nil)
	broken := pt.due(t, "broken.example.com", 90*day)
	require.NoError(t, pt.db.Model(broken).Update("delegated_node_id", node.ID).Error)
	other := pt.due(t, "other.example.com", 90*day)
	pt.issues(t, 0)
	pt.panicOnQuery(t, "nodes")

	AutoCert()
	pt.assertRenewed(t, broken.ID)
	pt.assertRenewed(t, other.ID)
	assert.Equal(t, 1, pt.notifications(t, "Sync Certificate Error"))
	assert.Zero(t, pt.notifications(t, "Renew Certificate Error"))
}

// The user is told about more than the renewal, and that can panic too.
func TestAutoCertKeepsAFinishedRenewalWhenANotificationPanics(t *testing.T) {
	pt := newPanicTest(t)
	record := pt.due(t, "example.com", 90*day)
	// Files in the configuration directory itself move to their own directory.
	shared := filepath.Join(pt.dir, "fullchain.cer")
	require.NoError(t, os.Rename(record.SSLCertificatePath, shared))
	require.NoError(t, pt.db.Model(record).Updates(&model.Cert{
		SSLCertificatePath: shared, SSLCertificateKeyPath: filepath.Join(pt.dir, "private.key")}).Error)
	pt.issues(t, 0)
	panicked := pt.panicOnNotification(t, "Certificate Relocated")

	AutoCert()
	require.Equal(t, 1, *panicked)
	pt.assertRenewed(t, record.ID)
	assert.Equal(t, 1, pt.notifications(t, "Renew Certificate Success"))
	assert.Zero(t, pt.notifications(t, "Renew Certificate Error"))
}

// The outcome itself may be impossible to announce.
func TestRenewalsContinueWhenTheOutcomeCannotBeAnnounced(t *testing.T) {
	for _, title := range []string{"Renew Certificate Success", "Renew Certificate Error"} {
		t.Run(title, func(t *testing.T) {
			pt := newPanicTest(t)
			withNginxCommands(t)
			first, second := pt.due(t, "a.example.com", 90*day), pt.due(t, "b.example.com", 90*day)
			selfSigned := []*model.Cert{pt.dueSelfSigned(t, "c.example.com"), pt.dueSelfSigned(t, "d.example.com")}
			pt.issues(t, 0)
			if title == "Renew Certificate Error" {
				require.NoError(t, pt.db.Model(first).Update("filename", "").Error)
				require.NoError(t, pt.db.Model(selfSigned[0]).Update("ssl_certificate_path", "").Error)
			}
			panicked := pt.panicOnNotification(t, title)

			AutoCert()
			RenewSelfSignedCerts()
			assert.Positive(t, *panicked)
			pt.assertRenewed(t, second.ID)
			pt.assertRenewed(t, selfSigned[1].ID)
		})
	}
}

// The status is published while the certificate lock changes hands.
func TestAutoCertContinuesWhenTheProcessingStatusPanics(t *testing.T) {
	pt := newPanicTest(t)
	records := []*model.Cert{pt.due(t, "a.example.com", 90*day), pt.due(t, "b.example.com", 90*day)}
	pt.issues(t, 0)
	t.Cleanup(event.Subscribe(func(e event.Event) {
		if e.Type == event.TypeAutoCertProcessing {
			panic("internal detail")
		}
	}))

	within(t, "the pass", AutoCert)
	for _, record := range records {
		pt.assertRenewed(t, record.ID)
	}
	assert.False(t, IsProcessing())
}

// An issuance that only has to be finished stays one after a panic.
func TestAutoCertStillFinishesAnIssuanceAfterAPanic(t *testing.T) {
	pt := newPanicTest(t)
	pt.panicAfterWrite(t)
	record := pt.due(t, "example.com", 90*day)
	AutoCert()
	require.Equal(t, ErrIssueInterruptedAfterWrite.Error(), pt.record(t, record.ID).LastAutoRenewError)

	// Make the certificate short-lived, so that the next try panics while it
	// asks for the renewal schedule.
	valid := pt.record(t, record.ID).SSLCertificatePath
	now := time.Now()
	require.NoError(t, os.WriteFile(valid, selfSignedLeafPEM(t, now, now.Add(5*day)), 0o644))
	pt.panicOnQuery(t, "acme_users")
	pt.passCooldown(t, record.ID)
	AutoCert()
	assert.Equal(t, ErrIssueInterruptedAfterWrite.Error(), pt.record(t, record.ID).LastAutoRenewError)

	require.NoError(t, pt.db.Callback().Query().Remove("test:panic"))
	pt.passCooldown(t, record.ID)
	require.NoError(t, os.WriteFile(valid, selfSignedLeafPEM(t, now, now.Add(90*day)), 0o644))
	AutoCert()
	pt.assertRenewed(t, record.ID)
	assert.Equal(t, 1, pt.orders)
	assert.Equal(t, 1, pt.loads)
}

// dueSelfSigned stores a self-signed certificate that is due for renewal.
func (pt *panicTest) dueSelfSigned(t *testing.T, name string) *model.Cert {
	t.Helper()
	record := pt.due(t, name, 90*day)
	require.NoError(t, pt.db.Model(record).Select("auto_cert", "filename", "challenge_method", "status", "last_attempt_at", "self_signed_config").
		Updates(&model.Cert{AutoCert: model.AutoCertSelfSigned, SelfSignedConfig: &model.SelfSignedCertConfig{ValidityDays: 365}}).Error)
	return record
}

func withNginxCommands(t *testing.T) {
	t.Helper()
	original := *settings.NginxSettings
	t.Cleanup(func() { *settings.NginxSettings = original })
	settings.NginxSettings.ReloadCmd = "true"
	settings.NginxSettings.RestartCmd = "true"
}

// Deploy targets and plugins learn about a renewal from this event.
func TestSelfSignedRenewalIsPublished(t *testing.T) {
	pt := newPanicTest(t)
	withNginxCommands(t)
	record := pt.dueSelfSigned(t, "example.com")

	RenewSelfSignedCerts()
	pt.assertRenewed(t, record.ID)
	require.Equal(t, []event.Type{event.TypeCertRenewed}, pt.eventTypes())
	data, ok := pt.events[0].Data.(map[string]any)
	require.True(t, ok)
	assert.Equal(t, record.ID, data["cert_id"])

	// Nothing is due any more, so nothing is announced again.
	RenewSelfSignedCerts()
	assert.Len(t, pt.eventTypes(), 1)
}

func TestSelfSignedRenewalContinuesAfterAPanicBeforeTheWrite(t *testing.T) {
	pt := newPanicTest(t)
	withNginxCommands(t)
	broken := pt.dueSelfSigned(t, "broken.example.com")
	other := pt.dueSelfSigned(t, "other.example.com")
	original := regenerateSelfSigned
	t.Cleanup(func() { regenerateSelfSigned = original })
	regenerateSelfSigned = func(c *model.Cert) ([]byte, []byte, error) {
		if c.ID == broken.ID {
			panic("internal detail")
		}
		return original(c)
	}
	before, err := os.ReadFile(broken.SSLCertificatePath)
	require.NoError(t, err)

	RenewSelfSignedCerts()
	pt.assertFailedRenewal(t, broken.ID, ErrRenewalInterrupted.Error())
	pt.assertRenewed(t, other.ID)
	after, err := os.ReadFile(broken.SSLCertificatePath)
	require.NoError(t, err)
	assert.Equal(t, before, after)
}

func TestSelfSignedRenewalContinuesAfterAPanicInTheCheck(t *testing.T) {
	pt := newPanicTest(t)
	withNginxCommands(t)
	broken := pt.dueSelfSigned(t, "broken.example.com")
	other := pt.dueSelfSigned(t, "other.example.com")
	original := selfSignedCertInfo
	t.Cleanup(func() { selfSignedCertInfo = original })
	selfSignedCertInfo = func(path string) (*Info, error) {
		if path == broken.SSLCertificatePath {
			panic("internal detail")
		}
		return original(path)
	}

	RenewSelfSignedCerts()
	pt.assertFailedRenewal(t, broken.ID, ErrRenewalInterrupted.Error())
	pt.assertRenewed(t, other.ID)
}

// The new files are in place but nginx may not have loaded them, and nothing
// else would load them before the next renewal.
func TestSelfSignedRenewalLoadsTheFilesAfterAPanicInTheReload(t *testing.T) {
	pt := newPanicTest(t)
	withNginxCommands(t)
	reloads := 0
	t.Cleanup(event.Subscribe(func(e event.Event) {
		if e.Type != event.TypeNginxReloaded {
			return
		}
		if reloads++; reloads == 1 {
			panic("internal detail")
		}
	}))
	broken := pt.dueSelfSigned(t, "broken.example.com")
	other := pt.dueSelfSigned(t, "other.example.com")

	RenewSelfSignedCerts()
	pt.assertFailedRenewal(t, broken.ID, ErrIssueInterruptedAfterWrite.Error())
	pt.assertRenewed(t, other.ID)
	assert.Equal(t, 2, reloads)

	RenewSelfSignedCerts()
	assert.Equal(t, 2, reloads, "the cooldown holds the next try back")

	written, err := os.ReadFile(broken.SSLCertificatePath)
	require.NoError(t, err)
	// A try that cannot read the files fails, and the one after it still loads them.
	require.NoError(t, os.Remove(broken.SSLCertificatePath))
	pt.passCooldown(t, broken.ID)
	RenewSelfSignedCerts()
	assert.Contains(t, pt.record(t, broken.ID).LastAutoRenewError, "certificate info error")
	require.NoError(t, os.WriteFile(broken.SSLCertificatePath, written, 0o644))
	pt.passCooldown(t, broken.ID)
	RenewSelfSignedCerts()
	pt.assertRenewed(t, broken.ID)
	assert.Equal(t, 3, reloads)
	again, err := os.ReadFile(broken.SSLCertificatePath)
	require.NoError(t, err)
	assert.Equal(t, written, again)
	assert.Equal(t, 2, pt.notifications(t, "Renew Certificate Success"))
}
