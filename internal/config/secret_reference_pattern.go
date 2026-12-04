package config

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/text/unicode/norm"
)

// auth_basic_user_file, auth_jwt_key_file and every *ssl_certificate_key
// evaluate variables in their argument, so the file such a directive opens is
// only known per request. The scan turns such an argument into a pattern in
// which every variable stands for any text, "/" included, since a variable may
// hold several path elements. Every file the pattern matches is a secret.
// Where the argument has nothing static to go by, it can name any file, and
// every file that Nginx does not load as configuration counts as a secret.

const (
	// maxSecretPatternWildcards bounds the variables one path may hold before
	// it is taken to name any file. A variable between two slashes doubles
	// the forms the pattern is matched in, since it may be empty.
	maxSecretPatternWildcards = 8

	// maxSecretPatternWalkEntries bounds the directory entries one scan visits
	// to find the files that variable paths name. Past it, any file may be one.
	maxSecretPatternWalkEntries = 1 << 16

	// patternWildcard stands for a variable while a path is cleaned. Nginx
	// cannot open a name holding it, so it never stands for itself.
	patternWildcard = "\x00"
)

// secretPathPattern is one form of a path built from variables: the literal
// fragments a cleaned absolute path holds in order, each pair separated by a
// wildcard that matches any text. An empty first fragment leaves the start of
// the path open. Fragments are folded with foldPathName, and match expects a
// folded path.
type secretPathPattern []string

// foldPathName folds letter case and Unicode normalization out of a name. A
// file system that ignores either opens the same file under every such
// spelling, so the patterns match all of them. On a file system that keeps
// them apart this hides a few more names than nginx can open, which is safe.
func foldPathName(name string) string {
	return norm.NFC.String(strings.ToLower(name))
}

func (pattern secretPathPattern) match(path string) bool {
	if len(pattern) == 1 {
		return path == pattern[0]
	}
	first, last := pattern[0], pattern[len(pattern)-1]
	if len(path) < len(first)+len(last) || !strings.HasPrefix(path, first) || !strings.HasSuffix(path, last) {
		return false
	}
	// Taking each middle fragment where it first occurs leaves the most room
	// for the rest, so this finds a match whenever there is one.
	rest := path[len(first) : len(path)-len(last)]
	for _, fragment := range pattern[1 : len(pattern)-1] {
		index := strings.Index(rest, fragment)
		if index < 0 {
			return false
		}
		rest = rest[index+len(fragment):]
	}
	return true
}

// splitVariables splits a value at the variables Nginx substitutes in it and
// returns the literal text around them. A value with n variables yields n+1
// fragments; adjacent variables leave an empty fragment between them.
func splitVariables(value string) []string {
	fragments, _ := splitVariableNames(value)
	return fragments
}

// splitVariableNames is splitVariables that also returns the lower-cased
// name of each variable, in order.
func splitVariableNames(value string) (fragments, names []string) {
	start := 0
	for i := 0; i < len(value); i++ {
		if value[i] != '$' {
			continue
		}
		fragments = append(fragments, value[start:i])
		end := variableNameEnd(value, i+1)
		name, _ := variableName(value[i:end])
		names = append(names, name)
		i = end - 1
		start = i + 1
	}
	return append(fragments, value[start:]), names
}

// variableNameEnd returns where the variable name starting at i ends, read the
// way ngx_http_script_compile reads it: a capture is one digit from 1 to 9, a
// name in braces runs to the closing brace, and any other name runs over
// letters, digits and underscores. Nginx rejects a '$' that starts no name,
// so how it is split does not matter.
func variableNameEnd(value string, i int) int {
	switch {
	case i >= len(value):
		return i
	case value[i] >= '1' && value[i] <= '9':
		return i + 1
	case value[i] == '{':
		if end := strings.IndexByte(value[i:], '}'); end >= 0 {
			return i + end + 1
		}
		return len(value)
	}
	for i < len(value) && isVariableNameByte(value[i]) {
		i++
	}
	return i
}

func isVariableNameByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_'
}

// secretPathPatterns returns the forms of a secret path built from variables,
// resolved against base the way Nginx resolves the evaluated path, and the
// directory the files it names lie below, or "" if they may lie anywhere.
// It returns false when the path can name any file: when nothing static is
// left to go by, or when a "." or ".." element next to a variable would make
// a lexical match differ from the file the kernel opens.
func secretPathPatterns(base, value string) (patterns []secretPathPattern, anchor string, ok bool) {
	fragments := splitVariables(value)
	if strings.Contains(value, patternWildcard) ||
		strings.Trim(strings.Join(fragments, ""), "/.") == "" ||
		hasDotElementNextToVariable(fragments) {
		return nil, "", false
	}

	// A value that starts with a variable may evaluate to an absolute path
	// or to one relative to the prefix, so its start stays open. Otherwise it
	// resolves like a static path.
	template := strings.Join(fragments, patternWildcard)
	if fragments[0] != "" {
		template = includeFullPath(base, template)
	}
	fragments = strings.Split(filepath.Clean(template), patternWildcard)

	// Adjacent variables are one wildcard.
	merged := []string{fragments[0]}
	for _, fragment := range fragments[1 : len(fragments)-1] {
		if fragment != "" {
			merged = append(merged, fragment)
		}
	}
	merged = append(merged, fragments[len(fragments)-1])
	if len(merged)-1 > maxSecretPatternWildcards {
		return nil, "", false
	}

	// An empty variable between two slashes leaves "a//b", which opens "a/b".
	patterns = []secretPathPattern{{merged[0]}}
	for _, fragment := range merged[1:] {
		var next []secretPathPattern
		for _, pattern := range patterns {
			previous := pattern[len(pattern)-1]
			next = append(next, append(slices.Clone(pattern), fragment))
			if strings.HasSuffix(previous, "/") && strings.HasPrefix(fragment, "/") {
				collapsed := slices.Clone(pattern)
				collapsed[len(collapsed)-1] = previous + fragment[1:]
				next = append(next, collapsed)
			}
		}
		patterns = next
	}

	if index := strings.LastIndex(merged[0], "/"); index >= 0 && filepath.IsAbs(merged[0]) {
		anchor = merged[0][:index+1]
	}
	for _, pattern := range patterns {
		for i, fragment := range pattern {
			pattern[i] = foldPathName(fragment)
		}
	}
	return patterns, anchor, true
}

// hasDotElementNextToVariable reports whether a "." or ".." path element may
// touch a variable. A variable may end or start with "/", which turns the
// text next to it into a whole element that cleaning would fold into the
// variable, and ".." after a variable climbs out of a directory that is only
// known per request.
func hasDotElementNextToVariable(fragments []string) bool {
	isDot := func(element string) bool { return element == "." || element == ".." }
	for i, fragment := range fragments {
		elements := strings.Split(fragment, "/")
		if i > 0 && (isDot(elements[0]) || slices.Contains(elements, "..")) {
			return true
		}
		if i < len(fragments)-1 && isDot(elements[len(elements)-1]) {
			return true
		}
	}
	return false
}

// variableReference records a secret path built from variables. Its patterns
// match the names a request may ask for. Each file they match is also
// recorded like a static reference, together with the file it opens, so that
// another name for that file, such as a hard link, a symlink or another
// spelling on a case-insensitive file system, is recognised too.
func (scan *secretReferenceScan) variableReference(base, value string) {
	patterns, anchor, ok := secretPathPatterns(base, value)
	if !ok {
		scan.references.anyFile = true
		return
	}
	// A path that starts with a variable may lie anywhere. Read-only callers
	// only reach files below the configuration root, so that is searched.
	// Otherwise the directory before the first variable is searched, since
	// the variable part may lead into the root through a symlink.
	walk := secretPatternWalk{root: scan.confRoot, matchRoot: scan.confRoot, fsys: scan.fsys}
	if anchor == "/" {
		// Searching the whole file system is out of reach, so any file
		// may be one this path names.
		scan.references.anyFile = true
		return
	}
	if anchor != "" {
		walk = secretPatternWalk{root: anchor, matchRoot: anchor, fsys: scan.fsys}
		// Search the directory as Nginx opens it, without folding "..", and
		// match what is found by the cleaned name the patterns use.
		if raw := includeFullPath(base, splitVariables(value)[0]); strings.Contains(raw, "/") {
			walk.root = raw[:strings.LastIndex(raw, "/")+1]
		}
	}

	key := walk.root + patternWildcard + strings.Join(patterns[0], patternWildcard)
	if _, done := scan.patterns[key]; done {
		return
	}
	scan.patterns[key] = struct{}{}
	scan.references.patterns = append(scan.references.patterns, patterns...)
	scan.walks[walk] = append(scan.walks[walk], patterns...)
}

// widenVariableReferences adds, for every secret path built from variables
// that may climb out of the directories written before them, the pattern
// that keeps only what follows the last such variable. The narrow pattern
// stays as well: it is one of the files the path may name.
func (scan *secretReferenceScan) widenVariableReferences() {
	if scan.definitions == nil {
		scan.definitions = map[string][]variableDefinition{}
	}
	for _, include := range scan.valueIncludes {
		for _, definition := range valueIncludeDefinitions(scan.fsys, include, scan.bases[0], scan.followIncludes) {
			scan.definitions[definition.name] = append(scan.definitions[definition.name], definition)
		}
	}
	climbing := variableClimbing{
		definitions:   scan.definitions,
		regexSubjects: scan.regexSubjects,
		rewrites:      scan.rewrites,
		scripting:     scan.scripting,
		memo:          map[string]bool{},
	}
	for _, reference := range scan.variableValues {
		if widened, ok := widenClimbingVariables(reference.value, climbing.climbs); ok {
			scan.variableReference(reference.base, widened)
		}
	}
}

// secretPatternWalk is a directory searched for the files that variable paths
// name, and the name it is matched under.
type secretPatternWalk struct {
	root, matchRoot string
	// fsys is the file system searched.
	fsys secretScanFS
}

// matchVariableReferences searches each directory once for the files that
// every variable path below it names. Each search may visit up to
// maxSecretPatternWalkEntries entries, and together they may visit no more
// than walkBudget; past either, any file may be a secret.
func (scan *secretReferenceScan) matchVariableReferences() {
	walks := make([]secretPatternWalk, 0, len(scan.walks))
	for walk := range scan.walks {
		walks = append(walks, walk)
	}
	// The configuration root first, then in a stable order, so that a
	// budget that runs out does so the same way on every scan.
	slices.SortFunc(walks, func(a, b secretPatternWalk) int {
		if (a.root == scan.confRoot) != (b.root == scan.confRoot) {
			if a.root == scan.confRoot {
				return -1
			}
			return 1
		}
		return strings.Compare(a.root+patternWildcard+a.matchRoot, b.root+patternWildcard+b.matchRoot)
	})
	for _, walk := range walks {
		result, _ := cachedSecretPatternWalk(walk, scan.walks[walk])
		scan.walkBudget -= result.entries
		if result.exhausted || scan.walkBudget < 0 {
			scan.references.anyFile = true
			return
		}
		// The files are looked up again, so a match the cache kept is
		// recorded with the file it opens now.
		for _, path := range result.matches {
			scan.record(scan.references.patternFiles, path)
		}
	}
}

// walkSecretPatternFiles finds every file below root whose name matches one
// of the patterns. Directory symlinks are followed, since Nginx follows them
// when it opens a path, except into a directory that is already being
// searched on the same path, which would never end. matchRoot is the name
// root is matched under. Past maxSecretPatternWalkEntries entries the search
// stops and the result is exhausted.
//
// Every directory and symlink the search looks up is kept with what the
// lookup found, so the result can be reused for as long as each of them
// looks the same; see cachedSecretPatternWalk.
func walkSecretPatternFiles(walk secretPatternWalk, patterns []secretPathPattern) *secretPatternWalkResult {
	fsys := walk.fsys
	result := &secretPatternWalkResult{searched: secretWalkClock(), fsys: fsys}
	lookup := func(path string, identityOnly bool) os.FileInfo {
		info, err := fsys.stat(path)
		if err != nil {
			result.noteError(err)
			info = nil
		}
		result.dependencies = append(result.dependencies, secretWalkDependency{
			path:         path,
			state:        secretWalkFileStateOf(info),
			identityOnly: identityOnly,
		})
		return info
	}

	type directory struct {
		path, name string
		ancestors  []string
	}
	pending := []directory{{path: walk.root, name: walk.matchRoot}}
	for len(pending) > 0 {
		last := len(pending) - 1
		current := pending[last]
		pending = pending[:last]

		// The directory is looked up before it is read, so an entry added
		// after the read changes what the lookup found.
		if lookup(current.path, false) == nil {
			continue
		}
		resolved, err := fsys.evalSymlinks(current.path)
		if err != nil {
			result.noteError(err)
			continue
		}
		if slices.Contains(current.ancestors, resolved) {
			continue
		}
		ancestors := append(slices.Clone(current.ancestors), resolved)
		entries, err := fsys.readDir(current.path)
		if err != nil {
			result.noteError(err)
			continue
		}
		for _, entry := range entries {
			if result.entries >= maxSecretPatternWalkEntries {
				result.exhausted = true
				return result
			}
			result.entries++

			path := strings.TrimSuffix(current.path, "/") + "/" + entry.Name()
			name := strings.TrimSuffix(current.name, "/") + "/" + entry.Name()
			isDir := entry.IsDir()
			if entry.Type()&fs.ModeSymlink != 0 {
				// A directory it opens is looked up again when it is
				// read; a file it opens only has to stay the same file.
				info := lookup(path, true)
				if info == nil {
					continue
				}
				isDir = info.IsDir()
			}
			if isDir {
				pending = append(pending, directory{path: path, name: name, ancestors: ancestors})
				continue
			}
			folded := foldPathName(name)
			if slices.ContainsFunc(patterns, func(pattern secretPathPattern) bool { return pattern.match(folded) }) {
				result.matches = append(result.matches, path)
			}
		}
	}
	return result
}

// matchesPattern reports whether a path matches a secret path built from
// variables.
func (references *SecretReferences) matchesPattern(path string) bool {
	if len(references.patterns) == 0 {
		return false
	}
	folded := foldPathName(path)
	return slices.ContainsFunc(references.patterns, func(pattern secretPathPattern) bool {
		return pattern.match(folded)
	})
}

// loadsAsConfiguration reports whether path is a file Nginx loads as
// configuration, by name or by the file it opens.
func (references *SecretReferences) loadsAsConfiguration(path, resolved string) bool {
	if _, ok := references.loaded[path]; ok {
		return true
	}
	if _, ok := references.loaded[resolved]; ok && resolved != "" {
		return true
	}
	info, err := references.fsys.stat(path)
	if err != nil {
		return false
	}
	for _, loaded := range references.loaded {
		if os.SameFile(info, loaded) {
			return true
		}
	}
	return false
}
