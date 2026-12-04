package certificate

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
)

// useLocalSSLDir points the nginx configuration directory at a temporary
// directory on the local disk and returns its ssl directory.
func useLocalSSLDir(t *testing.T) string {
	t.Helper()
	originalConfigDir := settings.NginxSettings.ConfigDir
	confDir := t.TempDir()
	settings.NginxSettings.ConfigDir = confDir
	t.Cleanup(func() { settings.NginxSettings.ConfigDir = originalConfigDir })

	sslDir := filepath.Join(confDir, "ssl")
	if err := os.MkdirAll(sslDir, 0o755); err != nil {
		t.Fatalf("create ssl dir: %v", err)
	}
	return sslDir
}

// writeTargetFiles writes each path with placeholder content on the nginx
// target filesystem, creating its parent directories.
func writeTargetFiles(t *testing.T, paths ...string) {
	t.Helper()
	for _, path := range paths {
		if err := nginx.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("create dir for %s: %v", path, err)
		}
		if err := nginx.WriteFile(path, []byte("content of "+filepath.Base(path)), 0o600); err != nil {
			t.Fatalf("write %s: %v", path, err)
		}
	}
}

func assertTargetExists(t *testing.T, paths ...string) {
	t.Helper()
	for _, path := range paths {
		if _, err := nginx.Stat(path); err != nil {
			t.Errorf("%s was removed: %v", path, err)
		}
	}
}

func assertTargetMissing(t *testing.T, paths ...string) {
	t.Helper()
	for _, path := range paths {
		if _, err := nginx.Stat(path); !os.IsNotExist(err) {
			t.Errorf("%s still exists, stat err: %v", path, err)
		}
	}
}

// TestCleanupSelfSignedCertFilesKeepsSSLDirectory shows that deleting a
// self-signed record whose files sit directly in the ssl directory removes
// only those two files, not the ssl directory and the other certificates in it.
func TestCleanupSelfSignedCertFilesKeepsSSLDirectory(t *testing.T) {
	sslDir := useLocalSSLDir(t)
	certPath := filepath.Join(sslDir, "fullchain.cer")
	keyPath := filepath.Join(sslDir, "private.key")
	siblingCert := filepath.Join(sslDir, "other.example.com.pem")
	siblingDirCert := filepath.Join(sslDir, "other_2", "fullchain.cer")
	writeTargetFiles(t, certPath, keyPath, siblingCert, siblingDirCert)

	cleanupSelfSignedCertFiles(&model.Cert{
		Model:                 model.Model{ID: 7},
		AutoCert:              model.AutoCertSelfSigned,
		SSLCertificatePath:    certPath,
		SSLCertificateKeyPath: keyPath,
	})

	assertTargetExists(t, sslDir, siblingCert, siblingDirCert)
	assertTargetMissing(t, certPath, keyPath)
}

// TestCleanupSelfSignedCertFilesKeepsSharedSubdirectory shows that a
// subdirectory of ssl that also holds other files is not removed with the
// record, even when its name looks like a generated one.
func TestCleanupSelfSignedCertFilesKeepsSharedSubdirectory(t *testing.T) {
	sslDir := useLocalSSLDir(t)
	sharedDir := filepath.Join(sslDir, "shared_7")
	certPath := filepath.Join(sharedDir, "fullchain.cer")
	keyPath := filepath.Join(sharedDir, "private.key")
	siblingCert := filepath.Join(sharedDir, "other.pem")
	writeTargetFiles(t, certPath, keyPath, siblingCert)

	cleanupSelfSignedCertFiles(&model.Cert{
		Model:                 model.Model{ID: 7},
		AutoCert:              model.AutoCertSelfSigned,
		SSLCertificatePath:    certPath,
		SSLCertificateKeyPath: keyPath,
	})

	assertTargetExists(t, sharedDir, siblingCert)
	assertTargetMissing(t, certPath, keyPath)
}

// TestCleanupSelfSignedCertFilesKeepsDirectoryOfAnotherRecord shows that an
// empty-after-cleanup subdirectory is kept when its name does not mark it as
// the one generated for this record.
func TestCleanupSelfSignedCertFilesKeepsDirectoryOfAnotherRecord(t *testing.T) {
	sslDir := useLocalSSLDir(t)
	otherDir := filepath.Join(sslDir, "example.com")
	certPath := filepath.Join(otherDir, "fullchain.cer")
	keyPath := filepath.Join(otherDir, "private.key")
	writeTargetFiles(t, certPath, keyPath)

	cleanupSelfSignedCertFiles(&model.Cert{
		Model:                 model.Model{ID: 7},
		AutoCert:              model.AutoCertSelfSigned,
		SSLCertificatePath:    certPath,
		SSLCertificateKeyPath: keyPath,
	})

	assertTargetExists(t, sslDir, otherDir)
	assertTargetMissing(t, certPath, keyPath)
}

// TestCleanupSelfSignedCertFilesRemovesGeneratedDirectory covers the normal
// case: the directory nginx-ui generated for the record is removed with it,
// while the other certificates in ssl stay.
func TestCleanupSelfSignedCertFilesRemovesGeneratedDirectory(t *testing.T) {
	sslDir := useLocalSSLDir(t)
	certDir := filepath.Join(sslDir, "example.com_7")
	certPath := filepath.Join(certDir, "fullchain.cer")
	keyPath := filepath.Join(certDir, "private.key")
	siblingDirCert := filepath.Join(sslDir, "example.com_8", "fullchain.cer")
	writeTargetFiles(t, certPath, keyPath, siblingDirCert)

	cleanupSelfSignedCertFiles(&model.Cert{
		Model:                 model.Model{ID: 7},
		AutoCert:              model.AutoCertSelfSigned,
		SSLCertificatePath:    certPath,
		SSLCertificateKeyPath: keyPath,
	})

	assertTargetMissing(t, certDir)
	assertTargetExists(t, sslDir, siblingDirCert)
}

// TestCleanupSelfSignedCertFilesKeepsRemoteSSLDirectory repeats the ssl
// directory case on a target that is not the local disk, as in SFTP mode.
func TestCleanupSelfSignedCertFilesKeepsRemoteSSLDirectory(t *testing.T) {
	useRemoteCertAPITarget(t)
	sslDir := filepath.Join(remoteCertAPIConfDir, "ssl")
	certPath := filepath.Join(sslDir, "fullchain.cer")
	keyPath := filepath.Join(sslDir, "private.key")
	siblingCert := filepath.Join(sslDir, "other.example.com.pem")
	writeTargetFiles(t, certPath, keyPath, siblingCert)

	cleanupSelfSignedCertFiles(&model.Cert{
		Model:                 model.Model{ID: 7},
		AutoCert:              model.AutoCertSelfSigned,
		SSLCertificatePath:    certPath,
		SSLCertificateKeyPath: keyPath,
	})

	assertTargetExists(t, sslDir, siblingCert, remoteCertAPILink)
	assertTargetMissing(t, certPath, keyPath)
}

// TestCleanupSelfSignedCertFilesRemovesRemoteGeneratedDirectory covers the
// normal case on a target that is not the local disk.
func TestCleanupSelfSignedCertFilesRemovesRemoteGeneratedDirectory(t *testing.T) {
	useRemoteCertAPITarget(t)
	sslDir := filepath.Join(remoteCertAPIConfDir, "ssl")
	certDir := filepath.Join(sslDir, "example.com_7")
	certPath := filepath.Join(certDir, "fullchain.cer")
	keyPath := filepath.Join(certDir, "private.key")
	writeTargetFiles(t, certPath, keyPath)

	cleanupSelfSignedCertFiles(&model.Cert{
		Model:                 model.Model{ID: 7},
		AutoCert:              model.AutoCertSelfSigned,
		SSLCertificatePath:    certPath,
		SSLCertificateKeyPath: keyPath,
	})

	assertTargetMissing(t, certDir)
	assertTargetExists(t, sslDir)
}

// TestRemoveCertKeepsSSLDirectoryForSelfSignedRecord deletes, through the
// API, a self-signed record whose paths were edited to point directly into
// the ssl directory, and checks that the other certificates there survive.
func TestRemoveCertKeepsSSLDirectoryForSelfSignedRecord(t *testing.T) {
	db := setupSelfSignedAPITest(t)
	sslDir := useLocalSSLDir(t)
	certPath := filepath.Join(sslDir, "fullchain.cer")
	keyPath := filepath.Join(sslDir, "private.key")
	siblingCert := filepath.Join(sslDir, "other.example.com.pem")
	siblingKey := filepath.Join(sslDir, "other.example.com.key")
	writeTargetFiles(t, certPath, keyPath, siblingCert, siblingKey)

	record := &model.Cert{
		Name:                  "edited self-signed",
		AutoCert:              model.AutoCertSelfSigned,
		SSLCertificatePath:    certPath,
		SSLCertificateKeyPath: keyPath,
	}
	if err := db.Create(record).Error; err != nil {
		t.Fatalf("create cert row: %v", err)
	}

	router := gin.New()
	router.DELETE("/certs/:id", RemoveCert)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodDelete, "/certs/"+strconv.FormatUint(record.ID, 10), nil)
	router.ServeHTTP(rec, req)
	if rec.Code >= http.StatusBadRequest {
		t.Fatalf("RemoveCert status = %d, body %s", rec.Code, rec.Body.String())
	}

	assertTargetExists(t, sslDir, siblingCert, siblingKey)
	assertTargetMissing(t, certPath, keyPath)
}
