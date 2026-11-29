package nginx

import (
	"context"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"
)

// ResolvedTargetPath is where the machine that runs nginx resolves a path.
type ResolvedTargetPath struct {
	// Path is the real path of the longest existing ancestor, with every
	// symlink and ".." in it resolved by the target, followed by the
	// components that do not exist yet, as written.
	Path string
	// LeafHidden reports that the last component could not be inspected
	// because its directory is not searchable by the user the report runs
	// as. It is kept as written then, as if it did not exist.
	LeafHidden bool
}

const (
	// maxTargetPathsPerRun and maxTargetPathBytesPerRun bound one report, so
	// a large configuration cannot exceed the limits of the target: docker
	// exec passes the script as a single argument, which Linux caps at
	// 128 KiB.
	maxTargetPathsPerRun     = 256
	maxTargetPathBytesPerRun = 64 * 1024
	targetPathsTimeout       = 15 * time.Second
)

// targetPathsScript runs on the nginx target with the paths to resolve as
// its positional parameters, which targetScript sets from a quoted
// here-document, never from script text or a command line. Every expansion
// below is quoted, so no character of a path is read as shell syntax.
//
// For each path it walks up to the longest ancestor that exists (or is a
// symlink, dangling or not), resolves that ancestor with readlink -f, which
// GNU, BusyBox and macOS all provide, and appends the components that do not
// exist. A missing component below a directory that cannot be searched may
// in fact exist, so a path is only resolved when that applies at most to its
// last component, and the line then says so. A path that cannot be resolved
// prints nothing.
//
// Each line is "R", the path's 1-based index, the hidden flag and the
// resolved path, separated by tabs and closed by a "." field, so a line cut
// short or split by a newline in a symlink target reads as malformed.
const targetPathsScript = `nl='
'
i=0
for p do
	i=$((i+1))
	b=$p s= n=0
	while [ "$b" != / ] && [ ! -e "$b" ] && [ ! -L "$b" ]; do
		s=/${b##*/}$s
		b=${b%/*}
		b=${b:-/}
		n=$((n+1))
	done
	h=0
	if [ "$n" -gt 0 ] && [ -d "$b" ] && [ ! -x "$b" ]; then
		[ "$n" -eq 1 ] || continue
		h=1
	fi
	r=$(readlink -f -- "$b" 2>/dev/null && echo x) || continue
	r=${r%x}
	case $r in
	/*"$nl") r=${r%"$nl"} ;;
	*) continue ;;
	esac
	if [ "$r" = / ] && [ -n "$s" ]; then r=; fi
	printf 'R\t%s\t%s\t%s%s\t.\n' "$i" "$h" "$r" "$s"
done
`

// ResolveTargetPaths asks the machine that runs nginx where each path
// leads, through the same runner every nginx command uses, in as few round
// trips as the size limits allow. It exists for the control modes where
// TargetFilesystemMatchesNginx is false.
//
// The result holds only the paths the target resolved. A path is left out
// when it is not absolute and clean in slash form, holds a ".." component, a
// NUL, a CR or a line feed, or when the target cannot resolve it; callers
// treat a missing path as unresolvable. The error is set when a report
// fails, in which case nothing is returned.
func ResolveTargetPaths(paths []string) (map[string]ResolvedTargetPath, error) {
	return ResolveTargetPathsVia(runTargetScript, paths)
}

// ResolveTargetPathsVia is ResolveTargetPaths with the script runner given.
func ResolveTargetPathsVia(run ScriptFunc, paths []string) (map[string]ResolvedTargetPath, error) {
	var valid []string
	for _, p := range paths {
		if isResolvableTargetPath(p) && !slices.Contains(valid, p) {
			valid = append(valid, p)
		}
	}

	resolved := make(map[string]ResolvedTargetPath, len(valid))
	for _, chunk := range chunkTargetPaths(valid) {
		if err := resolveTargetPathChunk(run, chunk, resolved); err != nil {
			return nil, err
		}
	}
	return resolved, nil
}

// chunkTargetPaths splits paths into reports of at most maxTargetPathsPerRun
// paths and, unless a single path is longer, maxTargetPathBytesPerRun bytes.
func chunkTargetPaths(paths []string) [][]string {
	var chunks [][]string
	var chunk []string
	size := 0
	for _, p := range paths {
		if len(chunk) > 0 && (len(chunk) == maxTargetPathsPerRun || size+len(p)+1 > maxTargetPathBytesPerRun) {
			chunks = append(chunks, chunk)
			chunk, size = nil, 0
		}
		chunk = append(chunk, p)
		size += len(p) + 1
	}
	if len(chunk) > 0 {
		chunks = append(chunks, chunk)
	}
	return chunks
}

func resolveTargetPathChunk(run ScriptFunc, chunk []string, resolved map[string]ResolvedTargetPath) error {
	ctx, cancel := context.WithTimeout(context.Background(), targetPathsTimeout)
	defer cancel()

	script, err := targetScript(targetPathsScript, chunk)
	if err != nil {
		return err
	}
	out, err := run(ctx, script)
	if err != nil {
		return err
	}
	for index, result := range parseTargetPaths(out, len(chunk)) {
		resolved[chunk[index]] = result
	}
	return nil
}

// isResolvableTargetPath reports a path that may be sent to the target: an
// absolute, clean slash path without "..", NUL, CR or line feed.
func isResolvableTargetPath(p string) bool {
	if !strings.HasPrefix(p, "/") || path.Clean(p) != p || strings.ContainsAny(p, "\x00\r\n") {
		return false
	}
	return !slices.Contains(strings.Split(p, "/"), "..")
}

// parseTargetPaths reads the report of targetPathsScript for count paths,
// keyed by 0-based index. A line that does not have exactly the expected
// fields, names an index out of range, or holds a path that is not absolute
// and clean is ignored, and an index reported twice is dropped, so stray or
// forged output can only make a path unresolvable.
func parseTargetPaths(out string, count int) map[int]ResolvedTargetPath {
	results := map[int]ResolvedTargetPath{}
	conflicting := map[int]bool{}
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Split(strings.TrimSuffix(line, "\r"), "\t")
		if len(fields) != 5 || fields[0] != "R" || fields[4] != "." {
			continue
		}
		index, err := strconv.Atoi(fields[1])
		if err != nil || index < 1 || index > count || (fields[2] != "0" && fields[2] != "1") {
			continue
		}
		p := fields[3]
		if !strings.HasPrefix(p, "/") || path.Clean(p) != p {
			continue
		}
		index--
		if _, seen := results[index]; seen || conflicting[index] {
			delete(results, index)
			conflicting[index] = true
			continue
		}
		results[index] = ResolvedTargetPath{Path: p, LeafHidden: fields[2] == "1"}
	}
	return results
}
