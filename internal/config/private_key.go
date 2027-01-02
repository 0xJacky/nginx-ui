package config

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
)

// privateKeyPEMHeader matches every PEM private key label, including RSA, EC,
// PKCS#8, encrypted and OpenSSH keys, as well as armored PGP private keys.
var privateKeyPEMHeader = regexp.MustCompile(`-----BEGIN [A-Z0-9 ]*PRIVATE KEY(?: BLOCK)?-----`)

// privateKeyPEMLine matches a PEM private key label that opens a line, as it
// does in a key file.
var privateKeyPEMLine = regexp.MustCompile(`(?m)^[ \t]*-----BEGIN [A-Z0-9 ]*PRIVATE KEY(?: BLOCK)?-----`)

// HasPrivateKeyLine reports whether a line of content opens with a PEM private
// key label. Unlike IsSecretFileContent it ignores a label inside a line, so a
// log entry that quotes one from a request does not read as a key file.
func HasPrivateKeyLine(content []byte) bool {
	return privateKeyPEMLine.Match(content)
}

// secretFileExtensions are data-file extensions reserved for secrets: private
// keys and basic auth password files.
var secretFileExtensions = map[string]struct{}{
	".key":      {},
	".htpasswd": {},
}

// IsSecretFileContent reports whether a file holds secret material judging by
// its extension or content alone. Certificates, CA bundles and ordinary
// configuration stay readable.
func IsSecretFileContent(path string, content []byte) bool {
	if _, ok := secretFileExtensions[strings.ToLower(filepath.Ext(path))]; ok {
		return true
	}
	if IsInstallationDataFile(path, content) {
		return true
	}
	return privateKeyPEMHeader.Match(content)
}

// IsSecretFile reports whether a file is secret by its extension, its content
// or a secret directive that references it. A file that a secret path built
// from variables can name is a secret as well, and when such a path can name
// any file, so is every other file. Files Nginx loads as configuration are
// exempt from both: Nginx would refuse to start if one held a password list,
// key or key set, so the variable cannot name them in a working setup.
//
// The file is looked up on the file system the references were found on.
// When that is a remote target that could not be reached, for the scan or for
// this lookup, the references may miss the directive that makes the file
// secret, so every file counts as a secret. SFTP reports no file identity, so
// on such a target a file is matched by its name and the file its symlinks
// lead to, but a hard link to a referenced file is not recognized.
func IsSecretFile(path string, content []byte, references *SecretReferences) bool {
	if IsSecretFileContent(path, content) {
		return true
	}
	if references == nil {
		return false
	}
	if references.incomplete {
		return true
	}
	fsys := references.fsys
	failures := fsys.failures()
	path = filepath.Clean(path)
	resolved, err := fsys.evalSymlinks(path)
	if err != nil {
		resolved = ""
	}
	names := []string{path}
	if resolved != "" {
		// A symlink opens the file it leads to, so that file's extension
		// counts as well.
		if IsSecretFileContent(resolved, nil) {
			return true
		}
		names = append(names, resolved)
	}
	for _, name := range names {
		if _, ok := references.files[name]; ok {
			return true
		}
	}
	if references.opensReferencedFile(path, references.files) {
		return true
	}

	variable := references.anyFile ||
		slices.ContainsFunc(names, references.matchesPattern) ||
		slices.ContainsFunc(names, func(name string) bool { _, ok := references.patternFiles[name]; return ok }) ||
		references.opensReferencedFile(path, references.patternFiles)
	if variable && !references.loadsAsConfiguration(path, resolved) {
		return true
	}
	return fsys.failedSince(failures)
}

// opensReferencedFile reports whether path opens a referenced file under
// another name. Which names open the same file depends on the file system:
// letter case and Unicode normalization, case folds that change a name's
// length, platform-specific aliases and hard links all do. No rule over the
// names covers every file system, so the file path opens is compared by
// identity with every referenced file, each of which the scan has already
// looked up once.
func (references *SecretReferences) opensReferencedFile(path string, files map[string]os.FileInfo) bool {
	if len(files) == 0 {
		return false
	}
	info, err := references.fsys.stat(path)
	return err == nil && holdsFile(files, info)
}

func holdsFile(files map[string]os.FileInfo, info os.FileInfo) bool {
	for _, file := range files {
		if file != nil && os.SameFile(info, file) {
			return true
		}
	}
	return false
}

// NamesOpenFile reports whether a secret directive names the local file that
// was opened by the absolute name path and that info describes. It follows the
// rules of IsSecretFile, which looks the file up by its name, and that may lead
// to another file by now.
func (references *SecretReferences) NamesOpenFile(path string, info os.FileInfo) bool {
	if holdsFile(references.files, info) {
		return true
	}
	variable := references.anyFile || references.matchesPattern(filepath.Clean(path)) ||
		holdsFile(references.patternFiles, info)
	return variable && !holdsFile(references.loaded, info)
}

// SecretBackupRedactor returns a transformer for configuration history entries
// that replaces the content of secret files and logs with the shared redaction
// placeholder. Editing a secret file through the configuration editor records
// its previous content as history, so history reads must follow the same rule
// as file reads.
func SecretBackupRedactor(references *SecretReferences) func(*model.ConfigBackup) model.ConfigBackup {
	isLog := logFileMatcher()
	return func(backup *model.ConfigBackup) model.ConfigBackup {
		redacted := *backup
		if isLog(backup.FilePath) || IsSecretFile(backup.FilePath, []byte(backup.Content), references) {
			redacted.Content = settings.RedactedSensitiveValue
		}
		return redacted
	}
}

// DataFileBackupRedactor returns a transformer for configuration history
// entries that redacts Nginx UI data files for write-scoped service tokens
// while keeping ordinary configuration and certificate files readable.
func DataFileBackupRedactor() func(*model.ConfigBackup) model.ConfigBackup {
	return func(backup *model.ConfigBackup) model.ConfigBackup {
		redacted := *backup
		if IsInstallationDataFile(backup.FilePath, []byte(backup.Content)) {
			redacted.Content = settings.RedactedSensitiveValue
		}
		return redacted
	}
}
