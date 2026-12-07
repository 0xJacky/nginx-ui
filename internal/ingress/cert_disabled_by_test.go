package ingress

import (
	"context"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/cert"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/go-acme/lego/v5/certcrypto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func storedCert(t *testing.T, id uint64) model.Cert {
	t.Helper()
	var row model.Cert
	require.NoError(t, model.UseDB().First(&row, id).Error)
	return row
}

// setCertRenewal records the ingress controller on the records it switches
// off and clears the mark of the records it switches on. Records that are in
// the wanted state already are not touched.
func TestSetCertRenewalRecordsWhoSwitchedItOff(t *testing.T) {
	h := newCertHarness(t)
	renewing := addTestCert(t, h.confDir, SiteName("a"), certcrypto.RSA2048, "a.example.com")
	userOff := addTestCert(t, h.confDir, SiteName("a"), certcrypto.EC256, "a.example.com")
	require.NoError(t, model.UseDB().Model(userOff).Update("auto_cert", model.AutoCertDisabled).Error)
	importOff := addTestCert(t, h.confDir, SiteName("a"), certcrypto.EC384, "a.example.com")
	require.NoError(t, model.UseDB().Model(importOff).Updates(map[string]any{
		"auto_cert": model.AutoCertDisabled, "auto_cert_disabled_by": model.AutoCertDisabledByImport,
	}).Error)
	other := addTestCert(t, h.confDir, SiteName("b"), certcrypto.RSA2048, "b.example.com")

	require.NoError(t, disableIngressCertRenewal("a"))

	row := storedCert(t, renewing.ID)
	assert.Equal(t, model.AutoCertDisabled, row.AutoCert)
	assert.Equal(t, model.AutoCertDisabledByIngress, row.AutoCertDisabledBy)
	assert.True(t, row.AutoRenewalDisabledBySystem())
	row = storedCert(t, userOff.ID)
	assert.Equal(t, model.AutoCertDisabledByUser, row.AutoCertDisabledBy)
	assert.False(t, row.AutoRenewalDisabledBySystem())
	assert.Equal(t, model.AutoCertDisabledByImport, storedCert(t, importOff.ID).AutoCertDisabledBy)
	row = storedCert(t, other.ID)
	assert.Equal(t, model.AutoCertEnabled, row.AutoCert)
	assert.Equal(t, model.AutoCertDisabledByUser, row.AutoCertDisabledBy)

	require.NoError(t, setCertRenewal(model.UseDB().Where("filename = ?", SiteName("a")), model.AutoCertEnabled))
	for _, id := range []uint64{renewing.ID, userOff.ID, importOff.ID} {
		row = storedCert(t, id)
		assert.Equal(t, model.AutoCertEnabled, row.AutoCert)
		assert.Equal(t, model.AutoCertDisabledByUser, row.AutoCertDisabledBy)
	}
}

func TestSupersededKeyTypeIsRecordedAsSwitchedOffByIngress(t *testing.T) {
	h := newCertHarness(t)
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

	row := storedCert(t, old.ID)
	assert.Equal(t, model.AutoCertDisabled, row.AutoCert)
	assert.Equal(t, model.AutoCertDisabledByIngress, row.AutoCertDisabledBy)
	row = storedCert(t, state.CertID)
	assert.Equal(t, model.AutoCertEnabled, row.AutoCert)
	assert.Equal(t, model.AutoCertDisabledByUser, row.AutoCertDisabledBy)
}

// keepCertRenewed turns the renewal of a record on that an issuance left
// off, and forgets who switched it off.
func TestKeepCertRenewedClearsWhoSwitchedItOff(t *testing.T) {
	h := newCertHarness(t)
	row := addTestCert(t, h.confDir, SiteName("a"), certcrypto.RSA2048, "a.example.com")
	require.NoError(t, disableIngressCertRenewal("a"))
	require.Equal(t, model.AutoCertDisabledByIngress, storedCert(t, row.ID).AutoCertDisabledBy)

	require.NoError(t, keepCertRenewed(row, &cert.ConfigPayload{ServerName: []string{"a.example.com"}}))

	stored := storedCert(t, row.ID)
	assert.Equal(t, model.AutoCertEnabled, stored.AutoCert)
	assert.Equal(t, model.AutoCertDisabledByUser, stored.AutoCertDisabledBy)
}
