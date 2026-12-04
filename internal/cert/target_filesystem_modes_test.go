package cert

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/settings"
)

// remoteCertModesTargetBase is where the stand-in SFTP target of the mode
// tests keeps its files. It must not exist on the machine running the tests.
const remoteCertModesTargetBase = "/nginxui-remote-cert-modes-test"

// certTargetMode is one way nginx-ui reaches the nginx configuration.
type certTargetMode struct {
	name          string
	containerName string
	hostMode      string
	accessMode    string
	// sftp replaces the target with the stand-in SFTP filesystem.
	sftp bool
}

var certTargetModes = []certTargetMode{
	{name: "local"},
	{name: "container", containerName: "nginx-ui-test-container"},
	{name: "mounted", hostMode: settings.HostModeSSH, accessMode: settings.HostAccessModeMounted},
	{name: "sftp", hostMode: settings.HostModeSSH, accessMode: settings.HostAccessModeSFTP, sftp: true},
}

// useCertTargetMode switches nginx-ui to mode and returns the base directory
// that stands for "/" on its target. The local, container and mounted modes
// use the local disk, the SFTP mode a stand-in target below a path that does
// not exist locally.
func useCertTargetMode(t *testing.T, mode certTargetMode) string {
	t.Helper()
	previous := *settings.NginxSettings
	settings.NginxSettings.ContainerName = mode.containerName
	settings.NginxSettings.HostMode = mode.hostMode
	settings.NginxSettings.HostAccessMode = mode.accessMode
	// Keep the SSH client the SSH modes build off the real known_hosts file.
	settings.NginxSettings.HostKnownHostsPath = filepath.Join(t.TempDir(), "known_hosts")
	t.Cleanup(func() {
		*settings.NginxSettings = previous
		nginx.ResetSSHClient()
	})

	if !mode.sftp {
		return t.TempDir()
	}
	if _, err := os.Lstat(remoteCertModesTargetBase); err == nil {
		t.Skip("the local disk holds the remote test path")
	}
	t.Cleanup(nginx.UseRootedTargetFilesystemForTesting(t.TempDir()))
	return remoteCertModesTargetBase
}

// TestCertificatePathContainmentMatchesAcrossTargetModes guards that every
// target mode judges certificate paths the same way:
//   - a symlink that stays inside the configuration directory, such as a
//     "current" link to a dated certificate directory or an enabled site
//     linked to its available file, is followed and accepted;
//   - a directory link out of the configuration directory, such as ssl
//     linked to Certbot's /etc/letsencrypt/live, counts as outside, so its
//     files are neither read, reused for renewal nor synced.
func TestCertificatePathContainmentMatchesAcrossTargetModes(t *testing.T) {
	for _, mode := range certTargetModes {
		t.Run(mode.name, func(t *testing.T) {
			base := useCertTargetMode(t, mode)
			confDir := filepath.Join(base, "etc", "nginx")
			settings.NginxSettings.ConfigDir = confDir
			settings.NginxSettings.ConfigPath = filepath.Join(confDir, "nginx.conf")

			pair := newArchiveTestCert(t, "modes.example.com", false, nil)

			// Inside: ssl/example_current -> ssl/example_2026.
			datedDir := filepath.Join(confDir, "ssl", "example_2026")
			writeRemoteCertFile(t, filepath.Join(datedDir, "fullchain.cer"), pair.pem)
			writeRemoteCertFile(t, filepath.Join(datedDir, "private.key"), pair.keyPEM)
			currentLink := filepath.Join(confDir, "ssl", "example_current")
			if err := nginx.Symlink(datedDir, currentLink); err != nil {
				t.Fatal(err)
			}

			// Inside: sites-enabled/site -> ../sites-available/site.
			availableSite := filepath.Join(confDir, "sites-available", "site")
			writeRemoteCertFile(t, availableSite, []byte("server {}\n"))
			if err := nginx.MkdirAll(filepath.Join(confDir, "sites-enabled"), 0o755); err != nil {
				t.Fatal(err)
			}
			enabledSite := filepath.Join(confDir, "sites-enabled", "site")
			if err := nginx.Symlink("../sites-available/site", enabledSite); err != nil {
				t.Fatal(err)
			}

			// Outside: ssl/letsencrypt -> /etc/letsencrypt/live/example.
			liveDir := filepath.Join(base, "etc", "letsencrypt", "live", "example")
			writeRemoteCertFile(t, filepath.Join(liveDir, "fullchain.pem"), pair.pem)
			writeRemoteCertFile(t, filepath.Join(liveDir, "privkey.pem"), pair.keyPEM)
			letsencryptLink := filepath.Join(confDir, "ssl", "letsencrypt")
			if err := nginx.Symlink(liveDir, letsencryptLink); err != nil {
				t.Fatal(err)
			}

			if !nginx.IsUnderDirectory(enabledSite, confDir) {
				t.Error("an enabled site linked to sites-available counts as outside the configuration directory")
			}

			insideCert := filepath.Join(currentLink, "fullchain.cer")
			insideKey := filepath.Join(currentLink, "private.key")
			if _, err := LoadCertificatePair(insideCert, insideKey); err != nil {
				t.Errorf("LoadCertificatePair refused a pair inside the configuration directory: %v", err)
			}
			if _, err := GetCertInfo(insideCert); err != nil {
				t.Errorf("GetCertInfo refused a certificate inside the configuration directory: %v", err)
			}
			if _, err := readManagedCertificateFile(insideKey); err != nil {
				t.Errorf("readManagedCertificateFile refused a key inside the configuration directory: %v", err)
			}
			if !syncablePath(insideCert, confDir) {
				t.Error("a certificate inside the configuration directory is not synced")
			}
			inside := &Content{
				SSLCertificatePath:    insideCert,
				SSLCertificateKeyPath: insideKey,
				SSLCertificate:        string(pair.pem),
				SSLCertificateKey:     string(pair.keyPEM),
			}
			if !inside.MatchesFiles() {
				t.Error("MatchesFiles does not compare a pair inside the configuration directory")
			}
			payload := &ConfigPayload{}
			payload.UseExistingCertificatePaths(insideCert, insideKey)
			if payload.SSLCertificatePath != insideCert || payload.SSLCertificateKeyPath != insideKey {
				t.Errorf("renewal no longer reuses paths inside the configuration directory: %q, %q",
					payload.SSLCertificatePath, payload.SSLCertificateKeyPath)
			}

			outsideCert := filepath.Join(letsencryptLink, "fullchain.pem")
			outsideKey := filepath.Join(letsencryptLink, "privkey.pem")
			if _, err := LoadCertificatePair(outsideCert, outsideKey); err == nil {
				t.Error("LoadCertificatePair read a pair behind a link out of the configuration directory")
			}
			if _, err := GetCertInfo(outsideCert); err == nil {
				t.Error("GetCertInfo parsed a certificate behind a link out of the configuration directory")
			}
			if _, err := readManagedCertificateFile(outsideKey); !errors.Is(err, errExternalCertificatePath) {
				t.Errorf("readManagedCertificateFile read a key behind a link out of the configuration directory: %v", err)
			}
			if syncablePath(outsideCert, confDir) {
				t.Error("a certificate behind a link out of the configuration directory is synced")
			}
			payload = &ConfigPayload{}
			payload.UseExistingCertificatePaths(outsideCert, outsideKey)
			if payload.SSLCertificatePath == outsideCert || payload.SSLCertificateKeyPath == outsideKey {
				t.Errorf("renewal reuses paths behind a link out of the configuration directory: %q, %q",
					payload.SSLCertificatePath, payload.SSLCertificateKeyPath)
			}
		})
	}
}
