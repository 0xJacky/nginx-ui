package inspect

import (
	"errors"
	"regexp"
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
	// What follows markerCopy is that directive, so that one a person
	// changed or put there instead stays.
	markerCopy = "# nginx-ui inspect: inherited, removed with inspection: "
	// markerInherited is what earlier builds wrote.
	markerInherited = "# nginx-ui inspect: inherited access_log, removed with inspection"
	markerInclude   = "# nginx-ui inspect: inherited include, removed with inspection"
	// markerOff precedes an inspection log that replaced "access_log off",
	// which would cancel every access_log of the block, the inspection log
	// included. The server still writes no file. When it ends with a
	// semicolon, what follows markerReplaces is the directive as it was.
	markerOff = markerReplaces + "access_log off"

	markerReplaces = "# nginx-ui inspect: replaces "
)

// ErrNoServerBlock is returned for a file without a server block.
var ErrNoServerBlock = errors.New("inspect: the configuration has no server block")

// ErrOffWithLogs is returned for a server with "access_log off" next to other
// logs, which nginx ignores then. Taking the off out would start them.
var ErrOffWithLogs = errors.New("inspect: a server has \"access_log off\" next to other access_log directives, which it turns off: remove one or the other first")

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
		if commentText(c.Text) == commentText(marker) {
			return true
		}
	}
	return false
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
		case off != nil && len(logs) > 0:
			return "", false, ErrOffWithLogs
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
				if log == IncludeDirective(HTTPInheritedFile) || log == IncludeDirective(StreamInheritedFile) {
					lines = append(lines, markerInclude, log)
				} else {
					lines = append(lines, markerCopy+log, log)
				}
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

// markerLine matches the comment lines inspection wrote. The parser gives a
// comment to the directive below it and drops one above a blank line, so after
// an edit by hand they are only found in the text.
var markerLine = regexp.MustCompile(`(?m)^[ \t]*(# nginx-ui inspect: [^\r\n]*?)[ \t]*\r?$`)

// offDirective is what a marker may hold. Anything else is not written back.
var offDirective = regexp.MustCompile(`^access_log\s+(off|"off"|'off')\s*;$`)

// removeFrom takes out every inspection log and inherited copy, and puts
// "access_log off" back where an inspection log replaced it.
func removeFrom(content string, servers []*textedit.Statement) (string, bool, error) {
	updated := content
	// From the last to the first, so the offsets of the earlier ones stay valid.
	for i := len(servers) - 1; i >= 0; i-- {
		updated = removeFromServer(updated, servers[i])
	}
	return updated, updated != content, nil
}

// replacement is a range of a text and what goes there instead.
type replacement struct {
	textedit.Span
	text string
}

func removeFromServer(content string, server *textedit.Statement) string {
	var logs []*textedit.Statement
	var includes []*textedit.Statement
	textedit.Walk(server.Children, func(st *textedit.Statement) {
		if st.Name == "access_log" {
			logs = append(logs, st)
		} else if st.Name == "include" {
			includes = append(includes, st)
		}
	})
	gone := map[*textedit.Statement]bool{}
	for _, st := range logs {
		gone[st] = isInspectLog(st)
	}
	var removed []textedit.Span
	var offs []textedit.Span
	for _, m := range markerLine.FindAllStringSubmatchIndex(content[server.BodyStart:server.BodyEnd], -1) {
		marker := textedit.Span{Start: server.BodyStart + m[2], End: server.BodyStart + m[3]}
		text := content[marker.Start:marker.End]
		switch {
		case text == markerInclude:
			removed = append(removed, marker)
			include := logBelow(content, marker, includes)
			if include != nil && directlyBelow(content, marker, include) && len(include.Args) == 1 &&
				(include.Args[0] == HTTPInheritedFile || include.Args[0] == StreamInheritedFile) {
				removed = append(removed, textedit.Span{Start: include.Start, End: include.End})
			}
		case text == markerInherited || strings.HasPrefix(text, markerCopy):
			removed = append(removed, marker)
			log := logBelow(content, marker, logs)
			if log == nil {
				continue
			}
			copied, known := strings.CutPrefix(text, markerCopy)
			if known && copied == "access_log "+strings.Join(log.RawArgs, " ")+";" || !known && directlyBelow(content, marker, log) {
				gone[log] = true
			}
		case strings.HasPrefix(text, markerReplaces):
			offs = append(offs, marker)
		}
	}
	// "access_log off" silences every other log of its block, one a person
	// added meanwhile too, so it only comes back when there is none.
	hasLog := slices.ContainsFunc(server.Children, func(st *textedit.Statement) bool {
		return st.Name == "access_log" && !gone[st]
	})
	var restored []replacement
	for _, marker := range offs {
		if hasLog {
			removed = append(removed, marker)
			continue
		}
		original := strings.TrimPrefix(content[marker.Start:marker.End], markerReplaces)
		if !offDirective.MatchString(original) {
			original = "access_log off;"
		}
		span := marker
		if log := logBelow(content, marker, logs); log != nil && isInspectLog(log) &&
			directlyBelow(content, marker, log) {
			// Up to the end of the log, so that what follows it on its line
			// follows the directive again.
			span.End = log.End
			delete(gone, log)
		}
		restored = append(restored, replacement{span, original})
	}
	for st, is := range gone {
		if is {
			removed = append(removed, textedit.Span{Start: st.Start, End: st.End})
		}
	}
	for i := len(restored) - 1; i >= 0; i-- {
		r := restored[i]
		content = content[:r.Start] + r.text + content[r.End:]
		for j := range removed {
			if removed[j].Start >= r.End {
				removed[j].Start += len(r.text) - (r.End - r.Start)
				removed[j].End += len(r.text) - (r.End - r.Start)
			}
		}
	}
	return textedit.RemoveSpans(content, removed)
}

// directlyBelow reports whether a log is on the line after its marker.
func directlyBelow(content string, marker textedit.Span, log *textedit.Statement) bool {
	between := content[marker.End:log.Start]
	return strings.TrimSpace(between) == "" && strings.Count(between, "\n") == 1
}

// logBelow returns the access_log a marker is about: the next one, with at most
// comments and blank lines in between.
func logBelow(content string, marker textedit.Span, logs []*textedit.Statement) *textedit.Statement {
	for _, log := range logs {
		if log.Start < marker.End {
			continue
		}
		for line := range strings.Lines(content[marker.End:log.Start]) {
			if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
				return nil
			}
		}
		return log
	}
	return nil
}
