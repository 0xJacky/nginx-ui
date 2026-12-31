package config

import "errors"

// maxIncludeReaderFiles bounds the files one IncludeReader reads. It is above
// maxConfigIncludeFiles, since the http block of nginx.conf includes every
// enabled site.
const maxIncludeReaderFiles = 16384

var errIncludeReaderLimit = errors.New("the configuration includes too many files")

// IncludedFile is a file an include statement of the nginx configuration
// names.
type IncludedFile struct {
	// Path has its symbolic links resolved.
	Path    string
	Content string
}

// IncludeReader reads the files include statements of the nginx configuration
// name, finding them the way nginx and the validation do. It is for a caller
// that parses the files itself. One reader bounds everything it reads in all.
type IncludeReader struct {
	files, bytes int
}

// Read returns the files the argument of an include statement names, in the
// order nginx reads them. The files it could read come with an error when
// another one could not be, so a caller that trusts what it finds can tell
// that something is missing.
func (r *IncludeReader) Read(pattern string) ([]IncludedFile, error) {
	matches, err := resolveIncludePattern(includeFullPath(includeBasePath(), pattern))
	if err != nil {
		return nil, err
	}
	var files []IncludedFile
	var errs []error
	for _, match := range matches {
		if r.files >= maxIncludeReaderFiles {
			errs = append(errs, errIncludeReaderLimit)
			break
		}
		r.files++
		content, err := readIncludedFile(match, maxConfigIncludeBytes-r.bytes)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		r.bytes += len(content)
		files = append(files, IncludedFile{Path: canonicalIncludePath(match), Content: string(content)})
	}
	return files, errors.Join(errs...)
}

// IsSameFile reports whether two paths lead to one file on the nginx target.
func IsSameFile(a, b string) bool {
	return canonicalIncludePath(a) == canonicalIncludePath(b)
}
