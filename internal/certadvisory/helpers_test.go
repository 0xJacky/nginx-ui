package certadvisory

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/site"
	"github.com/0xJacky/Nginx-UI/internal/testdb"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

const (
	letsEncryptDir        = "https://acme-v02.api.letsencrypt.org/directory"
	letsEncryptStagingDir = "https://acme-staging-v02.api.letsencrypt.org/directory"
	zeroSSLDir            = "https://acme.zerossl.com/v2/DV90"
	googleDir             = "https://dv.acme-v02.api.pki.goog/directory"
	buypassDir            = "https://api.buypass.com/acme/directory"
	buypassTestDir        = "https://api.test4.buypass.no/acme/directory"
	customDir             = "https://acme.example.net/directory"
)

// testNow is a fixed evaluation time after every dated rule but before the
// first lifetime stage.
var testNow = time.Date(2026, time.December, 6, 12, 0, 0, 0, time.UTC)

type testEnv struct {
	db      *gorm.DB
	confDir string
	users   map[string]*model.AcmeUser
}

// setupTest opens a database with every table the evaluation reads, points
// the Nginx configuration at a temporary directory and stubs the DNS-01
// providers with cloudflare only.
func setupTest(t *testing.T) *testEnv {
	t.Helper()

	db, err := gorm.Open(sqlite.Open(testdb.DSN(t)), &gorm.Config{Logger: gormlogger.Default.LogMode(gormlogger.Silent)})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&model.Cert{}, &model.AcmeUser{}, &model.DnsCredential{},
		&model.CertAdvisoryIgnore{}, &model.CertAdvisoryNotice{},
		&model.Site{}, &model.Stream{}, &model.Namespace{},
	))
	model.Use(db)
	query.SetDefault(db)
	t.Cleanup(func() { model.Use(nil) })

	confDir := t.TempDir()
	for _, dir := range []string{"sites-available", "sites-enabled", "streams-available", "streams-enabled", "ssl", "snippets"} {
		require.NoError(t, os.MkdirAll(filepath.Join(confDir, dir), 0o755))
	}
	previousNginx := *settings.NginxSettings
	previousCert := *settings.CertSettings
	settings.NginxSettings.ConfigDir = confDir
	settings.CertSettings.CADir = ""
	settings.CertSettings.RenewalInterval = 30
	settings.CertSettings.RenewAfterIssuanceDays = 0
	t.Cleanup(func() {
		*settings.NginxSettings = previousNginx
		*settings.CertSettings = previousCert
	})

	previousCodes, previousUsage, previousNow := dns01ProviderCodes, buildUsageIndex, now
	dns01ProviderCodes = func() map[string]bool { return map[string]bool{"cloudflare": true} }
	buildUsageIndex = site.BuildCertificateUsageIndex
	now = func() time.Time { return testNow }
	t.Cleanup(func() {
		dns01ProviderCodes, buildUsageIndex, now = previousCodes, previousUsage, previousNow
	})

	env := &testEnv{db: db, confDir: confDir, users: map[string]*model.AcmeUser{}}
	for name, dir := range map[string]string{
		"letsencrypt": letsEncryptDir, "staging": letsEncryptStagingDir, "zerossl": zeroSSLDir,
		"google": googleDir, "buypass": buypassDir, "buypass_test": buypassTestDir, "custom": customDir,
	} {
		user := &model.AcmeUser{Name: name, Email: name + "@example.com", CADir: dir}
		require.NoError(t, db.Create(user).Error)
		env.users[name] = user
	}
	return env
}

func (env *testEnv) user(name string) uint64 {
	return env.users[name].ID
}

// managedCert returns an HTTP-01 certificate issued by Nginx UI with
// automatic renewal on.
func managedCert(name string) *model.Cert {
	return &model.Cert{
		Name:            name,
		Domains:         []string{name},
		ChallengeMethod: model.CertChallengeMethodHTTP01,
		AutoCert:        model.AutoCertEnabled,
	}
}

func (env *testEnv) create(t *testing.T, c *model.Cert) *model.Cert {
	t.Helper()
	require.NoError(t, env.db.Create(c).Error)
	return c
}

// writeLeaf writes a certificate for name into the ssl directory and returns
// its path. clientAuth adds the TLS client authentication usage.
func (env *testEnv) writeLeaf(t *testing.T, name string, clientAuth bool) string {
	t.Helper()

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	usages := []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}
	if clientAuth {
		usages = append(usages, x509.ExtKeyUsageClientAuth)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()),
		Subject:      pkix.Name{CommonName: name},
		DNSNames:     []string{name},
		NotBefore:    testNow.Add(-24 * time.Hour),
		NotAfter:     testNow.Add(60 * 24 * time.Hour),
		ExtKeyUsage:  usages,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	require.NoError(t, err)

	path := filepath.Join(env.confDir, "ssl", name, "fullchain.cer")
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o644))
	return path
}

func (env *testEnv) writeConfig(t *testing.T, dir, name, content string) {
	t.Helper()
	path := filepath.Join(env.confDir, dir, name)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
}

func ruleIDs(findings []Finding) []string {
	ids := make([]string, 0, len(findings))
	for _, finding := range findings {
		ids = append(ids, finding.RuleID)
	}
	return ids
}

func evaluateAll(t *testing.T) *Result {
	t.Helper()
	result, err := Evaluate(Options{Now: testNow})
	require.NoError(t, err)
	return result
}

func findingsOf(result *Result, certID uint64) []Finding {
	var findings []Finding
	for _, finding := range result.Findings {
		if finding.CertID == certID {
			findings = append(findings, finding)
		}
	}
	return findings
}

type siteUsage = site.CertificateUsage

// settingsCADir sets the default ACME directory; setupTest restores it.
func settingsCADir(t *testing.T, dir string) {
	t.Helper()
	settings.CertSettings.CADir = dir
}

// settingsRenewalInterval sets the renewal interval; setupTest restores it.
func settingsRenewalInterval(t *testing.T, days int) {
	t.Helper()
	settings.CertSettings.RenewalInterval = days
}
