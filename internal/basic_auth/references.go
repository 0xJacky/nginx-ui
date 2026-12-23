package basic_auth

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/internal/nginx/textedit"
	"github.com/uozi-tech/cosy/logger"
)

const (
	sitesDir = "sites-available"
	// maxConfigFileBytes keeps a huge file from filling the memory.
	maxConfigFileBytes = 64 << 20
)

// scannedDirs hold the configuration files that are read even when no other
// file includes them, so a disabled site still counts as a user of a file.
var scannedDirs = []string{sitesDir, "conf.d", "snippets"}

// Reference is one use of a managed password file in the configuration.
type Reference struct {
	// File is the configuration file, relative to the configuration directory
	// when it is below it.
	File string `json:"file"`
	// Site is the name of the site when the file is one, otherwise empty.
	Site string `json:"site"`
	// Server is the index of the server block, or -1 outside every server.
	Server     int    `json:"server"`
	ServerName string `json:"server_name"`
	// Location is empty when the whole server is protected.
	Location string `json:"location,omitempty"`
	Slug     string `json:"slug"`
}

// configFile is one scanned configuration file.
type configFile struct {
	refs     []Reference
	includes []*configFile
}

// scanner reads configuration files and what they include, each file once.
type scanner struct {
	files map[string]*configFile
	// dirs holds the directories globs list, and whether they are directories.
	dirs   map[string]bool
	errors []error
}

func newScanner() *scanner {
	return &scanner{files: map[string]*configFile{}, dirs: map[string]bool{}}
}

func (s *scanner) fail(path string, err error) {
	// Nginx cannot use a missing file, a directory or a link to itself either.
	if os.IsNotExist(err) || errors.Is(err, nginx.ErrNotRegularFile) ||
		errors.Is(err, syscall.ENOTDIR) || errors.Is(err, syscall.ELOOP) {
		return
	}
	logger.Warnf("Reading %s for password file references failed: %v", path, err)
	s.errors = append(s.errors, fmt.Errorf("%s: %w", displayPath(path), err))
}

// read scans the file at path. canonical is the path without symbolic links.
func (s *scanner) read(path, canonical string) *configFile {
	if file, ok := s.files[canonical]; ok {
		return file
	}
	file := &configFile{}
	s.files[canonical] = file
	content, err := nginx.ReadRegularFile(path, maxConfigFileBytes)
	if err != nil {
		s.fail(path, err)
		return file
	}
	s.scan(file, string(content))
	for i := range file.refs {
		file.refs[i].File = displayPath(path)
	}
	return file
}

func (s *scanner) scan(file *configFile, content string) {
	file.refs = ReferencesIn(content)
	if !strings.Contains(strings.ToLower(content), "include") {
		return
	}
	var paths []string
	config.IncludeWalk{
		Visit: func([]string, string, int) {},
		// The walk only resolves the includes. The files are read here, so that
		// a file many sites include is read once.
		Allow: func(path string) (string, bool) {
			paths = append(paths, path)
			return "", false
		},
		AllowDir: s.canList,
		Failed:   s.fail,
	}.Run("", []byte(content))
	for _, path := range paths {
		file.includes = append(file.includes, s.read(path, canonicalPath(path)))
	}
}

// canList reports whether a glob can list dir. The glob itself takes a
// directory that cannot be read for an empty one.
func (s *scanner) canList(dir string) bool {
	if isDir, ok := s.dirs[dir]; ok {
		return isDir
	}
	info, err := nginx.Stat(dir)
	isDir := err == nil && info.IsDir()
	if isDir {
		_, err = nginx.ReadDir(dir)
	}
	if err != nil {
		s.fail(dir, err)
	}
	s.dirs[dir] = isDir
	return isDir
}

// slugs returns the password files that file uses, itself or through the files
// it includes.
func (file *configFile) slugs() []string {
	var slugs []string
	seen := map[*configFile]bool{}
	var walk func(file *configFile)
	walk = func(file *configFile) {
		if seen[file] {
			return
		}
		seen[file] = true
		for _, ref := range file.refs {
			if !slices.Contains(slugs, ref.Slug) {
				slugs = append(slugs, ref.Slug)
			}
		}
		for _, included := range file.includes {
			walk(included)
		}
	}
	walk(file)
	return slugs
}

// Usage tells where the managed password files are used.
type Usage struct {
	// References holds every use, each file listed once.
	References []Reference
	sites      map[string]*configFile
	err        error
}

// Err reports the files that could not be read. They may use a password file.
func (u *Usage) Err() error {
	return u.err
}

// SitesUsing returns the names of the sites that use a password file,
// themselves or through a file they include.
func (u *Usage) SitesUsing(slug string) []string {
	var sites []string
	for name, file := range u.sites {
		if slices.Contains(file.slugs(), slug) {
			sites = append(sites, name)
		}
	}
	slices.Sort(sites)
	return sites
}

// ScanUsage looks for uses of the managed password files in the sites, disabled
// ones included, conf.d, the snippets, the main configuration file and all
// files these include.
func ScanUsage() *Usage {
	s := newScanner()
	usage := &Usage{sites: map[string]*configFile{}}

	type root struct{ path, canonical, site string }
	var roots []root
	for _, name := range scannedDirs {
		dir := nginx.GetConfPath(name)
		entries, err := nginx.ReadDir(dir)
		if err != nil {
			s.fail(dir, err)
			continue
		}
		canonicalDir := canonicalPath(dir)
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			r := root{path: filepath.Join(dir, entry.Name()), canonical: filepath.Join(canonicalDir, entry.Name())}
			if !entry.Type().IsRegular() {
				r.canonical = canonicalPath(r.path)
			}
			if name == sitesDir {
				r.site = entry.Name()
			}
			roots = append(roots, r)
		}
	}
	if entry := nginx.GetConfEntryPath(); entry != "" {
		roots = append(roots, root{path: entry, canonical: canonicalPath(entry)})
	}

	for _, r := range roots {
		file := s.read(r.path, r.canonical)
		if r.site == "" {
			continue
		}
		usage.sites[r.site] = file
		for i := range file.refs {
			file.refs[i].Site = r.site
		}
	}
	for _, canonical := range slices.Sorted(maps.Keys(s.files)) {
		usage.References = append(usage.References, s.files[canonical].refs...)
	}
	usage.err = errors.Join(s.errors...)
	return usage
}

func canonicalPath(path string) string {
	if resolved, err := nginx.EvalSymlinks(path); err == nil {
		path = resolved
	}
	return filepath.Clean(path)
}

func displayPath(path string) string {
	path = filepath.Clean(path)
	if rel, err := filepath.Rel(nginx.GetConfPath(), path); err == nil && filepath.IsLocal(rel) {
		path = rel
	}
	return filepath.ToSlash(path)
}

// ReferencesIn returns every use of a managed password file in one
// configuration file, at any depth. Text that cannot be parsed uses each file
// whose path it contains: Nginx may understand what the parser does not, and
// the file must not be deleted while somebody repairs the configuration.
func ReferencesIn(content string) []Reference {
	roots, err := parse(content)
	if err != nil {
		return referencesInText(content)
	}

	servers := map[*textedit.Statement]int{}
	for i, server := range textedit.ServerBlocks(roots) {
		servers[server] = i
	}
	var refs []Reference
	var walk func(children []*textedit.Statement, in Reference)
	walk = func(children []*textedit.Statement, in Reference) {
		for _, st := range children {
			if st.Name == directiveUserFile {
				if slug, ok := SlugFromPath(st.Arg(0)); ok {
					ref := in
					ref.Slug = slug
					refs = append(refs, ref)
				}
			}
			if !st.HasBody() {
				continue
			}
			inner := in
			if index, ok := servers[st]; ok {
				inner = Reference{Server: index, ServerName: serverName(st.Children)}
			} else if st.Name == "location" {
				inner.Location = textedit.LocationPath(st)
			}
			walk(st.Children, inner)
		}
	}
	walk(roots, Reference{Server: -1})
	return refs
}

func referencesInText(content string) []Reference {
	var refs []Reference
	for _, match := range textPattern.FindAllStringSubmatch(content, -1) {
		ref := Reference{Server: -1, Slug: match[1]}
		if !slices.Contains(refs, ref) {
			refs = append(refs, ref)
		}
	}
	return refs
}

// Slugs returns every managed password file a configuration uses, itself or
// through the files it includes.
func Slugs(content string) []string {
	file := &configFile{}
	newScanner().scan(file, content)
	return file.slugs()
}

// FilterReferences keeps the references to one password file.
func FilterReferences(refs []Reference, slug string) []Reference {
	result := []Reference{}
	for _, ref := range refs {
		if ref.Slug == slug {
			result = append(result, ref)
		}
	}
	return result
}

func describeReferences(refs []Reference) string {
	parts := make([]string, 0, len(refs))
	for _, ref := range refs {
		part := "file " + ref.File
		if ref.Site != "" {
			part = "site " + ref.Site
		}
		if ref.Location != "" {
			part += " (location " + ref.Location + ")"
		}
		if !slices.Contains(parts, part) {
			parts = append(parts, part)
		}
	}
	return strings.Join(parts, ", ")
}
