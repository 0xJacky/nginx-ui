package ingress

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/cert"
	"github.com/0xJacky/Nginx-UI/internal/certadvisory"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/go-acme/lego/v5/certcrypto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uozi-tech/cosy"
)

// The certificate advisories must not take a renewal the ingress controller
// switched off itself for a choice of the user: such a record gets no
// auto_renewal_disabled finding, no notification and no automatic fix, which
// would renew a superseded or orphaned certificate.

// renewalOffNotificationTitle is the title of the notification of an
// auto_renewal_disabled finding.
const renewalOffNotificationTitle = "Certificate Auto Renewal Disabled"

// useAdvisories adds the tables the certificate advisories and their
// notifications use to the test database.
func useAdvisories(t *testing.T) {
	t.Helper()
	db := model.UseDB()
	require.NoError(t, db.AutoMigrate(
		&model.AcmeUser{}, &model.DnsCredential{}, &model.CertAdvisoryIgnore{}, &model.CertAdvisoryNotice{},
		&model.Notification{}, &model.ExternalNotify{}, &model.Site{}, &model.Stream{}, &model.Namespace{},
	))
	query.SetDefault(db)
}

// issueWithRecord stands in for site.IssueCertificate. It keeps the record
// the way cert.IssueWithRecord does (the draft, the files, the success), so
// the record is the one a real issuance leaves, but asks no CA.
func issueWithRecord(t *testing.T) certIssuer {
	return func(_ context.Context, siteName string, payload *cert.ConfigPayload) (*model.Cert, error) {
		row, err := cert.PersistCertDraft(siteName, payload)
		if err != nil {
			return nil, err
		}
		payload.UseExistingCertificatePaths(row.SSLCertificatePath, row.SSLCertificateKeyPath)
		writeTestCert(t, payload.GetCertificatePath(), payload.GetCertificateKeyPath(), payload.ServerName,
			time.Now().Add(-time.Hour), time.Now().Add(90*24*time.Hour))
		cert.MarkCertSuccess(row.ID, payload.GetCertificatePath(), payload.GetCertificateKeyPath(), nil, payload.Profile)
		return row, nil
	}
}

// addACMECert stores the record of a certificate the ingress controller
// issued earlier for the generated site: it renews and carries the challenge.
func addACMECert(t *testing.T, confDir, filename string, keyType certcrypto.KeyType, names ...string) *model.Cert {
	t.Helper()
	row := addTestCert(t, confDir, filename, keyType, names...)
	require.NoError(t, model.UseDB().Model(row).Update("challenge_method", model.CertChallengeMethodHTTP01).Error)
	row.ChallengeMethod = model.CertChallengeMethodHTTP01
	return row
}

func renewalOffNotifications(t *testing.T) int64 {
	t.Helper()
	var count int64
	require.NoError(t, model.UseDB().Model(&model.Notification{}).
		Where("title = ?", renewalOffNotificationTitle).Count(&count).Error)
	return count
}

func advisoryErrorCode(t *testing.T, err error) int32 {
	t.Helper()
	var cosyErr *cosy.Error
	require.True(t, errors.As(err, &cosyErr), "%v is not a cosy error", err)
	return cosyErr.Code
}

// assertRenewalOffNotReported checks everything an auto_renewal_disabled
// finding would cause for a record whose renewal is off.
func assertRenewalOffNotReported(t *testing.T, certID uint64) {
	t.Helper()
	db := model.UseDB()

	var stored model.Cert
	require.NoError(t, db.First(&stored, certID).Error)
	require.Equal(t, model.AutoCertDisabled, stored.AutoCert)
	require.True(t, certadvisory.IsManaged(&stored), "the record must be in scope of the advisories")

	result, err := certadvisory.Evaluate(certadvisory.Options{})
	require.NoError(t, err)
	_, found := result.Find(certID, certadvisory.RuleAutoRenewalDisabled)
	assert.False(t, found, "auto_renewal_disabled is reported")
	assert.False(t, result.CertsNeedingAction()[certID], "the certificate needs action")

	before := renewalOffNotifications(t)
	certadvisory.Notify()
	assert.Equal(t, before, renewalOffNotifications(t), "a notification was sent")
	var notices int64
	require.NoError(t, db.Model(&model.CertAdvisoryNotice{}).
		Where("cert_id = ? AND rule_id = ?", certID, certadvisory.RuleAutoRenewalDisabled).Count(&notices).Error)
	assert.Zero(t, notices)

	_, err = certadvisory.ApplyFix(certID, certadvisory.RuleAutoRenewalDisabled)
	require.Error(t, err, "the automatic fix is offered")
	assert.Equal(t, advisoryErrorCode(t, certadvisory.ErrFindingNotFound), advisoryErrorCode(t, err))
	require.NoError(t, db.First(&stored, certID).Error)
	assert.Equal(t, model.AutoCertDisabled, stored.AutoCert, "the fix turned the renewal on")
}

// assertRenewalOffReported is the opposite: the finding, its notification
// and a fix that turns the renewal back on.
func assertRenewalOffReported(t *testing.T, certID uint64) {
	t.Helper()
	db := model.UseDB()

	result, err := certadvisory.Evaluate(certadvisory.Options{})
	require.NoError(t, err)
	_, found := result.Find(certID, certadvisory.RuleAutoRenewalDisabled)
	require.True(t, found, "auto_renewal_disabled is not reported")

	before := renewalOffNotifications(t)
	certadvisory.Notify()
	assert.Equal(t, before+1, renewalOffNotifications(t))

	_, err = certadvisory.ApplyFix(certID, certadvisory.RuleAutoRenewalDisabled)
	require.NoError(t, err)
	var stored model.Cert
	require.NoError(t, db.First(&stored, certID).Error)
	assert.Equal(t, model.AutoCertEnabled, stored.AutoCert)
}

func assertNoAdvisory(t *testing.T, certID uint64) {
	t.Helper()
	result, err := certadvisory.Evaluate(certadvisory.Options{})
	require.NoError(t, err)
	assert.Empty(t, result.ForCert(certID))
}

// The record of the old key type stops renewing once the certificate of the
// new key type is issued.
func TestSupersededKeyTypeIsNotReportedAsRenewalOff(t *testing.T) {
	h := newCertHarness(t)
	useAdvisories(t)
	h.m.issue = issueWithRecord(t)
	old := addACMECert(t, h.confDir, SiteName("rekey"), certcrypto.RSA2048, "rekey.example.com")
	ing := certIngress("rekey", model.IngressTLSModeACME, "rekey.example.com")
	ing.Spec.TLS.KeyType = "P256"
	h.addIngress(ing)

	h.m.Ensure(context.Background(), ing)
	h.waitEnqueued("rekey")
	h.waitIdle("rekey")
	state := resolve(t, h.m, ing)
	require.True(t, state.Ready)
	require.NotEqual(t, old.ID, state.CertID)

	assertRenewalOffNotReported(t, old.ID)

	// The certificate in use renews and has nothing to report.
	var current model.Cert
	require.NoError(t, model.UseDB().First(&current, state.CertID).Error)
	assert.Equal(t, model.AutoCertEnabled, current.AutoCert)
	assertNoAdvisory(t, current.ID)
}

// A delete without purge_cert keeps the records for a re-create and stops
// renewing them.
func TestDeletedIngressCertificateIsNotReportedAsRenewalOff(t *testing.T) {
	env := setupEnv(t)
	useAdvisories(t)
	kept := &model.Cert{
		Name: "kept.example.com", Filename: SiteName("kept"), Domains: []string{"kept.example.com"},
		ChallengeMethod: model.CertChallengeMethodHTTP01, KeyType: certcrypto.RSA2048,
		AutoCert: model.AutoCertEnabled,
	}
	require.NoError(t, model.UseDB().Create(kept).Error)
	env.startWorker(t)
	ing := waitApplied(t, upsertBasic(t, "kept", "kept.example.com"))

	require.NoError(t, Delete(context.Background(), ing.Name, "tester", false, false))

	assertRenewalOffNotReported(t, kept.ID)
}

// An issuance that completes after the ingress was deleted leaves a record
// nobody owns, which must not renew.
func TestCertificateIssuedAfterDeleteIsNotReportedAsRenewalOff(t *testing.T) {
	h := newCertHarness(t)
	useAdvisories(t)
	issue := issueWithRecord(t)
	started, gate := make(chan struct{}), make(chan struct{})
	h.m.issue = func(ctx context.Context, siteName string, payload *cert.ConfigPayload) (*model.Cert, error) {
		close(started)
		<-gate
		return issue(ctx, siteName, payload)
	}
	ing := h.addIngress(certIngress("late", model.IngressTLSModeACME, "late.example.com"))

	h.m.Ensure(context.Background(), ing)
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("the issuance did not start")
	}
	require.NoError(t, model.UseDB().Unscoped().Where("name = ?", "late").Delete(&model.Ingress{}).Error)
	close(gate)
	h.waitIdle("late")

	var row model.Cert
	require.NoError(t, model.UseDB().Where("filename = ?", SiteName("late")).First(&row).Error)
	assertRenewalOffNotReported(t, row.ID)
}

// A re-created ingress renews the kept certificate again. From then on the
// record is an ordinary one: a renewal the user switches off is reported and
// the fix turns it back on.
func TestRecreatedIngressCertificateIsReportedWhenTheUserSwitchesItOff(t *testing.T) {
	h := newCertHarness(t)
	useAdvisories(t)
	h.m.issue = issueWithRecord(t)
	kept := addACMECert(t, h.confDir, SiteName("back"), certcrypto.RSA2048, "back.example.com")
	require.NoError(t, disableIngressCertRenewal("back"))
	assertRenewalOffNotReported(t, kept.ID)

	ing := h.addIngress(certIngress("back", model.IngressTLSModeACME, "back.example.com"))
	h.m.Ensure(context.Background(), ing)
	var row model.Cert
	require.NoError(t, model.UseDB().First(&row, kept.ID).Error)
	require.Equal(t, model.AutoCertEnabled, row.AutoCert)
	assertNoAdvisory(t, kept.ID)

	require.NoError(t, cert.SetAutoRenewal(&row, false))
	assertRenewalOffReported(t, kept.ID)
}

// A renewal the user switched off before the ingress controller would have
// stays the user's choice and is reported as before.
func TestUserDisabledIngressCertificateIsStillReported(t *testing.T) {
	t.Run("deleted ingress", func(t *testing.T) {
		h := newCertHarness(t)
		useAdvisories(t)
		kept := addACMECert(t, h.confDir, SiteName("gone"), certcrypto.RSA2048, "gone.example.com")
		require.NoError(t, cert.SetAutoRenewal(kept, false))

		require.NoError(t, disableIngressCertRenewal("gone"))

		assertRenewalOffReported(t, kept.ID)
	})
	t.Run("superseded key type", func(t *testing.T) {
		h := newCertHarness(t)
		useAdvisories(t)
		h.m.issue = issueWithRecord(t)
		old := addACMECert(t, h.confDir, SiteName("rekey"), certcrypto.RSA2048, "rekey.example.com")
		require.NoError(t, cert.SetAutoRenewal(old, false))
		ing := certIngress("rekey", model.IngressTLSModeACME, "rekey.example.com")
		ing.Spec.TLS.KeyType = "P256"
		h.addIngress(ing)

		h.m.Ensure(context.Background(), ing)
		h.waitEnqueued("rekey")
		h.waitIdle("rekey")
		require.True(t, resolve(t, h.m, ing).Ready)

		assertRenewalOffReported(t, old.ID)
	})
}
