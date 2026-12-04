package config

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/settings"
)

// secretFileDirectives name the files Nginx reads secrets from: session ticket
// keys, QUIC host keys, ECH keys, basic auth users and JSON Web Key Sets. A
// file one of them references is a secret whatever its name or format. The
// value tells whether Nginx evaluates variables in the argument.
var secretFileDirectives = map[string]bool{
	"ssl_session_ticket_key": false,
	"quic_host_key":          false,
	"ssl_ech_file":           false,
	"auth_basic_user_file":   true,
	"auth_jwt_key_file":      true,
}

// Every module that opens TLS connections has its own copy of these
// directives (proxy_ssl_*, grpc_ssl_*, uwsgi_ssl_*, zone_sync_ssl_*, ...), so
// they are matched by suffix. The key log holds session secrets Nginx writes.
const (
	certificateKeyDirectiveSuffix = "ssl_certificate_key"
	passwordFileDirectiveSuffix   = "ssl_password_file"
	keyLogDirectiveSuffix         = "ssl_key_log"
)

// keySourceSchemes are the certificate key values Nginx does not open as a
// file. Any other colon is part of a file name.
var keySourceSchemes = []string{"data:", "engine:"}

// storeKeySource marks a certificate key that Nginx hands to the OpenSSL store
// loader, which opens local files as well.
const storeKeySource = "store:"

const (
	// maxSecretReferenceScanSize skips files under the configuration root that
	// no include reaches and that cannot be ordinary configuration, such as a
	// GeoIP database stored next to it.
	maxSecretReferenceScanSize = 1 << 20

	// maxSecretReferenceScanBytes bounds what one scan reads through includes.
	// Files that Nginx loads through an include are read whatever their size,
	// since a large map or geo file is configuration too; this is the size the
	// include validation accepts for a whole configuration. The walk over the
	// configuration root is not charged to it: each file the walk reads is
	// small, and ordinary files under the root must not use up the budget
	// before the files only the walk reaches, such as disabled sites.
	maxSecretReferenceScanBytes = maxConfigIncludeBytes

	// maxCachedConfigSummaries bounds the summaries kept for large files.
	maxCachedConfigSummaries = 64
)

// configSummary holds what the reference scan needs from one file: the
// arguments of its secret directives and of its includes, as Nginx reads them.
// variableSecrets are the secret paths built from variables, which only name
// a file per request. definitions are the values the file assigns to
// variables, regexSubjects the values its regexes match other than the URI
// and host name, and scripting is set when it runs code that may assign
// variables.
type configSummary struct {
	secrets         []string
	variableSecrets []string
	includes        []string
	definitions     []variableDefinition
	regexSubjects   []string
	rewrites        []string
	valueIncludes   []valueInclude
	scripting       bool
}

type cachedConfigSummary struct {
	size    int64
	modTime time.Time
	summary configSummary
}

// largeConfigSummaries remembers the summary of files larger than
// maxSecretReferenceScanSize until their size or modification time changes, so
// a multi-megabyte include is tokenized once, not on every read request.
// Smaller files are cheap to read and are never cached.
var largeConfigSummaries = struct {
	sync.Mutex
	entries map[string]cachedConfigSummary
}{entries: map[string]cachedConfigSummary{}}

// SecretReferences describes the files the Nginx configuration names as
// secret files.
type SecretReferences struct {
	// files maps the absolute paths of secret files to the file each one
	// opened when the configuration was scanned, or nil where it opened none.
	files map[string]os.FileInfo
	// patterns match the files a secret path built from variables can name,
	// and patternFiles maps the files found to match them to the file each
	// one opens, like files.
	patterns     []secretPathPattern
	patternFiles map[string]os.FileInfo
	// anyFile is set when a secret path built from variables can name any
	// file. Every file that Nginx does not load as configuration then counts
	// as a secret.
	anyFile bool
	// loaded maps the files Nginx loads as configuration, the main file and
	// everything its includes reach, to the file each one opens.
	loaded map[string]os.FileInfo
	// fsys is the file system the references were found on, where files are
	// looked up again when they are classified.
	fsys secretScanFS
	// incomplete is set when the scan could not reach the target for some of
	// what it had to read, so a secret file may be missing from files.
	incomplete bool
}

// SecretFileReferences collects the absolute paths that the Nginx
// configuration names as secret files. The configuration is read the way Nginx
// reads it: tokenized with its quoting, escaping and comment rules, starting
// at the main configuration file and following every include wherever it
// leads. Files under the configuration root that no include reaches, such as
// disabled sites, are scanned as well.
//
// Relative paths resolve against the configuration prefix, as Nginx resolves
// them. Non-file key sources such as data: and engine: are skipped. A path
// built from variables names a different file per request, so it is kept as a
// pattern in which each variable stands for any text; see secretPathPatterns.
//
// The scan reads the file system Nginx runs on: the local one, or the SSH host
// when nginx-ui reaches it over SFTP. The references found there are kept for
// a short while, see targetSecretFileReferences; a scan that could not reach
// the host is marked incomplete, and IsSecretFile then counts every file as a
// secret. So does a target that cannot be determined.
func SecretFileReferences() *SecretReferences {
	local, err := nginx.UsesLocalFilesystem()
	if err != nil {
		return &SecretReferences{incomplete: true}
	}
	if !local {
		return targetSecretFileReferences()
	}
	return scanSecretFileReferences(secretScanFS{})
}

func scanSecretFileReferences(fsys secretScanFS) *SecretReferences {
	confRoot := nginx.GetConfPath()
	references := &SecretReferences{
		files:        map[string]os.FileInfo{},
		patternFiles: map[string]os.FileInfo{},
		loaded:       map[string]os.FileInfo{},
		fsys:         fsys,
	}
	if confRoot == "" {
		return references
	}

	scan := secretReferenceScan{
		fsys:       fsys,
		failures:   fsys.failures(),
		confRoot:   confRoot,
		bases:      []string{includeBasePath()},
		references: references,
		scanned:    map[string]struct{}{},
		included:   map[string]struct{}{},
		resolved:   map[string]string{},
		patterns:   map[string]struct{}{},
		walks:      map[secretPatternWalk][]secretPathPattern{},
		budget:     maxSecretReferenceScanBytes,
		walkBudget: maxSecretPatternWalkEntries,
	}
	if scan.bases[0] != confRoot {
		scan.bases = append(scan.bases, confRoot)
	}
	// Include patterns resolve on the file system Nginx runs on, through the
	// nginx target filesystem, which is the one this scan reads unless the
	// target cannot be determined.
	if _, err := nginx.UsesLocalFilesystem(); err == nil {
		scan.followIncludes = true
	}

	// The main file and its includes come first, so the files Nginx loads are
	// recorded as loaded before the walk reaches any of them.
	scan.file(mainConfigPath(confRoot), 0, true)

	// The walk does not descend into a root that is itself a symlink.
	walkRoot := confRoot
	if resolved, err := fsys.evalSymlinks(confRoot); err == nil {
		walkRoot = resolved
	}
	fsys.walkFiles(walkRoot, func(path string) bool {
		// Certificates and other data files are not parsed as directives
		// unless an include makes Nginx read them as such.
		if _, isData := dataFileExtensions[strings.ToLower(filepath.Ext(path))]; isData {
			return true
		}
		scan.file(path, maxSecretReferenceScanSize, false)
		// A target that stopped answering is not read any further.
		return !scan.failed()
	})
	if !scan.failed() {
		scan.widenVariableReferences()
		scan.matchVariableReferences()
	}
	references.incomplete = scan.failed()
	return references
}

// mainConfigPath returns the file Nginx starts reading at. With a configured
// directory and no configured file it is that directory's nginx.conf, the
// prefix includeBasePath uses too, rather than a path asked from the binary.
func mainConfigPath(confRoot string) string {
	if settings.NginxSettings.ConfigPath == "" && settings.NginxSettings.ConfigDir != "" {
		return filepath.Join(confRoot, "nginx.conf")
	}
	return nginx.GetConfEntryPath()
}

type secretReferenceScan struct {
	fsys secretScanFS
	// failures is fsys.failures when the scan began.
	failures uint64
	confRoot string
	// bases are the directories a relative secret path may resolve against.
	// The first one is the configuration prefix, which includes resolve
	// against as well.
	bases          []string
	followIncludes bool
	references     *SecretReferences
	// scanned holds the symlink-resolved path of every file already read, so
	// a file reached both by an include and by the directory walk, or through
	// an include cycle, is read once.
	scanned map[string]struct{}
	// included holds every include argument already expanded. Sites tend to
	// include the same few snippets.
	included map[string]struct{}
	// resolved holds the symlink-resolved path of every directory seen.
	resolved map[string]string
	budget   int64
	// patterns holds every variable path already recorded, by its compiled
	// form and where it is searched; walks the directories to search for
	// the files they name, and walkBudget the directory entries that search
	// may still visit.
	patterns   map[string]struct{}
	walks      map[secretPatternWalk][]secretPathPattern
	walkBudget int
	// variableValues are the secret paths built from variables, kept to be
	// widened once definitions holds the values every scanned file assigns
	// to variables, and scripting whether any of them runs code.
	variableValues []variableValue
	definitions    map[string][]variableDefinition
	regexSubjects  []string
	rewrites       []string
	valueIncludes  []valueInclude
	scripting      bool
}

// variableValue is a secret path built from variables and the directory it
// resolves against.
type variableValue struct {
	base, value string
}

// file scans one file and everything it includes. sizeLimit applies to the
// file itself when it is positive, and such a file is not charged to the
// budget; included files have no limit of their own and are charged. loaded
// tells whether Nginx loads the file, and with it everything it includes, as
// configuration.
func (scan *secretReferenceScan) file(path string, sizeLimit int64, loaded bool) {
	pending := []string{path}
	for len(pending) > 0 && !scan.failed() {
		last := len(pending) - 1
		path, pending = pending[last], pending[:last]

		if loaded {
			scan.load(path)
		}
		summary, ok := scan.summarize(path, sizeLimit)
		sizeLimit = 0
		if !ok {
			continue
		}
		for _, secret := range summary.secrets {
			for _, base := range scan.bases {
				scan.reference(includeFullPath(base, secret))
			}
		}
		for _, secret := range summary.variableSecrets {
			for _, base := range scan.bases {
				scan.variableReference(base, secret)
				scan.variableValues = append(scan.variableValues, variableValue{base: base, value: secret})
			}
		}
		if scan.definitions == nil {
			scan.definitions = map[string][]variableDefinition{}
		}
		for _, definition := range summary.definitions {
			scan.definitions[definition.name] = append(scan.definitions[definition.name], definition)
		}
		scan.regexSubjects = append(scan.regexSubjects, summary.regexSubjects...)
		scan.rewrites = append(scan.rewrites, summary.rewrites...)
		scan.valueIncludes = append(scan.valueIncludes, summary.valueIncludes...)
		scan.scripting = scan.scripting || summary.scripting
		if !scan.followIncludes {
			continue
		}
		for _, include := range summary.includes {
			if _, done := scan.included[include]; done {
				continue
			}
			scan.included[include] = struct{}{}
			matches, err := resolveIncludePattern(includeFullPath(scan.bases[0], include))
			if err != nil {
				continue
			}
			pending = append(pending, matches...)
		}
	}
}

// failed reports whether an operation of the scan could not reach the target.
func (scan *secretReferenceScan) failed() bool {
	return scan.fsys.failedSince(scan.failures)
}

func (scan *secretReferenceScan) summarize(path string, sizeLimit int64) (configSummary, bool) {
	// Stat follows symlinks, as Nginx does when it opens an enabled site.
	info, err := scan.fsys.stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return configSummary{}, false
	}
	if sizeLimit > 0 && info.Size() > sizeLimit {
		return configSummary{}, false
	}

	canonical, err := scan.evalSymlinks(path)
	if err != nil {
		canonical = filepath.Clean(path)
	}
	if _, done := scan.scanned[canonical]; done {
		return configSummary{}, false
	}

	isLarge := info.Size() > maxSecretReferenceScanSize
	if summary, ok := scan.cachedSummary(canonical, info); ok {
		scan.scanned[canonical] = struct{}{}
		return summary, true
	}

	if sizeLimit == 0 {
		// A file the budget no longer covers is left unscanned, not marked
		// as scanned, so the walk over the configuration root still reads it
		// when it is small enough.
		if info.Size() > scan.budget {
			return configSummary{}, false
		}
		scan.budget -= info.Size()
	}
	scan.scanned[canonical] = struct{}{}
	content, err := scan.fsys.readFile(path)
	if err != nil {
		return configSummary{}, false
	}

	summary := summarizeConfig(content)
	switch {
	case scan.fsys.target:
		cacheTargetConfigSummary(scan.fsys.generation, canonical, info, summary)
	case isLarge:
		cacheConfigSummary(canonical, info, summary)
	}
	return summary, true
}

// cachedSummary returns the summary kept for a file that has not changed. On
// the local file system only large files are kept; on a remote target every
// file is, since each read is a round trip to the host.
func (scan *secretReferenceScan) cachedSummary(path string, info os.FileInfo) (configSummary, bool) {
	if scan.fsys.target {
		return targetConfigSummaryFor(scan.fsys.generation, path, info)
	}
	if info.Size() > maxSecretReferenceScanSize {
		return cachedConfigSummaryFor(path, info)
	}
	return configSummary{}, false
}

func cachedConfigSummaryFor(path string, info os.FileInfo) (configSummary, bool) {
	largeConfigSummaries.Lock()
	defer largeConfigSummaries.Unlock()

	cached, ok := largeConfigSummaries.entries[path]
	if !ok || cached.size != info.Size() || !cached.modTime.Equal(info.ModTime()) {
		return configSummary{}, false
	}
	return cached.summary, true
}

func cacheConfigSummary(path string, info os.FileInfo, summary configSummary) {
	largeConfigSummaries.Lock()
	defer largeConfigSummaries.Unlock()

	if _, ok := largeConfigSummaries.entries[path]; !ok && len(largeConfigSummaries.entries) >= maxCachedConfigSummaries {
		clear(largeConfigSummaries.entries)
	}
	largeConfigSummaries.entries[path] = cachedConfigSummary{size: info.Size(), modTime: info.ModTime(), summary: summary}
}

// summarizeConfig tokenizes content the way ngx_conf_read_token does and
// returns the arguments of its secret directives and includes.
func summarizeConfig(content []byte) configSummary {
	// Nginx reads its configuration byte by byte, while the lexer decodes
	// runes and would rewrite a byte that is not valid UTF-8, such as a file
	// name in a legacy encoding. Widening every byte to the rune of the same
	// value keeps the ASCII syntax in place, and narrowing the words back
	// returns the exact bytes Nginx sees.
	word := func(value string) string { return value }
	if !utf8.Valid(content) {
		content, word = widenBytes(content), narrowRunes
	}

	var summary configSummary
	variables := variableCollector{summary: &summary, word: word}
	_ = visitConfigBlocksAsNginx(content, func(statement []string, terminator rune) error {
		variables.statement(statement, terminator)
		if len(statement) < 2 {
			return nil
		}
		argument := word(statement[1])
		if strings.EqualFold(statement[0], "include") {
			summary.includes = append(summary.includes, argument)
			return nil
		}
		paths, variable := secretFilePaths(statement[0], argument)
		if variable {
			summary.variableSecrets = append(summary.variableSecrets, paths...)
		} else {
			summary.secrets = append(summary.secrets, paths...)
		}
		return nil
	})
	return summary
}

// secretFilePaths returns the files that the first argument of a directive
// makes Nginx read a secret from, or nil if it names none. variable is set
// when the paths are built from variables that Nginx evaluates per request;
// they still hold the variables then.
func secretFilePaths(directive, argument string) (paths []string, variable bool) {
	if argument == "" {
		return nil, false
	}

	paths = []string{argument}
	hasVariables, known := secretFileDirectives[directive]
	switch {
	case strings.HasSuffix(directive, certificateKeyDirectiveSuffix):
		for _, scheme := range keySourceSchemes {
			if strings.HasPrefix(argument, scheme) {
				return nil, false
			}
		}
		uri, isStore := strings.CutPrefix(argument, storeKeySource)
		if isStore {
			paths = storeURIPaths(uri)
		}
		hasVariables = true
		// A variable may complete the store: or file: prefix, which is then
		// not part of the file name. Only the text after the last variable
		// is certain to end the name of the file opened, less any part of
		// it that may still belong to such a prefix.
		if strings.Contains(argument, "$") &&
			(!isStore && completesPrefix(argument, storeKeySource, false) ||
				isStore && completesPrefix(uri, "file://localhost/", true)) {
			fragments := splitVariables(argument)
			paths = []string{"${}" + trimKeySourcePrefix(fragments[len(fragments)-1])}
		}
	case strings.HasSuffix(directive, passwordFileDirectiveSuffix),
		strings.HasSuffix(directive, keyLogDirectiveSuffix):
	case !known:
		return nil, false
	}

	// Where Nginx evaluates variables the file is only known per request.
	// Everywhere else '$' is an ordinary character of the file name.
	return paths, hasVariables && strings.Contains(argument, "$")
}

// completesPrefix reports whether a variable in value may complete prefix:
// the text before the first variable is a proper beginning of prefix.
func completesPrefix(value, prefix string, foldCase bool) bool {
	static, _, _ := strings.Cut(value, "$")
	if len(static) >= len(prefix) {
		return false
	}
	if foldCase {
		return strings.EqualFold(static, prefix[:len(static)])
	}
	return strings.HasPrefix(prefix, static)
}

// keySourcePrefixes are the prefixes Nginx and the OpenSSL store loader remove
// from a certificate key before they open it as a file.
var keySourcePrefixes = []string{"store:file://localhost", "store:file://", "store:file:", "store:"}

// trimKeySourcePrefix removes from the start of text the longest part that
// may end one of keySourcePrefixes, ignoring letter case. What is left ends
// the name of the file opened whatever the variables before text hold.
func trimKeySourcePrefix(text string) string {
	longest := 0
	for _, prefix := range keySourcePrefixes {
		for start := range len(prefix) {
			tail := prefix[start:]
			if len(tail) > longest && len(tail) <= len(text) && strings.EqualFold(text[:len(tail)], tail) {
				longest = len(tail)
			}
		}
	}
	return text[longest:]
}

// storeURIPaths returns the files the OpenSSL store loader may open for a
// store URI. Its file loader is tried first for every URI and takes the URI
// as a path, and a file: URI names an absolute path as well. Recording a name
// that turns out to be no file costs nothing, so other schemes are not told
// apart.
func storeURIPaths(uri string) []string {
	const fileScheme = "file:"
	if len(uri) < len(fileScheme) || !strings.EqualFold(uri[:len(fileScheme)], fileScheme) {
		return []string{uri}
	}
	path := uri[len(fileScheme):]
	authority, ok := strings.CutPrefix(path, "//")
	if !ok {
		return []string{uri, path}
	}
	// With an authority the URI itself is not tried as a path.
	if len(authority) >= len("localhost/") && strings.EqualFold(authority[:len("localhost/")], "localhost/") {
		authority = authority[len("localhost"):]
	}
	return []string{authority}
}

func widenBytes(content []byte) []byte {
	widened := make([]byte, 0, len(content)+len(content)/2)
	for _, c := range content {
		widened = utf8.AppendRune(widened, rune(c))
	}
	return widened
}

func narrowRunes(value string) string {
	narrowed := make([]byte, 0, len(value))
	for _, r := range value {
		narrowed = append(narrowed, byte(r))
	}
	return string(narrowed)
}

// reference records a path the way Nginx opens it, together with the file it
// opens. The path is not cleaned before symlinks are resolved: cleaning folds
// "dir/../file" lexically, while the kernel follows ".." from wherever "dir"
// really points.
func (scan *secretReferenceScan) reference(path string) {
	scan.record(scan.references.files, path)
}

// record adds path to files the way reference describes.
func (scan *secretReferenceScan) record(files map[string]os.FileInfo, path string) {
	cleaned := filepath.Clean(path)
	if _, done := files[cleaned]; done {
		return
	}
	// Stat follows symlinks and walks ".." the way the kernel does, so this
	// is the file Nginx opens. A failed stat leaves only the name to match.
	var info os.FileInfo
	if opened, err := scan.fsys.stat(path); err == nil {
		info = opened
	}
	files[cleaned] = info
	if resolved, err := scan.evalSymlinks(path); err == nil {
		files[resolved] = info
	}
}

// load records a file Nginx loads as configuration, by name and by the file
// it opens, the way reference records a secret file.
func (scan *secretReferenceScan) load(path string) {
	info, err := scan.fsys.stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return
	}
	scan.references.loaded[filepath.Clean(path)] = info
	if resolved, err := scan.evalSymlinks(path); err == nil {
		scan.references.loaded[resolved] = info
	}
}

// evalSymlinks resolves symlinks on the scanned file system with the
// directory part remembered.
// A configuration keeps hundreds of files in a handful of directories, so
// resolving every component of every path again would dominate the scan.
func (scan *secretReferenceScan) evalSymlinks(path string) (string, error) {
	if filepath.Clean(path) != path {
		return scan.fsys.evalSymlinks(path)
	}
	info, err := scan.fsys.lstat(path)
	if err != nil {
		return "", err
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		return scan.fsys.evalSymlinks(path)
	}

	dir := filepath.Dir(path)
	resolved, ok := scan.resolved[dir]
	if !ok {
		if resolved, err = scan.fsys.evalSymlinks(dir); err != nil {
			return "", err
		}
		scan.resolved[dir] = resolved
	}
	return filepath.Join(resolved, filepath.Base(path)), nil
}
