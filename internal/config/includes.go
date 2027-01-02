package config

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/uozi-tech/cosy"
)

const (
	maxConfigIncludeDepth = 16
	maxConfigIncludeFiles = 1024
	// maxConfigIncludeBytes bounds what one validation reads in all, the
	// edited file and every file it includes together.
	maxConfigIncludeBytes = 64 << 20
	// maxConfigIncludeFileBytes bounds one included file. mime.types and
	// generated maps or blocklists stay far below it.
	maxConfigIncludeFileBytes = 16 << 20
)

type configIncludeValidator struct {
	base    string
	active  map[string]bool
	visited map[string]bool
	bytes   int
	files   int
	opts    validateOptions
	// pattern is the argument of the include statement in the edited file
	// that is being expanded, used to name the source of an error.
	pattern string
}

// validateConfigIncludes applies the directive policy to existing include
// targets as well as the edited file. Relative includes use Nginx's main config
// prefix, not the directory of the file containing the include. Globs with no
// matches remain valid. An include outside the conf root and the trusted
// system directories is restricted on its own, before any file it matches is
// read; see nginxPathPolicy.includeStaysInTrustedDirs.
func validateConfigIncludes(path string, content []byte, opts validateOptions) error {
	validator := configIncludeValidator{
		base:    includeBasePath(),
		active:  make(map[string]bool),
		visited: make(map[string]bool),
		opts:    opts,
	}
	return validator.validate(path, content, 0)
}

// isDataDirContextDirective reports whether directive can define or modify a
// variable, include another file, serve files, or change the enclosing block
// context of an include or variable expansion.
func isDataDirContextDirective(directive string) bool {
	switch directive {
	case "include", "map", "geo", "split_clients", "set",
		"root", "alias", "server_name",
		"server", "location", "if", "limit_except", "http", "stream",
		"rewrite", "auth_request_set", "js_set", "perl_set",
		"geoip_country", "geoip_city", "geoip2":
		return true
	}
	return strings.HasSuffix(directive, "_set") || strings.HasSuffix(directive, "_var")
}

// isVariableTableBlock reports whether a block directive defines variable
// mappings whose inner statements must all be part of the signature.
func isVariableTableBlock(directive string) bool {
	switch directive {
	case "map", "geo", "split_clients", "geoip2":
		return true
	}
	return false
}

// dataDirIncludeContextSignature builds a deterministic signature of every
// statement in content (in order, with its full enclosing block path) that can
// affect included files or variable/path resolution. It returns ok=false if
// braces are unbalanced so callers fail closed and run the full include check.
func dataDirIncludeContextSignature(content []byte) (signature string, hasInclude bool, ok bool) {
	var sig strings.Builder
	var blockStack []string
	var blockDirectives []string
	var tableDepth int

	writeWord := func(w string) {
		sig.WriteString(strconv.Itoa(len(w)))
		sig.WriteByte(':')
		sig.WriteString(w)
		sig.WriteByte(' ')
	}
	writeStatement := func(statement []string, terminator rune) {
		for _, b := range blockStack {
			sig.WriteString(b)
			sig.WriteByte('>')
		}
		for _, w := range statement {
			writeWord(w)
		}
		sig.WriteRune(terminator)
		sig.WriteByte('\n')
	}

	unbalanced := false
	_ = visitStatementsWithSource(content, true, func(statement []string, terminator rune, source statementSource) error {
		if len(statement) > 0 {
			directive := strings.ToLower(statement[0])
			if directive == "include" {
				hasInclude = true
			}
			if tableDepth > 0 || isDataDirContextDirective(directive) {
				writeStatement(statement, terminator)
			} else if terminator == '{' && !source.lua {
				// Record any other block header that encloses statements so
				// moving an include between blocks is always detected.
				writeStatement(statement, terminator)
			}
		}

		switch terminator {
		case '{':
			if !source.lua {
				var header strings.Builder
				directive := ""
				if len(statement) > 0 {
					directive = strings.ToLower(statement[0])
					for _, w := range statement {
						header.WriteString(strconv.Itoa(len(w)))
						header.WriteByte(':')
						header.WriteString(w)
						header.WriteByte(' ')
					}
				}
				blockStack = append(blockStack, header.String())
				blockDirectives = append(blockDirectives, directive)
				if isVariableTableBlock(directive) {
					tableDepth++
				}
			}
		case '}':
			if len(blockStack) == 0 {
				unbalanced = true
				return nil
			}
			last := blockDirectives[len(blockDirectives)-1]
			blockStack = blockStack[:len(blockStack)-1]
			blockDirectives = blockDirectives[:len(blockDirectives)-1]
			if isVariableTableBlock(last) {
				tableDepth--
			}
			sig.WriteString("}\n")
		}
		return nil
	})
	if unbalanced || len(blockStack) != 0 {
		return "", false, false
	}
	return sig.String(), hasInclude, true
}

// includeBasePath returns the directory relative include patterns resolve
// against: Nginx's main config prefix.
func includeBasePath() string {
	if settings.NginxSettings.ConfigPath != "" && filepath.IsAbs(settings.NginxSettings.ConfigPath) {
		return filepath.Dir(settings.NginxSettings.ConfigPath)
	}
	return nginx.GetConfPath()
}

// canonicalIncludePath returns the path with symlinks resolved when possible,
// so one file reached through different paths is recognized as the same.
func canonicalIncludePath(path string) string {
	if resolved, err := nginx.EvalSymlinks(path); err == nil {
		return filepath.Clean(resolved)
	}
	return filepath.Clean(path)
}

func (validator *configIncludeValidator) validate(path string, content []byte, depth int) error {
	// A walk that only records goes on past every error, skipping the file or
	// include that caused it; see recordSourceStatements.
	recordOnly := validator.opts.record != nil
	if depth > maxConfigIncludeDepth || validator.files >= maxConfigIncludeFiles || validator.bytes+len(content) > maxConfigIncludeBytes {
		if recordOnly {
			return nil
		}
		return cosy.WrapErrorWithParams(ErrConfigIncludeLimitExceeded, validator.fileName(path, depth))
	}
	canonical := canonicalIncludePath(path)
	if validator.active[canonical] {
		if recordOnly {
			return nil
		}
		return fmt.Errorf("cyclic nginx include: %s", path)
	}
	if validator.visited[canonical] {
		return nil
	}
	validator.active[canonical] = true
	defer delete(validator.active, canonical)
	validator.files++
	validator.bytes += len(content)
	if err := validator.validateContent(path, content, depth); err != nil {
		return err
	}
	if err := visitConfigStatementsAsNginx(content, func(statement []string) error {
		if len(statement) != 2 || !strings.EqualFold(statement[0], "include") {
			return nil
		}
		if depth == 0 {
			validator.pattern = statement[1]
		}
		pattern := includeFullPath(validator.base, statement[1])
		matches, err := resolveIncludePattern(pattern)
		if err != nil && recordOnly {
			return nil
		}
		if err != nil {
			if _, ok := errors.AsType[*cosy.Error](err); ok {
				return err
			}
			return fmt.Errorf("resolve nginx include %s: %w", pattern, err)
		}
		for _, match := range matches {
			included, err := readIncludedFile(match, maxConfigIncludeBytes-validator.bytes)
			if err != nil && recordOnly {
				continue
			}
			if err != nil {
				return validator.includeReadError(match, err)
			}
			if err = validator.validate(match, included, depth+1); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return err
	}
	validator.visited[canonical] = true
	return nil
}

// readIncludedFile reads one file an include matched, refusing it unread
// unless it is a regular file within both maxConfigIncludeFileBytes and
// budget, the bytes the validation may still read. A path in /proc, /sys or
// /dev, as written or once resolved, fails with errProcessRelativePath
// before anything is opened: such files report a size they do not hold,
// block, or never end, and nginx-ui reading them in its own process says
// nothing about what nginx would read. The include policy already
// restricts these paths for a save without the step-up; this keeps the
// step-up save, the restricted directive scan and the prefetch walk from
// reading them too.
func readIncludedFile(path string, budget int) ([]byte, error) {
	return readIncludedFileWithin(path, min(maxConfigIncludeFileBytes, budget))
}

var readIncludedFileHook func(path string)

// readIncludedFileWithin is readIncludedFile with the caller's own limit for
// the file.
func readIncludedFileWithin(path string, limit int) ([]byte, error) {
	if readIncludedFileHook != nil {
		readIncludedFileHook(path)
	}
	if isWrittenProcessRelativePath(path) {
		return nil, errProcessRelativePath
	}
	resolved, err := nginx.EvalSymlinks(path)
	if err != nil {
		return nil, err
	}
	if isResolvedProcessRelativePath(resolved) {
		return nil, errProcessRelativePath
	}
	return nginx.ReadRegularFile(path, int64(limit))
}

// includeReadError reports why an included file was not read, naming it
// the way includedFileName does.
func (validator *configIncludeValidator) includeReadError(path string, err error) error {
	name := validator.includedFileName(path)
	switch {
	case errors.Is(err, errProcessRelativePath):
		return cosy.WrapErrorWithParams(ErrPathIsProcessRelative, name)
	case errors.Is(err, nginx.ErrNotRegularFile):
		return cosy.WrapErrorWithParams(ErrConfigIncludeNotRegularFile, name)
	case errors.Is(err, nginx.ErrFileTooLarge):
		return cosy.WrapErrorWithParams(ErrConfigIncludeLimitExceeded, name)
	}
	return fmt.Errorf("read nginx include %s: %w", path, err)
}

// fileName is the name a file at depth is reported under: the edited file
// by its own path, an included one as includedFileName names it.
func (validator *configIncludeValidator) fileName(path string, depth int) string {
	if depth == 0 {
		return path
	}
	return validator.includedFileName(path)
}

// validateContent applies the content policy to one file and names that file
// on every restricted directive it finds, since the statement validation only
// knows the directive itself. The edited file is held to the full policy; a
// file it includes from disk is held to the relaxed one, which accepts the
// load_module statement a distribution's own modules-enabled snippet wrote
// (#2087).
func (validator *configIncludeValidator) validateContent(path string, content []byte, depth int) error {
	opts := validator.opts
	if opts.record != nil {
		recordSourceStatements(content, opts)
		return nil
	}
	// A configuration derived from another one is held to the content check
	// only for what it wrote itself: the files it includes are on disk
	// already, and bytes it copied from a source that holds them are the
	// source's own. See ValidateDerivedConfigFile.
	if opts.existing != nil && (depth > 0 || opts.existing.rawContent) {
		opts.skipDataContent = true
	}
	if depth > 0 && opts.refuseDataDirServe && opts.skipIncludedDataDirServe {
		opts.refuseDataDirServe = false
	}

	var found []RestrictedStatement
	if validator.opts.found != nil {
		opts.found = &found
	}

	var err error
	if depth == 0 {
		err = validateConfigContent(content, opts)
	} else {
		err = validateIncludedConfigContent(content, opts)
	}

	// The edited file is named by the path the caller asked to save. An
	// included file is named the way includedDirectiveError names it, so the
	// confirmation an administrator sees never reveals a path outside the
	// config directory either.
	name := validator.fileName(path, depth)

	if validator.opts.found != nil {
		for index := range found {
			found[index].File = name
			// As in includedRejection, a path is named only for the edited
			// file.
			if depth > 0 {
				found[index].Path = ""
			}
		}
		*validator.opts.found = append(*validator.opts.found, found...)
	}

	if restricted, ok := errors.AsType[*RestrictedDirectiveError](err); ok {
		rejection := restricted.err
		if depth > 0 {
			rejection = validator.includedDirectiveError(path, rejection)
		}
		return &RestrictedDirectiveError{
			Found: RestrictedDirective{Directive: restricted.Found.Directive, File: name},
			err:   rejection,
		}
	}

	if err != nil && depth > 0 {
		return validator.includedDirectiveError(path, err)
	}

	return err
}

// includedDirectiveError names the included file that holds a restricted
// directive, since the edited file itself may contain none. A file is named by
// its path only when that path lies inside the Nginx config directory without
// leaving it through "..". Any other file is named by the include argument
// written in the edited file, so the error never reveals a file name outside
// the config directory that the caller did not write.
func (validator *configIncludeValidator) includedDirectiveError(path string, err error) error {
	cErr, ok := errors.AsType[*cosy.Error](err)
	if !ok || len(cErr.Params) == 0 {
		return err
	}
	directive := cErr.Params[0]
	included := includedRejection(cErr, directive)
	if included == nil {
		return err
	}

	return cosy.WrapErrorWithParams(included, validator.includedFileName(path), directive)
}

// pathRejections are the errors of a statement refused for the path or
// address it names.
var pathRejections = []error{
	ErrConfigWritePathNotAllowed,
	ErrConfigLogPathProtected,
	ErrConfigWritePathProtected,
	ErrConfigIncludePathNotTrusted,
	ErrConfigModulePathNotTrusted,
	ErrConfigContainerSocketNotAllowed,
	ErrConfigDataDirServeNotAllowed,
}

// includedRejection returns the error that reports got for an included file,
// or nil when got is no rejection of a directive. It takes the file and the
// directive only, so the error never echoes a path the included file holds.
func includedRejection(got *cosy.Error, directive string) error {
	if isCosyErrorCode(got, ErrConfigDirectiveNotAllowed) {
		return ErrIncludedDirectiveNotAllowed
	}
	if !slices.ContainsFunc(pathRejections, func(want error) bool { return isCosyErrorCode(got, want) }) {
		return nil
	}
	if writesNginxLog(directive) {
		return ErrIncludedLogPathNotAllowed
	}
	return ErrIncludedPathNotAllowed
}

// isCosyErrorCode reports whether got is the cosy error want.
func isCosyErrorCode(got *cosy.Error, want error) bool {
	wantErr, ok := errors.AsType[*cosy.Error](want)
	return ok && got.Scope == wantErr.Scope && got.Code == wantErr.Code
}

// includedFileName is the name an included file is reported under: its own
// path when that path lies inside the Nginx config directory, otherwise the
// include argument the edited file wrote. See includedDirectiveError.
func (validator *configIncludeValidator) includedFileName(path string) string {
	if isPlainPathInConfDir(path) {
		return filepath.Clean(path)
	}
	return validator.pattern
}

func isPlainPathInConfDir(path string) bool {
	for _, segment := range strings.Split(filepath.ToSlash(path), "/") {
		if segment == ".." {
			return false
		}
	}
	if !strings.HasPrefix(filepath.Clean(path), filepath.Clean(nginx.GetConfPath())+string(filepath.Separator)) {
		return false
	}
	// A symlinked directory inside the conf dir can resolve to a location
	// outside it, so a name under the conf dir may belong to a file that does
	// not. Only name a file whose symlink-resolved path still lies under the
	// symlink-resolved conf dir; anything else falls back to the include
	// argument. Both sides are resolved so a conf dir that is itself reached
	// through a symlink (such as /var on macOS) still matches.
	confPath := canonicalIncludePath(nginx.GetConfPath())
	return strings.HasPrefix(canonicalIncludePath(path), confPath+string(filepath.Separator))
}

type includeWalker struct {
	base   string
	active map[string]bool
	bytes  int
	files  int
	// blocks holds the directives of the blocks that are open at the
	// statement being read, outermost first, across the files of the walk.
	blocks []string
	opts   IncludeWalk
}

// VisitStatementsWithIncludes calls visit for every statement of a
// configuration and, right after each include, for the statements of the files
// it matches, so the statements arrive in the order Nginx reads them. depth is
// 0 for the statements of content itself and grows by one per include level.
// path may be empty when content is not saved yet.
//
// The walk never fails: includes built from variables, globs without matches,
// and files that cannot be read or that readIncludedFile refuses are skipped,
// and expansion stops at include cycles and at the limits the include
// validation applies.
func VisitStatementsWithIncludes(path string, content []byte, visit func(statement []string, depth int)) {
	IncludeWalk{Visit: func(statement []string, _ string, depth int) { visit(statement, depth) }}.Run(path, content)
}

// IncludeWalk is VisitStatementsWithIncludes for a caller that needs the
// block a statement is in, or that follows only some of the included files.
type IncludeWalk struct {
	// Visit is called for every statement, as VisitStatementsWithIncludes
	// calls its visit. block is the directive of the innermost block the
	// statement is in, as written, and "" outside every block. The statements
	// of an included file are in the block their include is in.
	Visit func(statement []string, block string, depth int)
	// Allow, when set, is asked about every file an include matches before
	// the file is read. It returns the path to read the file by, which lets
	// it hand back the path it checked, such as the one with symbolic links
	// resolved, so that the file read is the file it allowed; false skips
	// the file.
	Allow func(path string) (read string, ok bool)
	// AllowDir, when set, is asked about every directory a glob in an
	// include would list, before it is listed. A directory it refuses is not
	// listed and matches nothing.
	AllowDir func(dir string) bool
	// Follow, when set, is asked about the block of every include, as
	// Visit receives it, and only the includes it accepts are followed.
	Follow func(block string) bool
	// Failed, when set, receives the argument of every include that could not
	// be resolved, which the walk skips.
	Failed func(pattern string, err error)
}

// Run walks content, the configuration at path, as
// VisitStatementsWithIncludes does.
func (walk IncludeWalk) Run(path string, content []byte) {
	walker := includeWalker{base: includeBasePath(), active: make(map[string]bool), opts: walk}
	walker.walk(path, content, 0)
}

func (walker *includeWalker) walk(path string, content []byte, depth int) {
	if path != "" {
		canonical := canonicalIncludePath(path)
		if walker.active[canonical] {
			return
		}
		walker.active[canonical] = true
		defer delete(walker.active, canonical)
	}
	walker.files++
	walker.bytes += len(content)

	// Nginx reads a file as a whole, so a file closes only the blocks it
	// opened and leaves none of them open for the file that includes it.
	opened := len(walker.blocks)
	defer func() { walker.blocks = walker.blocks[:opened] }()

	_ = visitConfigBlocksAsNginx(content, func(statement []string, terminator rune) error {
		if len(statement) > 0 {
			block := ""
			if len(walker.blocks) > 0 {
				block = walker.blocks[len(walker.blocks)-1]
			}
			walker.opts.Visit(statement, block, depth)
			if len(statement) == 2 && strings.EqualFold(statement[0], "include") && depth < maxConfigIncludeDepth &&
				(walker.opts.Follow == nil || walker.opts.Follow(block)) {
				walker.include(statement[1], depth+1)
			}
		}
		switch terminator {
		case '{':
			// The body of a *_by_lua_block is skipped with its closing
			// brace, so that block is never seen open.
			if !isLuaBlockDirective(statement) {
				directive := ""
				if len(statement) > 0 {
					directive = statement[0]
				}
				walker.blocks = append(walker.blocks, directive)
			}
		case '}':
			if len(walker.blocks) > opened {
				walker.blocks = walker.blocks[:len(walker.blocks)-1]
			}
		}
		return nil
	})
}

func (walker *includeWalker) include(pattern string, depth int) {
	if strings.Contains(pattern, "$") {
		return
	}
	matches, err := resolveIncludePatternWithin(includeFullPath(walker.base, pattern), walker.opts.AllowDir)
	if err != nil {
		if walker.opts.Failed != nil {
			walker.opts.Failed(pattern, err)
		}
		return
	}
	for _, match := range matches {
		if walker.files >= maxConfigIncludeFiles {
			return
		}
		if walker.opts.Allow != nil {
			var ok bool
			if match, ok = walker.opts.Allow(match); !ok {
				continue
			}
		}
		included, err := readIncludedFile(match, maxConfigIncludeBytes-walker.bytes)
		if err != nil {
			continue
		}
		walker.walk(match, included, depth)
	}
}
