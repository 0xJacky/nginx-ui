package certificate

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/cert"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// revokeCertStatuses runs the revoke WebSocket handler for record with the
// given query string and returns the status of every message it sent.
func revokeCertStatuses(t *testing.T, record *model.Cert, rawQuery string) []string {
	t.Helper()

	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/certs/:id/revoke", RevokeCert)
	srv := httptest.NewServer(router)
	t.Cleanup(srv.Close)

	header := http.Header{}
	header.Set("Origin", srv.URL)
	url := "ws" + strings.TrimPrefix(srv.URL, "http") + "/certs/" + strconv.FormatUint(record.ID, 10) + "/revoke"
	if rawQuery != "" {
		url += "?" + rawQuery
	}
	conn, _, err := websocket.DefaultDialer.Dial(url, header)
	require.NoError(t, err)
	defer conn.Close()

	var statuses []string
	for {
		_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
		_, data, err := conn.ReadMessage()
		if err != nil {
			break
		}
		var msg struct {
			Status string `json:"status"`
		}
		if json.Unmarshal(data, &msg) == nil && msg.Status != "" {
			statuses = append(statuses, msg.Status)
		}
	}

	return statuses
}

// createUnrevokableCert stores a certificate whose ACME account does not
// exist, so the revocation fails before reaching a CA.
func createUnrevokableCert(t *testing.T) (*gorm.DB, *model.Cert) {
	t.Helper()

	db := setupCertTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.AcmeUser{}))
	query.SetDefault(db)

	record := &model.Cert{
		Name: "example.com", Domains: []string{"example.com"}, ACMEUserID: 42,
		Resource: &model.CertificateResource{Certificate: []byte("certificate")},
	}
	require.NoError(t, db.Create(record).Error)

	return db, record
}

func certRecordCount(t *testing.T, db *gorm.DB, record *model.Cert) int64 {
	t.Helper()

	var count int64
	require.NoError(t, db.Model(&model.Cert{}).Where("id = ?", record.ID).Count(&count).Error)
	return count
}

func TestRevokeCertKeepsRecordWhenRevocationFails(t *testing.T) {
	db, record := createUnrevokableCert(t)

	statuses := revokeCertStatuses(t, record, "")

	assert.Contains(t, statuses, Error)
	assert.NotContains(t, statuses, Success, "a failed revocation must not be reported as successful")
	assert.Equal(t, int64(1), certRecordCount(t, db, record), "the certificate record must survive a failed revocation")
}

func TestRevokeCertDeletesRecordOnFailureWhenRequested(t *testing.T) {
	db, record := createUnrevokableCert(t)

	statuses := revokeCertStatuses(t, record, "delete_on_failure=true")

	assert.Equal(t, []string{Warning}, statuses, "a deletion after a failed revocation must be reported once, as a warning")
	assert.Equal(t, int64(0), certRecordCount(t, db, record), "the record must be deleted when requested despite the failed revocation")
}

// A revocation that panics leaves the certificate valid. The certificate is one
// issued for a node, because only those lose their files with the record.
func TestRevokeCertReportsAPanicAsAFailure(t *testing.T) {
	for name, tc := range map[string]struct {
		rawQuery string
		status   string
		isKept   bool
	}{
		"keep on failure":   {"", Error, true},
		"delete on failure": {"delete_on_failure=true", Warning, false},
	} {
		t.Run(name, func(t *testing.T) {
			db, record := createUnrevokableCert(t)
			files := makeDelegated(t, db, record)
			// The revocation itself panics while it looks for the ACME account.
			require.NoError(t, db.Callback().Query().Before("gorm:query").Register("test:panic", func(tx *gorm.DB) {
				if tx.Statement.Table == "acme_users" {
					panic("internal detail")
				}
			}))

			statuses := revokeCertStatuses(t, record, tc.rawQuery)

			require.NotEmpty(t, statuses)
			assert.Equal(t, tc.status, statuses[len(statuses)-1])
			assert.NotContains(t, statuses, Success, "a panic must not be reported as a revocation")
			assert.Equal(t, tc.isKept, certRecordCount(t, db, record) == 1, "the certificate record")
			for _, file := range files {
				_, err := os.Stat(file)
				assert.Equal(t, tc.isKept, err == nil, "the file %s", filepath.Base(file))
			}
		})
	}
}

// A client that is gone does not turn a failure into a success.
func TestRevokeCertKeepsTheRecordOfAFailureWithoutAClient(t *testing.T) {
	db, record := createUnrevokableCert(t)
	original := revokeCert
	t.Cleanup(func() { revokeCert = original })
	started, isClientGone := make(chan struct{}), make(chan struct{})
	revokeCert = func(ctx context.Context, asked *model.Cert, options cert.RevokeOptions, log *cert.Logger,
		logChan chan<- string) cert.RevokeResult {
		close(started)
		<-isClientGone
		return original(ctx, asked, options, log, logChan)
	}

	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/certs/:id/revoke", RevokeCert)
	handled := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(handled)
		router.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	conn, _, err := websocket.DefaultDialer.Dial(
		"ws"+strings.TrimPrefix(srv.URL, "http")+"/certs/"+strconv.FormatUint(record.ID, 10)+"/revoke",
		http.Header{"Origin": []string{srv.URL}})
	require.NoError(t, err)
	<-started
	require.NoError(t, conn.Close())
	close(isClientGone)

	select {
	case <-handled:
	case <-time.After(30 * time.Second):
		t.Fatal("the handler does not end")
	}
	assert.Equal(t, int64(1), certRecordCount(t, db, record))
}

// whileWaiting runs change after the handler has read the record and before the
// revocation gets its turn.
func whileWaiting(t *testing.T, change func()) {
	t.Helper()
	original := revokeCert
	t.Cleanup(func() { revokeCert = original })
	revokeCert = func(ctx context.Context, asked *model.Cert, options cert.RevokeOptions, log *cert.Logger,
		logChan chan<- string) cert.RevokeResult {
		change()
		return original(ctx, asked, options, log, logChan)
	}
}

// The certificate is one issued for a node, because only those lose their files
// with the record.
func TestRevokeCertKeepsACertificateRenewedMeanwhile(t *testing.T) {
	for _, rawQuery := range []string{"", "delete_on_failure=true"} {
		t.Run(rawQuery, func(t *testing.T) {
			db, record := createUnrevokableCert(t)
			// An expired certificate would be removed without a CA.
			record.Resource = &model.CertificateResource{Certificate: expiredCertificatePEM(t)}
			files := makeDelegated(t, db, record)
			whileWaiting(t, func() {
				assert.NoError(t, db.Model(&model.Cert{}).Where("id = ?", record.ID).Select("resource", "fingerprint").
					Updates(&model.Cert{Fingerprint: "new", Resource: &model.CertificateResource{Certificate: []byte("new")}}).Error)
			})

			statuses := revokeCertStatuses(t, record, rawQuery)

			assert.Equal(t, []string{Error}, statuses)
			var got model.Cert
			require.NoError(t, db.First(&got, record.ID).Error, "the record of the new certificate")
			assert.Equal(t, []byte("new"), got.Resource.Certificate)
			for _, file := range files {
				assert.FileExists(t, file)
			}
		})
	}
}

func TestRevokeCertReportsAnIssuanceThatStartedDuringTheRevocation(t *testing.T) {
	original := revokeCert
	t.Cleanup(func() { revokeCert = original })
	for status, revokeErr := range map[string]error{Warning: nil, Error: errors.New("refused")} {
		t.Run(status, func(t *testing.T) {
			_, record := createUnrevokableCert(t)
			revokeCert = func(_ context.Context, _ *model.Cert, _ cert.RevokeOptions, _ *cert.Logger,
				logChan chan<- string) cert.RevokeResult {
				close(logChan)
				return cert.RevokeResult{IsReissued: true, RevokeErr: revokeErr}
			}
			assert.Equal(t, []string{status}, revokeCertStatuses(t, record, "delete_on_failure=true"))
		})
	}
}

func TestRevokeCertReportsARecordDeletedMeanwhile(t *testing.T) {
	_, record := createUnrevokableCert(t)
	whileWaiting(t, func() { assert.NoError(t, record.Remove()) })

	assert.Equal(t, []string{Error}, revokeCertStatuses(t, record, "delete_on_failure=true"))
}

// makeDelegated turns record into a certificate issued for a node and returns
// the files this instance keeps of it.
func makeDelegated(t *testing.T, db *gorm.DB, record *model.Cert) []string {
	t.Helper()
	originalConfigDir := settings.NginxSettings.ConfigDir
	settings.NginxSettings.ConfigDir = t.TempDir()
	t.Cleanup(func() { settings.NginxSettings.ConfigDir = originalConfigDir })

	dir := cert.DelegatedCertificateDir(1, record.Domains, record.KeyType)
	require.NoError(t, os.MkdirAll(dir, 0o755))
	record.DelegatedNodeID = 1
	record.SSLCertificatePath = filepath.Join(dir, "fullchain.cer")
	record.SSLCertificateKeyPath = filepath.Join(dir, "private.key")
	require.NoError(t, db.Save(record).Error)
	files := []string{record.SSLCertificatePath, record.SSLCertificateKeyPath}
	for _, file := range files {
		require.NoError(t, os.WriteFile(file, []byte("content"), 0o600))
	}
	return files
}

// Nobody trusts an expired certificate, so it is removed without a CA.
func TestRevokeCertRemovesAnExpiredCertificate(t *testing.T) {
	db, record := createUnrevokableCert(t)
	record.Resource = &model.CertificateResource{Certificate: expiredCertificatePEM(t)}
	require.NoError(t, db.Save(record).Error)

	statuses := revokeCertStatuses(t, record, "")

	require.NotEmpty(t, statuses)
	assert.Equal(t, Success, statuses[len(statuses)-1])
	assert.Zero(t, certRecordCount(t, db, record))
}

func expiredCertificatePEM(t *testing.T) []byte {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		DNSNames:     []string{"example.com"},
		NotBefore:    time.Now().Add(-48 * time.Hour),
		NotAfter:     time.Now().Add(-24 * time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, key.Public(), key)
	require.NoError(t, err)
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}
