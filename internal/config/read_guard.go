package config

// ReadGuard decides whether a caller may see a configuration file. A read that
// returns a file's content, or anything parsed from it, runs the guard on the
// content it read before it does anything else with it, so the guard judges
// exactly what the caller would get. A nil guard allows every file.
type ReadGuard func(path string, content []byte) error

// Check runs the guard on a file.
func (guard ReadGuard) Check(path string, content []byte) error {
	if guard == nil {
		return nil
	}
	return guard(path, content)
}

// SecretFileGuard returns the guard of a caller that may not read secret
// files when withhold is set, and nil otherwise. It refuses logs and the files
// that IsSecretFile counts as secret with ErrSecretFileHiddenFromReadOnly, the rule
// GET /api/config applies. The references are scanned once, when the guard
// checks its first file, and the guard belongs to one request.
func SecretFileGuard(withhold bool) ReadGuard {
	return CallerReadGuard(withhold, false)
}

// CallerReadGuard returns the guard for a caller that may not read secret
// files (read-only service tokens) or Nginx UI data files (any service token).
// When neither applies, it returns nil.
func CallerReadGuard(withholdAllSecrets, withholdDataFiles bool) ReadGuard {
	if !withholdAllSecrets && !withholdDataFiles {
		return nil
	}
	if !withholdAllSecrets {
		return func(path string, content []byte) error {
			if IsInstallationDataFile(path, content) {
				return ErrDataFileHiddenFromServiceToken
			}
			return nil
		}
	}
	var references *SecretReferences
	var isLog LogFileMatcher
	return func(path string, content []byte) error {
		if references == nil {
			references = SecretFileReferences()
			isLog = logFileMatcher()
		}
		if isLog(path) || IsSecretFile(path, content, references) {
			return ErrSecretFileHiddenFromReadOnly
		}
		return nil
	}
}
