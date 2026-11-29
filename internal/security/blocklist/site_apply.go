package blocklist

import (
	"errors"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/0xJacky/Nginx-UI/internal/access_list"
	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/internal/nginx/textedit"
	"github.com/uozi-tech/cosy/logger"
)

var (
	// ErrConfigSyntax is returned when a site configuration cannot be parsed
	// safely for blocklist include edits.
	ErrConfigSyntax = textedit.ErrSyntax
	// ErrNoServerBlock is returned when applying a blocklist to a site file
	// that contains no server block.
	ErrNoServerBlock = errors.New("no server block found in site configuration")

	relativeIncludePattern = regexp.MustCompile(`^` + DirName + `/([0-9]+)\.conf$`)
	fileNamePattern        = regexp.MustCompile(`^([0-9]+)\.conf$`)
	windowsDrivePattern    = regexp.MustCompile(`^[A-Za-z]:/`)
)

// SourceIDFromInclude extracts the blocklist source ID from an include
// parameter that points into the directory the blocklist files are written
// to: the relative blocklists/<id>.conf that IncludePath writes, which nginx
// resolves against its configuration directory, or the absolute path of that
// file. A blocklists directory anywhere else belongs to something else and is
// never treated as a blocklist source.
func SourceIDFromInclude(param string) (uint64, bool) {
	param = path.Clean(toSlash(strings.TrimSpace(param)))
	match := relativeIncludePattern.FindStringSubmatch(param)
	if match == nil {
		match = fileNamePattern.FindStringSubmatch(path.Base(param))
		if match == nil || !sameDir(path.Dir(param), path.Clean(toSlash(Default().Dir()))) {
			return 0, false
		}
	}
	id, err := strconv.ParseUint(match[1], 10, 64)
	if err != nil || id == 0 {
		return 0, false
	}
	return id, true
}

func toSlash(p string) string {
	return strings.ReplaceAll(p, `\`, "/")
}

// sameDir compares two cleaned, slash separated directories. Windows paths
// are compared without regard to case, as the Windows filesystem does.
func sameDir(a, b string) bool {
	if windowsDrivePattern.MatchString(a) && windowsDrivePattern.MatchString(b) {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// ScanSiteReferences scans sites-available under confDir and returns a map from
// blocklist source ID to the sorted list of site filenames that include it.
// Unparsable files are skipped.
func ScanSiteReferences(confDir string) map[uint64][]string {
	refs := make(map[uint64][]string)
	dir := filepath.Join(confDir, "sites-available")
	entries, err := nginx.ReadDir(dir)
	if err != nil {
		if !os.IsNotExist(err) {
			logger.Warnf("Scanning %s for blocklist references failed: %v", dir, err)
		}
		return refs
	}

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		raw, readErr := nginx.ReadFile(filepath.Join(dir, entry.Name()))
		if readErr != nil {
			continue
		}
		ids, parseErr := ReferencesInContent(string(raw))
		if parseErr != nil {
			continue
		}
		for _, id := range ids {
			refs[id] = append(refs[id], entry.Name())
		}
	}

	for id := range refs {
		slices.Sort(refs[id])
	}
	return refs
}

// ReferencesInContent returns the deduplicated list of blocklist source IDs
// included anywhere inside the given Nginx configuration content.
func ReferencesInContent(content string) ([]uint64, error) {
	roots, err := textedit.Parse(content)
	if err != nil {
		return nil, err
	}
	seen := make(map[uint64]struct{})
	var ids []uint64
	textedit.Walk(roots, func(st *textedit.Statement) {
		if st.Name == "include" && len(st.Args) == 1 {
			if id, ok := SourceIDFromInclude(st.Args[0]); ok {
				if _, exists := seen[id]; !exists {
					seen[id] = struct{}{}
					ids = append(ids, id)
				}
			}
		}
	})
	return ids, nil
}

// ApplyToContent adds or removes `include blocklists/<sourceID>.conf;` in a
// site configuration without altering any other bytes of the file.
//
// When enable is true, every server block that does not already include the
// source directly receives the include directive in front of its first allow
// or deny rule or access list include, otherwise after server_name (or listen,
// or at the top of the block). Nginx checks allow and deny rules in order and
// stops at the first match, so a blocklist behind an "allow" rule, or behind
// the closing "allow all" or "deny all" of an access list, would never apply.
// For the same reason an existing direct include of the source that sits
// behind such a rule is moved in front of it.
//
// When enable is false, every include of the source anywhere in the file
// (server or location blocks) is removed.
func ApplyToContent(content string, sourceID uint64, enable bool) (string, bool, error) {
	roots, err := textedit.Parse(content)
	if err != nil {
		return "", false, err
	}

	if !enable {
		var spans []textedit.Span
		textedit.Walk(roots, func(st *textedit.Statement) {
			if st.Name == "include" && len(st.Args) == 1 {
				if id, ok := SourceIDFromInclude(st.Args[0]); ok && id == sourceID {
					spans = append(spans, textedit.Span{Start: st.Start, End: st.End})
				}
			}
		})
		if len(spans) == 0 {
			return content, false, nil
		}
		return textedit.RemoveSpans(content, spans), true, nil
	}

	servers := textedit.ServerBlocks(roots)
	if len(servers) == 0 {
		return "", false, ErrNoServerBlock
	}

	updated := content
	changed := false

	// Drop direct includes of the source that come after an access rule, so
	// the pass below puts them back in front of it.
	var misplaced []textedit.Span
	for _, server := range servers {
		misplaced = append(misplaced, misplacedIncludes(server.Children, sourceID)...)
	}
	if len(misplaced) > 0 {
		updated = textedit.RemoveSpans(updated, misplaced)
		changed = true
		if roots, err = textedit.Parse(updated); err != nil {
			return "", false, err
		}
		servers = textedit.ServerBlocks(roots)
	}

	includeDirective := IncludeLine(sourceID)

	// Process server blocks from last to first so earlier byte offsets remain
	// valid while inserting into later blocks.
	for i := len(servers) - 1; i >= 0; i-- {
		server := servers[i]
		if hasDirectBlocklistInclude(server.Children, sourceID) {
			continue
		}
		if rule := firstAccessRule(server.Children); rule != nil {
			updated = textedit.InsertBefore(updated, rule, []string{includeDirective})
		} else {
			updated = textedit.InsertLines(updated, server, false, insertAnchor(server.Children), []string{includeDirective})
		}
		changed = true
	}

	return updated, changed, nil
}

func hasDirectBlocklistInclude(children []*textedit.Statement, sourceID uint64) bool {
	for _, st := range children {
		if isSourceInclude(st, sourceID) {
			return true
		}
	}
	return false
}

func isSourceInclude(st *textedit.Statement, sourceID uint64) bool {
	if st.Name != "include" || len(st.Args) != 1 {
		return false
	}
	id, ok := SourceIDFromInclude(st.Args[0])
	return ok && id == sourceID
}

// misplacedIncludes returns the direct includes of the source that follow the
// first access rule of a server block, where they would never take effect.
func misplacedIncludes(children []*textedit.Statement, sourceID uint64) []textedit.Span {
	rule := firstAccessRule(children)
	if rule == nil {
		return nil
	}
	var spans []textedit.Span
	for _, st := range children {
		if st.Start > rule.Start && isSourceInclude(st, sourceID) {
			spans = append(spans, textedit.Span{Start: st.Start, End: st.End})
		}
	}
	return spans
}

// firstAccessRule returns the first allow or deny rule, or access list
// include, directly inside a server block. The blocklist include has to come
// before it, see ApplyToContent.
func firstAccessRule(children []*textedit.Statement) *textedit.Statement {
	for _, st := range children {
		switch st.Name {
		case "allow", "deny":
			return st
		case "include":
			if len(st.Args) == 1 {
				if _, ok := access_list.SlugFromInclude(st.Args[0]); ok {
					return st
				}
			}
		}
	}
	return nil
}

// insertAnchor picks the directive after which a blocklist include should be
// placed inside a server block: after server_name when present, otherwise after
// the last listen directive, or nil to insert at the top of the block.
func insertAnchor(children []*textedit.Statement) *textedit.Statement {
	var lastListen *textedit.Statement
	for _, st := range children {
		if st.Name == "server_name" {
			return st
		}
		if st.Name == "listen" {
			lastListen = st
		}
	}
	return lastListen
}
