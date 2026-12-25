package cert

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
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

// panicTest replaces the order of IssueCert, so no test contacts a CA.
type panicTest struct {
	db     *gorm.DB
	dir    string
	orders int
	loads  int

	mu     sync.Mutex
	events []event.Event
}

func newPanicTest(t *testing.T) *panicTest {
	t.Helper()
	pt := &panicTest{db: withDelegationDB(t), dir: withSyncConfDir(t, nil)}

	secret := settings.CryptoSettings.Secret
	settings.CryptoSettings.Secret = "issue-panic-test"
	originalRun, originalLoad, originalProbe := runIssue, loadFiles, autoRenewHTTP01Probe
	loadFiles = func(string, string) { pt.loads++ }
	autoRenewHTTP01Probe = func(context.Context, []string, ...HTTP01ProbeOption) ([]HTTP01ProbeResult, error) {
		t.Error("the challenge route must not be probed after an internal error")
		return nil, nil
	}
	unsubscribe := event.Subscribe(func(e event.Event) {
		if e.Type == event.TypeCertIssued || e.Type == event.TypeCertRenewed {
			pt.mu.Lock()
			defer pt.mu.Unlock()
			pt.events = append(pt.events, e)
		}
	})
	t.Cleanup(func() {
		unsubscribe()
		settings.CryptoSettings.Secret = secret
		runIssue, loadFiles, autoRenewHTTP01Probe = originalRun, originalLoad, originalProbe
	})
	return pt
}

func (pt *panicTest) eventTypes() (types []event.Type) {
	pt.mu.Lock()
	defer pt.mu.Unlock()
	for _, e := range pt.events {
		types = append(types, e.Type)
	}
	return types
}

// panicBeforeWrite makes the order panic before it has a certificate.
func (pt *panicTest) panicBeforeWrite() {
	runIssue = func(*ConfigPayload, *Logger) error {
		pt.orders++
		panic("internal detail")
	}
}

// panicAfterWrite makes the order write a certificate that is valid for 90
// days and then panic.
func (pt *panicTest) panicAfterWrite(t *testing.T) {
	runIssue = func(payload *ConfigPayload, log *Logger) error {
		pt.orders++
		certPEM, keyPEM := pt.pair(t, payload.ServerName[0])
		payload.Resource = &model.CertificateResource{Resource: &certificate.Resource{}, Certificate: certPEM, PrivateKey: keyPEM}
		require.NoError(t, payload.WriteFile(log))
		panic("internal detail")
	}
}

func (pt *panicTest) pair(t *testing.T, name string) (certPEM, keyPEM []byte) {
	t.Helper()
	certPEM, keyPEM, err := GenerateSelfSigned(SelfSignedOptions{DNSNames: []string{name}, KeyType: certcrypto.EC256, ValidityDays: 90})
	require.NoError(t, err)
	return certPEM, keyPEM
}

// expiring stores an issued certificate that is due for renewal.
func (pt *panicTest) expiring(t *testing.T) *model.Cert {
	t.Helper()
	certPEM := selfSignedLeafPEM(t, time.Now().AddDate(0, 0, -85), time.Now().AddDate(0, 0, 5))
	dir := filepath.Join(pt.dir, "ssl", "example.com")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	attempt := time.Now().Add(-60 * 24 * time.Hour)
	record := &model.Cert{
		Name: "example.com", Filename: "example.com", Domains: []string{"example.com"}, KeyType: certcrypto.EC256,
		ChallengeMethod: HTTP01, AutoCert: model.AutoCertEnabled, Status: model.CertStatusSuccess, LastAttemptAt: &attempt,
		SSLCertificatePath: filepath.Join(dir, "fullchain.cer"), SSLCertificateKeyPath: filepath.Join(dir, "private.key"),
	}
	require.NoError(t, os.WriteFile(record.SSLCertificatePath, certPEM, 0o644))
	require.NoError(t, os.WriteFile(record.SSLCertificateKeyPath, []byte("old key"), 0o600))
	require.NoError(t, pt.db.Create(record).Error)
	return record
}

func (pt *panicTest) record(t *testing.T, id uint64) *model.Cert {
	t.Helper()
	var record model.Cert
	require.NoError(t, pt.db.First(&record, id).Error)
	return &record
}

func (pt *panicTest) state(record *model.Cert) State {
	info, _ := GetCertInfo(record.SSLCertificatePath)
	return BuildOverview(record, info, time.Now(), RenewalPolicy{ThresholdDays: 30}).State
}

// passCooldown moves the last renewal attempt out of the retry cooldown.
func (pt *panicTest) passCooldown(t *testing.T, id uint64) {
	t.Helper()
	past := time.Now().Add(-autoRenewFailureRetryCooldown - time.Minute)
	require.NoError(t, pt.db.Model(&model.Cert{}).Where("id = ?", id).
		Updates(map[string]any{"last_auto_renew_at": past, "last_attempt_at": past.Add(-time.Minute)}).Error)
}

func (pt *panicTest) notifications(t *testing.T, title string) int {
	t.Helper()
	var count int64
	require.NoError(t, pt.db.Model(&model.Notification{}).Where("title = ?", title).Count(&count).Error)
	return int(count)
}

func issueTestPayload() *ConfigPayload {
	return &ConfigPayload{ServerName: []string{"example.com"}, ChallengeMethod: HTTP01, KeyType: certcrypto.EC256}
}

func TestIssueCertReturnsAPanicAsAnError(t *testing.T) {
	pt := newPanicTest(t)
	pt.panicBeforeWrite()
	err := IssueCert(issueTestPayload(), nil)
	require.ErrorIs(t, err, ErrIssueInterrupted)
	assert.NotContains(t, err.Error(), "internal detail")
	assert.False(t, IsProcessing(), "the issuance lock is released")

	require.ErrorIs(t, IssueCert(nil, nil), ErrIssueInterrupted)

	// The real order panics too, here because of the missing logger.
	runIssue = issue
	require.ErrorIs(t, IssueCert(issueTestPayload(), nil), ErrIssueInterrupted)

	// A payload that is used again does not remember the files of the last run.
	log := NewLogger()
	defer log.Close()
	payload := issueTestPayload()
	pt.panicAfterWrite(t)
	require.ErrorIs(t, IssueCert(payload, log), ErrIssueInterruptedAfterWrite)
	pt.panicBeforeWrite()
	require.ErrorIs(t, IssueCert(payload, log), ErrIssueInterrupted)
}

func TestIssueWithRecordRecordsAPanicAsAFailure(t *testing.T) {
	pt := newPanicTest(t)
	pt.panicBeforeWrite()
	log := NewLogger()
	record, err := IssueWithRecord("example.com", issueTestPayload(), log)
	log.Close()
	require.ErrorIs(t, err, ErrIssueInterrupted)

	got := pt.record(t, record.ID)
	assert.Equal(t, model.CertStatusFailure, got.Status)
	assert.Equal(t, ErrIssueInterrupted.Error(), got.LastError)
	assert.Contains(t, got.Log, ErrIssueInterrupted.Error())
	assert.Empty(t, got.SSLCertificatePath)
	assert.Empty(t, pt.eventTypes())

	// Like any failed issuance without files, it waits for the user.
	pt.passCooldown(t, record.ID)
	AutoCert()
	assert.Equal(t, 1, pt.orders)
}

func TestIssueWithRecordNeverShowsAPanicAsIssued(t *testing.T) {
	pt := newPanicTest(t)
	pt.panicAfterWrite(t)
	var statuses []string
	require.NoError(t, pt.db.Callback().Update().After("gorm:update").Register("test:status", func(tx *gorm.DB) {
		var status string
		tx.Session(&gorm.Session{NewDB: true}).Raw("SELECT status FROM certs LIMIT 1").Scan(&status)
		statuses = append(statuses, status)
	}))
	log := NewLogger()
	defer log.Close()
	_, err := IssueWithRecord("example.com", issueTestPayload(), log)
	require.ErrorIs(t, err, ErrIssueInterruptedAfterWrite)
	require.NotEmpty(t, statuses)
	assert.NotContains(t, statuses, model.CertStatusSuccess)
	assert.Empty(t, pt.eventTypes())
}

// The files are in place, so automatic renewal finishes the issuance after the
// cooldown without another order.
func TestAutoCertFinishesAnIssuanceInterruptedAfterWrite(t *testing.T) {
	pt := newPanicTest(t)
	pt.panicAfterWrite(t)
	log := NewLogger()
	record, err := IssueWithRecord("example.com", issueTestPayload(), log)
	log.Close()
	require.ErrorIs(t, err, ErrIssueInterruptedAfterWrite)

	got := pt.record(t, record.ID)
	assert.Equal(t, model.CertStatusFailure, got.Status)
	assert.Equal(t, ErrIssueInterruptedAfterWrite.Error(), got.LastError)
	assert.Equal(t, StateFailed, pt.state(got))
	require.FileExists(t, got.SSLCertificatePath)
	require.NotNil(t, got.Resource)
	assert.NotEmpty(t, got.Resource.PrivateKey)

	AutoCert()
	assert.Zero(t, pt.loads, "the cooldown holds it back")

	// Another panic is a failure again and does not stop the worker.
	pt.passCooldown(t, record.ID)
	load := loadFiles
	loadFiles = func(string, string) { panic("internal detail") }
	AutoCert()
	got = pt.record(t, record.ID)
	assert.Equal(t, StateFailed, pt.state(got))
	assert.True(t, shouldSkipAutoRenew(got, time.Now()))
	assert.Empty(t, pt.eventTypes())
	assert.Equal(t, 1, pt.notifications(t, "Renew Certificate Error"))

	loadFiles = load
	pt.passCooldown(t, record.ID)
	AutoCert()
	got = pt.record(t, record.ID)
	assert.Equal(t, model.CertStatusSuccess, got.Status)
	assert.Empty(t, got.LastError)
	assert.Equal(t, StateValid, pt.state(got))
	assert.Equal(t, []event.Type{event.TypeCertIssued}, pt.eventTypes())

	AutoCert()
	assert.Equal(t, 1, pt.loads)
	assert.Equal(t, 1, pt.orders)
}

func TestAutoCertRecordsAPanicAsAFailedRenewal(t *testing.T) {
	pt := newPanicTest(t)
	record := pt.expiring(t)
	pt.panicBeforeWrite()

	AutoCert()
	got := pt.record(t, record.ID)
	assert.Equal(t, ErrIssueInterrupted.Error(), got.LastAutoRenewError)
	assert.Equal(t, StateFailed, pt.state(got))
	assert.Contains(t, got.Log, ErrIssueInterrupted.Error())
	assert.Empty(t, pt.eventTypes())
	assert.Equal(t, 1, pt.notifications(t, "Renew Certificate Error"))
	assert.Zero(t, pt.notifications(t, "Renew Certificate Success"))

	AutoCert()
	assert.Equal(t, 1, pt.orders, "the cooldown holds the next order back")
	pt.passCooldown(t, record.ID)
	AutoCert()
	assert.Equal(t, 2, pt.orders)
}

func TestAutoCertFinishesARenewalInterruptedAfterWrite(t *testing.T) {
	pt := newPanicTest(t)
	fake, node := newFakeNode(t, pt.db, nil)
	record := pt.expiring(t)
	require.NoError(t, pt.db.Model(record).Updates(&model.Cert{
		DelegatedNodeID: node.ID, RemoteSSLCertificatePath: "/etc/nginx/c.cer", RemoteSSLCertificateKeyPath: "/etc/nginx/c.key",
	}).Error)
	// A record from before the status was stored.
	require.NoError(t, pt.db.Exec("UPDATE certs SET status = NULL, last_error = NULL").Error)
	pt.panicAfterWrite(t)

	AutoCert()
	got := pt.record(t, record.ID)
	assert.Equal(t, ErrIssueInterruptedAfterWrite.Error(), got.LastAutoRenewError)
	assert.Equal(t, StateFailed, pt.state(got))
	assert.Empty(t, pt.eventTypes())

	pt.passCooldown(t, record.ID)
	AutoCert()
	got = pt.record(t, record.ID)
	assert.Equal(t, StateValid, pt.state(got))
	assert.Equal(t, []event.Type{event.TypeCertRenewed}, pt.eventTypes())
	assert.Equal(t, 1, pt.loads)
	assert.Equal(t, 1, pt.orders)
	assert.Len(t, fake.requests, 1, "the node gets the new certificate")
}

// Issuing again settles the interruption, whatever the outcome is.
func TestAutoCertLeavesALaterIssuanceAlone(t *testing.T) {
	for name, outcome := range map[string]error{"success": nil, "failure": errors.New("unauthorized")} {
		t.Run(name, func(t *testing.T) {
			pt := newPanicTest(t)
			pt.panicAfterWrite(t)
			log := NewLogger()
			defer log.Close()
			record, err := IssueWithRecord("example.com", issueTestPayload(), log)
			require.ErrorIs(t, err, ErrIssueInterruptedAfterWrite)
			pt.passCooldown(t, record.ID)

			runIssue = func(*ConfigPayload, *Logger) error { return outcome }
			_, err = IssueWithRecord("example.com", issueTestPayload(), log)
			require.Equal(t, outcome, err)
			AutoCert()
			assert.Zero(t, pt.loads)
		})
	}
}

// A try that cannot read the files fails, and the one after it still finishes.
func TestAutoCertFinishesAfterAFailedTry(t *testing.T) {
	pt := newPanicTest(t)
	pt.panicAfterWrite(t)
	first, err := IssueWithRecord("example.com", issueTestPayload(), nopLogger(t))
	require.ErrorIs(t, err, ErrIssueInterruptedAfterWrite)
	pt.passCooldown(t, first.ID)
	path := pt.record(t, first.ID).SSLCertificatePath
	require.NoError(t, os.Rename(path, path+".away"))
	AutoCert()
	got := pt.record(t, first.ID)
	assert.Contains(t, got.LastAutoRenewError, "get certificate info error")
	assert.Zero(t, pt.loads)

	require.NoError(t, os.Rename(path+".away", path))
	pt.passCooldown(t, first.ID)
	AutoCert()
	assert.Equal(t, StateValid, pt.state(pt.record(t, first.ID)))
	assert.Equal(t, 1, pt.loads)
	assert.Equal(t, 1, pt.orders)
}

// The pass works on the records it loaded at its start. The user may issue the
// certificate again before it gets to this one.
func TestAutoCertDoesNotOverwriteANewerIssuance(t *testing.T) {
	for _, status := range []string{model.CertStatusPending, model.CertStatusFailure} {
		t.Run(status, func(t *testing.T) {
			pt := newPanicTest(t)
			pt.panicAfterWrite(t)
			record, err := IssueWithRecord("example.com", issueTestPayload(), nopLogger(t))
			require.ErrorIs(t, err, ErrIssueInterruptedAfterWrite)
			pt.passCooldown(t, record.ID)
			loaded := pt.record(t, record.ID)
			stale := *loaded
			lastError := map[bool]string{true: "unauthorized"}[status == model.CertStatusFailure]
			require.NoError(t, pt.db.Model(&model.Cert{}).Where("id = ?", record.ID).
				Updates(map[string]any{"status": status, "last_error": lastError, "last_attempt_at": time.Now()}).Error)

			autoCert(loaded)
			got := pt.record(t, record.ID)
			assert.Equal(t, status, got.Status)
			assert.Equal(t, lastError, got.LastError)
			assert.Empty(t, pt.eventTypes())
			assert.Zero(t, pt.notifications(t, "Renew Certificate Success"))

			// The same for a record that is due and was ordered again.
			clearCertFailure(&stale)
			assert.Equal(t, status, pt.record(t, record.ID).Status)
		})
	}
}

func nopLogger(t *testing.T) *Logger {
	log := NewLogger()
	t.Cleanup(log.Close)
	return log
}

func TestIssueForNodeReportsAPanic(t *testing.T) {
	pt := newPanicTest(t)
	fake, node := newFakeNode(t, pt.db, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"ssl_certificate_path":"/etc/nginx/c.cer","ssl_certificate_key_path":"/etc/nginx/c.key"}`))
	})
	pt.panicAfterWrite(t)
	payload := issueTestPayload()
	payload.ChallengeMethod = DNS01
	log := NewLogger()
	defer log.Close()

	issued, err := IssueForNode(context.Background(), node.ID, "example.com", payload, log)
	require.ErrorIs(t, err, ErrIssueInterruptedAfterWrite)
	require.NotNil(t, issued)
	assert.Equal(t, StateFailed, pt.state(pt.record(t, issued.Cert.ID)))
	for _, request := range fake.requests {
		assert.True(t, strings.HasSuffix(request.URL.Path, "/paths"), "nothing is sent to the node yet")
	}

	pt.passCooldown(t, issued.Cert.ID)
	AutoCert()
	assert.Equal(t, StateValid, pt.state(pt.record(t, issued.Cert.ID)))
	assert.Len(t, fake.requests, 2, "automatic renewal sends the certificate")
	assert.Equal(t, 1, pt.orders)
}
