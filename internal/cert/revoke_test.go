package cert

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/testdb"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/go-acme/lego/v5/acme"
	"github.com/go-acme/lego/v5/certcrypto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// newRefusingACMEServer serves just enough of an ACME directory for lego to
// build a client, and answers every revocation request with a problem document
// of the given type. The returned counter tracks the revocation requests.
func newRefusingACMEServer(t *testing.T, problemType string) (*httptest.Server, *atomic.Int32) {
	t.Helper()

	var revokeCalls atomic.Int32

	var srv *httptest.Server
	srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Replay-Nonce", "nonce-"+time.Now().Format(time.RFC3339Nano))
		switch r.URL.Path {
		case "/directory":
			_ = json.NewEncoder(w).Encode(map[string]string{
				"newNonce":   srv.URL + "/nonce",
				"newAccount": srv.URL + "/account",
				"newOrder":   srv.URL + "/order",
				"revokeCert": srv.URL + "/revoke",
			})
		case "/nonce":
			w.WriteHeader(http.StatusOK)
		case "/revoke":
			revokeCalls.Add(1)
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(http.StatusForbidden)
			_ = json.NewEncoder(w).Encode(map[string]string{
				"type":   problemType,
				"detail": "revocation refused",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	// lego insists on HTTPS; the test server certificate is self-signed.
	original := settings.HTTPSettings.InsecureSkipVerify
	settings.HTTPSettings.InsecureSkipVerify = true
	t.Cleanup(func() { settings.HTTPSettings.InsecureSkipVerify = original })

	return srv, &revokeCalls
}

func selfSignedLeafPEM(t *testing.T, notBefore, notAfter time.Time) []byte {
	t.Helper()

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "example.com"},
		DNSNames:     []string{"example.com"},
		NotBefore:    notBefore,
		NotAfter:     notAfter,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	require.NoError(t, err)

	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

// revokeAgainstRefusingCA runs RevokeAndRemove for certPEM against a CA that
// answers every revocation with problemType, and returns the result together
// with the number of revocation requests the CA saw. Without certPEM the record
// holds no copy of the certificate.
func revokeAgainstRefusingCA(t *testing.T, problemType string, certPEM []byte) (RevokeResult, int32) {
	t.Helper()

	db := newRevokeDB(t)

	srv, revokeCalls := newRefusingACMEServer(t, problemType)

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	user := &model.AcmeUser{
		Name:  "test",
		Email: "test@example.com",
		CADir: srv.URL + "/directory",
		Registration: model.AcmeRegistration{
			URI: srv.URL + "/account/1",
		},
		Key: model.PrivateKey{X: key.X, Y: key.Y, D: key.D},
	}
	require.NoError(t, db.Create(user).Error)

	record := &model.Cert{Name: "example.com", ACMEUserID: user.ID}
	if certPEM != nil {
		record.Resource = &model.CertificateResource{Certificate: certPEM}
	}
	require.NoError(t, db.Create(record).Error)
	result := revokeAndRemove(t, record, RevokeOptions{})
	require.NoError(t, result.LoadErr)
	require.NoError(t, result.RemoveErr)
	require.Equal(t, result.RevokeErr != nil, isStored(t, db, record.ID))
	return result, revokeCalls.Load()
}

func newRevokeDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(testdb.DSN(t)), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.AcmeUser{}, &model.Cert{}, &model.CertAdvisoryIgnore{}, &model.CertAdvisoryNotice{}))
	model.Use(db)
	query.SetDefault(db)
	secret := settings.CryptoSettings.Secret
	settings.CryptoSettings.Secret = "revoke-test"
	t.Cleanup(func() {
		settings.CryptoSettings.Secret = secret
		model.Use(nil)
	})
	return db
}

// revokeAndRemove runs RevokeAndRemove like its caller, which reads the log.
func revokeAndRemove(t *testing.T, asked *model.Cert, options RevokeOptions) RevokeResult {
	t.Helper()
	logChan := make(chan string)
	logDone := make(chan struct{})
	go func() {
		defer close(logDone)
		for range logChan {
		}
	}()
	certLogger := NewLogger()
	defer certLogger.Close()
	result := RevokeAndRemove(context.Background(), asked, options, certLogger, logChan)
	within(t, "closing the log", func() { <-logDone })
	return result
}

func isStored(t *testing.T, db *gorm.DB, id uint64) bool {
	t.Helper()
	var count int64
	require.NoError(t, db.Model(&model.Cert{}).Where("id = ?", id).Count(&count).Error)
	return count == 1
}

func validLeafPEM(t *testing.T) []byte {
	t.Helper()
	return selfSignedLeafPEM(t, time.Now().Add(-time.Hour), time.Now().Add(time.Hour))
}

func TestRevokeCertReportsCARefusal(t *testing.T) {
	result, _ := revokeAgainstRefusingCA(t, acme.UnauthorizedErrorType, validLeafPEM(t))

	require.ErrorContains(t, result.RevokeErr, "revocation refused")
}

func TestRevokeCertTreatsAlreadyRevokedAsRevoked(t *testing.T) {
	result, revokeCalls := revokeAgainstRefusingCA(t, acme.AlreadyRevokedErrorType, validLeafPEM(t))

	require.EqualValues(t, 1, revokeCalls)
	require.NoError(t, result.RevokeErr, "a certificate the CA has already revoked needs no further revocation")
}

func TestRevokeCertSkipsExpiredCertificate(t *testing.T) {
	expired := selfSignedLeafPEM(t, time.Now().Add(-48*time.Hour), time.Now().Add(-24*time.Hour))
	result, revokeCalls := revokeAgainstRefusingCA(t, acme.UnauthorizedErrorType, expired)

	require.NoError(t, result.RevokeErr, "an expired certificate needs no revocation")
	require.Zero(t, revokeCalls, "an expired certificate should not be sent to the CA")
}

// A certificate can have no stored copy, for example when its first issuance
// failed. Revoking it is then impossible and not an internal error.
func TestRevokeCertReportsAMissingCopy(t *testing.T) {
	result, revokeCalls := revokeAgainstRefusingCA(t, acme.UnauthorizedErrorType, nil)

	require.Equal(t, ErrNoCertificateToRevoke, result.RevokeErr)
	require.Zero(t, revokeCalls)
}

// The caller reports a revocation without an error as successful, so a panic
// must reach it, and the record stays.
func TestRevokeCertReportsAPanic(t *testing.T) {
	db := newRevokeDB(t)
	record := &model.Cert{Name: "example.com", Resource: &model.CertificateResource{Certificate: validLeafPEM(t)}}
	require.NoError(t, db.Create(record).Error)
	require.NoError(t, db.Callback().Query().Before("gorm:query").Register("test:panic", func(tx *gorm.DB) {
		if tx.Statement.Table == "acme_users" {
			panic("internal detail")
		}
	}))

	result := revokeAndRemove(t, record, RevokeOptions{})
	require.Equal(t, RevokeResult{RevokeErr: ErrRevokeInterrupted}, result)
	require.True(t, isStored(t, db, record.ID))

	// The next operation is not locked out.
	lock()
	unlock()
}

// revokeWhileIssuing asks to revoke record while an issuance holds the
// certificate lock, lets finish change the record before the issuance ends, and
// returns what the revocation did afterwards.
func revokeWhileIssuing(t *testing.T, record *model.Cert, options RevokeOptions, finish func(log *Logger)) RevokeResult {
	t.Helper()
	original := runIssue
	t.Cleanup(func() { runIssue = original })
	isIssuing, isAsked := make(chan struct{}), make(chan struct{})
	runIssue = func(_ *ConfigPayload, log *Logger) error {
		close(isIssuing)
		<-isAsked
		finish(log)
		return nil
	}
	issued := make(chan error, 1)
	log := nopLogger(t)
	go func() { issued <- IssueCert(&ConfigPayload{CertID: record.ID}, log) }()
	<-isIssuing

	// The handler reads the record when the user asks.
	asked, err := query.Cert.FirstByID(record.ID)
	require.NoError(t, err)
	close(isAsked)
	result := revokeAndRemove(t, asked, options)
	require.NoError(t, <-issued)
	return result
}

func TestRevokeCertKeepsACertificateRenewedMeanwhile(t *testing.T) {
	expired := selfSignedLeafPEM(t, time.Now().Add(-48*time.Hour), time.Now().Add(-24*time.Hour))
	for name, options := range map[string]RevokeOptions{"default": {}, "delete on failure": {DeleteOnFailure: true}} {
		t.Run(name, func(t *testing.T) {
			db := newRevokeDB(t)
			confDir := withSyncConfDir(t, nil)
			record := &model.Cert{Name: "example.com", Domains: []string{"example.com"},
				Resource: &model.CertificateResource{Certificate: expired}}
			require.NoError(t, db.Create(record).Error)
			renewed := validLeafPEM(t)

			result := revokeWhileIssuing(t, record, options, func(log *Logger) {
				payload := &ConfigPayload{CertID: record.ID, ServerName: record.Domains,
					CertificateDir: filepath.Join(confDir, "ssl", "example.com"),
					Resource:       &model.CertificateResource{Certificate: renewed, PrivateKey: []byte("key")}}
				assert.NoError(t, payload.WriteFile(log))
			})

			require.Equal(t, RevokeResult{IsReplaced: true}, result)
			got, err := query.Cert.FirstByID(record.ID)
			require.NoError(t, err)
			require.Equal(t, renewed, got.Resource.Certificate)
		})
	}
}

// An issuance that waits for the certificate lock behind the revocation would
// write a certificate that no record knows.
func TestRevokeCertKeepsTheRecordOfAnIssuanceThatStartedMeanwhile(t *testing.T) {
	db := newRevokeDB(t)
	before, now := time.Now().Add(-time.Hour), time.Now()
	record := &model.Cert{Name: "example.com", Status: model.CertStatusSuccess, LastAttemptAt: &before,
		Resource: &model.CertificateResource{Certificate: validLeafPEM(t)}}
	require.NoError(t, db.Create(record).Error)

	result := revokeWhileIssuing(t, record, RevokeOptions{DeleteOnFailure: true}, func(*Logger) {
		assert.NoError(t, db.Model(&model.Cert{}).Where("id = ?", record.ID).
			Updates(map[string]any{"status": model.CertStatusPending, "last_attempt_at": now}).Error)
	})

	require.Equal(t, RevokeResult{IsReplaced: true}, result)
	require.True(t, isStored(t, db, record.ID))
}

// The CA can take long to answer, and the user may issue the certificate again
// in that time. That issuance waits for the lock and needs its record.
func TestRevokeCertKeepsTheRecordOfAnIssuanceThatStartsDuringTheRevocation(t *testing.T) {
	for name, revoked := range map[string]bool{"revoked": true, "refused": false} {
		t.Run(name, func(t *testing.T) {
			db := newRevokeDB(t)
			before := time.Now().Add(-time.Hour)
			record := &model.Cert{Name: "example.com", Filename: "example.com", Domains: []string{"example.com"},
				KeyType: certcrypto.EC256, Status: model.CertStatusSuccess, LastAttemptAt: &before,
				Resource: &model.CertificateResource{Certificate: validLeafPEM(t)}}
			caURL := newFakeCA(t, map[string]http.HandlerFunc{"/revoke": func(w http.ResponseWriter, _ *http.Request) {
				draft, err := PersistCertDraft("example.com", issueTestPayload())
				if assert.NoError(t, err) {
					assert.Equal(t, record.ID, draft.ID)
				}
				if !revoked {
					writeACMEProblem(w, http.StatusForbidden, "unauthorized", "revocation refused")
				}
			}})
			key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
			require.NoError(t, err)
			user := &model.AcmeUser{Name: "test", CADir: caURL + "/directory", Key: model.PrivateKey{X: key.X, Y: key.Y, D: key.D},
				Registration: model.AcmeRegistration{URI: caURL + "/account/1"}}
			require.NoError(t, db.Create(user).Error)
			record.ACMEUserID = user.ID
			require.NoError(t, db.Create(record).Error)

			result := revokeAndRemove(t, record, RevokeOptions{DeleteOnFailure: true})
			require.True(t, result.IsReissued)
			require.Equal(t, revoked, result.RevokeErr == nil)
			require.True(t, isStored(t, db, record.ID))
		})
	}
}

// A renewal can wait for the lock behind a revocation or a manual issuance. It
// must not order a certificate that nobody needs any more.
func TestAutoCertOrdersNothingWhenTheRecordChangedMeanwhile(t *testing.T) {
	for name, change := range map[string]func(pt *panicTest, record *model.Cert) error{
		"deleted": func(_ *panicTest, record *model.Cert) error { return record.Remove() },
		"issued again": func(pt *panicTest, record *model.Cert) error {
			return pt.db.Model(&model.Cert{}).Where("id = ?", record.ID).Update("fingerprint", "new").Error
		},
		"holds another certificate": func(pt *panicTest, record *model.Cert) error {
			return pt.db.Model(&model.Cert{}).Where("id = ?", record.ID).Select("resource").
				Updates(&model.Cert{Resource: &model.CertificateResource{Certificate: []byte("new")}}).Error
		},
	} {
		t.Run(name, func(t *testing.T) {
			pt := newPanicTest(t)
			pt.issues(t, 0)
			record := pt.due(t, "example.com", 90*day)
			loaded := pt.record(t, record.ID)
			require.NoError(t, change(pt, record))

			autoCert(loaded)
			assert.Zero(t, pt.orders)
			assert.Empty(t, pt.eventTypes())
			assert.Zero(t, pt.notifications(t, "Renew Certificate Success"))
			assert.Zero(t, pt.notifications(t, "Renew Certificate Error"))
		})
	}
}

// A manual issuance that waits behind the renewal may still fail, so it does not
// replace the renewal.
func TestAutoCertRenewsWhileAnIssuanceWaits(t *testing.T) {
	pt := newPanicTest(t)
	pt.issues(t, 0)
	record := pt.due(t, "example.com", 90*day)
	loaded := pt.record(t, record.ID)
	_, err := PersistCertDraft("example.com", issueTestPayload())
	require.NoError(t, err)

	autoCert(loaded)
	assert.Equal(t, 1, pt.orders)
}

// Another operation on the certificate must not start before the record is gone.
func TestRevokeCertHoldsTheLockUntilTheRecordIsGone(t *testing.T) {
	db := newRevokeDB(t)
	expired := selfSignedLeafPEM(t, time.Now().Add(-48*time.Hour), time.Now().Add(-24*time.Hour))
	record := &model.Cert{Name: "example.com", Resource: &model.CertificateResource{Certificate: expired}}
	require.NoError(t, db.Create(record).Error)
	deletions := 0
	require.NoError(t, db.Callback().Delete().After("gorm:delete").Register("test:lock", func(tx *gorm.DB) {
		if tx.Statement.Table != "certs" {
			return
		}
		deletions++
		if mutex.TryLock() {
			mutex.Unlock()
			t.Error("the certificate lock is free while the record is deleted")
		}
	}))

	require.Equal(t, RevokeResult{}, revokeAndRemove(t, record, RevokeOptions{}))
	require.Equal(t, 1, deletions)
}

// A failed attempt leaves the certificate as the user saw it, and so does the
// record of an issuance that a restart of Nginx UI cut off.
func TestRevokeCertRemovesACertificateThatWasNotReplaced(t *testing.T) {
	expired := selfSignedLeafPEM(t, time.Now().Add(-48*time.Hour), time.Now().Add(-24*time.Hour))
	attempt := time.Now().Add(-time.Hour)
	for name, tc := range map[string]struct {
		status  string
		updates map[string]any
	}{
		"failed renewal":   {model.CertStatusSuccess, map[string]any{"last_auto_renew_at": time.Now(), "last_auto_renew_error": "unauthorized"}},
		"failed issuance":  {model.CertStatusSuccess, map[string]any{"status": model.CertStatusFailure, "last_attempt_at": time.Now()}},
		"orphaned pending": {model.CertStatusPending, map[string]any{"log": "log"}},
	} {
		t.Run(name, func(t *testing.T) {
			db := newRevokeDB(t)
			record := &model.Cert{Name: "example.com", Status: tc.status, LastAttemptAt: &attempt,
				Resource: &model.CertificateResource{Certificate: expired}}
			require.NoError(t, db.Create(record).Error)

			result := revokeWhileIssuing(t, record, RevokeOptions{}, func(*Logger) {
				assert.NoError(t, db.Model(&model.Cert{}).Where("id = ?", record.ID).Updates(tc.updates).Error)
			})

			require.Equal(t, RevokeResult{}, result)
			require.False(t, isStored(t, db, record.ID))
		})
	}
}

func TestRevokeCertReportsARecordDeletedMeanwhile(t *testing.T) {
	db := newRevokeDB(t)
	record := &model.Cert{Name: "example.com", Resource: &model.CertificateResource{Certificate: validLeafPEM(t)}}
	require.NoError(t, db.Create(record).Error)

	result := revokeWhileIssuing(t, record, RevokeOptions{DeleteOnFailure: true}, func(*Logger) {
		assert.NoError(t, record.Remove())
	})

	require.ErrorIs(t, result.LoadErr, gorm.ErrRecordNotFound)
	require.NoError(t, result.RevokeErr)
}
