package config

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/0xJacky/Nginx-UI/internal/nginx"
)

// maxIncludeReaderFiles and maxIncludeReaderBytes bound what one IncludeReader
// reads. They are above the limits of the validation, since the http block of
// nginx.conf includes every enabled site and may include large geo files.
const (
	maxIncludeReaderFiles = 16384
	maxIncludeReaderBytes = 512 << 20
)

var errIncludeReaderLimit = errors.New("the configuration includes too many files")

// IncludedFile is a file an include statement of the nginx configuration
// names.
type IncludedFile struct {
	Path    string
	Content string
}

// IncludeReader reads the files include statements of the nginx configuration
// name, finding them the way nginx does. It is for a caller that parses the
// files itself. One reader bounds everything it reads in all.
type IncludeReader struct {
	files, bytes int
}

// Read returns the files the argument of an include statement names, in the
// order nginx reads them. The files it could read come with an error when
// another one could not be, so a caller that trusts what it finds can tell
// that something is missing.
func (r *IncludeReader) Read(pattern string) ([]IncludedFile, error) {
	matches, err := resolveIncludePatternStrict(includeFullPath(includeBasePath(), pattern))
	var files []IncludedFile
	errs := []error{err}
	for _, match := range matches {
		if r.files >= maxIncludeReaderFiles {
			errs = append(errs, errIncludeReaderLimit)
			break
		}
		r.files++
		content, err := readIncludedFileWithin(match, maxIncludeReaderBytes-r.bytes)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		r.bytes += len(content)
		files = append(files, IncludedFile{Path: match, Content: string(content)})
	}
	return files, errors.Join(errs...)
}

// SeesNginxConfig reports whether what an IncludeReader finds is what nginx
// reads, given the nginx.conf at entry: the files are the ones nginx sees, by
// the path rules implemented here, and relative includes start where nginx.conf
// is. It is false for a container or a mounted host, and for Windows.
func SeesNginxConfig(entry string) bool {
	return targetFilesystemMatchesNginx() &&
		runtime.GOOS != "windows" && nginx.TargetGOOS() != "windows" &&
		filepath.IsAbs(entry) && filepath.Dir(entry) == filepath.Clean(includeBasePath())
}

// IsSameFile reports whether two paths lead to one file on the nginx target,
// through symbolic links, as hard links, or by another case where that may be
// the same name. An error means that it cannot tell.
func IsSameFile(a, b string) (bool, error) {
	resolvedA, err := nginx.EvalSymlinks(a)
	if err != nil {
		return false, err
	}
	resolvedB, err := nginx.EvalSymlinks(b)
	if err != nil {
		return false, err
	}
	resolvedA, resolvedB = filepath.Clean(resolvedA), filepath.Clean(resolvedB)
	if resolvedA == resolvedB || targetFoldsCase() && strings.EqualFold(resolvedA, resolvedB) {
		return true, nil
	}
	infoA, err := nginx.Stat(resolvedA)
	if err != nil {
		return false, err
	}
	infoB, err := nginx.Stat(resolvedB)
	if err != nil {
		return false, err
	}
	return os.SameFile(infoA, infoB), nil
}
