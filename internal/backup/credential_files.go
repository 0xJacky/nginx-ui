package backup

import (
	"bytes"
	"encoding/base64"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/0xJacky/Nginx-UI/settings"
	cosysettings "github.com/uozi-tech/cosy/settings"
)

const (
	// minCredentialLength keeps a short or placeholder secret from matching
	// unrelated files. A copy of app.ini counts whatever the length.
	minCredentialLength = 8
	// minNginxCredentialLength is higher, because leaving out a configuration
	// file by mistake breaks Nginx on a new server.
	minNginxCredentialLength = 16
	// maxBackupKeyFileSize is more than a key file of writeKeyFile takes.
	maxBackupKeyFileSize = 256
)

// plainArchiveName matches the archives of custom directory tasks, which are
// not encrypted.
var plainArchiveName = regexp.MustCompile(`^` + customDirFilePrefix + `.*\.zip$`)

// workDirectoryName matches the temporary directories of a backup or restore,
// which hold its content unencrypted.
var workDirectoryName = regexp.MustCompile(`^nginx-ui-(?:backup|restore)-\d+$`)

// inWorkDirectory reports whether path is in such a directory, which only
// counts directly below the temporary directory of the system.
func inWorkDirectory(path string) bool {
	temporary := os.TempDir()
	roots := []string{temporary}
	if resolved, err := filepath.EvalSymlinks(temporary); err == nil {
		roots = append(roots, resolved)
	}
	return slices.ContainsFunc(roots, func(root string) bool {
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return false
		}
		name, _, below := strings.Cut(filepath.ToSlash(relative), "/")
		return below && workDirectoryName.MatchString(name)
	})
}

// settingsSections are the headers that tell a copy of app.ini from another
// file that uses the same value.
var settingsSections = [][]byte{[]byte("[app]"), []byte("[cluster]"), []byte("[crypto]"), []byte("[node]"), []byte("[server]")}

// credentialFiles recognizes the files that hold credentials of this
// installation. A backup that omits credentials leaves them out.
type credentialFiles struct {
	files  []os.FileInfo
	values [][]byte
	// anywhere holds the values that count in any file. The others count only
	// in a copy of app.ini.
	anywhere [][]byte
}

// newCredentialFiles recognizes the files for a custom directory archive.
func newCredentialFiles() *credentialFiles {
	master, node := settings.InstallationCredentialValues()
	return credentialFilesWith(slices.Concat(master, node), minCredentialLength)
}

// newNginxCredentialFiles recognizes them in the Nginx configuration
// directory. Nginx configuration may use the node secret itself, and a backup
// without it would not be complete, so such a file stays.
func newNginxCredentialFiles() *credentialFiles {
	master, _ := settings.InstallationCredentialValues()
	return credentialFilesWith(master, minNginxCredentialLength)
}

func credentialFilesWith(anywhere []string, minLength int) *credentialFiles {
	credentials := &credentialFiles{}
	hostKey := settings.NginxSettings.HostPrivateKeyPath
	if hostKey == "" {
		hostKey = settings.DefaultHostPrivateKeyPath
	}
	for _, path := range []string{cosysettings.ConfPath, hostKey} {
		if info, err := os.Stat(path); path != "" && err == nil {
			credentials.files = append(credentials.files, info)
		}
	}
	for _, value := range anywhere {
		if len(value) >= minLength {
			credentials.anywhere = append(credentials.anywhere, []byte(value))
		}
	}
	master, node := settings.InstallationCredentialValues()
	for _, value := range slices.Concat(master, node) {
		credentials.values = append(credentials.values, []byte(value))
	}
	return credentials
}

// contains reports whether the file at path is the configuration or the SSH
// key of this installation, holds one of its secrets, or opens another
// backup. An earlier archive of a custom directory counts as well, because it
// is not encrypted and may hold any of them.
func (credentials *credentialFiles) contains(path string, info os.FileInfo) (bool, error) {
	if !info.Mode().IsRegular() {
		return false, nil
	}
	for _, file := range credentials.files {
		if os.SameFile(info, file) {
			return true, nil
		}
	}
	if plainArchiveName.MatchString(filepath.Base(path)) || inWorkDirectory(path) {
		return true, nil
	}

	file, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer file.Close()
	if info.Size() <= maxBackupKeyFileSize {
		content, err := io.ReadAll(io.LimitReader(file, maxBackupKeyFileSize))
		if err != nil {
			return false, err
		}
		if isBackupKey(string(content)) {
			return true, nil
		}
		if _, err := file.Seek(0, io.SeekStart); err != nil {
			return false, err
		}
	}
	return credentials.repeatedIn(file)
}

// repeatedIn reports whether file holds one of the secrets.
func (credentials *credentialFiles) repeatedIn(file io.ReadSeeker) (bool, error) {
	if found, err := streamContainsAny(file, credentials.anywhere); found || err != nil {
		return found, err
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return false, err
	}
	found, err := streamContainsAny(file, settingsSections)
	if !found || err != nil {
		return false, err
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return false, err
	}
	return streamContainsAny(file, credentials.values)
}

// isBackupKey reports whether content is the key and IV writeKeyFile stores.
func isBackupKey(content string) bool {
	encodedKey, encodedIV, found := strings.Cut(strings.TrimSpace(content), ":")
	if !found {
		return false
	}
	key, keyErr := base64.StdEncoding.DecodeString(encodedKey)
	iv, ivErr := base64.StdEncoding.DecodeString(encodedIV)
	return keyErr == nil && ivErr == nil && len(key) == 32 && len(iv) == 16
}

// streamContainsAny reports whether reader holds one of values. Blocks overlap
// by the longest value, so a match across two reads is found.
func streamContainsAny(reader io.Reader, values [][]byte) (bool, error) {
	longest := 0
	for _, value := range values {
		longest = max(longest, len(value))
	}
	if longest == 0 {
		return false, nil
	}

	buffer := make([]byte, longest+64<<10)
	kept := 0
	for {
		read, err := io.ReadFull(reader, buffer[kept:])
		block := buffer[:kept+read]
		for _, value := range values {
			if bytes.Contains(block, value) {
				return true, nil
			}
		}
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		kept = copy(buffer, block[len(block)-longest:])
	}
}
