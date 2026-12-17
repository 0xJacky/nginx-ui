package cert

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/0xJacky/Nginx-UI/settings"
)

func TestContentWriteFileUsesOwnerOnlyPrivateKeyMode(t *testing.T) {
	pair := newArchiveTestCert(t, "example.com", false, nil)
	originalConfigDir := settings.NginxSettings.ConfigDir
	confDir := t.TempDir()
	settings.NginxSettings.ConfigDir = confDir
	t.Cleanup(func() {
		settings.NginxSettings.ConfigDir = originalConfigDir
	})

	dir := filepath.Join(confDir, "ssl", "example")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("create cert dir: %v", err)
	}

	// Simulate a pair left behind by an earlier version that wrote 0644 keys.
	certPath := filepath.Join(dir, "fullchain.cer")
	keyPath := filepath.Join(dir, "private.key")
	if err := os.WriteFile(certPath, []byte("old cert"), 0o644); err != nil {
		t.Fatalf("write old cert: %v", err)
	}
	if err := os.WriteFile(keyPath, []byte("old key"), 0o644); err != nil {
		t.Fatalf("write old key: %v", err)
	}

	content := &Content{
		SSLCertificatePath:    certPath,
		SSLCertificateKeyPath: keyPath,
		SSLCertificate:        string(pair.pem),
		SSLCertificateKey:     string(pair.keyPEM),
	}
	if err := content.WriteFile(); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	assertFileMode(t, certPath, 0644)
	assertFileMode(t, keyPath, 0600)
}

func TestContentWriteFilePreservesGroupReadablePrivateKeyMode(t *testing.T) {
	pair := newArchiveTestCert(t, "example.com", false, nil)
	originalConfigDir := settings.NginxSettings.ConfigDir
	confDir := t.TempDir()
	settings.NginxSettings.ConfigDir = confDir
	t.Cleanup(func() {
		settings.NginxSettings.ConfigDir = originalConfigDir
	})

	dir := filepath.Join(confDir, "ssl", "example")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("create cert dir: %v", err)
	}
	certPath := filepath.Join(dir, "fullchain.cer")
	keyPath := filepath.Join(dir, "private.key")
	if err := os.WriteFile(certPath, []byte("old cert"), 0o644); err != nil {
		t.Fatalf("write old cert: %v", err)
	}
	if err := os.WriteFile(keyPath, []byte("old key"), 0o640); err != nil {
		t.Fatalf("write old key: %v", err)
	}

	content := &Content{
		SSLCertificatePath:    certPath,
		SSLCertificateKeyPath: keyPath,
		SSLCertificate:        string(pair.pem),
		SSLCertificateKey:     string(pair.keyPEM),
	}
	if err := content.WriteFile(); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	assertFileContent(t, keyPath, string(pair.keyPEM))
	assertFileMode(t, keyPath, 0640)
}

func TestContentWriteFileKeepsExistingPairWhenKeyWriteFails(t *testing.T) {
	pair := newArchiveTestCert(t, "example.com", false, nil)
	originalConfigDir := settings.NginxSettings.ConfigDir
	confDir := t.TempDir()
	settings.NginxSettings.ConfigDir = confDir
	t.Cleanup(func() {
		settings.NginxSettings.ConfigDir = originalConfigDir
	})

	certPath := filepath.Join(confDir, "ssl", "example", "fullchain.cer")
	if err := os.MkdirAll(filepath.Dir(certPath), 0o755); err != nil {
		t.Fatalf("create cert dir: %v", err)
	}
	if err := os.WriteFile(certPath, []byte("old cert"), 0o644); err != nil {
		t.Fatalf("write old cert: %v", err)
	}

	keyPath := filepath.Join(confDir, "ssl", "example", "private.key")
	if err := os.MkdirAll(keyPath, 0o755); err != nil {
		t.Fatalf("create key path directory: %v", err)
	}

	content := &Content{
		SSLCertificatePath:    certPath,
		SSLCertificateKeyPath: keyPath,
		SSLCertificate:        string(pair.pem),
		SSLCertificateKey:     string(pair.keyPEM),
	}
	if err := content.WriteFile(); err == nil {
		t.Fatalf("expected key write failure")
	}

	got, err := os.ReadFile(certPath)
	if err != nil {
		t.Fatalf("read cert after failed write: %v", err)
	}
	if string(got) != "old cert" {
		t.Fatalf("certificate changed after failed key write: %q", got)
	}
}

func TestContentWriteFileCreatesMissingDirectoriesAndLeavesNoTempFiles(t *testing.T) {
	pair := newArchiveTestCert(t, "example.com", false, nil)
	originalConfigDir := settings.NginxSettings.ConfigDir
	confDir := t.TempDir()
	settings.NginxSettings.ConfigDir = confDir
	t.Cleanup(func() {
		settings.NginxSettings.ConfigDir = originalConfigDir
	})

	// Neither ssl/ nor the certificate directory exists yet; WriteFile has to
	// create them on the nginx target filesystem.
	dir := filepath.Join(confDir, "ssl", "fresh")
	certPath := filepath.Join(dir, "fullchain.cer")
	keyPath := filepath.Join(dir, "private.key")

	content := &Content{
		SSLCertificatePath:    certPath,
		SSLCertificateKeyPath: keyPath,
		SSLCertificate:        string(pair.pem),
		SSLCertificateKey:     string(pair.keyPEM),
	}
	if err := content.WriteFile(); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	assertFileContent(t, certPath, string(pair.pem))
	assertFileContent(t, keyPath, string(pair.keyPEM))
	assertFileMode(t, certPath, 0644)
	assertFileMode(t, keyPath, 0600)
	assertNoTempFiles(t, dir)
}

func TestWriteFileWithModeReplacesContentAndRepairsMode(t *testing.T) {
	originalConfigDir := settings.NginxSettings.ConfigDir
	confDir := t.TempDir()
	settings.NginxSettings.ConfigDir = confDir
	t.Cleanup(func() {
		settings.NginxSettings.ConfigDir = originalConfigDir
	})

	dir := filepath.Join(confDir, "ssl", "example")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("create cert dir: %v", err)
	}
	keyPath := filepath.Join(dir, "private.key")
	if err := os.WriteFile(keyPath, []byte("old key"), 0o644); err != nil {
		t.Fatalf("write old key: %v", err)
	}

	if err := writeFileWithMode(keyPath, []byte("new key"), 0600); err != nil {
		t.Fatalf("writeFileWithMode: %v", err)
	}

	assertFileContent(t, keyPath, "new key")
	assertFileMode(t, keyPath, 0600)
	assertNoTempFiles(t, dir)
}

func TestWriteFileWithModeRejectsDirectoryTarget(t *testing.T) {
	originalConfigDir := settings.NginxSettings.ConfigDir
	confDir := t.TempDir()
	settings.NginxSettings.ConfigDir = confDir
	t.Cleanup(func() {
		settings.NginxSettings.ConfigDir = originalConfigDir
	})

	target := filepath.Join(confDir, "ssl", "example", "private.key")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatalf("create directory at target path: %v", err)
	}

	if err := writeFileWithMode(target, []byte("key"), 0600); err == nil {
		t.Fatalf("expected an error when the target is a directory")
	}
	assertNoTempFiles(t, filepath.Dir(target))
}

func TestWriteTempFileNextToCreatesFileWithRequestedMode(t *testing.T) {
	originalConfigDir := settings.NginxSettings.ConfigDir
	confDir := t.TempDir()
	settings.NginxSettings.ConfigDir = confDir
	t.Cleanup(func() {
		settings.NginxSettings.ConfigDir = originalConfigDir
	})

	target := filepath.Join(confDir, "private.key")
	tmpPath, err := writeTempFileNextTo(target, []byte("staged"), 0600)
	if err != nil {
		t.Fatalf("writeTempFileNextTo: %v", err)
	}
	t.Cleanup(func() { _ = os.Remove(tmpPath) })

	if filepath.Dir(tmpPath) != confDir {
		t.Fatalf("temp file %s is not next to %s", tmpPath, target)
	}
	if base := filepath.Base(tmpPath); !strings.HasPrefix(base, ".private.key.") || !strings.HasSuffix(base, ".tmp") {
		t.Fatalf("unexpected temp file name %q", base)
	}
	assertFileContent(t, tmpPath, "staged")
	assertFileMode(t, tmpPath, 0600)

	// A second staging for the same target must not collide with the first.
	other, err := writeTempFileNextTo(target, []byte("again"), 0600)
	if err != nil {
		t.Fatalf("second writeTempFileNextTo: %v", err)
	}
	t.Cleanup(func() { _ = os.Remove(other) })
	if other == tmpPath {
		t.Fatalf("temp file names collided: %s", other)
	}
}

func assertFileContent(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if string(got) != want {
		t.Fatalf("%s content = %q, want %q", path, got, want)
	}
}

// assertNoTempFiles fails when a staging file was left behind in dir.
func assertNoTempFiles(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read %s: %v", dir, err)
	}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".tmp") {
			t.Fatalf("temp file left behind: %s", filepath.Join(dir, entry.Name()))
		}
	}
}

// TestPrivateKeyRenewalModeMatrix pins which existing private key modes keep
// their owner, group and mode across renewal (issue #2226) and which are reset
// to the default owner-only 0600. Only secure group-readable modes are kept:
// the group may read but neither write nor execute, and other users get no
// access. Everything else, including owner-only keys, is reset.
func TestPrivateKeyRenewalModeMatrix(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix permission bits and ownership are not available on Windows")
	}

	tests := []struct {
		name     string
		existing os.FileMode
		keep     bool
	}{
		{name: "group readable 0640 is kept", existing: 0o640, keep: true},
		{name: "read-only group readable 0440 is kept", existing: 0o440, keep: true},
		{name: "group readable with owner exec 0740 is kept", existing: 0o740, keep: true},
		{name: "owner-only 0600 uses the default", existing: 0o600, keep: false},
		{name: "owner read-only 0400 is reset", existing: 0o400, keep: false},
		{name: "world readable 0644 is reset", existing: 0o644, keep: false},
		{name: "group writable 0660 is reset", existing: 0o660, keep: false},
		{name: "other readable 0604 is reset", existing: 0o604, keep: false},
		{name: "group executable 0650 is reset", existing: 0o650, keep: false},
		{name: "group read with other exec 0641 is reset", existing: 0o641, keep: false},
		{name: "group read with other write 0642 is reset", existing: 0o642, keep: false},
		{name: "group read write exec 0670 is reset", existing: 0o670, keep: false},
		{name: "world readable 0444 is reset", existing: 0o444, keep: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			keyPath := filepath.Join(dir, "private.key")
			if err := os.WriteFile(keyPath, []byte("old key"), 0o600); err != nil {
				t.Fatalf("write old key: %v", err)
			}
			// Chmod explicitly so the process umask cannot alter the mode.
			if err := os.Chmod(keyPath, tt.existing); err != nil {
				t.Fatalf("chmod old key: %v", err)
			}

			options, err := privateKeyWriteOptions(keyPath)
			if err != nil {
				t.Fatalf("privateKeyWriteOptions: %v", err)
			}
			wantPerm := os.FileMode(0o600)
			if tt.keep {
				wantPerm = tt.existing
			}
			if options.perm != wantPerm {
				t.Fatalf("options perm = %04o, want %04o", options.perm, wantPerm)
			}
			if tt.keep && options.ownership == nil {
				t.Fatalf("options do not keep the existing ownership")
			}
			if !tt.keep && options.ownership != nil {
				t.Fatalf("options keep ownership %+v for a mode that must be reset", *options.ownership)
			}

			if err := writePrivateKey(keyPath, []byte("new key")); err != nil {
				t.Fatalf("writePrivateKey: %v", err)
			}
			assertFileContent(t, keyPath, "new key")
			assertFileMode(t, keyPath, wantPerm)
			assertNoTempFiles(t, dir)
		})
	}
}

func TestPrivateKeyWriteOptionsDefaultsForMissingKey(t *testing.T) {
	options, err := privateKeyWriteOptions(filepath.Join(t.TempDir(), "private.key"))
	if err != nil {
		t.Fatalf("privateKeyWriteOptions: %v", err)
	}
	if options.perm != 0o600 || options.ownership != nil {
		t.Fatalf("options = %04o ownership %v, want 0600 without ownership", options.perm, options.ownership)
	}
}

func TestIsPreservablePrivateKeyModeNeverAcceptsGroupWriteOrOtherBits(t *testing.T) {
	for perm := os.FileMode(0); perm <= 0o777; perm++ {
		got := isPreservablePrivateKeyMode(perm)
		want := perm&0o040 != 0 && perm&0o030 == 0 && perm&0o007 == 0
		if got != want {
			t.Fatalf("isPreservablePrivateKeyMode(%04o) = %v, want %v", perm, got, want)
		}
	}
}
