package certificate

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
)

// remoteCertAPITargetBase is the directory the stand-in SFTP target keeps
// its files under. It must not exist on the machine running the tests, so a
// containment check that wrongly looks at the local disk finds nothing there
// and accepts the path by name.
const remoteCertAPITargetBase = "/nginxui-remote-cert-api-target-test"

var (
	remoteCertAPIConfDir    = filepath.Join(remoteCertAPITargetBase, "etc", "nginx")
	remoteCertAPIOutsideDir = filepath.Join(remoteCertAPITargetBase, "home", "deploy")
	// remoteCertAPILink is a pre-existing symlink inside the ssl directory that
	// points outside the configuration directory.
	remoteCertAPILink = filepath.Join(remoteCertAPIConfDir, "ssl", "outside")
)

func useRemoteCertAPITarget(t *testing.T) {
	t.Helper()
	if _, err := os.Lstat(remoteCertAPITargetBase); err == nil {
		t.Skip("the local disk holds the remote test path")
	}
	previous := *settings.NginxSettings
	settings.NginxSettings.ConfigDir = remoteCertAPIConfDir
	settings.NginxSettings.ConfigPath = filepath.Join(remoteCertAPIConfDir, "nginx.conf")
	t.Cleanup(func() { *settings.NginxSettings = previous })

	t.Cleanup(nginx.UseRootedTargetFilesystemForTesting(t.TempDir()))
	for _, dir := range []string{filepath.Join(remoteCertAPIConfDir, "ssl"), remoteCertAPIOutsideDir} {
		if err := nginx.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := nginx.Symlink(remoteCertAPIOutsideDir, remoteCertAPILink); err != nil {
		t.Fatal(err)
	}
}

// TestCleanupSelfSignedCertFilesKeepsRemoteDirectoryOutsideConfDir shows that
// deleting a self-signed certificate record does not remove a directory that
// a symlink of the SFTP target places outside the ssl directory. The record
// paths are editable through ModifyCert, which only checks them by name when
// they do not exist yet.
func TestCleanupSelfSignedCertFilesKeepsRemoteDirectoryOutsideConfDir(t *testing.T) {
	useRemoteCertAPITarget(t)
	victimDir := filepath.Join(remoteCertAPIOutsideDir, ".ssh")
	victimFile := filepath.Join(victimDir, "authorized_keys")
	if err := nginx.MkdirAll(victimDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := nginx.WriteFile(victimFile, []byte("ssh-ed25519 AAAA deploy"), 0o600); err != nil {
		t.Fatal(err)
	}

	cleanupSelfSignedCertFiles(&model.Cert{
		AutoCert:              model.AutoCertSelfSigned,
		SSLCertificatePath:    filepath.Join(remoteCertAPILink, ".ssh", "cert.pem"),
		SSLCertificateKeyPath: filepath.Join(remoteCertAPILink, ".ssh", "key.pem"),
	})

	if _, err := nginx.Stat(victimFile); err != nil {
		t.Fatalf("a directory outside the configuration directory was removed: %v", err)
	}
}

// TestReadCertificatePairRefusesRemoteSymlinkOutsideConfDir shows that the
// certificate download does not return a private key that a symlink of the
// SFTP target places outside the configuration directory.
func TestReadCertificatePairRefusesRemoteSymlinkOutsideConfDir(t *testing.T) {
	useRemoteCertAPITarget(t)
	certPEM, keyPEM := newDownloadTestPair(t)
	for name, content := range map[string][]byte{"cert.pem": certPEM, "key.pem": keyPEM} {
		if err := nginx.WriteFile(filepath.Join(remoteCertAPIOutsideDir, name), content, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	_, key, err := readCertificatePair(filepath.Join(remoteCertAPILink, "cert.pem"),
		filepath.Join(remoteCertAPILink, "key.pem"))
	if err == nil && len(key) > 0 {
		t.Fatal("the download read a private key outside the configuration directory")
	}
}
