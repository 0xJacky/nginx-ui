package parser

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	pathpkg "path"
	"sort"
	"strings"

	"github.com/0xJacky/Nginx-UI/internal/ngxconf/ast"
)

type includeState struct {
	activeStack map[string]struct{}
	depth       int
	files       int
	bytes       int64
	maxDepth    int
	maxFiles    int
	maxBytes    int64
}

func newIncludeState(opts Options, initialPath string) *includeState {
	maxDepth := opts.MaxIncludeDepth
	if maxDepth <= 0 {
		maxDepth = DefaultMaxIncludeDepth
	}
	maxFiles := opts.MaxIncludeFiles
	if maxFiles <= 0 {
		maxFiles = DefaultMaxIncludeFiles
	}
	maxBytes := opts.MaxIncludeBytes
	if maxBytes <= 0 {
		maxBytes = DefaultMaxIncludeBytes
	}
	stack := make(map[string]struct{})
	if initialPath != "" {
		stack[normalizeIncludePath(initialPath)] = struct{}{}
	}
	return &includeState{
		activeStack: stack,
		maxDepth:    maxDepth,
		maxFiles:    maxFiles,
		maxBytes:    maxBytes,
	}
}

func parseWithIncludes(src string, opts Options, state *includeState) (*ast.Config, error) {
	p := newParser(src, opts, state)
	p.onInclude = p.expandInclude
	return p.parse()
}

func (p *parser) includeLimitErr(d *ast.Directive, msg string) error {
	return &SyntaxError{
		Err:     ErrIncludeLimitExceeded,
		Message: msg,
		File:    p.opts.FilePath,
		Offset:  d.Span.Start,
		Line:    d.Line,
		Column:  d.Column,
	}
}

func (p *parser) expandInclude(d *ast.Directive) error {
	rawPattern := d.Parameters[0].Value
	if rawPattern == "" {
		return nil
	}

	if p.opts.FS == nil {
		if p.opts.SkipIncludeErrors {
			return nil
		}
		return errors.New("ParseIncludes requires ParseFS or ParseFile")
	}

	resolved, err := p.resolveIncludePattern(rawPattern)
	if err != nil {
		if p.opts.SkipIncludeErrors {
			return nil
		}
		return err
	}

	isGlob := hasGlobMeta(rawPattern)

	var matches []string
	if isGlob {
		matches, err = fs.Glob(p.opts.FS, resolved)
		if err != nil {
			if p.opts.SkipIncludeErrors {
				return nil
			}
			return err
		}
		sort.Strings(matches)
	} else {
		matches = []string{resolved}
	}

	state := p.includeState
	for _, match := range matches {
		if strings.Contains(match, "..") || !fs.ValidPath(match) {
			if isGlob || p.opts.SkipIncludeErrors {
				continue
			}
			return fmt.Errorf("invalid include path %q", match)
		}
		if isGlob && isHiddenGlobMatch(resolved, match) {
			continue
		}

		// Skip directories matched by wildcards.
		info, err := fs.Stat(p.opts.FS, match)
		if err != nil {
			if isGlob || p.opts.SkipIncludeErrors {
				continue
			}
			return err
		}
		if info.IsDir() {
			continue
		}

		canon := normalizeIncludePath(match)
		if _, inStack := state.activeStack[canon]; inStack {
			if p.opts.ErrorOnIncludeCycle {
				return &SyntaxError{
					Err:     ErrIncludeCycle,
					Message: fmt.Sprintf("include cycle detected: %s", canon),
					File:    p.opts.FilePath,
					Offset:  d.Span.Start,
					Line:    d.Line,
					Column:  d.Column,
				}
			}
			continue
		}

		// Resource limits always abort, even when SkipIncludeErrors is true.
		if state.depth+1 > state.maxDepth {
			return p.includeLimitErr(d, fmt.Sprintf("include depth exceeds maximum (%d)", state.maxDepth))
		}
		if state.files+1 > state.maxFiles {
			return p.includeLimitErr(d, fmt.Sprintf("included file count exceeds maximum (%d)", state.maxFiles))
		}

		remainingBytes := state.maxBytes - state.bytes
		if remainingBytes < 0 {
			return p.includeLimitErr(d, fmt.Sprintf("included bytes exceed maximum (%d)", state.maxBytes))
		}

		data, err := readBoundedIncludeFile(p.opts.FS, match, remainingBytes)
		if err != nil {
			if errors.Is(err, ErrIncludeLimitExceeded) {
				return p.includeLimitErr(d, fmt.Sprintf("included bytes exceed maximum (%d)", state.maxBytes))
			}
			if p.opts.SkipIncludeErrors {
				continue
			}
			return err
		}

		state.files++
		state.bytes += int64(len(data))

		childOpts := p.opts
		childOpts.FilePath = match
		if childOpts.ConfigRoot == "" {
			childOpts.ConfigRoot = pathpkg.Dir(match)
		}

		state.activeStack[canon] = struct{}{}
		state.depth++
		childCfg, err := parseWithIncludes(string(data), childOpts, state)
		state.depth--
		delete(state.activeStack, canon)
		if err != nil {
			if errors.Is(err, ErrIncludeLimitExceeded) {
				return err
			}
			if p.opts.SkipIncludeErrors {
				continue
			}
			return err
		}

		d.Included = append(d.Included, childCfg)
		p.included = append(p.included, childCfg)
	}

	return nil
}

func readBoundedIncludeFile(fsys fs.FS, name string, maxBytes int64) ([]byte, error) {
	f, err := fsys.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, ErrIncludeLimitExceeded
	}
	return data, nil
}

func (p *parser) resolveIncludePattern(pattern string) (string, error) {
	if strings.Contains(pattern, "..") || strings.Contains(pattern, "\\") {
		return "", fmt.Errorf("invalid include path %q: parent directory traversal is not allowed", pattern)
	}
	if strings.HasPrefix(pattern, "/") {
		return "", fmt.Errorf("invalid include path %q: absolute paths are not allowed", pattern)
	}
	for _, seg := range strings.Split(pattern, "/") {
		if seg == ".." {
			return "", fmt.Errorf("invalid include path %q: parent directory traversal is not allowed", pattern)
		}
	}

	base := p.opts.ConfigRoot
	if base == "" && p.opts.FilePath != "" {
		base = pathpkg.Dir(p.opts.FilePath)
	}
	var resolved string
	if base == "" || base == "." {
		resolved = pathpkg.Clean(pattern)
	} else {
		resolved = pathpkg.Clean(pathpkg.Join(base, pattern))
	}
	if strings.Contains(resolved, "..") || !fs.ValidPath(resolved) {
		return "", fmt.Errorf("invalid include path %q", pattern)
	}
	return resolved, nil
}

func normalizeIncludePath(p string) string {
	return strings.TrimPrefix(pathpkg.Clean(p), "/")
}

func hasGlobMeta(pattern string) bool {
	return strings.ContainsAny(pattern, "*?[")
}

// isHiddenGlobMatch reports whether match contains a dot-prefixed path segment
// that was NOT explicitly dot-prefixed in pattern, matching Nginx/POSIX glob
// semantics where "conf.d/*" skips "conf.d/.DS_Store" while ".conf.d/*" still
// matches ".conf.d/app.conf".
func isHiddenGlobMatch(pattern, match string) bool {
	pSegs := splitSegments(pattern)
	mSegs := splitSegments(match)
	if len(mSegs) == 0 {
		return false
	}
	if len(pSegs) != len(mSegs) {
		mBase := mSegs[len(mSegs)-1]
		pBase := ""
		if len(pSegs) > 0 {
			pBase = pSegs[len(pSegs)-1]
		}
		return strings.HasPrefix(mBase, ".") && !strings.HasPrefix(pBase, ".")
	}
	for i := range mSegs {
		if strings.HasPrefix(mSegs[i], ".") && !strings.HasPrefix(pSegs[i], ".") {
			return true
		}
	}
	return false
}

func splitSegments(p string) []string {
	parts := strings.Split(p, "/")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if part == "" || part == "." {
			continue
		}
		out = append(out, part)
	}
	return out
}
