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
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/cert"
	"github.com/0xJacky/Nginx-UI/internal/cert/dns"
	"github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/internal/site"
	"github.com/0xJacky/Nginx-UI/internal/testdb"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/go-acme/lego/v5/certcrypto"
	mcpgo "github.com/mark3labs/mcp-go/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

const (
	testCredentialSecret = "dns-token-must-stay-secret"
	testKeyMarker        = "resource-key-must-stay-secret"
)

func setupCertificates(t *testing.T) string {
	t.Helper()
	confDir := t.TempDir()
	previousDir, previousSecret, previousDemo := settings.NginxSettings.ConfigDir, settings.CryptoSettings.Secret, settings.NodeSettings.Demo
	settings.NginxSettings.ConfigDir = confDir
	settings.CryptoSettings.Secret = "mcp-certificate-test"

	db, err := gorm.Open(sqlite.Open(testdb.DSN(t)), &gorm.Config{})
	require.NoError(t, err)
	// The shared in-memory database locks a table while another connection reads
	// it, which a background issuance would run into.
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(&model.Cert{}, &model.DnsCredential{}, &model.AcmeUser{}, &model.Node{}, &model.Notification{}, &model.ExternalNotify{}))
	model.Use(db)
	query.SetDefault(db)

	previousWait, previousIssue := issueWait, issueCertificate
	t.Cleanup(func() {
		// An issuance that outlived its call still uses the seams.
		issuing.Lock()
		issueWait, issueCertificate = previousWait, previousIssue
		issuing.Unlock()
		settings.NginxSettings.ConfigDir, settings.CryptoSettings.Secret, settings.NodeSettings.Demo = previousDir, previousSecret, previousDemo
		model.Use(nil)
	})
	return confDir
}

// storeCertificate creates a record with files that expire in the given number
// of days.
func storeCertificate(t *testing.T, confDir, name string, days int) *model.Cert {
	t.Helper()
	certPEM, keyPEM, err := cert.GenerateSelfSigned(cert.SelfSignedOptions{
		DNSNames: []string{name}, KeyType: certcrypto.EC384, ValidityDays: days,
	})
	require.NoError(t, err)
	dir := filepath.Join(confDir, "ssl", name)
	require.NoError(t, os.MkdirAll(dir, 0o755))
	certPath, keyPath := filepath.Join(dir, "fullchain.cer"), filepath.Join(dir, "private.key")
	require.NoError(t, os.WriteFile(certPath, certPEM, 0o644))
	require.NoError(t, os.WriteFile(keyPath, keyPEM, 0o600))

	record := &model.Cert{
		Name: name, Filename: name, Domains: []string{name}, KeyType: certcrypto.EC384,
		ChallengeMethod: cert.HTTP01, AutoCert: model.AutoCertEnabled, Status: model.CertStatusSuccess,
		SSLCertificatePath: certPath, SSLCertificateKeyPath: keyPath,
		Resource: &model.CertificateResource{PrivateKey: []byte(testKeyMarker)},
		Log:      "issuance log",
	}
	require.NoError(t, model.UseDB().Create(record).Error)
	return record
}

func call(t *testing.T, handler func(context.Context, mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error), args map[string]any) (string, error) {
	t.Helper()
	result, err := handler(context.Background(), mcpgo.CallToolRequest{Params: mcpgo.CallToolParams{Arguments: args}})
	if err != nil {
		return "", err
	}
	require.Len(t, result.Content, 1)
	text, ok := result.Content[0].(mcpgo.TextContent)
	require.True(t, ok)
	return text.Text, nil
}

func decodeView(t *testing.T, content string) certificateView {
	t.Helper()
	var view certificateView
	require.NoError(t, json.Unmarshal([]byte(content), &view))
	return view
}

// fakeIssue replaces the ACME order and keeps the bookkeeping of the record.
func fakeIssue(t *testing.T, run func() error) *int {
	t.Helper()
	calls := 0
	issueCertificate = func(_ context.Context, name string, payload *cert.ConfigPayload, _ *cert.Logger) (*model.Cert, error) {
		calls++
		record, err := cert.PersistCertDraft(name, payload)
		if err != nil {
			return nil, err
		}
		if err = run(); err != nil {
			cert.MarkCertFailure(record.ID, cert.ShortError(err))
			return record, err
		}
		cert.MarkCertSuccess(record.ID, payload.GetCertificatePath(), payload.GetCertificateKeyPath(), nil, "")
		return record, nil
	}
	return &calls
}

func TestCertificateToolsNeverReturnSecrets(t *testing.T) {
	confDir := setupCertificates(t)
	require.NoError(t, model.UseDB().Create(&model.DnsCredential{
		Name: "zone", Provider: "Cloudflare",
		Config: &dns.Config{Configuration: &dns.Configuration{Credentials: map[string]string{"TOKEN": testCredentialSecret}}},
	}).Error)
	record := storeCertificate(t, confDir, "example.com", 365)
	keyPEM, err := os.ReadFile(record.SSLCertificateKeyPath)
	require.NoError(t, err)

	list, err := call(t, handleCertificateList, nil)
	require.NoError(t, err)
	single, err := call(t, handleCertificateGet, map[string]any{"id": float64(record.ID)})
	require.NoError(t, err)
	_, missingCredential := call(t, handleCertificateIssue, map[string]any{"domains": []any{"*.example.com"}, "challenge_method": "dns01"})
	require.Error(t, missingCredential)
	assert.Contains(t, missingCredential.Error(), "1 (zone, Cloudflare)")

	for _, output := range []string{list, single, missingCredential.Error()} {
		assert.NotContains(t, output, "PRIVATE KEY")
		assert.NotContains(t, output, testKeyMarker)
		assert.NotContains(t, output, testCredentialSecret)
		assert.NotContains(t, output, string(keyPEM))
	}
	view := decodeView(t, single)
	assert.Equal(t, cert.StateValid, view.State)
	assert.Equal(t, record.SSLCertificateKeyPath, view.CertificateKeyPath)
	assert.InDelta(t, 364, *view.DaysLeft, 1)
}

// The last error can quote the address of the CA.
func TestCertificateToolsHideURLCredentialsFromReadOnlyClients(t *testing.T) {
	setupCertificates(t)
	record := &model.Cert{Name: "failed.example.com", Status: model.CertStatusFailure,
		LastError: "get directory at 'https://u:MARK@ca.example/dir': EOF"}
	require.NoError(t, model.UseDB().Create(record).Error)
	request := mcpgo.CallToolRequest{Params: mcpgo.CallToolParams{Arguments: map[string]any{"id": float64(record.ID)}}}

	for _, handler := range []func(context.Context, mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error){handleCertificateList, handleCertificateGet} {
		for ctx, hidden := range map[context.Context]bool{
			context.Background(): false,
			mcp.WithReadOnlyServiceToken(context.Background()): true,
		} {
			result, err := handler(ctx, request)
			require.NoError(t, err)
			text := result.Content[0].(mcpgo.TextContent).Text
			assert.Contains(t, text, "ca.example")
			assert.Equal(t, !hidden, strings.Contains(text, "MARK"))
		}
	}
}

func TestCertificateListFiltersByDomain(t *testing.T) {
	confDir := setupCertificates(t)
	storeCertificate(t, confDir, "one.example.com", 90)
	storeCertificate(t, confDir, "two.example.org", 90)

	content, err := call(t, handleCertificateList, map[string]any{"filter_by_domain": "EXAMPLE.org"})
	require.NoError(t, err)
	var list struct {
		Certificates []certificateView `json:"certificates"`
	}
	require.NoError(t, json.Unmarshal([]byte(content), &list))
	require.Len(t, list.Certificates, 1)
	assert.Equal(t, "two.example.org", list.Certificates[0].Name)
}

func TestCertificateGetReportsUnknownID(t *testing.T) {
	setupCertificates(t)
	_, err := call(t, handleCertificateGet, map[string]any{"id": float64(9)})
	assert.ErrorIs(t, err, errCertificateNotFound)
}

func TestCertificateIssueReturnsTheOutcome(t *testing.T) {
	setupCertificates(t)
	fakeIssue(t, func() error { return errors.New("acme: the challenge returned 404") })

	content, err := call(t, handleCertificateIssue, map[string]any{"domains": []any{"example.com", "www.example.com"}, "name": "example"})
	require.NoError(t, err)
	view := decodeView(t, content)
	assert.Equal(t, cert.StateFailed, view.State)
	assert.Contains(t, view.LastError, "404")
	assert.Equal(t, "example", view.Name)
	assert.Equal(t, []string{"example.com", "www.example.com"}, view.Domains)
	assert.Equal(t, "EC384", view.KeyType)
	assert.Equal(t, cert.HTTP01, view.ChallengeMethod)

	// A failed attempt left no usable certificate, so a retry needs no flag.
	calls := fakeIssue(t, func() error { return nil })
	_, err = call(t, handleCertificateIssue, map[string]any{"domains": []any{"example.com"}, "name": "example"})
	require.NoError(t, err)
	assert.Equal(t, 1, *calls)
}

func TestCertificateIssueDoesNotBlock(t *testing.T) {
	setupCertificates(t)
	issueWait = 50 * time.Millisecond
	finish := make(chan struct{})
	calls := fakeIssue(t, func() error { <-finish; return nil })

	content, err := call(t, handleCertificateIssue, map[string]any{"domains": []any{"example.com"}})
	require.NoError(t, err)
	view := decodeView(t, content)
	assert.Equal(t, cert.StateIssuing, view.State)
	require.NotZero(t, view.ID)

	_, err = call(t, handleCertificateIssue, map[string]any{"domains": []any{"example.org"}})
	assert.ErrorIs(t, err, errIssueRunning, "orders do not queue up")

	close(finish)
	require.Eventually(t, func() bool {
		content, err = call(t, handleCertificateGet, map[string]any{"id": float64(view.ID)})
		return err == nil && decodeView(t, content).State != cert.StateIssuing
	}, 5*time.Second, 10*time.Millisecond)
	assert.Equal(t, 1, *calls)
}

func TestCertificateIssueKeepsUsableCertificate(t *testing.T) {
	confDir := setupCertificates(t)
	storeCertificate(t, confDir, "example.com", 365)
	calls := fakeIssue(t, func() error { return nil })

	args := map[string]any{"domains": []any{"example.com", "other.example.com"}, "name": "example.com"}
	_, err := call(t, handleCertificateIssue, args)
	require.ErrorContains(t, err, "replace_existing")
	assert.Zero(t, *calls)

	args["replace_existing"] = true
	_, err = call(t, handleCertificateIssue, args)
	require.NoError(t, err)
	assert.Equal(t, 1, *calls)
}

func TestCertificateIssueRejectsInvalidRequests(t *testing.T) {
	setupCertificates(t)
	calls := fakeIssue(t, func() error { return nil })

	for name, args := range map[string]map[string]any{
		"no domains":            {},
		"blank domains":         {"domains": []any{" "}},
		"path in a domain":      {"domains": []any{"../example.com"}},
		"wildcard over http01":  {"domains": []any{"*.example.com"}},
		"path as a name":        {"domains": []any{"example.com"}, "name": "../nginx.conf"},
		"unknown method":        {"domains": []any{"example.com"}, "challenge_method": "tls-alpn"},
		"unknown key type":      {"domains": []any{"example.com"}, "key_type": "DSA"},
		"dns01, no credential":  {"domains": []any{"example.com"}, "challenge_method": "dns01"},
		"dns01, unknown one":    {"domains": []any{"example.com"}, "challenge_method": "dns01", "dns_credential_id": float64(7)},
		"IP address over dns01": {"domains": []any{"203.0.113.1"}, "challenge_method": "dns01"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := call(t, handleCertificateIssue, args)
			assert.Error(t, err)
		})
	}
	settings.NodeSettings.Demo = true
	_, err := call(t, handleCertificateIssue, map[string]any{"domains": []any{"example.com"}})
	assert.ErrorIs(t, err, errIssueInDemo)
	assert.Zero(t, *calls)
}

func TestCertificateIssueUsesTheSharedIssuingCode(t *testing.T) {
	setupCertificates(t)
	_, err := site.IssueCertificate(context.Background(), "example.com", &cert.ConfigPayload{ServerName: []string{"_"}}, nil)
	require.Error(t, err)
	_, toolErr := call(t, handleCertificateIssue, map[string]any{"domains": []any{"_"}})
	require.Error(t, toolErr)
	assert.Equal(t, err.Error(), toolErr.Error())
}

func TestCertificateIssueKeepsCertificateOfAnotherName(t *testing.T) {
	confDir := setupCertificates(t)
	record := storeCertificate(t, confDir, "first", 365)
	require.NoError(t, model.UseDB().Model(record).Select("domains").
		Updates(&model.Cert{Domains: []string{"Example.com", "www.example.com"}}).Error)
	calls := fakeIssue(t, func() error { return nil })

	args := map[string]any{"domains": []any{"WWW.example.com", "example.com"}, "name": "second"}
	_, err := call(t, handleCertificateIssue, args)
	require.ErrorContains(t, err, "replace_existing")
	assert.ErrorContains(t, err, `certificate 1 with the name "first"`)
	assert.Zero(t, *calls)

	// Other domains or another key type are another certificate.
	_, err = call(t, handleCertificateIssue, map[string]any{"domains": []any{"example.com"}, "name": "subset"})
	require.NoError(t, err)
	_, err = call(t, handleCertificateIssue, map[string]any{"domains": args["domains"], "name": "rsa", "key_type": "RSA2048"})
	require.NoError(t, err)
	assert.Equal(t, 2, *calls)

	args["replace_existing"] = true
	_, err = call(t, handleCertificateIssue, args)
	require.NoError(t, err)
	assert.Equal(t, 3, *calls)
}

func TestCertificateIssueComparesDomainsOfTheFile(t *testing.T) {
	confDir := setupCertificates(t)
	record := storeCertificate(t, confDir, "example.com", 365)
	// The record of an imported certificate names only one of its domains.
	certPEM, _, err := cert.GenerateSelfSigned(cert.SelfSignedOptions{
		DNSNames: []string{"example.com", "www.example.com"}, KeyType: certcrypto.EC384, ValidityDays: 365,
	})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(record.SSLCertificatePath, certPEM, 0o644))
	calls := fakeIssue(t, func() error { return nil })

	_, err = call(t, handleCertificateIssue, map[string]any{"domains": []any{"www.example.com", "example.com"}, "name": "second"})
	require.ErrorContains(t, err, "certificate 1")
	assert.Zero(t, *calls)
}

func TestCertificateIssueKeepsFilesOfAnotherName(t *testing.T) {
	for name, stored := range map[string]func(dir string) *model.Cert{
		"issued": func(dir string) *model.Cert {
			return &model.Cert{
				Name: "first", Filename: "first", Domains: []string{"old.example.com"}, KeyType: certcrypto.EC384,
				SSLCertificatePath:    filepath.Join(dir, "fullchain.cer"),
				SSLCertificateKeyPath: filepath.Join(dir, "private.key"),
			}
		},
		// Both lists derive the same directory name.
		"not issued yet": func(string) *model.Cert {
			return &model.Cert{Name: "first", Filename: "first", Domains: []string{"a.example_b.example"}, KeyType: certcrypto.EC384}
		},
	} {
		t.Run(name, func(t *testing.T) {
			confDir := setupCertificates(t)
			require.NoError(t, model.UseDB().Create(stored(filepath.Join(confDir, "ssl", "a.example_b.example_EC384"))).Error)
			calls := fakeIssue(t, func() error { return nil })

			args := map[string]any{"domains": []any{"a.example", "b.example"}, "name": "second"}
			_, err := call(t, handleCertificateIssue, args)
			require.ErrorContains(t, err, "replace_existing")
			assert.ErrorContains(t, err, `certificate 1 with the name "first"`)
			assert.Zero(t, *calls)

			args["replace_existing"] = true
			_, err = call(t, handleCertificateIssue, args)
			require.NoError(t, err)
			assert.Equal(t, 1, *calls)
		})
	}
}

func TestCertificateIssueWaitsForCertificateOfAnotherName(t *testing.T) {
	setupCertificates(t)
	require.NoError(t, model.UseDB().Create(&model.Cert{
		Name: "first", Filename: "first", Domains: []string{"example.com"}, KeyType: certcrypto.EC384, Status: model.CertStatusPending,
	}).Error)
	calls := fakeIssue(t, func() error { return nil })

	_, err := call(t, handleCertificateIssue, map[string]any{"domains": []any{"example.com"}, "name": "second", "replace_existing": true})
	assert.ErrorIs(t, err, errIssueRunning)
	assert.ErrorContains(t, err, `certificate 1 with the name "first"`)
	assert.Zero(t, *calls)
}

func TestCertificateIssueIgnoresUnreadableKeyOfAnotherCertificate(t *testing.T) {
	confDir := setupCertificates(t)
	record := storeCertificate(t, confDir, "other.example.com", 365)
	require.NoError(t, model.UseDB().Exec("UPDATE certs SET resource = ? WHERE id = ?", "not decryptable", record.ID).Error)
	_, err := query.Cert.Find()
	require.Error(t, err)
	calls := fakeIssue(t, func() error { return nil })

	_, err = call(t, handleCertificateIssue, map[string]any{"domains": []any{"example.com"}})
	require.NoError(t, err)
	assert.Equal(t, 1, *calls)
}

func TestCertificateIssueRenewsExpiringCertificate(t *testing.T) {
	confDir := setupCertificates(t)
	record := storeCertificate(t, confDir, "example.com", 90)
	key, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	require.NoError(t, err)
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1), DNSNames: []string{"example.com"},
		NotBefore: time.Now().AddDate(0, 0, -85), NotAfter: time.Now().AddDate(0, 0, 5),
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, key.Public(), key)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(record.SSLCertificatePath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o644))
	storeCertificate(t, confDir, "other.example.com", 365)
	calls := fakeIssue(t, func() error { return nil })

	_, err = call(t, handleCertificateIssue, map[string]any{"domains": []any{"EXAMPLE.com"}, "name": "example.com"})
	require.NoError(t, err)
	assert.Equal(t, 1, *calls)
}

func TestCertificateIssueChecksTheACMEAccount(t *testing.T) {
	setupCertificates(t)
	calls := fakeIssue(t, func() error { return nil })
	args := map[string]any{"domains": []any{"example.com"}, "acme_user_id": float64(9999)}

	_, err := call(t, handleCertificateIssue, args)
	require.ErrorContains(t, err, "ACME account 9999 does not exist, and none is stored")

	user := &model.AcmeUser{Name: "staging", Email: "admin@example.com"}
	require.NoError(t, model.UseDB().Create(user).Error)
	deleted := &model.AcmeUser{Name: "deleted"}
	require.NoError(t, model.UseDB().Create(deleted).Error)
	require.NoError(t, model.UseDB().Delete(deleted).Error)

	for _, id := range []any{float64(9999), float64(deleted.ID)} {
		args["acme_user_id"] = id
		_, err = call(t, handleCertificateIssue, args)
		require.ErrorContains(t, err, "one of: 1 (staging)")
		assert.NotContains(t, err.Error(), user.Email)
	}
	for _, id := range []any{float64(-1), 1.5, 1e30, "staging"} {
		args["acme_user_id"] = id
		_, err = call(t, handleCertificateIssue, args)
		require.ErrorContains(t, err, "must be the id of an ACME account", "%v", id)
	}
	assert.Zero(t, *calls)

	// The default account needs no id, and 0 stands for it.
	for i, id := range []any{float64(user.ID), nil, float64(0)} {
		args["acme_user_id"] = id
		args["replace_existing"] = true
		_, err = call(t, handleCertificateIssue, args)
		require.NoError(t, err)
		assert.Equal(t, i+1, *calls)
		var record model.Cert
		require.NoError(t, model.UseDB().First(&record).Error)
		assert.EqualValues(t, map[bool]uint64{true: user.ID, false: 0}[i == 0], record.ACMEUserID)
	}
}

func TestCertificateIssueSurvivesPanic(t *testing.T) {
	setupCertificates(t)
	fakeIssue(t, func() error { panic("internal detail") })

	_, err := call(t, handleCertificateIssue, map[string]any{"domains": []any{"example.com"}})
	require.ErrorIs(t, err, cert.ErrIssueInterrupted)
	assert.NotContains(t, err.Error(), "internal detail")
	content, err := call(t, handleCertificateGet, map[string]any{"id": float64(1)})
	require.NoError(t, err)
	view := decodeView(t, content)
	assert.Equal(t, cert.StateFailed, view.State)
	assert.Equal(t, cert.ErrIssueInterrupted.Error(), view.LastError)

	// The next issuance is not locked out.
	calls := fakeIssue(t, func() error { return nil })
	_, err = call(t, handleCertificateIssue, map[string]any{"domains": []any{"example.com"}})
	require.NoError(t, err)
	assert.Equal(t, 1, *calls)
}

// The issuing code returns a panic of the order as an error and has recorded it.
func TestCertificateIssueReportsPanicOfTheOrder(t *testing.T) {
	for _, interrupted := range []error{cert.ErrIssueInterrupted, cert.ErrIssueInterruptedAfterWrite} {
		setupCertificates(t)
		fakeIssue(t, func() error { return interrupted })

		_, err := call(t, handleCertificateIssue, map[string]any{"domains": []any{"example.com"}})
		require.ErrorIs(t, err, interrupted)
		content, err := call(t, handleCertificateGet, map[string]any{"id": float64(1)})
		require.NoError(t, err)
		view := decodeView(t, content)
		assert.Equal(t, cert.StateFailed, view.State)
		assert.Equal(t, interrupted.Error(), view.LastError)
	}
}

// The real order panics before it contacts the CA.
func TestCertificateIssueRecordsPanicOfTheOrder(t *testing.T) {
	setupCertificates(t)
	users := query.AcmeUser
	query.AcmeUser = nil
	t.Cleanup(func() { query.AcmeUser = users })
	issueCertificate = func(ctx context.Context, _ string, payload *cert.ConfigPayload, log *cert.Logger) (*model.Cert, error) {
		payload.ConfigName, payload.ACMEUserID = "", 1
		return site.IssueCertificate(ctx, "example.com", payload, log)
	}

	_, err := call(t, handleCertificateIssue, map[string]any{"domains": []any{"example.com"}})
	require.ErrorIs(t, err, cert.ErrIssueInterrupted)
	content, err := call(t, handleCertificateGet, map[string]any{"id": float64(1)})
	require.NoError(t, err)
	assert.Equal(t, cert.StateFailed, decodeView(t, content).State)
}

func TestCertificateIssueSurvivesPanicInTheBackground(t *testing.T) {
	setupCertificates(t)
	issueWait = 50 * time.Millisecond
	finish := make(chan struct{})
	fakeIssue(t, func() error { <-finish; panic("internal detail") })

	content, err := call(t, handleCertificateIssue, map[string]any{"domains": []any{"example.com"}})
	require.NoError(t, err)
	view := decodeView(t, content)
	assert.Equal(t, cert.StateIssuing, view.State)

	close(finish)
	require.Eventually(t, func() bool {
		content, err = call(t, handleCertificateGet, map[string]any{"id": float64(view.ID)})
		return err == nil && decodeView(t, content).State == cert.StateFailed
	}, 5*time.Second, 10*time.Millisecond)
}
