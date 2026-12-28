package cert

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/event"
	"github.com/0xJacky/Nginx-UI/internal/translation"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/go-acme/lego/v5/acme"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// issuingCA is an ACME server that issues without a challenge and refuses
// every revocation.
type issuingCA struct {
	mu          sync.Mutex
	orders      int
	revocations int
	issued      []byte
}

func (ca *issuingCA) count() (orders, revocations int) {
	ca.mu.Lock()
	defer ca.mu.Unlock()
	return ca.orders, ca.revocations
}

// useIssuingCA makes a new CA the one of the stored ACME account. It issues
// 90-day certificates and backdates them by age.
func (pt *panicTest) useIssuingCA(t *testing.T, age time.Duration) (*issuingCA, *model.AcmeUser) {
	t.Helper()
	ca := &issuingCA{}
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)

	var url string
	answer := func(w http.ResponseWriter, status int, body map[string]any) {
		w.Header().Set("Location", url+"/order/1")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(body)
	}
	identifiers := []map[string]string{{"type": "dns", "value": "example.com"}}
	url = newFakeCA(t, map[string]http.HandlerFunc{
		"/order": func(w http.ResponseWriter, _ *http.Request) {
			ca.mu.Lock()
			ca.orders++
			ca.mu.Unlock()
			answer(w, http.StatusCreated, map[string]any{"status": "ready", "identifiers": identifiers,
				"authorizations": []string{}, "finalize": url + "/finalize"})
		},
		"/finalize": func(w http.ResponseWriter, r *http.Request) {
			var signed struct{ Payload string }
			var message acme.CSRMessage
			assert.NoError(t, json.NewDecoder(r.Body).Decode(&signed))
			payload, err := base64.RawURLEncoding.DecodeString(signed.Payload)
			assert.NoError(t, err)
			assert.NoError(t, json.Unmarshal(payload, &message))
			raw, err := base64.RawURLEncoding.DecodeString(message.Csr)
			assert.NoError(t, err)
			csr, err := x509.ParseCertificateRequest(raw)
			if !assert.NoError(t, err) {
				return
			}
			issued := time.Now().Add(-age)
			template := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), DNSNames: csr.DNSNames,
				NotBefore: issued, NotAfter: issued.Add(90 * day)}
			der, err := x509.CreateCertificate(rand.Reader, template, template, csr.PublicKey, caKey)
			assert.NoError(t, err)
			ca.mu.Lock()
			ca.issued = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
			ca.mu.Unlock()
			answer(w, http.StatusOK, map[string]any{"status": "valid", "identifiers": identifiers,
				"authorizations": []string{}, "finalize": url + "/finalize", "certificate": url + "/cert"})
		},
		"/cert": func(w http.ResponseWriter, _ *http.Request) {
			ca.mu.Lock()
			defer ca.mu.Unlock()
			_, _ = w.Write(ca.issued)
		},
		"/revoke": func(w http.ResponseWriter, _ *http.Request) {
			ca.mu.Lock()
			ca.revocations++
			ca.mu.Unlock()
			writeACMEProblem(w, http.StatusForbidden, "unauthorized", "revocation refused")
		},
	})

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	user := &model.AcmeUser{Name: "test", Email: "admin@example.com", CADir: url + "/directory",
		Key:          model.PrivateKey{X: key.X, Y: key.Y, D: key.D},
		Registration: model.AcmeRegistration{URI: url + "/account/1", Body: acme.Account{Status: acme.StatusValid}}}
	require.NoError(t, pt.db.Create(user).Error)
	runIssue = issue
	return ca, user
}

// revokesOld makes record revoke the certificate it replaces.
func (pt *panicTest) revokesOld(t *testing.T, record *model.Cert, user *model.AcmeUser, old []byte) {
	t.Helper()
	require.NoError(t, pt.db.Model(record).Select("revoke_old", "acme_user_id", "resource").Updates(&model.Cert{
		RevokeOld: true, ACMEUserID: user.ID, Resource: &model.CertificateResource{Certificate: old},
	}).Error)
}

const oldCertificateNotRevoked = "Old Certificate Not Revoked"

// The new certificate is in place and in use, so the renewal worked, whatever
// happens to the old one. As a failure it would be ordered again after every
// cooldown here, because the CA backdates it past the renewal setting.
func TestAutoCertRenewsWhenTheOldCertificateCannotBeRevoked(t *testing.T) {
	pt := newPanicTest(t)
	withNginxCommands(t)
	setRenewalPolicy(t, RenewalPolicy{ThresholdDays: 30, AfterIssuanceDays: 15})
	fake, node := newFakeNode(t, pt.db, nil)
	ca, user := pt.useIssuingCA(t, 16*day)
	record := pt.due(t, "example.com", 90*day)
	pt.revokesOld(t, record, user, validLeafPEM(t))
	require.NoError(t, pt.db.Model(record).Updates(&model.Cert{
		DelegatedNodeID: node.ID, RemoteSSLCertificatePath: "/etc/nginx/c.cer", RemoteSSLCertificateKeyPath: "/etc/nginx/c.key",
	}).Error)

	AutoCert()
	orders, revocations := ca.count()
	assert.Equal(t, 1, orders)
	assert.Equal(t, 1, revocations)
	pt.assertRenewed(t, record.ID)
	got := pt.record(t, record.ID)
	assert.Equal(t, ca.issued, got.Resource.Certificate)
	assert.Contains(t, got.Log, "could not be revoked")
	assert.Equal(t, []event.Type{event.TypeCertRenewed}, pt.eventTypes())
	assert.Len(t, fake.requests, 1, "the node gets the new certificate")
	assert.Equal(t, 1, pt.notifications(t, "Renew Certificate Success"))
	assert.Equal(t, 1, pt.notifications(t, oldCertificateNotRevoked))
	assert.Zero(t, pt.notifications(t, "Renew Certificate Error"))

	past := time.Now().Add(-autoRenewFailureRetryCooldown - time.Minute)
	require.NoError(t, pt.db.Model(record).Update("last_auto_renew_at", past).Error)
	AutoCert()
	orders, _ = ca.count()
	assert.Equal(t, 1, orders)
	assert.Equal(t, 1, pt.notifications(t, oldCertificateNotRevoked))
}

// As a failure the certificate would never renew again, because automatic
// renewal leaves a failed issuance to the user.
func TestIssueWithRecordSucceedsWhenTheOldCertificateCannotBeRevoked(t *testing.T) {
	pt := newPanicTest(t)
	withNginxCommands(t)
	ca, user := pt.useIssuingCA(t, 0)
	record := pt.due(t, "example.com", 90*day)
	pt.revokesOld(t, record, user, validLeafPEM(t))
	payload := issueTestPayload()
	payload.RevokeOld = true
	payload.ACMEUserID = user.ID

	var mu sync.Mutex
	var messages []string
	log, closeLog := NewStreamLogger(func(message *translation.Container) {
		mu.Lock()
		defer mu.Unlock()
		messages = append(messages, message.ToString())
	})
	_, err := IssueWithRecord("example.com", payload, log)
	closeLog()
	require.NoError(t, err)

	got := pt.record(t, record.ID)
	assert.Equal(t, model.CertStatusSuccess, got.Status)
	assert.Empty(t, got.LastError)
	assert.Equal(t, ca.issued, got.Resource.Certificate)
	assert.False(t, shouldSkipAutoCertByStatus(got))
	assert.Equal(t, []event.Type{event.TypeCertIssued}, pt.eventTypes())
	assert.Equal(t, 1, pt.notifications(t, oldCertificateNotRevoked))
	require.NotEmpty(t, messages)
	assert.Contains(t, messages[len(messages)-1], "could not be revoked", "the user who waits for the issuance sees it")

	// A payload that is used again does not remember the last revocation.
	payload.RevokeOld = false
	_, err = IssueWithRecord("example.com", payload, nopLogger(t))
	require.NoError(t, err)
	assert.Equal(t, 1, pt.notifications(t, oldCertificateNotRevoked))
}

// A CA refuses to revoke a certificate that has expired, and nobody trusts it.
func TestIssueDoesNotRevokeAnExpiredOldCertificate(t *testing.T) {
	pt := newPanicTest(t)
	withNginxCommands(t)
	ca, user := pt.useIssuingCA(t, 0)
	record := pt.due(t, "example.com", 90*day)
	pt.revokesOld(t, record, user, selfSignedLeafPEM(t, time.Now().Add(-48*time.Hour), time.Now().Add(-24*time.Hour)))

	AutoCert()
	orders, revocations := ca.count()
	assert.Equal(t, 1, orders)
	assert.Zero(t, revocations)
	pt.assertRenewed(t, record.ID)
	assert.Zero(t, pt.notifications(t, oldCertificateNotRevoked))
}

func TestRevokeOldReportsAPanic(t *testing.T) {
	// The missing client makes the revocation panic.
	err := revokeOld(&model.CertificateResource{Certificate: validLeafPEM(t)}, nil, nopLogger(t))
	require.ErrorIs(t, err, ErrRevokeInterrupted)
}
