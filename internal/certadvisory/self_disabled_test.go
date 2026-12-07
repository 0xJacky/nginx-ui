package certadvisory

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/cert"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/go-acme/lego/v5/certcrypto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// writePair writes a certificate for name and its key into the ssl directory
// and returns both paths.
func (env *testEnv) writePair(t *testing.T, name string) (certPath, keyPath string) {
	t.Helper()

	certPEM, keyPEM, err := cert.GenerateSelfSigned(cert.SelfSignedOptions{
		CommonName:   name,
		DNSNames:     []string{name},
		KeyType:      certcrypto.EC256,
		ValidityDays: 90,
	})
	require.NoError(t, err)
	dir := filepath.Join(env.confDir, "ssl", name)
	require.NoError(t, os.MkdirAll(dir, 0o755))
	certPath, keyPath = filepath.Join(dir, "fullchain.pem"), filepath.Join(dir, "privkey.pem")
	require.NoError(t, os.WriteFile(certPath, certPEM, 0o644))
	require.NoError(t, os.WriteFile(keyPath, keyPEM, 0o600))
	return certPath, keyPath
}

func (env *testEnv) importOver(t *testing.T, name string) *model.Cert {
	t.Helper()
	certPath, keyPath := env.writePair(t, name)
	imported, err := cert.ImportExistingCertificate(cert.ImportCertificateOptions{
		Name: name, CertPath: certPath, KeyPath: keyPath,
	})
	require.NoError(t, err)
	return imported
}

// assertRenewalOffNotReported checks everything an auto_renewal_disabled
// finding would cause for a certificate whose renewal is off: the finding in
// a whole evaluation and in one of the certificate alone, the notification
// and its notice, the place in "Needs action" and the automatic fix.
func assertRenewalOffNotReported(t *testing.T, env *testEnv, sent *[]sentNotification, certID uint64) {
	t.Helper()

	var stored model.Cert
	require.NoError(t, env.db.First(&stored, certID).Error)
	require.Equal(t, model.AutoCertDisabled, stored.AutoCert)
	require.True(t, IsManaged(&stored), "the record must still be in scope of the advisories")

	whole := evaluateAll(t)
	_, found := whole.Find(certID, RuleAutoRenewalDisabled)
	assert.False(t, found, "auto_renewal_disabled is reported")
	assert.False(t, whole.CertsNeedingAction()[certID], "the certificate needs action")

	single, err := Evaluate(Options{Now: testNow, Certs: []*model.Cert{&stored}})
	require.NoError(t, err)
	_, found = single.Find(certID, RuleAutoRenewalDisabled)
	assert.False(t, found, "auto_renewal_disabled is reported for the certificate alone")

	before := len(*sent)
	Notify()
	assert.Len(t, *sent, before, "a notification was sent")
	var notices int64
	require.NoError(t, env.db.Model(&model.CertAdvisoryNotice{}).
		Where("cert_id = ? AND rule_id = ?", certID, RuleAutoRenewalDisabled).Count(&notices).Error)
	assert.Zero(t, notices)

	_, err = ApplyFix(certID, RuleAutoRenewalDisabled)
	require.Error(t, err, "the automatic fix is offered")
	assert.Equal(t, codeOf(t, ErrFindingNotFound), codeOf(t, err))
	require.NoError(t, env.db.First(&stored, certID).Error)
	assert.Equal(t, model.AutoCertDisabled, stored.AutoCert, "the fix turned the renewal on")
}

// assertRenewalOffReported is the opposite: the finding, one notification and
// a fix that turns the renewal back on.
func assertRenewalOffReported(t *testing.T, env *testEnv, sent *[]sentNotification, certID uint64) {
	t.Helper()

	result := evaluateAll(t)
	finding, found := result.Find(certID, RuleAutoRenewalDisabled)
	require.True(t, found, "auto_renewal_disabled is not reported")
	assert.Equal(t, FixAuto, finding.Fix)
	assert.True(t, result.CertsNeedingAction()[certID])

	before := len(*sent)
	Notify()
	require.Len(t, *sent, before+1)
	assert.Equal(t, "Certificate Auto Renewal Disabled", (*sent)[before].title)

	_, err := ApplyFix(certID, RuleAutoRenewalDisabled)
	require.NoError(t, err)
	var stored model.Cert
	require.NoError(t, env.db.First(&stored, certID).Error)
	assert.Equal(t, model.AutoCertEnabled, stored.AutoCert)
	_, found = evaluateAll(t).Find(certID, RuleAutoRenewalDisabled)
	assert.False(t, found)
}

// Importing existing files over a certificate Nginx UI issued switches its
// renewal off, so the renewal does not write over the imported files. The
// user did not switch it off, and turning it back on would do exactly that.
func TestImportOverACMERecordIsNotReportedAsRenewalOff(t *testing.T) {
	env := setupTest(t)
	sent := captureNotifications(t)
	issued := env.create(t, managedCert("shop.example.com"))
	require.Empty(t, findingsOf(evaluateAll(t), issued.ID))

	imported := env.importOver(t, "shop.example.com")
	require.Equal(t, issued.ID, imported.ID)

	assertRenewalOffNotReported(t, env, sent, issued.ID)
}

// The other rules still apply to a record whose renewal Nginx UI switched
// off.
func TestImportOverACMERecordKeepsTheOtherAdvisories(t *testing.T) {
	env := setupTest(t)
	stapled := managedCert("staple.example.com")
	stapled.MustStaple = true
	env.create(t, stapled)

	env.importOver(t, "staple.example.com")

	assert.Equal(t, []string{RuleMustStapleUnsupported}, ruleIDs(findingsOf(evaluateAll(t), stapled.ID)))
}

// A renewal the user switched off stays the user's choice when files are
// imported over the record afterwards.
func TestImportOverUserDisabledRecordIsStillReported(t *testing.T) {
	env := setupTest(t)
	sent := captureNotifications(t)
	issued := env.create(t, managedCert("shop.example.com"))
	require.NoError(t, cert.SetAutoRenewal(issued, false))

	imported := env.importOver(t, "shop.example.com")
	require.Equal(t, issued.ID, imported.ID)
	require.Equal(t, model.AutoCertDisabled, imported.AutoCert)

	assertRenewalOffReported(t, env, sent, issued.ID)
}

// Once the user switches the renewal of an imported-over record on and off
// again, it is the user's choice and is reported like any other.
func TestUserSwitchAfterImportIsReported(t *testing.T) {
	env := setupTest(t)
	sent := captureNotifications(t)
	issued := env.create(t, managedCert("shop.example.com"))
	imported := env.importOver(t, "shop.example.com")
	require.Equal(t, issued.ID, imported.ID)

	require.NoError(t, cert.SetAutoRenewal(imported, true))
	require.Empty(t, findingsOf(evaluateAll(t), issued.ID))
	require.NoError(t, cert.SetAutoRenewal(imported, false))

	assertRenewalOffReported(t, env, sent, issued.ID)
}

// An import that creates a record leaves it out of scope, as before.
func TestImportOfNewFilesIsOutOfScope(t *testing.T) {
	env := setupTest(t)
	imported := env.importOver(t, "new.example.com")
	require.Equal(t, model.AutoCertDisabled, imported.AutoCert)

	assert.False(t, IsManaged(imported))
	assert.Empty(t, findingsOf(evaluateAll(t), imported.ID))
}
