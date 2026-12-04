package cert

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/settings"
)

// remoteCertTargetBase is the directory the stand-in SFTP target keeps its
// files under. It must not exist on the machine running the tests, so a
// containment check that wrongly looks at the local disk finds nothing there
// and accepts the path by name.
const remoteCertTargetBase = "/nginxui-remote-cert-target-test"

var (
	remoteCertConfDir = filepath.Join(remoteCertTargetBase, "etc", "nginx")
	// remoteCertOutsideDir is a directory of the SSH host outside the nginx
	// configuration directory.
	remoteCertOutsideDir = filepath.Join(remoteCertTargetBase, "srv", "secrets")
	// remoteCertLink is a pre-existing symlink inside the configuration
	// directory that points at remoteCertOutsideDir, such as an ssl directory
	// linked to another tool's certificate store.
	remoteCertLink = filepath.Join(remoteCertConfDir, "ssl", "outside")
)

// useRemoteCertTarget makes the nginx target filesystem a stand-in for an
// SFTP target whose configuration directory holds remoteCertLink.
func useRemoteCertTarget(t *testing.T) {
	t.Helper()
	if _, err := os.Lstat(remoteCertTargetBase); err == nil {
		t.Skip("the local disk holds the remote test path")
	}
	previous := *settings.NginxSettings
	settings.NginxSettings.ConfigDir = remoteCertConfDir
	settings.NginxSettings.ConfigPath = filepath.Join(remoteCertConfDir, "nginx.conf")
	t.Cleanup(func() { *settings.NginxSettings = previous })

	t.Cleanup(nginx.UseRootedTargetFilesystemForTesting(t.TempDir()))
	for _, dir := range []string{filepath.Join(remoteCertConfDir, "ssl"), remoteCertOutsideDir} {
		if err := nginx.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := nginx.Symlink(remoteCertOutsideDir, remoteCertLink); err != nil {
		t.Fatal(err)
	}
}

func writeRemoteCertFile(t *testing.T, path string, content []byte) {
	t.Helper()
	if err := nginx.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := nginx.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
}

// TestReferencedSyncPayloadsSkipsRemoteSymlinkOutsideConfDir shows that a
// site that names a certificate through a symlink of the SFTP target which
// leaves the configuration directory does not make nginx-ui read the file it
// opens there. The payload is sent to the sync nodes unvalidated, so any
// file reachable through the link would leave the host.
func TestReferencedSyncPayloadsSkipsRemoteSymlinkOutsideConfDir(t *testing.T) {
	withSyncDB(t)
	useRemoteCertTarget(t)
	writeRemoteCertFile(t, filepath.Join(remoteCertOutsideDir, "shadow"), []byte("root:secret-hash"))
	writeRemoteCertFile(t, filepath.Join(remoteCertOutsideDir, "token"), []byte("outside-token"))

	content := "server {\n" +
		"    ssl_certificate " + filepath.Join(remoteCertLink, "shadow") + ";\n" +
		"    ssl_certificate_key " + filepath.Join(remoteCertLink, "token") + ";\n" +
		"}\n"

	for _, payload := range ReferencedSyncPayloads(content) {
		if strings.Contains(payload.SSLCertificate, "secret-hash") ||
			strings.Contains(payload.SSLCertificateKey, "outside-token") {
			t.Fatalf("a file outside the configuration directory was read for sync: %q", payload.SSLCertificatePath)
		}
		t.Fatalf("a certificate behind a symlink that leaves the configuration directory was synced: %q",
			payload.SSLCertificatePath)
	}
}

// TestCertificateReadersRefuseRemoteSymlinkOutsideConfDir shows that the
// readers behind the certificate API, import and download do not read a
// certificate or private key that a symlink of the SFTP target places outside
// the configuration directory.
func TestCertificateReadersRefuseRemoteSymlinkOutsideConfDir(t *testing.T) {
	useRemoteCertTarget(t)
	pair := newArchiveTestCert(t, "outside.example.com", false, nil)
	writeRemoteCertFile(t, filepath.Join(remoteCertOutsideDir, "cert.pem"), pair.pem)
	writeRemoteCertFile(t, filepath.Join(remoteCertOutsideDir, "key.pem"), pair.keyPEM)
	certPath := filepath.Join(remoteCertLink, "cert.pem")
	keyPath := filepath.Join(remoteCertLink, "key.pem")

	t.Run("LoadCertificatePair", func(t *testing.T) {
		if _, err := LoadCertificatePair(certPath, keyPath); err == nil {
			t.Fatal("LoadCertificatePair read a pair outside the configuration directory")
		}
	})
	t.Run("ValidateCertificateAndKey", func(t *testing.T) {
		if _, err := ValidateCertificateAndKey(certPath, keyPath); err == nil {
			t.Fatal("ValidateCertificateAndKey accepted a pair outside the configuration directory for import")
		}
	})
	t.Run("GetCertInfo", func(t *testing.T) {
		if _, err := GetCertInfo(certPath); err == nil {
			t.Fatal("GetCertInfo parsed a certificate outside the configuration directory")
		}
	})
	t.Run("readManagedCertificateFile", func(t *testing.T) {
		if _, err := readManagedCertificateFile(keyPath); !errors.Is(err, errExternalCertificatePath) {
			t.Fatalf("readManagedCertificateFile read a key outside the configuration directory: %v", err)
		}
	})
	t.Run("MatchesFiles", func(t *testing.T) {
		content := &Content{
			SSLCertificatePath:    certPath,
			SSLCertificateKeyPath: keyPath,
			SSLCertificate:        string(pair.pem),
			SSLCertificateKey:     string(pair.keyPEM),
		}
		if content.MatchesFiles() {
			t.Fatal("MatchesFiles compared files outside the configuration directory")
		}
	})
}

// TestRemoveSyncedRefusesRemoteSymlinkOutsideConfDir shows that the cert sync
// removal endpoint does not delete a file that a symlink of the SFTP target
// places outside the configuration directory. The target refuses and records
// every Remove below the outside directory, so the test deletes nothing.
func TestRemoveSyncedRefusesRemoteSymlinkOutsideConfDir(t *testing.T) {
	useRemoteCertTarget(t)
	writeRemoteCertFile(t, filepath.Join(remoteCertOutsideDir, "passwd"), []byte("root:x:0:0"))
	writeRemoteCertFile(t, filepath.Join(remoteCertOutsideDir, "group"), []byte("root:x:0:"))

	var mu sync.Mutex
	var attempted []string
	t.Cleanup(nginx.FailTargetFilesystemForTesting(func(op, path string) error {
		if op == "Remove" && strings.HasPrefix(path, remoteCertLink+"/") {
			mu.Lock()
			attempted = append(attempted, path)
			mu.Unlock()
			return errors.New("blocked by test")
		}
		return nil
	}))

	err := RemoveSynced(SyncPaths{
		SSLCertificatePath:    filepath.Join(remoteCertLink, "passwd"),
		SSLCertificateKeyPath: filepath.Join(remoteCertLink, "group"),
	})
	if len(attempted) > 0 {
		t.Fatalf("RemoveSynced tried to delete files outside the configuration directory: %v", attempted)
	}
	if err == nil {
		t.Fatal("RemoveSynced accepted paths outside the configuration directory")
	}
}

// TestUseExistingCertificatePathsIgnoresRemoteSymlinkOutsideConfDir shows
// that a renewal does not reuse record paths that a symlink of the SFTP
// target places outside the configuration directory, since the renewed pair
// is then written, replacing any file there, through that symlink.
func TestUseExistingCertificatePathsIgnoresRemoteSymlinkOutsideConfDir(t *testing.T) {
	useRemoteCertTarget(t)
	certPath := filepath.Join(remoteCertLink, "site", "fullchain.cer")
	keyPath := filepath.Join(remoteCertLink, "site", "private.key")

	payload := &ConfigPayload{}
	payload.UseExistingCertificatePaths(certPath, keyPath)
	if payload.SSLCertificatePath == certPath || payload.SSLCertificateKeyPath == keyPath {
		t.Fatalf("renewal reuses paths outside the configuration directory: %q, %q",
			payload.SSLCertificatePath, payload.SSLCertificateKeyPath)
	}
}

// TestCertificateReadersFollowRemoteSymlinkInsideConfDir guards the links a
// fix must keep working: a symlink of the SFTP target that stays inside the
// configuration directory, such as a "current" link to a dated certificate
// directory, is still read through.
func TestCertificateReadersFollowRemoteSymlinkInsideConfDir(t *testing.T) {
	useRemoteCertTarget(t)
	pair := newArchiveTestCert(t, "inside.example.com", false, nil)
	datedDir := filepath.Join(remoteCertConfDir, "ssl", "example_2026")
	writeRemoteCertFile(t, filepath.Join(datedDir, "fullchain.cer"), pair.pem)
	writeRemoteCertFile(t, filepath.Join(datedDir, "private.key"), pair.keyPEM)
	currentLink := filepath.Join(remoteCertConfDir, "ssl", "example_current")
	if err := nginx.Symlink(datedDir, currentLink); err != nil {
		t.Fatal(err)
	}
	certPath := filepath.Join(currentLink, "fullchain.cer")
	keyPath := filepath.Join(currentLink, "private.key")

	if _, err := LoadCertificatePair(certPath, keyPath); err != nil {
		t.Fatalf("LoadCertificatePair refused a pair inside the configuration directory: %v", err)
	}
	if _, err := GetCertInfo(certPath); err != nil {
		t.Fatalf("GetCertInfo refused a certificate inside the configuration directory: %v", err)
	}
	if _, err := readManagedCertificateFile(keyPath); err != nil {
		t.Fatalf("readManagedCertificateFile refused a key inside the configuration directory: %v", err)
	}
	payload := &ConfigPayload{}
	payload.UseExistingCertificatePaths(certPath, keyPath)
	if payload.SSLCertificatePath != certPath || payload.SSLCertificateKeyPath != keyPath {
		t.Fatalf("renewal no longer reuses paths inside the configuration directory: %q, %q",
			payload.SSLCertificatePath, payload.SSLCertificateKeyPath)
	}
}
