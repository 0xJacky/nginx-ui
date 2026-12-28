package inspect

import (
	"errors"
	"slices"
	"strings"

	"github.com/0xJacky/Nginx-UI/internal/nginx/textedit"
)

// Comments that mark the lines inspection adds to a server block besides its
// own access_log, so that turning inspection off restores the block.
const (
	// markerInherited precedes a copy of an access_log the server inherited.
	// A server inherits the access_log directives of the http or stream
	// block only while it has none of its own, so adding the inspection
	// log alone would stop the logging it had.
	markerInherited = "# nginx-ui inspect: inherited access_log, removed with inspection"
	// markerOff precedes an inspection log that replaced "access_log off",
	// which would cancel every access_log of the block, the inspection log
	// included. The server still writes no file. When it ends with a
	// semicolon, what follows markerReplaces is the directive as it was.
	markerOff = markerReplaces + "access_log off"

	markerReplaces = "# nginx-ui inspect: replaces "
)

// ErrNoServerBlock is returned for a file without a server block.
var ErrNoServerBlock = errors.New("inspect: the configuration has no server block")

// isInspectLog reports whether st is an access_log that sends to inspection.
func isInspectLog(st *textedit.Statement) bool {
	return st.Name == "access_log" && len(st.Args) > 0 &&
		strings.HasPrefix(st.Args[0], "syslog:") &&
		strings.Contains(st.Args[0], "tag="+SyslogTag)
}

// inspectTargets lists where the inspection logs of a site or stream file send
// to.
func inspectTargets(content string) []string {
	roots, err := textedit.Parse(content)
	if err != nil {
		return nil
	}
	var targets []string
	for _, server := range textedit.ServerBlocks(roots) {
		for _, st := range server.Children {
			if isInspectLog(st) {
				targets = append(targets, st.Args[0])
			}
		}
	}
	return targets
}

// retarget makes the inspection logs that send to one of from send to target.
// Their other parameters, and logs a person pointed elsewhere, stay.
func retarget(content string, from []string, target string) (string, bool, error) {
	roots, err := textedit.Parse(content)
	if err != nil {
		return "", false, err
	}
	servers := textedit.ServerBlocks(roots)
	changed := false
	// From the last to the first, so the offsets of the earlier ones stay
	// valid.
	for i := len(servers) - 1; i >= 0; i-- {
		children := servers[i].Children
		for j := len(children) - 1; j >= 0; j-- {
			st := children[j]
			if !isInspectLog(st) || !slices.Contains(from, st.Args[0]) {
				continue
			}
			args := append([]string{target}, st.RawArgs[1:]...)
			content = content[:st.Start] + "access_log " + strings.Join(args, " ") + ";" + content[st.End:]
			changed = true
		}
	}
	return content, changed, nil
}

func commentText(s string) string {
	return strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(s), "#"))
}

func hasMarker(st *textedit.Statement, marker string) bool {
	for _, c := range st.Comments {
		if commentText(c.Text) == commentText(marker) ||
			marker == markerOff && strings.HasPrefix(strings.TrimSpace(c.Text), markerReplaces) {
			return true
		}
	}
	return false
}

// restoreOff puts the directive an inspection log took the place of back where
// its marker is, and removes the log. ok is false when the marker does not hold
// the directive.
func restoreOff(content string, log *textedit.Statement) (restored string, ok bool) {
	for _, c := range log.Comments {
		original, found := strings.CutPrefix(strings.TrimSpace(c.Text), markerReplaces)
		if !found || !strings.HasSuffix(original, ";") || c.Start >= log.Start {
			continue
		}
		_, below, _ := strings.Cut(content[c.Start:log.Start], "\n")
		if strings.TrimSpace(below) == "" {
			return content[:c.Start] + original + content[log.End:], true
		}
		// A person wrote comments in between, which stay.
		content = textedit.RemoveSpans(content, []textedit.Span{{Start: log.Start, End: log.End}})
		return content[:c.Start] + original + content[c.End:], true
	}
	return content, false
}

// replaceOff puts the inspection log where off is, and keeps off as it was in
// the marker above it, so that removing the log restores every byte. It
// leaves an off that does not start its line, or spans several, to the caller.
func replaceOff(content string, off *textedit.Statement, directive string) (string, bool) {
	lineStart := strings.LastIndexByte(content[:off.Start], '\n') + 1
	indent, original := content[lineStart:off.Start], content[off.Start:off.End]
	if strings.TrimSpace(indent) != "" || strings.ContainsAny(original, "\r\n#") || !strings.HasSuffix(original, ";") {
		return content, false
	}
	eol := "\n"
	if strings.Contains(content, "\r\n") {
		eol = "\r\n"
	}
	return content[:off.Start] + markerReplaces + original + eol + indent + directive + content[off.End:], true
}

// Inspected reports whether every server block of a site or stream file sends
// to inspection, and whether any does.
func Inspected(content string) (all, any bool, err error) {
	roots, err := textedit.Parse(content)
	if err != nil {
		return false, false, err
	}
	servers := textedit.ServerBlocks(roots)
	if len(servers) == 0 {
		return false, false, nil
	}
	all = true
	for _, server := range servers {
		found := false
		for _, st := range server.Children {
			if isInspectLog(st) {
				found = true
			}
		}
		all = all && found
		any = any || found
	}
	return all, any, nil
}

// ApplyToContent adds or removes the inspection access_log in every server
// block of a site or stream file and leaves every other byte as it was.
//
// directive is the access_log to add (AccessLogDirective). inherited are the
// access_log directives of the enclosing http or stream block, which a server
// without an access_log of its own uses: they are copied into such a server
// so that its logging does not change. A server with "access_log off" gets
// the inspection log in its place.
//
// Locations with an access_log of their own keep it and are not inspected.
func ApplyToContent(content, directive string, inherited []string, enable bool) (string, bool, error) {
	roots, err := textedit.Parse(content)
	if err != nil {
		return "", false, err
	}
	servers := textedit.ServerBlocks(roots)
	if len(servers) == 0 {
		return "", false, ErrNoServerBlock
	}
	if !enable {
		return removeFrom(content, servers)
	}

	updated, changed := content, false
	// From the last server to the first, so the offsets of the earlier ones
	// stay valid.
	for i := len(servers) - 1; i >= 0; i-- {
		server := servers[i]
		var logs []*textedit.Statement
		var off *textedit.Statement
		inspected := false
		for _, st := range server.Children {
			if st.Name != "access_log" {
				continue
			}
			switch {
			case isInspectLog(st):
				inspected = true
			case len(st.Args) == 1 && st.Args[0] == "off":
				off = st
			default:
				logs = append(logs, st)
			}
		}
		switch {
		case inspected:
			continue
		case off != nil:
			if replaced, ok := replaceOff(updated, off, directive); ok {
				updated = replaced
				break
			}
			updated = textedit.InsertBefore(updated, off, []string{markerOff, directive})
			updated, err = removeReplacedOff(updated)
			if err != nil {
				return "", false, err
			}
		case len(logs) > 0:
			updated = textedit.InsertLines(updated, server, false, logs[len(logs)-1], []string{directive})
		default:
			lines := make([]string, 0, 2*len(inherited)+1)
			for _, log := range inherited {
				lines = append(lines, markerInherited, log)
			}
			lines = append(lines, directive)
			updated = textedit.InsertLines(updated, server, false, anchorOf(server), lines)
		}
		changed = true
	}
	return updated, changed, nil
}

// removeReplacedOff removes the "access_log off" that follows the
// lines just inserted in front of it. The file is parsed again, since the
// insertion moved it: it is the off directive whose comments carry no marker
// and that directly follows an inspection log with markerOff.
func removeReplacedOff(content string) (string, error) {
	roots, err := textedit.Parse(content)
	if err != nil {
		return "", err
	}
	var spans []textedit.Span
	for _, server := range textedit.ServerBlocks(roots) {
		for i, st := range server.Children {
			if i > 0 && st.Name == "access_log" && len(st.Args) == 1 && st.Args[0] == "off" &&
				isInspectLog(server.Children[i-1]) && hasMarker(server.Children[i-1], markerOff) {
				spans = append(spans, textedit.Span{Start: st.Start, End: st.End})
			}
		}
	}
	return textedit.RemoveSpans(content, spans), nil
}

// anchorOf is the directive after which the inspection lines go: the last
// server_name or listen, or nil for the top of the block.
func anchorOf(server *textedit.Statement) *textedit.Statement {
	var anchor *textedit.Statement
	for _, st := range server.Children {
		if st.Name == "listen" || st.Name == "server_name" {
			anchor = st
		}
	}
	return anchor
}

// removeFrom takes out every inspection log and inherited copy, and puts
// "access_log off" back where an inspection log replaced it.
func removeFrom(content string, servers []*textedit.Statement) (string, bool, error) {
	restored := restoreReplaced(content, servers)
	if restored == content {
		return removeLogs(content, servers)
	}
	roots, err := textedit.Parse(restored)
	if err != nil {
		return "", false, err
	}
	updated, _, err := removeLogs(restored, textedit.ServerBlocks(roots))
	return updated, true, err
}

// restoreReplaced puts back every directive a marker holds.
func restoreReplaced(content string, servers []*textedit.Statement) string {
	var logs []*textedit.Statement
	for _, server := range servers {
		textedit.Walk([]*textedit.Statement{server}, func(st *textedit.Statement) {
			if isInspectLog(st) {
				logs = append(logs, st)
			}
		})
	}
	// From the last to the first, so the offsets of the earlier ones stay valid.
	slices.SortFunc(logs, func(a, b *textedit.Statement) int { return b.Start - a.Start })
	for _, log := range logs {
		content, _ = restoreOff(content, log)
	}
	return content
}

func removeLogs(content string, servers []*textedit.Statement) (string, bool, error) {
	var spans []textedit.Span
	var restore []*textedit.Statement
	for _, server := range servers {
		textedit.Walk([]*textedit.Statement{server}, func(st *textedit.Statement) {
			if st.Name != "access_log" {
				return
			}
			switch {
			case isInspectLog(st) && hasMarker(st, markerOff):
				restore = append(restore, st)
			case isInspectLog(st) || hasMarker(st, markerInherited):
				spans = append(spans, withComments(st))
			}
		})
	}
	if len(spans) == 0 && len(restore) == 0 {
		return content, false, nil
	}
	// Put "access_log off" in front of the logs it was replaced by, from
	// the last to the first, then remove those logs with their marker.
	updated := content
	for i := len(restore) - 1; i >= 0; i-- {
		updated = textedit.InsertBefore(updated, restore[i], []string{"access_log off;"})
	}
	if len(restore) > 0 {
		roots, err := textedit.Parse(updated)
		if err != nil {
			return "", false, err
		}
		spans = spans[:0]
		textedit.Walk(roots, func(st *textedit.Statement) {
			if st.Name == "access_log" && (isInspectLog(st) || hasMarker(st, markerInherited)) {
				spans = append(spans, withComments(st))
			}
		})
	}
	return textedit.RemoveSpans(updated, spans), true, nil
}

// withComments is the span of a statement with the marker comments above it.
func withComments(st *textedit.Statement) textedit.Span {
	start := st.Start
	for _, c := range st.Comments {
		if strings.HasPrefix(commentText(c.Text), "nginx-ui inspect:") && c.Start < start {
			start = c.Start
		}
	}
	return textedit.Span{Start: start, End: st.End}
}
