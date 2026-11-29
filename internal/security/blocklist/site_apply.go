package blocklist

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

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

	includePattern = regexp.MustCompile(`(?:^|/)blocklists/([0-9]+)\.conf$`)
)

// SourceIDFromInclude extracts the blocklist source ID from an include
// parameter, accepting relative and absolute spellings of blocklists/<id>.conf.
func SourceIDFromInclude(param string) (uint64, bool) {
	param = strings.ReplaceAll(strings.TrimSpace(param), `\`, "/")
	match := includePattern.FindStringSubmatch(param)
	if match == nil {
		return 0, false
	}
	id, err := strconv.ParseUint(match[1], 10, 64)
	if err != nil || id == 0 {
		return 0, false
	}
	return id, true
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
// source directly receives the include directive after server_name (or listen,
// or at the top of the block).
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

	includeDirective := IncludeLine(sourceID)
	updated := content
	changed := false

	// Process server blocks from last to first so earlier byte offsets remain
	// valid while inserting into later blocks.
	for i := len(servers) - 1; i >= 0; i-- {
		server := servers[i]
		if hasDirectBlocklistInclude(server.Children, sourceID) {
			continue
		}
		anchor := insertAnchor(server.Children)
		updated = textedit.InsertLines(updated, server, false, anchor, []string{includeDirective})
		changed = true
	}

	return updated, changed, nil
}

func hasDirectBlocklistInclude(children []*textedit.Statement, sourceID uint64) bool {
	for _, st := range children {
		if st.Name == "include" && len(st.Args) == 1 {
			if id, ok := SourceIDFromInclude(st.Args[0]); ok && id == sourceID {
				return true
			}
		}
	}
	return false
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
