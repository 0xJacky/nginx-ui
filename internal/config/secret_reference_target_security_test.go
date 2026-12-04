package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
)

// secretLayoutFS writes a test layout either to the local disk or to the
// nginx target filesystem.
type secretLayoutFS struct {
	mkdir   func(string) error
	write   func(string, string) error
	symlink func(target, link string) error
}

var localLayoutFS = secretLayoutFS{
	mkdir:   func(dir string) error { return os.MkdirAll(dir, 0o755) },
	write:   func(path, content string) error { return os.WriteFile(path, []byte(content), 0o644) },
	symlink: os.Symlink,
}

var targetLayoutFS = secretLayoutFS{
	mkdir:   func(dir string) error { return nginx.MkdirAll(dir, 0o755) },
	write:   func(path, content string) error { return nginx.WriteFile(path, []byte(content), 0o644) },
	symlink: nginx.Symlink,
}

// writeSecretLayout lays out a configuration whose secret files have
// ordinary names: one referenced by an enabled site, one relative to the
// prefix, one only a disabled site references and one reached through a
// symlink. It returns the files expected to be secret and those expected not.
func writeSecretLayout(t *testing.T, fsys secretLayoutFS, confDir string) (secrets, ordinary []string) {
	t.Helper()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, dir := range []string{"sites-available", "sites-enabled", "conf.d", "ssl"} {
		must(fsys.mkdir(filepath.Join(confDir, dir)))
	}
	path := func(name string) string { return filepath.Join(confDir, name) }
	must(fsys.write(path("nginx.conf"), "events {}\nhttp {\n    include conf.d/*.conf;\n    include sites-enabled/*;\n}\n"))
	must(fsys.write(path("sites-available/site"), "server {\n    listen 443 ssl;\n"+
		"    ssl_password_file "+path("ssl/passwords.txt")+";\n"+
		"    auth_basic_user_file ssl/users;\n"+
		"    auth_jwt_key_file "+path("ssl/keys")+"/$host.jwks;\n}\n"))
	must(fsys.symlink(path("sites-available/site"), path("sites-enabled/site")))
	must(fsys.write(path("sites-available/off"), "server { ssl_password_file "+path("ssl/disabled.txt")+"; }\n"))
	must(fsys.write(path("conf.d/gzip.conf"), "gzip on;\n"))
	for _, name := range []string{"ssl/passwords.txt", "ssl/users", "ssl/disabled.txt", "ssl/notes.txt"} {
		must(fsys.write(path(name), "hunter2\n"))
	}
	must(fsys.symlink("../ssl/passwords.txt", path("conf.d/alias.txt")))
	must(fsys.mkdir(path("ssl/keys")))
	must(fsys.write(path("ssl/keys/example.com.jwks"), "{}\n"))
	must(fsys.write(path("ssl/keys/readme.txt"), "keys\n"))

	secrets = []string{path("ssl/passwords.txt"), path("ssl/users"), path("ssl/disabled.txt"), path("conf.d/alias.txt"), path("ssl/keys/example.com.jwks")}
	ordinary = []string{path("nginx.conf"), path("sites-available/site"), path("sites-enabled/site"), path("conf.d/gzip.conf"), path("ssl/notes.txt"), path("ssl/keys/readme.txt")}
	return secrets, ordinary
}

func requireSecretClassification(t *testing.T, references *SecretReferences, secrets, ordinary []string) {
	t.Helper()
	for _, path := range secrets {
		if !IsSecretFile(path, []byte("hunter2\n"), references) {
			t.Errorf("%s is referenced by a secret directive but was not classified as secret", path)
		}
	}
	for _, path := range ordinary {
		if IsSecretFile(path, []byte("server {}\n"), references) {
			t.Errorf("%s was classified as secret", path)
		}
	}
}

// With an SFTP target the references are read from the SSH host, where the
// files a read returns live, and classify them as on a local installation.
func TestSecretReferencesAreReadFromRemoteTarget(t *testing.T) {
	settleSearches(t)
	t.Run("local", func(t *testing.T) {
		confDir := useDataValidationRoot(t)
		secrets, ordinary := writeSecretLayout(t, localLayoutFS, confDir)
		references := SecretFileReferences()
		if references.incomplete {
			t.Fatal("local scan reported as incomplete")
		}
		requireSecretClassification(t, references, secrets, ordinary)
	})
	t.Run("remote", func(t *testing.T) {
		useRemoteConfigTarget(t)
		secrets, ordinary := writeSecretLayout(t, targetLayoutFS, remoteTargetConfDir)
		references := SecretFileReferences()
		if references.incomplete {
			t.Fatal("remote scan reported as incomplete")
		}
		requireSecretClassification(t, references, secrets, ordinary)

		redact := SecretBackupRedactor(references)
		backup := redact(&model.ConfigBackup{FilePath: secrets[0], Content: "hunter2\n"})
		if backup.Content != settings.RedactedSensitiveValue {
			t.Fatalf("history of a referenced secret was not redacted: %q", backup.Content)
		}
		backup = redact(&model.ConfigBackup{FilePath: ordinary[1], Content: "server {}\n"})
		if backup.Content != "server {}\n" {
			t.Fatalf("history of a site was redacted: %q", backup.Content)
		}
	})
}

// The references found on a remote target are kept, so a read does not scan
// the host again, until nginx-ui changes the target or they grow old.
func TestRemoteSecretReferencesAreKeptUntilTheTargetChanges(t *testing.T) {
	advance := settleSearches(t)
	root := useRemoteConfigTarget(t)
	writeSecretLayout(t, targetLayoutFS, remoteTargetConfDir)

	first := SecretFileReferences()
	if second := SecretFileReferences(); second != first {
		t.Fatal("the references were scanned again without a change")
	}

	// A site saved through nginx-ui is seen at once.
	added := filepath.Join(remoteTargetConfDir, "ssl", "added.txt")
	mustTargetWrite(t, added, "hunter2\n")
	mustTargetWrite(t, filepath.Join(remoteTargetConfDir, "sites-available", "added"),
		"server { ssl_password_file "+added+"; }\n")
	if !IsSecretFile(added, nil, SecretFileReferences()) {
		t.Fatal("a secret referenced by a site nginx-ui saved was missed")
	}

	// A change made on the host by other means is seen once they are old.
	external := filepath.Join(remoteTargetConfDir, "ssl", "external.txt")
	mustTargetWrite(t, external, "hunter2\n")
	references := SecretFileReferences()
	if err := os.WriteFile(filepath.Join(root, remoteTargetConfDir, "sites-available", "external"),
		[]byte("server { ssl_password_file "+external+"; }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if SecretFileReferences() != references {
		t.Fatal("the references were scanned again before they were old")
	}
	advance(targetSecretReferencesMaxAge)
	if !IsSecretFile(external, nil, SecretFileReferences()) {
		t.Fatal("a secret referenced by a site changed on the host was missed")
	}
}

// When the target cannot be reached for the scan, or for the lookup of the
// file, every file counts as a secret, configuration included, so read-only
// tokens are refused rather than served a file whose directive was missed.
func TestRemoteSecretScanFailureWithholdsEveryFile(t *testing.T) {
	settleSearches(t)
	useRemoteConfigTarget(t)
	_, ordinary := writeSecretLayout(t, targetLayoutFS, remoteTargetConfDir)
	lost := errors.New("connection lost")

	t.Run("scan", func(t *testing.T) {
		restore := nginx.FailTargetFilesystemForTesting(func(op, path string) error {
			if op == "ReadDir" && strings.HasPrefix(path, filepath.Join(remoteTargetConfDir, "sites-available")) {
				return lost
			}
			return nil
		})
		references := SecretFileReferences()
		restore()
		if !references.incomplete {
			t.Fatal("a scan that could not read the target was reported complete")
		}
		for _, path := range ordinary {
			if !IsSecretFile(path, []byte("server {}\n"), references) {
				t.Fatalf("%s was readable after a failed scan", path)
			}
		}
		if again := SecretFileReferences(); again == references || again.incomplete {
			t.Fatal("an incomplete scan was kept")
		}
	})

	t.Run("lookup", func(t *testing.T) {
		references := SecretFileReferences()
		requireSecretClassification(t, references, nil, ordinary)
		t.Cleanup(nginx.FailTargetFilesystemForTesting(func(op, path string) error { return lost }))
		for _, path := range ordinary {
			if !IsSecretFile(path, []byte("server {}\n"), references) {
				t.Fatalf("%s was readable while the target could not be reached", path)
			}
		}
	})
}

// The scan of a remote target does not reuse what a local scan kept.
func TestSecretPatternWalkCacheSeparatesTargets(t *testing.T) {
	local := secretPatternWalk{root: "/etc/nginx", matchRoot: "/etc/nginx"}
	remote := local
	remote.fsys = secretScanFS{target: true, generation: 1}
	patterns := []secretPathPattern{{"/etc/nginx/", ""}}
	if secretPatternWalkKey(local, patterns) == secretPatternWalkKey(remote, patterns) {
		t.Fatal("local and remote searches share a cache key")
	}
	later := remote
	later.fsys.generation = 2
	if secretPatternWalkKey(remote, patterns) == secretPatternWalkKey(later, patterns) {
		t.Fatal("a search kept before the target changed is reused after it")
	}
}

// When the target filesystem cannot be determined, the scan does not fall
// back to the local disk: every file counts as a secret.
func TestSecretReferencesWithUndeterminedTargetWithholdEveryFile(t *testing.T) {
	setNginxControlModeForTest(t, "", settings.HostModeSSH, "unknown")
	references := SecretFileReferences()
	if !references.incomplete {
		t.Fatal("references for an unknown target were reported complete")
	}
	if !IsSecretFile("/etc/nginx/nginx.conf", []byte("events {}\n"), references) {
		t.Fatal("a file was readable while the target filesystem is unknown")
	}
}
