package certificate

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/event"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// importedCert is a stored certificate and the log of the reloads since.
type importedCert struct {
	model.Cert
	reloads string
}

func (c *importedCert) reloadCount(t *testing.T) int {
	t.Helper()
	content, err := os.ReadFile(c.reloads)
	if os.IsNotExist(err) {
		return 0
	}
	require.NoError(t, err)
	return strings.Count(string(content), "reload")
}

func (c *importedCert) save(t *testing.T, name string, certPEM, keyPEM []byte) *httptest.ResponseRecorder {
	t.Helper()
	return certPathAPIRequest(t, fmt.Sprintf("/certs/%d", c.ID), gin.H{
		"name":                     name,
		"ssl_certificate_path":     c.SSLCertificatePath,
		"ssl_certificate_key_path": c.SSLCertificateKeyPath,
		"ssl_certificate":          string(certPEM),
		"ssl_certificate_key":      string(keyPEM),
	})
}

func importCert(t *testing.T) (record *importedCert, certPEM, keyPEM []byte) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("uses harmless POSIX commands")
	}
	root := setupCertPathAPITest(t)
	dir := filepath.Join(root, "ssl", "imported")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	certPEM, keyPEM = newDownloadTestPair(t)
	record = &importedCert{
		Cert: model.Cert{
			Name:                  "imported",
			SSLCertificatePath:    filepath.Join(dir, "fullchain.pem"),
			SSLCertificateKeyPath: filepath.Join(dir, "private.key"),
		},
		reloads: filepath.Join(root, "reloads.log"),
	}
	require.NoError(t, os.WriteFile(record.SSLCertificatePath, certPEM, 0o644))
	require.NoError(t, os.WriteFile(record.SSLCertificateKeyPath, keyPEM, 0o600))
	require.NoError(t, model.UseDB().Create(&record.Cert).Error)

	// Nginx does not run here, so a reload starts it with the restart command.
	command := "echo reload >> '" + record.reloads + "'"
	settings.NginxSettings.ReloadCmd, settings.NginxSettings.RestartCmd = command, command
	return record, certPEM, keyPEM
}

func requireFile(t *testing.T, path string, want []byte) {
	t.Helper()
	got, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, string(want), string(got), path)
}

func TestModifyCertReloadsNginxForANewCertificate(t *testing.T) {
	record, certPEM, keyPEM := importCert(t)

	// Other fields do not concern Nginx. The editor sends the content along.
	response := record.save(t, "renamed", certPEM, keyPEM)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.Zero(t, record.reloadCount(t))

	nextCert, nextKey := newDownloadTestPair(t)
	response = record.save(t, "renamed", nextCert, nextKey)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	requireFile(t, record.SSLCertificatePath, nextCert)
	requireFile(t, record.SSLCertificateKeyPath, nextKey)
	assert.Equal(t, 1, record.reloadCount(t))
}

func TestModifyCertRestoresTheFilesNginxRejects(t *testing.T) {
	record, certPEM, keyPEM := importCert(t)
	expected := filepath.Join(settings.NginxSettings.ConfigDir, "expected.pem")
	require.NoError(t, os.WriteFile(expected, certPEM, 0o600))
	settings.NginxSettings.TestConfigCmd = "cmp -s '" + record.SSLCertificatePath + "' '" + expected + "'"

	nextCert, nextKey := newDownloadTestPair(t)
	response := record.save(t, "imported", nextCert, nextKey)
	require.NotEqual(t, http.StatusOK, response.Code)
	requireFile(t, record.SSLCertificatePath, certPEM)
	requireFile(t, record.SSLCertificateKeyPath, keyPEM)
	assert.Zero(t, record.reloadCount(t))
}

// The new certificate may be what repairs the configuration.
func TestModifyCertKeepsAValidPairWhileTheConfigurationIsBroken(t *testing.T) {
	record, _, _ := importCert(t)
	settings.NginxSettings.TestConfigCmd = "false"

	nextCert, nextKey := newDownloadTestPair(t)
	response := record.save(t, "imported", nextCert, nextKey)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	requireFile(t, record.SSLCertificatePath, nextCert)
	assert.Zero(t, record.reloadCount(t))
}

func TestSelfSignedCertificatesArePublished(t *testing.T) {
	setupCertPathAPITest(t)
	var published []event.Event
	t.Cleanup(event.Subscribe(func(e event.Event) {
		if e.Type == event.TypeCertIssued || e.Type == event.TypeCertRenewed {
			published = append(published, e)
		}
	}))
	router := gin.New()
	router.POST("/self_signed", GenerateSelfSignedCert)
	router.POST("/self_signed/:id", ModifySelfSignedCert)
	send := func(path string) {
		t.Helper()
		request := httptest.NewRequest(http.MethodPost, path,
			strings.NewReader(`{"name":"internal","domains":["internal.example"],"validity_days":30}`))
		request.Header.Set("Content-Type", "application/json")
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request)
		require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	}

	send("/self_signed")
	var stored model.Cert
	require.NoError(t, model.UseDB().First(&stored).Error)
	send(fmt.Sprintf("/self_signed/%d", stored.ID))

	require.Len(t, published, 2)
	assert.Equal(t, event.TypeCertIssued, published[0].Type)
	assert.Equal(t, event.TypeCertRenewed, published[1].Type)
	for _, e := range published {
		assert.Equal(t, stored.ID, e.Data.(map[string]any)["cert_id"])
	}
}
