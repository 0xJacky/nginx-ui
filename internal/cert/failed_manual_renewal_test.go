package cert

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/event"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/go-acme/lego/v5/certcrypto"
	"github.com/go-acme/lego/v5/certificate"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// pairValid returns a certificate with the given validity and its key.
func pairValid(t *testing.T, notBefore, notAfter time.Time) (certPEM, keyPEM []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "example.com"},
		DNSNames: []string{"example.com"}, NotBefore: notBefore, NotAfter: notAfter,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	require.NoError(t, err)
	keyDER, err := x509.MarshalECPrivateKey(key)
	require.NoError(t, err)
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
}

// issued stores a certificate that expires after left, with its files and the
// copy and fingerprint of it that an issuance records.
func (pt *panicTest) issued(t *testing.T, left time.Duration) *model.Cert {
	t.Helper()
	certPEM, keyPEM := pairValid(t, time.Now().Add(left-90*day), time.Now().Add(left))
	dir := filepath.Join(pt.dir, "ssl", "example.com")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	attempt := time.Now().Add(-60 * day)
	record := &model.Cert{
		Name: "example.com", Filename: "example.com", Domains: []string{"example.com"}, KeyType: certcrypto.EC256,
		ChallengeMethod: HTTP01, AutoCert: model.AutoCertEnabled, Status: model.CertStatusSuccess, LastAttemptAt: &attempt,
		SSLCertificatePath: filepath.Join(dir, "fullchain.cer"), SSLCertificateKeyPath: filepath.Join(dir, "private.key"),
		Resource: &model.CertificateResource{Resource: &certificate.Resource{}, Certificate: certPEM, PrivateKey: keyPEM},
	}
	require.NoError(t, os.WriteFile(record.SSLCertificatePath, certPEM, 0o644))
	require.NoError(t, os.WriteFile(record.SSLCertificateKeyPath, keyPEM, 0o600))
	fingerprint, err := CertificateFingerprintFromPath(record.SSLCertificatePath)
	require.NoError(t, err)
	record.Fingerprint = fingerprint
	require.NoError(t, pt.db.Create(record).Error)
	return record
}

// failManually issues the certificate again by hand, which fails.
func (pt *panicTest) failManually(t *testing.T) {
	t.Helper()
	original := runIssue
	runIssue = func(*ConfigPayload, *Logger) error { return errors.New("unauthorized") }
	defer func() { runIssue = original }()
	_, err := IssueWithRecord("example.com", issueTestPayload(), nopLogger(t))
	require.Error(t, err)
}

// attemptedAgo moves the last manual issuance into the past.
func (pt *panicTest) attemptedAgo(t *testing.T, id uint64, ago time.Duration) {
	t.Helper()
	require.NoError(t, pt.db.Model(&model.Cert{}).Where("id = ?", id).
		Update("last_attempt_at", time.Now().Add(-ago)).Error)
}

func TestAutoCertRenewsAfterAFailedManualIssuance(t *testing.T) {
	pt := newPanicTest(t)
	record := pt.issued(t, 5*day)
	pt.failManually(t)
	pt.issues(t, 0)

	AutoCert()
	assert.Zero(t, pt.orders, "the failed manual order starts the cooldown")

	pt.attemptedAgo(t, record.ID, 13*time.Hour)
	AutoCert()
	got := pt.record(t, record.ID)
	assert.Equal(t, 1, pt.orders)
	assert.Equal(t, model.CertStatusSuccess, got.Status)
	assert.Empty(t, got.LastError)
	assert.Equal(t, StateValid, pt.state(got))
	assert.Equal(t, []event.Type{event.TypeCertRenewed}, pt.eventTypes())

	AutoCert()
	assert.Equal(t, 1, pt.orders)
}

func TestAutoCertRetriesAFailedManualIssuanceAtTheCooldown(t *testing.T) {
	pt := newPanicTest(t)
	record := pt.issued(t, 5*day)
	require.NoError(t, pt.db.Model(record).Update("challenge_method", DNS01).Error)
	pt.failManually(t)
	require.NoError(t, pt.db.Model(record).Update("challenge_method", DNS01).Error)
	pt.attemptedAgo(t, record.ID, 13*time.Hour)
	runIssue = func(*ConfigPayload, *Logger) error {
		pt.orders++
		return errors.New("rate limited")
	}

	AutoCert()
	AutoCert()
	assert.Equal(t, 1, pt.orders)
	got := pt.record(t, record.ID)
	assert.Equal(t, model.CertStatusFailure, got.Status)
	assert.Equal(t, "rate limited", got.LastAutoRenewError)

	pt.passCooldown(t, record.ID)
	AutoCert()
	assert.Equal(t, 2, pt.orders)
}

// Older versions marked a record failed when only the revocation of the
// replaced certificate had failed.
func TestAutoCertRenewsARecordFailedByAnOldVersion(t *testing.T) {
	pt := newPanicTest(t)
	record := pt.issued(t, 5*day)
	require.NoError(t, pt.db.Model(record).Updates(map[string]any{
		"status": model.CertStatusFailure, "last_error": "revoke certificate error",
	}).Error)
	pt.issues(t, 0)

	AutoCert()
	assert.Equal(t, 1, pt.orders)
	assert.Equal(t, model.CertStatusSuccess, pt.record(t, record.ID).Status)
}

func TestShouldSkipAFailedCertificateOnlyWithoutAUsableOne(t *testing.T) {
	_, otherKey := pairValid(t, time.Now(), time.Now().Add(day))
	for name, tc := range map[string]struct {
		left    time.Duration
		change  func(t *testing.T, c *model.Cert)
		skipped bool
	}{
		"valid":                 {left: 60 * day},
		"expired recently":      {left: -10 * day},
		"expired long ago":      {left: -31 * day, skipped: true},
		"only the copy matches": {left: 60 * day, change: func(_ *testing.T, c *model.Cert) { c.Fingerprint = "" }},
		// Nginx UI did not issue what it has no copy of, such as an import.
		"no copy": {left: 60 * day, skipped: true, change: func(_ *testing.T, c *model.Cert) { c.Resource = nil }},
		// The certificate form stores the fingerprint of what the user uploads.
		"uploaded over it": {left: 60 * day, skipped: true, change: func(t *testing.T, c *model.Cert) {
			certPEM, keyPEM := pairValid(t, time.Now(), time.Now().Add(90*day))
			require.NoError(t, os.WriteFile(c.SSLCertificatePath, certPEM, 0o644))
			require.NoError(t, os.WriteFile(c.SSLCertificateKeyPath, keyPEM, 0o600))
			fingerprint, err := CertificateFingerprintFromPath(c.SSLCertificatePath)
			require.NoError(t, err)
			c.Fingerprint = fingerprint
		}},
		"another certificate": {left: 60 * day, skipped: true, change: func(t *testing.T, c *model.Cert) {
			certPEM, keyPEM := pairValid(t, time.Now(), time.Now().Add(90*day))
			require.NoError(t, os.WriteFile(c.SSLCertificatePath, certPEM, 0o644))
			require.NoError(t, os.WriteFile(c.SSLCertificateKeyPath, keyPEM, 0o600))
		}},
		"key of another certificate": {left: 60 * day, skipped: true, change: func(t *testing.T, c *model.Cert) {
			require.NoError(t, os.WriteFile(c.SSLCertificateKeyPath, otherKey, 0o600))
		}},
		"no certificate file": {left: 60 * day, skipped: true, change: func(t *testing.T, c *model.Cert) {
			require.NoError(t, os.Remove(c.SSLCertificatePath))
		}},
		"no key file": {left: 60 * day, skipped: true, change: func(t *testing.T, c *model.Cert) {
			require.NoError(t, os.Remove(c.SSLCertificateKeyPath))
		}},
		"never issued": {left: 60 * day, skipped: true, change: func(_ *testing.T, c *model.Cert) {
			c.SSLCertificatePath, c.SSLCertificateKeyPath, c.Fingerprint, c.Resource = "", "", "", nil
		}},
	} {
		t.Run(name, func(t *testing.T) {
			pt := newPanicTest(t)
			c := pt.issued(t, tc.left)
			c.Status, c.LastError = model.CertStatusFailure, "unauthorized"
			if tc.change != nil {
				tc.change(t, c)
			}
			assert.Equal(t, tc.skipped, shouldSkipAutoCertByStatus(c))

			// A pending issuance is never touched.
			c.Status = model.CertStatusPending
			assert.True(t, shouldSkipAutoCertByStatus(c))
		})
	}
}

// The lock is reported as released while it is still held, so the record shows
// what a renewal that waits for it is going to read.
func TestIssueWithRecordRecordsTheFailureUnderTheLock(t *testing.T) {
	pt := newPanicTest(t)
	record := pt.issued(t, 5*day)
	var statuses []string
	t.Cleanup(event.Subscribe(func(e event.Event) {
		if e.Type == event.TypeAutoCertProcessing && e.Data == false {
			statuses = append(statuses, pt.record(t, record.ID).Status)
		}
	}))

	pt.failManually(t)
	assert.Equal(t, []string{model.CertStatusFailure}, statuses)
}

// A renewal that waits for the certificate lock behind an issuance which fails
// orders nothing: the failure is recorded before the lock is released.
func TestAutoCertOrdersNothingBehindAFailingIssuance(t *testing.T) {
	pt := newPanicTest(t)
	record := pt.issued(t, 5*day)
	loaded := pt.record(t, record.ID)
	ordering, fail := make(chan struct{}), make(chan struct{})
	renewals := 0
	runIssue = func(payload *ConfigPayload, _ *Logger) error {
		if payload.renewalOf != nil {
			renewals++
			return nil
		}
		close(ordering)
		<-fail
		return errors.New("unauthorized")
	}

	log := nopLogger(t)
	var wg sync.WaitGroup
	wg.Go(func() {
		_, err := IssueWithRecord("example.com", issueTestPayload(), log)
		assert.Error(t, err)
	})
	<-ordering
	wg.Go(func() { autoCert(loaded) })
	// Gives the renewal the time to queue for the lock.
	time.Sleep(200 * time.Millisecond)
	close(fail)
	wg.Wait()

	assert.Zero(t, renewals)
	assert.Equal(t, model.CertStatusFailure, pt.record(t, record.ID).Status)
}

// An issuance that starts during a renewal reports its own outcome after it.
func TestAutoCertKeepsTheFailureOfALaterIssuance(t *testing.T) {
	pt := newPanicTest(t)
	record := pt.issued(t, 5*day)
	pt.issues(t, 0)
	issue := runIssue
	runIssue = func(payload *ConfigPayload, log *Logger) error {
		require.NoError(t, pt.db.Model(&model.Cert{}).Where("id = ?", record.ID).
			Updates(map[string]any{"status": model.CertStatusPending, "last_attempt_at": time.Now()}).Error)
		return issue(payload, log)
	}

	AutoCert()
	assert.Equal(t, 1, pt.orders)
	assert.Equal(t, model.CertStatusPending, pt.record(t, record.ID).Status)
}

// The pass works on the records it loaded at its start. An issuance that fails
// before the pass gets to the certificate starts the cooldown as well.
func TestAutoCertOrdersNothingRightAfterAFailedIssuance(t *testing.T) {
	pt := newPanicTest(t)
	record := pt.issued(t, 5*day)
	loaded := pt.record(t, record.ID)
	pt.failManually(t)
	pt.issues(t, 0)

	autoCert(loaded)
	assert.Zero(t, pt.orders)
	got := pt.record(t, record.ID)
	assert.Equal(t, model.CertStatusFailure, got.Status)
	assert.Empty(t, got.LastAutoRenewError)
	assert.Zero(t, pt.notifications(t, "Renew Certificate Error"))
}

func TestOverviewAnnouncesARenewalOfAFailureOnlyWhenItRuns(t *testing.T) {
	overview := func(left time.Duration, change func(c *model.Cert)) Overview {
		pt := newPanicTest(t)
		c := pt.issued(t, left)
		c.Status = model.CertStatusFailure
		info, err := GetCertInfo(c.SSLCertificatePath)
		require.NoError(t, err)
		if change != nil {
			change(c)
		}
		return BuildOverview(c, info, time.Now(), RenewalPolicy{ThresholdDays: 30})
	}

	assert.NotNil(t, overview(-10*day, nil).RenewAt)
	assert.Nil(t, overview(-31*day, nil).RenewAt, "expired for long")
	assert.Nil(t, overview(60*day, func(c *model.Cert) { c.Resource = nil }).RenewAt, "no copy")
	assert.Nil(t, overview(60*day, func(c *model.Cert) {
		require.NoError(t, os.Remove(c.SSLCertificateKeyPath))
	}).RenewAt, "no key")
}
