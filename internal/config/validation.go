package config

import (
	"errors"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/internal/ngxconf/lexer"
	"github.com/0xJacky/Nginx-UI/internal/ngxconf/lua"
	"github.com/samber/lo"
	"github.com/uozi-tech/cosy"
)

var allowedConfigBaseNames = map[string]struct{}{
	"nginx.conf":     {},
	"mime.types":     {},
	"fastcgi_params": {},
	"fastcgi.conf":   {},
	"scgi_params":    {},
	"uwsgi_params":   {},
	"proxy_params":   {},
	"koi-utf":        {},
	"koi-win":        {},
	"win-utf":        {},
}

// dataFileExtensions are non-directive files that live next to the
// configuration, such as TLS certificates, keys and basic auth files. They are
// allowed outside the managed directories but never parsed as Nginx directives.
var dataFileExtensions = map[string]struct{}{
	".pem":       {},
	".crt":       {},
	".cer":       {},
	".key":       {},
	".csr":       {},
	".crl":       {},
	".ca-bundle": {},
	".htpasswd":  {},
}

var managedConfigDirs = map[string]struct{}{
	"sites-available":   {},
	"sites-enabled":     {},
	"streams-available": {},
	"streams-enabled":   {},
}

// Keep managed site/stream names flexible for common host-based naming such as
// example.com, while still rejecting obviously unsafe non-config extensions.
var blockedManagedConfigExtensions = map[string]struct{}{
	".html":   {},
	".htm":    {},
	".css":    {},
	".js":     {},
	".jsx":    {},
	".ts":     {},
	".tsx":    {},
	".json":   {},
	".xml":    {},
	".svg":    {},
	".map":    {},
	".woff":   {},
	".woff2":  {},
	".ttf":    {},
	".eot":    {},
	".otf":    {},
	".png":    {},
	".jpg":    {},
	".jpeg":   {},
	".gif":    {},
	".ico":    {},
	".webp":   {},
	".bmp":    {},
	".tiff":   {},
	".avif":   {},
	".zip":    {},
	".tar":    {},
	".gz":     {},
	".bz2":    {},
	".xz":     {},
	".rar":    {},
	".7z":     {},
	".pdf":    {},
	".doc":    {},
	".docx":   {},
	".xls":    {},
	".xlsx":   {},
	".ppt":    {},
	".pptx":   {},
	".mp3":    {},
	".mp4":    {},
	".avi":    {},
	".mov":    {},
	".wmv":    {},
	".flv":    {},
	".webm":   {},
	".ogg":    {},
	".wav":    {},
	".exe":    {},
	".dll":    {},
	".so":     {},
	".dylib":  {},
	".bin":    {},
	".py":     {},
	".rb":     {},
	".php":    {},
	".java":   {},
	".go":     {},
	".rs":     {},
	".c":      {},
	".cpp":    {},
	".h":      {},
	".hpp":    {},
	".sh":     {},
	".bat":    {},
	".ps1":    {},
	".db":     {},
	".sqlite": {},
	".sql":    {},
	".csv":    {},
	".yml":    {},
	".yaml":   {},
	".toml":   {},
	".md":     {},
	".txt":    {},
	".log":    {},
	".lock":   {},
	".pl":     {},
}

var blockedConfigDirectives = map[string]struct{}{
	"js_access":                         {},
	"js_body_filter":                    {},
	"js_content":                        {},
	"js_fetch_buffer_size":              {},
	"js_fetch_ciphers":                  {},
	"js_fetch_keepalive":                {},
	"js_fetch_keepalive_requests":       {},
	"js_fetch_keepalive_time":           {},
	"js_fetch_keepalive_timeout":        {},
	"js_fetch_max_response_buffer_size": {},
	"js_fetch_protocols":                {},
	"js_fetch_proxy":                    {},
	"js_fetch_timeout":                  {},
	"js_fetch_trusted_certificate":      {},
	"js_fetch_verify":                   {},
	"js_fetch_verify_depth":             {},
	"js_filter":                         {},
	"js_header_filter":                  {},
	"js_import":                         {},
	"js_include":                        {},
	"js_load_http_native_module":        {},
	"js_load_stream_native_module":      {},
	"js_path":                           {},
	"js_periodic":                       {},
	"js_preload_object":                 {},
	"js_preread":                        {},
	"js_set":                            {},
	"js_shared_dict_zone":               {},
	"js_var":                            {},
	"perl":                              {},
	"perl_modules":                      {},
	"perl_require":                      {},
	"perl_set":                          {},
	// ngx_http_lua and ngx_stream_lua run init_by_lua* in the master
	// process, usually root, while the configuration is loaded, and the
	// master's Lua VM loads resty.core through lua_package_path and
	// lua_package_cpath before that; see isBlockedConfigDirective.
	"init_by_lua":       {},
	"init_by_lua_block": {},
	"init_by_lua_file":  {},
	"lua_package_path":  {},
	"lua_package_cpath": {},
}

var blockedDynamicModules = []string{
	"ngx_http_js_module.so",
	"ngx_stream_js_module.so",
	"ngx_http_perl_module.so",
}

// nginxWritePathDirectives name a file or directory as their first argument
// that nginx creates and fills, partly with request data: log files, the pid
// and lock files, the core dump directory, profiles, stored responses, the
// upstream state file and the state directories of the ACME and mgmt
// modules. The *_temp_path, *_cache_path and *ssl_key_log directives are
// matched by suffix, and keyval_zone names its file in a state= parameter;
// see nginxWritePathArguments. Each of them is restricted when it points
// into the modules directory, or into a directory includes read without the
// step-up such as the configuration directory (see
// nginxPathPolicy.writesIntoProtectedDir), and, where the master process
// writes the path as root, when it points anywhere outside nginx's own log
// and temp directories (see nginxPathPolicy.writesOutsideAllowedDirs).
var nginxWritePathDirectives = map[string]struct{}{
	"access_log":                {},
	"error_log":                 {},
	"pid":                       {},
	"lock_file":                 {},
	"working_directory":         {},
	"google_perftools_profiles": {},
	"proxy_store":               {},
	"fastcgi_store":             {},
	"uwsgi_store":               {},
	"scgi_store":                {},
	"state":                     {},
	"state_path":                {},
}

// RestrictedDirective names one restricted statement and the configuration
// file it was found in.
type RestrictedDirective struct {
	// Directive is the statement's name, such as "js_import", or
	// "load_module" for a restricted dynamic module.
	Directive string `json:"directive"`
	// File is the configuration file holding the statement: the file being
	// saved for a statement in the edited content, and the included file
	// otherwise.
	File string `json:"file"`
}

// RestrictionReason says why a restricted statement needs the step-up, so the
// confirmation can explain it. The frontend knows these values; see
// app/src/composables/useRestrictedDirectives.ts.
type RestrictionReason string

const (
	// RestrictionCode loads, sets up or runs code or commands in Nginx.
	RestrictionCode RestrictionReason = "code"
	// RestrictionPrivileges gives the Nginx processes more rights.
	RestrictionPrivileges RestrictionReason = "privileges"
	// RestrictionModulePath loads a module that is not installed in the
	// modules directory.
	RestrictionModulePath RestrictionReason = "module_path"
	// RestrictionLogPath and RestrictionWritePath write a log, or another
	// file or directory, to a path that needs the step-up.
	RestrictionLogPath   RestrictionReason = "log_path"
	RestrictionWritePath RestrictionReason = "write_path"
	// RestrictionIncludePath includes files from outside the trusted
	// directories.
	RestrictionIncludePath RestrictionReason = "include_path"
	// RestrictionContainerSocket connects to a container runtime's control
	// socket.
	RestrictionContainerSocket RestrictionReason = "container_socket"
)

// RestrictedStatement is a RestrictedDirective with why it is restricted.
type RestrictedStatement struct {
	RestrictedDirective
	// Reason is empty when it is not known.
	Reason RestrictionReason `json:"reason,omitempty"`
	// Path is the path the statement is restricted for. It is set only for
	// the file being saved: the caller may not be able to read an included
	// file.
	Path string `json:"path,omitempty"`
}

// RestrictedDirectiveError marks a validation that failed only because the
// configuration holds a restricted js_*, perl*, RTMP exec* or load_module
// statement, a Lua statement that acts in the master process while nginx
// loads the configuration (init_by_lua, init_by_lua_block, init_by_lua_file,
// lua_package_path, lua_package_cpath), a statement that makes nginx write
// files into its modules directory, or as root outside its log and temp
// directories, an OpenSSL engine, "master_process off", worker processes in
// a privileged group, or an upstream address that is a container runtime's
// control socket.
// Such a statement loads code into the Nginx worker or the root master, or
// hands it root-equivalent access, which an interactive administrator may
// still have a reason to deploy, so the API turns this error into a
// two-factor step-up instead of a flat rejection. It wraps the cosy error
// that every caller which cannot step up — a cluster node, a service token,
// MCP — gets as its response.
//
// "user root" is rejected without this type on purpose: it makes the worker
// processes run as root rather than adding to what they can do, and no
// step-up unlocks it.
type RestrictedDirectiveError struct {
	// Found is the statement that stopped the validation.
	Found RestrictedDirective
	err   error
}

func (e *RestrictedDirectiveError) Error() string {
	return e.err.Error()
}

func (e *RestrictedDirectiveError) Unwrap() error {
	return e.err
}

// validateOptions carries the per-request decisions a caller may make about
// the directive denylist. Its zero value is the behavior every caller had
// before the step-up existed.
type validateOptions struct {
	// allowRestricted keeps the restricted js_*, perl* and load_module
	// statements instead of rejecting them. Only a request that passed the
	// two-factor step-up may set it.
	allowRestricted bool
	// found collects every restricted statement the walk meets, including
	// the ones allowRestricted lets through, so a caller can report what a
	// save would enable.
	found *[]RestrictedStatement
	// paths decides which load_module and file writing statements point
	// outside, or into, the nginx modules directory. One policy is shared by
	// the edited file and every file it includes.
	paths *nginxPathPolicy
	// existing holds the restricted statements of the configuration a
	// generated file is derived from. A restricted statement it holds passes
	// without allowRestricted; see ValidateDerivedConfigFile.
	existing *sourceStatements
	// record collects every restricted statement the walk meets, keyed the
	// way existing is. A walk with record set only collects: it skips the
	// content check and goes on past every error, see recordSourceStatements.
	record *sourceStatements
	// statement is the statement being checked, set while existing or
	// record is in use.
	statement *statementRef
	// skipDataContent leaves out the UTF-8 and control character check of
	// one file, for a file a derived configuration did not write; see
	// ValidateDerivedConfigFile.
	skipDataContent bool
	// refuseDataDirServe refuses root and alias statements that can serve
	// Nginx UI's data directory (or a parent or symlink of it). Enabled for
	// service tokens; interactive administrators are not restricted.
	refuseDataDirServe bool
	// skipIncludedDataDirServe skips refuseDataDirServe on depth > 0 included
	// files when editing an existing file left every include, block context,
	// variable-defining directive, and root/alias/server_name statement
	// unchanged relative to the on-disk file.
	skipIncludedDataDirServe bool
}

// sourceStatements are the restricted statements of the configuration a
// generated file is derived from, with what the walk over it found.
type sourceStatements struct {
	keys map[string]struct{}
	// rawContent is set when the source, or a file it includes, holds bytes
	// the content check refuses, such as a comment in another encoding. A
	// generated file copying from it may hold them as well.
	rawContent bool
}

func newSourceStatements() *sourceStatements {
	return &sourceStatements{keys: make(map[string]struct{})}
}

func (s *sourceStatements) has(key string) bool {
	if s == nil {
		return false
	}
	_, ok := s.keys[key]
	return ok
}

// The two walks of validation read the same statements with different
// escape handling, and judge them by different rules, so a statement is keyed
// together with the walk that judged it.
const (
	strictStatementWalk = 's'
	nginxStatementWalk  = 'n'
)

// statementRef is a statement as restrictedDirectiveFound keys it: the walk
// that judged it, its words as nginx reads them and, for a *_by_lua_block,
// the code of the block.
type statementRef struct {
	walk    byte
	values  []string
	lua     bool
	luaCode string
}

// key identifies the statement exactly as nginx reads it. The words are the
// values nginx's own escape handling gives, and Lua code is compared in the
// form the configuration dumper writes it, which a generated file carries.
// Every part is written with its length, so no two statements share a key
// whatever bytes their words hold.
func (ref *statementRef) key() string {
	var key strings.Builder
	key.WriteByte(ref.walk)
	writePart := func(part string) {
		key.WriteString(strconv.Itoa(len(part)))
		key.WriteByte(':')
		key.WriteString(part)
	}
	for _, word := range ref.values {
		writePart(word)
	}
	if ref.lua {
		key.WriteByte('{')
		writePart(canonicalLuaCode(ref.luaCode))
	}
	return key.String()
}

// canonicalLuaCode returns Lua code formatted without a starting
// indentation. The dumper formats the code of a *_by_lua_block when a
// generated file copies it, and formatting is idempotent, so the code of the
// source and of its copy compare equal; the lines of a long string are kept
// as written. This trusts the formatter to keep what the code does, which
// holds for the generated copy: it is the dumper's own output of the
// source's code, and nothing else writes Lua code into it.
func canonicalLuaCode(code string) string {
	formatted, _ := lua.Format(code, lua.Options{})
	return strings.TrimSpace(formatted)
}

// forStatement returns opts for checking one statement, carrying the
// statement when a caller compares restricted statements.
func (opts validateOptions) forStatement(walk byte, source statementSource) validateOptions {
	if opts.existing == nil && opts.record == nil {
		return opts
	}
	opts.statement = &statementRef{walk: walk, values: source.values, lua: source.lua, luaCode: source.luaCode}
	return opts
}

func ValidateConfigFile(path string, content string) error {
	return validateConfigFile(path, []byte(content), validateOptions{})
}

func ValidateConfigFileBytes(path string, content []byte) error {
	return validateConfigFile(path, content, validateOptions{})
}

// ValidateConfigFileWithRestricted is ValidateConfigFile with the restricted
// js_*, perl* and load_module denylist lifted when allowRestricted is set.
// Only a request that passed the two-factor step-up may set it; every other
// caller keeps using ValidateConfigFile.
func ValidateConfigFileWithRestricted(path string, content string, allowRestricted bool) error {
	return validateConfigFile(path, []byte(content), validateOptions{allowRestricted: allowRestricted})
}

// ValidateConfigFileForServiceToken is ValidateConfigFile with the data
// directory serving check enabled for service token callers.
func ValidateConfigFileForServiceToken(path string, content string) error {
	return validateConfigFile(path, []byte(content), validateOptions{refuseDataDirServe: true})
}

// ValidateConfigFileForCaller validates a configuration file for either an
// interactive administrator or a service token. Service tokens never receive
// allowRestricted and are additionally refused from serving Nginx UI's data
// directory via root or alias.
func ValidateConfigFileForCaller(path string, content string, allowRestricted, serviceToken bool) error {
	if serviceToken {
		return validateConfigFile(path, []byte(content), validateOptions{refuseDataDirServe: true})
	}
	return validateConfigFile(path, []byte(content), validateOptions{allowRestricted: allowRestricted})
}

// ValidateConfigDataDirServe checks only whether content or any file it
// includes configures root or alias to serve Nginx UI's data directory.
// Used when a service token activates, renames, or duplicates an existing file.
func ValidateConfigDataDirServe(path string, content []byte) error {
	opts := validateOptions{
		allowRestricted:    true,
		refuseDataDirServe: true,
		skipDataContent:    true,
		paths:              &nginxPathPolicy{},
	}
	opts.paths.prefetchStatements(path, content, true)
	return validateConfigIncludes(path, content, opts)
}

// ValidateConfigPathDataDirServe checks an existing file or directory of files
// on disk before a service token enables, renames, or duplicates it.
func ValidateConfigPathDataDirServe(path string) error {
	return validateConfigPathDataDirServe(path, map[string]struct{}{})
}

func validateConfigPathDataDirServe(path string, visited map[string]struct{}) error {
	info, err := nginx.Stat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		content, err := nginx.ReadFile(path)
		if err != nil {
			return err
		}
		return ValidateConfigDataDirServe(path, content)
	}
	visitKey := filepath.Clean(path)
	if resolved, err := nginx.EvalSymlinks(path); err == nil {
		visitKey = filepath.Clean(resolved)
	}
	if _, seen := visited[visitKey]; seen {
		return nil
	}
	visited[visitKey] = struct{}{}
	entries, err := nginx.ReadDir(path)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		childPath := filepath.Join(path, entry.Name())
		if err := validateConfigPathDataDirServe(childPath, visited); err != nil {
			return err
		}
	}
	return nil
}

// FindRestrictedDirectives reports the restricted statements in content and
// in the files it includes, in the order Nginx reads them and without
// repeating a directive from the same file. It walks exactly as validation
// does, so it names the files validation reaches.
//
// The second value is false when the walk could not finish — an include that
// changed since the content was validated, a limit, a cycle — so a caller can
// tell "this configuration holds none" from "this walk could not say". An
// audit record must not read an aborted walk as a clean one.
func FindRestrictedDirectives(path string, content string) ([]RestrictedDirective, bool) {
	statements, complete := FindRestrictedStatements(path, content)
	return RestrictedDirectivesOf(statements), complete
}

// FindRestrictedStatements is FindRestrictedDirectives with why each
// statement is restricted. A directive restricted for several reasons or
// paths is reported once for each of them.
func FindRestrictedStatements(path string, content string) ([]RestrictedStatement, bool) {
	found := make([]RestrictedStatement, 0, 1)
	err := validateConfigFile(path, []byte(content), validateOptions{allowRestricted: true, found: &found})

	return lo.Uniq(found), err == nil
}

// RestrictedDirectivesOf returns the directives of statements in the same
// order, without repeating a directive from the same file.
func RestrictedDirectivesOf(statements []RestrictedStatement) []RestrictedDirective {
	directives := make([]RestrictedDirective, 0, len(statements))
	for _, statement := range statements {
		directives = append(directives, statement.RestrictedDirective)
	}

	return lo.Uniq(directives)
}

func validateConfigFile(path string, content []byte, opts validateOptions) error {
	if opts.paths == nil {
		opts.paths = &nginxPathPolicy{}
	}

	if err := ValidateConfigFilename(path); err != nil {
		return err
	}

	// Where the target resolves paths, everything this validation compares
	// goes to it in one report: the file itself and the paths the write and
	// include statements of the file and its includes name.
	dataFile := IsDataFile(path)
	if !dataFile {
		opts.paths.prefetchStatements(path, content, true)
	}

	// Validation precedes every write of a file, so this is where the
	// modules directory is kept out of reach. ValidateConfigFilename itself
	// only checks the name and where the path resolves, so walks over many
	// files can still call it.
	if err := opts.paths.validateConfigWritePath(path); err != nil {
		return err
	}

	if dataFile {
		return ValidateDataFileContent(path, content)
	}

	if opts.refuseDataDirServe && path != "" && !opts.skipIncludedDataDirServe {
		if newSig, hasInclude, ok := dataDirIncludeContextSignature(content); ok && hasInclude {
			if existingContent, err := nginx.ReadFile(path); err == nil {
				if existingSig, _, ok := dataDirIncludeContextSignature(existingContent); ok && existingSig == newSig {
					opts.skipIncludedDataDirServe = true
				}
			}
		}
	}

	return validateConfigIncludes(path, content, opts)
}

// IsDataFile reports whether path is a certificate, key or similar data file
// outside the site and stream directories. Such files are stored verbatim.
func IsDataFile(path string) bool {
	confPath := filepath.Clean(nginx.GetConfPath())
	cleanPath := filepath.Clean(path)
	if !nginx.IsUnderDirectory(cleanPath, confPath) {
		return false
	}

	if _, ok := dataFileExtensions[strings.ToLower(filepath.Ext(cleanPath))]; !ok {
		return false
	}

	relativePath, err := filepath.Rel(confPath, cleanPath)
	if err != nil {
		return false
	}

	firstSegment := strings.ToLower(strings.SplitN(filepath.ToSlash(relativePath), "/", 2)[0])
	_, managed := managedConfigDirs[firstSegment]

	return !managed
}

// ValidateDataContent only checks that a data file is plain text without
// control characters, since it holds no Nginx directives.
func ValidateDataContent(content []byte) error {
	if !utf8.Valid(content) {
		return ErrConfigContentMustBeUTF8Text
	}

	for remaining := content; len(remaining) > 0; {
		r, size := utf8.DecodeRune(remaining)
		if unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' {
			return ErrConfigContentHasControlChars
		}
		remaining = remaining[size:]
	}

	return nil
}

func ValidateConfigFilename(path string) error {
	confPath := filepath.Clean(nginx.GetConfPath())
	cleanPath := filepath.Clean(path)
	if !nginx.IsUnderDirectory(cleanPath, confPath) {
		return cosy.WrapErrorWithParams(ErrPathIsNotUnderTheNginxConfDir, cleanPath, confPath)
	}

	baseName := filepath.Base(cleanPath)
	if baseName == "." || baseName == string(filepath.Separator) || baseName == "" {
		return cosy.WrapErrorWithParams(ErrConfigFilenameNotAllowed, baseName)
	}

	lowerBaseName := strings.ToLower(baseName)
	if strings.ToLower(filepath.Ext(baseName)) == ".conf" {
		return nil
	}

	if _, ok := allowedConfigBaseNames[lowerBaseName]; ok {
		return nil
	}

	if IsDataFile(cleanPath) {
		return nil
	}

	relativePath, err := filepath.Rel(confPath, cleanPath)
	if err != nil {
		return cosy.WrapErrorWithParams(ErrConfigFilenameNotAllowed, baseName)
	}

	segments := strings.Split(filepath.ToSlash(relativePath), "/")
	if len(segments) == 0 {
		return cosy.WrapErrorWithParams(ErrConfigFilenameNotAllowed, baseName)
	}

	firstSegment := strings.ToLower(segments[0])
	if _, ok := managedConfigDirs[firstSegment]; ok {
		ext := strings.ToLower(filepath.Ext(baseName))
		if ext == "" {
			return nil
		}

		if _, blocked := blockedManagedConfigExtensions[ext]; blocked {
			return cosy.WrapErrorWithParams(ErrConfigFilenameNotAllowed, baseName)
		}

		return nil
	}

	return cosy.WrapErrorWithParams(ErrConfigFilenameNotAllowed, baseName)
}

func ValidateConfigContent(content string) error {
	return ValidateConfigContentBytes([]byte(content))
}

func ValidateConfigContentBytes(content []byte) error {
	return validateConfigContent(content, validateOptions{})
}

func validateConfigContent(content []byte, opts validateOptions) error {
	if !opts.skipDataContent {
		if err := ValidateDataContent(content); err != nil {
			return err
		}
	}

	if err := validateConfigDirectives(content, opts); err != nil {
		return err
	}

	return nil
}

func ValidateConfigDirectives(content []byte) error {
	return validateConfigDirectives(content, validateOptions{})
}

func validateConfigDirectives(content []byte, opts validateOptions) error {
	if err := visitConfigStatementsWithSource(content, func(statement []string, source statementSource) error {
		return validateConfigStatement(statement, opts.forStatement(strictStatementWalk, source))
	}); err != nil {
		return err
	}

	return validateNginxPaths(content, opts)
}

// validateNginxPaths applies the modules directory policy to the edited file
// and to every file it includes alike. load_module is accepted without the
// step-up only for a regular file installed in the nginx modules directory,
// and a statement that makes nginx create files there is restricted, so the
// configuration can neither load a file from elsewhere nor stage one in the
// directory it trusts. The same holds one step earlier for configuration
// itself: an include may read without the step-up only from the
// configuration directory and trusted system directories, and nginx may not
// write into those, so request data nginx logs or stores never becomes
// configuration, a load_module of it included.
//
// It reads the words with nginx's own escape handling: the arguments are
// paths, and the check must resolve the exact file nginx opens.
func validateNginxPaths(content []byte, opts validateOptions) error {
	if opts.paths == nil {
		opts.paths = &nginxPathPolicy{}
	}
	// Collected per file as well, for content validated on its own; paths
	// already resolved are not asked about again.
	opts.paths.prefetchStatements("", content, false)

	var blockStack []*locationContext
	currentLocation := func() *locationContext {
		for i := len(blockStack) - 1; i >= 0; i-- {
			if blockStack[i] != nil {
				return blockStack[i]
			}
		}
		return nil
	}

	return visitStatementsWithSource(content, true, func(statement []string, terminator rune, source statementSource) error {
		if err := validateNginxPathStatement(statement, opts.forStatement(nginxStatementWalk, source), currentLocation()); err != nil {
			return err
		}
		switch terminator {
		case '{':
			if !source.lua {
				blockStack = append(blockStack, parseLocationContext(statement))
			}
		case '}':
			if len(blockStack) > 0 {
				blockStack = blockStack[:len(blockStack)-1]
			}
		}
		return nil
	})
}

func parseLocationContext(statement []string) *locationContext {
	if len(statement) < 2 || strings.ToLower(statement[0]) != "location" {
		return nil
	}
	if len(statement) >= 3 {
		switch statement[1] {
		case "=", "^~", "~", "~*":
			return &locationContext{modifier: statement[1], pattern: statement[2]}
		}
	}
	return &locationContext{pattern: statement[1]}
}

func validateNginxPathStatement(statement []string, opts validateOptions, loc *locationContext) error {
	if len(statement) < 2 {
		return nil
	}

	directive := strings.ToLower(statement[0])
	if directive == "load_module" {
		for _, name := range statement[1:] {
			if !opts.paths.loadsInstalledModule(name) {
				if err := restrictedValueFound(directive, RestrictionModulePath, opts, ErrConfigModulePathNotTrusted, name); err != nil {
					return err
				}
			}
		}
		return nil
	}

	if directive == "include" {
		if len(statement) == 2 && !opts.paths.includeStaysInTrustedDirs(statement[1]) {
			return restrictedValueFound(directive, RestrictionIncludePath, opts, ErrConfigIncludePathNotTrusted, statement[1])
		}
		return nil
	}

	if opts.refuseDataDirServe {
		if directive == "root" {
			if opts.paths.servesDataDir(statement[1]) {
				return cosy.WrapErrorWithParams(ErrConfigDataDirServeNotAllowed, directive, statement[1])
			}
			return nil
		}
		if directive == "alias" {
			if opts.paths.servesDataDirAlias(statement[1], loc) {
				return cosy.WrapErrorWithParams(ErrConfigDataDirServeNotAllowed, directive, statement[1])
			}
			return nil
		}
		if directive == "server_name" {
			for _, arg := range statement[1:] {
				if isUnsafeServerNameForDataDir(arg) {
					return cosy.WrapErrorWithParams(ErrConfigDataDirServeNotAllowed, directive, arg)
				}
			}
			return nil
		}
	}

	reason := RestrictionWritePath
	if writesNginxLog(directive) {
		reason = RestrictionLogPath
	}
	for _, name := range nginxWritePathArguments(statement) {
		if opts.paths.writesIntoProtectedDir(directive, name) {
			rejection := ErrConfigWritePathProtected
			if reason == RestrictionLogPath {
				rejection = ErrConfigLogPathProtected
			}
			if err := restrictedValueFound(directive, reason, opts, rejection, name); err != nil {
				return err
			}
			continue
		}
		if opts.paths.writesOutsideAllowedDirs(directive, name) {
			if err := restrictedValueFound(directive, reason, opts, ErrConfigWritePathNotAllowed, name); err != nil {
				return err
			}
		}
	}

	return nil
}

// writesNginxLog reports a directive whose path is a log file.
func writesNginxLog(directive string) bool {
	return directive == "access_log" || directive == "error_log" || strings.HasSuffix(directive, "ssl_key_log")
}

func writesNginxPath(directive string) bool {
	if strings.HasSuffix(directive, "_temp_path") || strings.HasSuffix(directive, "_cache_path") ||
		strings.HasSuffix(directive, "ssl_key_log") {
		return true
	}

	_, ok := nginxWritePathDirectives[directive]
	return ok
}

// nginxWritePathArguments returns the arguments of statement that name a
// file or directory nginx creates or writes: the first argument of a write
// directive, and every state= parameter of keyval_zone.
func nginxWritePathArguments(statement []string) []string {
	if len(statement) < 2 {
		return nil
	}

	directive := strings.ToLower(statement[0])
	if directive == "keyval_zone" {
		var names []string
		for _, argument := range statement[1:] {
			if name, ok := strings.CutPrefix(argument, "state="); ok {
				names = append(names, name)
			}
		}
		return names
	}

	if writesNginxPath(directive) {
		return statement[1:2]
	}
	return nil
}

// validateIncludedConfigContent applies the directive policy to a file that
// the edited configuration includes from disk. A load_module of the njs or
// Perl module is not rejected by name there: distribution packages enable
// installed modules through files such as modules-enabled/50-mod-http-perl.conf,
// and rejecting them made nginx.conf uneditable on those hosts (#2087).
// Loading an installed module runs no script by itself. Where the module file
// lives is still checked, exactly as in the edited file: see
// validateNginxPaths.
//
// Every js_* and perl* directive that would run one is still restricted here,
// and is subject to the same step-up as in the edited file: an included
// snippet that an administrator already confirmed must not make the file
// including it unsavable, which would be the #2087 trap again one directive
// along.
func validateIncludedConfigContent(content []byte, opts validateOptions) error {
	if !opts.skipDataContent {
		if err := ValidateDataContent(content); err != nil {
			return err
		}
	}

	if err := visitConfigStatementsWithSource(content, func(statement []string, source statementSource) error {
		return validateIncludedConfigStatement(statement, opts.forStatement(strictStatementWalk, source))
	}); err != nil {
		return err
	}

	return validateNginxPaths(content, opts)
}

func validateIncludedConfigStatement(statement []string, opts validateOptions) error {
	if len(statement) > 0 && strings.EqualFold(statement[0], "load_module") {
		return nil
	}

	return validateConfigStatement(statement, opts)
}

// visitConfigStatementsWithSource is visitConfigStatements that also passes
// what statementSource holds about each statement.
func visitConfigStatementsWithSource(content []byte, visit func(statement []string, source statementSource) error) error {
	return visitStatementsWithSource(content, false, func(statement []string, _ rune, source statementSource) error {
		return visit(statement, source)
	})
}

// visitConfigStatementsAsNginx is visitConfigStatements with every word
// holding the value nginx reads for it, backslashes kept where nginx keeps
// them. The denylist uses the stricter visitConfigStatements; this is for
// arguments that must match exactly, such as include paths.
func visitConfigStatementsAsNginx(content []byte, visit func([]string) error) error {
	return visitTerminatedStatements(content, true, func(statement []string, _ rune) error {
		return visit(statement)
	})
}

// visitConfigBlocksAsNginx is visitConfigStatementsAsNginx that also passes
// what ends each statement: ';', '{' when it opens a block, '}' when the
// statement is the last of a block, or 0 at the end of the content. The body
// of a *_by_lua_block is skipped with its closing brace.
func visitConfigBlocksAsNginx(content []byte, visit func(statement []string, terminator rune) error) error {
	return visitTerminatedStatements(content, true, visit)
}

func visitTerminatedStatements(content []byte, nginxEscapes bool, visit func([]string, rune) error) error {
	return visitStatementsWithSource(content, nginxEscapes, func(statement []string, terminator rune, _ statementSource) error {
		return visit(statement, terminator)
	})
}

// statementSource is what a walk knows about a statement besides the words
// it judges it by.
type statementSource struct {
	// values are the words as nginx reads them, with nginx's own escape
	// handling, whichever handling the walk judges them by.
	values []string
	// lua is set for a *_by_lua_block, and luaCode is its code, which may
	// be empty.
	lua     bool
	luaCode string
}

// visitStatementsWithSource is visitTerminatedStatements that also passes
// what statementSource holds about each statement.
func visitStatementsWithSource(content []byte, nginxEscapes bool, visit func(statement []string, terminator rune, source statementSource) error) error {
	lex := lexer.New(string(content), lexer.Options{SkipComments: true, AllowUnterminated: true})
	statement := make([]string, 0, 4)
	values := make([]string, 0, 4)
	// held is a token read ahead after a brace that turned out not to open
	// Lua code; it is handled next.
	var held *lexer.Token

	for {
		var tok lexer.Token
		if held != nil {
			tok, held = *held, nil
		} else {
			tok, _ = lex.Next()
		}
		switch tok.Kind {
		case lexer.EOF:
			return visit(statement, 0, statementSource{values: values})
		case lexer.Word:
			if nginxEscapes {
				statement = append(statement, tok.Value)
			} else {
				statement = append(statement, tok.StrictValue())
			}
			values = append(values, tok.Value)
		case lexer.Semicolon:
			if err := visit(statement, ';', statementSource{values: values}); err != nil {
				return err
			}
			statement = statement[:0]
			values = values[:0]
		case lexer.BlockStart:
			// The lexer returns the body of a *_by_lua_block as one LuaCode
			// token right after the brace. It is read here so the statement
			// is visited with its code, and the closing '}' after it is
			// consumed without calling visit so block-stack walkers never pop
			// the enclosing block.
			source := statementSource{values: values}
			if isLuaBlockDirective(statement) {
				next, _ := lex.Next()
				if next.Kind == lexer.LuaCode {
					source.lua, source.luaCode = true, next.Raw
					_, _ = lex.Next()
				} else {
					held = &next
				}
			}
			if err := visit(statement, '{', source); err != nil {
				return err
			}
			statement = statement[:0]
			values = values[:0]
		case lexer.LuaCode:
			// Code the brace above did not announce. Consume its closing '}'
			// without calling visit, as above.
			_, _ = lex.Next()
		case lexer.BlockEnd:
			// nginx rejects a '}' that arrives while a statement is still
			// open ("unexpected }"), so checking the pending words can only
			// reject configs nginx refuses as well.
			if err := visit(statement, '}', statementSource{values: values}); err != nil {
				return err
			}
			statement = statement[:0]
			values = values[:0]
		}
	}
}

func validateConfigStatement(statement []string, opts validateOptions) error {
	if len(statement) == 0 {
		return nil
	}

	directive := strings.ToLower(statement[0])
	if directive == "" {
		return nil
	}

	// "user root" is outside the step-up: it decides which system account the
	// worker processes run as, which is not what an administrator confirms
	// when they accept loading their own njs or Perl code.
	if directive == "user" && configuresRootWorkers(statement) {
		return cosy.WrapErrorWithParams(ErrConfigDirectiveNotAllowed, "user root")
	}

	// A privileged group is unlocked by the step-up instead: an
	// administrator may run the workers in a group such as adm on purpose,
	// but the group can reach root-equivalent resources, so a caller that
	// cannot step up must not set it.
	if directive == "user" && configuresPrivilegedWorkerGroup(statement) {
		return restrictedDirectiveFound(directive, opts)
	}

	// Proxying to a container runtime's control socket hands every client
	// that reaches the location the runtime's API, and with it the host.
	if reachesContainerRuntimeSocket(directive, statement) {
		return restrictedValueFound(directive, RestrictionContainerSocket, opts, ErrConfigContainerSocketNotAllowed)
	}

	// The njs and Perl modules stay restricted by name in the edited file even
	// when they are installed, since they exist to run scripts. Every other
	// module is judged by where its file lives, in validateNginxPaths.
	if directive == "load_module" && loadsRestrictedDynamicModule(statement) {
		return restrictedDirectiveFound(directive, opts)
	}

	// "env PERL*" is outside the step-up as well. Nothing legitimate needs it:
	// an administrator who confirms running their own Perl writes perl_require
	// or perl_set, which the step-up does unlock. Exporting PERL5OPT only ever
	// smuggles code into "nginx -t" and reload, so it stays denied to everyone
	// and keeps protecting the callers that can never step up.
	if directive == "env" && setsRestrictedEnvVariable(statement) {
		return cosy.WrapErrorWithParams(ErrConfigDirectiveNotAllowed, "env "+restrictedEnvVariableName(statement))
	}

	if isBlockedConfigDirective(directive) || loadsOpenSSLEngine(directive, statement) || runsWithoutMasterProcess(directive, statement) {
		return restrictedDirectiveFound(directive, opts)
	}

	return nil
}

// restrictedDirectiveFound records a restricted statement and reports whether
// it stops the validation. The file it was found in is filled in by the
// include validator, the only place that knows it.
func restrictedDirectiveFound(directive string, opts validateOptions) error {
	reason := RestrictionCode
	if directive == "user" || directive == "master_process" {
		reason = RestrictionPrivileges
	}
	return restrictedStatementFound(directive, reason, "", opts)
}

func restrictedStatementFound(directive string, reason RestrictionReason, path string, opts validateOptions) error {
	if opts.found != nil {
		*opts.found = append(*opts.found, RestrictedStatement{
			RestrictedDirective: RestrictedDirective{Directive: directive},
			Reason:              reason,
			Path:                path,
		})
	}

	if opts.record != nil && opts.statement != nil {
		opts.record.keys[opts.statement.key()] = struct{}{}
	}

	if opts.allowRestricted {
		return nil
	}

	if opts.existing != nil && opts.statement != nil && opts.existing.has(opts.statement.key()) {
		return nil
	}

	return &RestrictedDirectiveError{
		Found: RestrictedDirective{Directive: directive},
		err:   cosy.WrapErrorWithParams(ErrConfigDirectiveNotAllowed, directive),
	}
}

// restrictedValueFound is restrictedDirectiveFound for a statement refused
// for the path or address it names rather than for its directive. The step-up
// is the same; a caller that cannot take it gets rejection, with the directive
// and the path, instead of reading that the directive itself is forbidden.
func restrictedValueFound(directive string, reason RestrictionReason, opts validateOptions, rejection error, params ...string) error {
	path := ""
	if len(params) > 0 {
		path = params[0]
	}
	err := restrictedStatementFound(directive, reason, path, opts)
	if restricted, ok := errors.AsType[*RestrictedDirectiveError](err); ok {
		restricted.err = cosy.WrapErrorWithParams(rejection, append([]string{directive}, params...)...)
	}
	return err
}

// isLuaBlockDirective reports a statement that opens an ngx_lua code block,
// such as content_by_lua_block or set_by_lua_block $var.
func isLuaBlockDirective(statement []string) bool {
	return len(statement) > 0 && lexer.IsLuaBlockDirective(statement[0])
}

// isBlockedConfigDirective implements a defense-in-depth denylist for
// stock-nginx deployments, not a security boundary: whoever can write the
// Nginx configuration is responsible for what that deployment runs. The Lua
// directives that run code in the worker processes (content_by_lua*,
// access_by_lua*, init_worker_by_lua*, exit_worker_by_lua*, the ssl_* and
// balancer phases, and the rest of the request phases, along with loading
// the lua module) are intentionally allowed for OpenResty compatibility —
// those deployments manage real Lua through the UI, and rejecting the
// directives would make their existing configs uneditable. The "allow
// existing lua block directives" case in validation_test.go and
// TestLuaWorkerPhaseDirectivesStayAllowed codify this.
//
// The Lua directives that act in the master process while nginx loads the
// configuration, at "nginx -t" and at every reload, are restricted like njs
// and Perl, since the master usually runs as root:
//   - init_by_lua, init_by_lua_block and init_by_lua_file run their code
//     there, in the http module and in the stream module alike. They are
//     also the only place ngx.process.enable_privileged_agent works, which
//     forks a helper that keeps the master's account.
//   - lua_package_path and lua_package_cpath choose the files the master's
//     Lua VM loads: ngx_lua requires resty.core whenever it creates the VM,
//     before init_by_lua* and without any of them, so a search path ahead of
//     the default one (a "?.conf" pattern in a directory nginx-ui writes,
//     say) runs that file as root. They are not code themselves, but leaving
//     them open would undo the restriction on init_by_lua*.
//
// Names compare against the lowercased directive like the rest of this
// denylist. nginx matches directive names exactly, so a spelling that only
// differs in case is an unknown directive there and fails the configuration
// test before any Lua runs; restricting it too costs nothing.
//
// The RTMP module's exec, exec_static and other exec_* directives are
// restricted like njs and Perl: they start commands in the worker, and the
// module is one distributions install, so load_module accepts it. A command
// running as the worker user can replace a log file in a temp directory the
// master handed it with a symlink, which the root master then follows at the
// next reload, whatever the write allowlist saw at save time.
func isBlockedConfigDirective(directive string) bool {
	if strings.HasPrefix(directive, "js_") || strings.HasPrefix(directive, "perl_") ||
		directive == "exec" || strings.HasPrefix(directive, "exec_") {
		return true
	}

	_, blocked := blockedConfigDirectives[directive]
	return blocked
}

// loadsOpenSSLEngine reports a statement that makes OpenSSL load an engine,
// which is a shared library like a dynamic module and runs during
// `nginx -t` as root: ssl_engine itself, and an "engine:" key such as
// ssl_certificate_key engine:name:id, which nginx hands to ENGINE_by_id for
// ssl_certificate_key and every proxied *_ssl_certificate_key alike. A plain
// key path or a "data:" key is not affected.
func loadsOpenSSLEngine(directive string, statement []string) bool {
	if directive == "ssl_engine" {
		return true
	}
	if !strings.Contains(directive, "ssl") && !strings.HasSuffix(directive, "_certificate_key") {
		return false
	}
	for _, argument := range statement[1:] {
		if strings.HasPrefix(strings.ToLower(argument), "engine:") {
			return true
		}
	}
	return false
}

// runsWithoutMasterProcess reports "master_process off", which makes the
// process that started nginx, root for the service, serve requests itself.
// The modules directory stays protected only because worker processes drop
// root and cannot write to it, so turning that off is restricted.
func runsWithoutMasterProcess(directive string, statement []string) bool {
	return directive == "master_process" && len(statement) > 1 && strings.EqualFold(statement[1], "off")
}

func loadsRestrictedDynamicModule(statement []string) bool {
	for _, token := range statement[1:] {
		lowerToken := strings.ToLower(token)
		for _, moduleName := range blockedDynamicModules {
			if strings.Contains(lowerToken, strings.ToLower(moduleName)) {
				return true
			}
		}
	}

	return false
}

// restrictedEnvVariableName returns the variable name set by an env directive,
// without the "=value" part. env takes a single argument, "NAME" or
// "NAME=value".
func restrictedEnvVariableName(statement []string) string {
	if len(statement) < 2 {
		return ""
	}
	name := statement[1]
	if i := strings.IndexByte(name, '='); i >= 0 {
		name = name[:i]
	}
	return name
}

// setsRestrictedEnvVariable reports an env directive that exports a Perl
// runtime variable such as PERL5OPT, PERL5LIB or PERL5DB. nginx applies env
// before it initializes the embedded Perl interpreter, and perl_parse honors
// these variables, so exporting them turns a loaded Perl module into
// arbitrary code execution during "nginx -t" and reload, without any perl*
// directive. Loading the module alone runs nothing, which is why included
// files may load it (#2087); feeding the interpreter stays blocked at every
// depth. The perl* directives themselves are already denied by
// isBlockedConfigDirective.
func setsRestrictedEnvVariable(statement []string) bool {
	return strings.HasPrefix(strings.ToUpper(restrictedEnvVariableName(statement)), "PERL")
}
