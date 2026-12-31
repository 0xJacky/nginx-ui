package inspect

import (
	"errors"
	"slices"
	"strings"

	"github.com/0xJacky/Nginx-UI/internal/nginx/textedit"
)

// The log formats are files of their own in the nginx configuration
// directory, included at the top of the http and stream blocks of nginx.conf:
// a log_format has to be read before the first access_log that names it.
const (
	DirName        = "inspect"
	HTTPFormatFile = DirName + "/http.conf"
	StreamFile     = DirName + "/stream.conf"
)

// Install errors.
var (
	ErrNoHTTPBlock   = errors.New("inspect: nginx.conf has no http block to add the log format to")
	ErrNoStreamBlock = errors.New("inspect: nginx.conf has no stream block to add the log format to")
)

// IncludeDirective is the include of a format file.
func IncludeDirective(file string) string {
	return "include " + file + ";"
}

// topBlock returns the top-level block of nginx.conf with that name.
func topBlock(roots []*textedit.Statement, name string) *textedit.Statement {
	for _, st := range roots {
		if st.Name == name && st.HasBody() {
			return st
		}
	}
	return nil
}

func includes(block *textedit.Statement, file string) bool {
	for _, st := range block.Children {
		if st.Name == "include" && len(st.Args) == 1 &&
			(st.Args[0] == file || strings.HasSuffix(st.Args[0], "/"+file)) {
			return true
		}
	}
	return false
}

// InstallIncludes adds the include of the format file as the first line of
// the block of nginx.conf, http or stream, when it is not there yet.
func InstallIncludes(content, block, file string) (string, bool, error) {
	roots, err := textedit.Parse(content)
	if err != nil {
		return "", false, err
	}
	b := topBlock(roots, block)
	if b == nil {
		if block == "stream" {
			return "", false, ErrNoStreamBlock
		}
		return "", false, ErrNoHTTPBlock
	}
	if includes(b, file) {
		return content, false, nil
	}
	return textedit.InsertLines(content, b, false, nil, []string{IncludeDirective(file)}), true, nil
}

// RemoveIncludes takes the includes of the format files out of the http and
// stream blocks of nginx.conf again.
func RemoveIncludes(content string) (string, bool, error) {
	roots, err := textedit.Parse(content)
	if err != nil {
		return "", false, err
	}
	var spans []textedit.Span
	for block, file := range map[string]string{"http": HTTPFormatFile, "stream": StreamFile} {
		b := topBlock(roots, block)
		if b == nil {
			continue
		}
		for _, st := range b.Children {
			if st.Name == "include" && len(st.Args) == 1 && st.Args[0] == file {
				spans = append(spans, textedit.Span{Start: st.Start, End: st.End})
			}
		}
	}
	if len(spans) == 0 {
		return content, false, nil
	}
	return textedit.RemoveSpans(content, spans), true, nil
}

// maxIncludeDepth bounds includes in included files, as nginx-ui does when it
// checks a configuration.
const maxIncludeDepth = 16

// includedFile is a file nginx.conf includes, directly or not.
type includedFile struct {
	content string
	// edited marks the site or stream file that inspection is changing.
	edited bool
}

// inheritance is what Inherited reads besides nginx.conf.
type inheritance struct {
	// read returns the files an include pattern names. Files it could read
	// come with an error when it could not read all of them.
	read func(pattern string) ([]includedFile, error)
	// defaultLog is the log of an http server when no access_log applies to
	// it, and compiled whether it is known to be the one built into nginx.
	defaultLog string
	compiled   bool
}

// inheritedLogs are the access_log directives a server inherits.
type inheritedLogs struct {
	// lines are the directives, one each, as they are copied.
	lines []string
	// inEffect are the lines nginx certainly has in effect already for a
	// server without an access_log. Copying one of these into a server lets
	// nginx write to no path it does not write to anyway, so the save accepts
	// them wherever they point; the other lines have to pass its rules.
	inEffect []string
}

// Inherited returns the access_log directives a server of the http or stream
// block of nginx.conf inherits while it has none of its own: those of the
// block itself and of the files included in it, at any depth. With "access_log
// off" the server inherits nothing; without any access_log an http server uses
// nginx's default, and a stream server logs nothing.
//
// Nothing counts as in effect when an included file could not be read or
// parsed, since that file may hold an "access_log off" or replace the default.
// What the edited file itself adds to the block never does.
func Inherited(content, block string, from inheritance) (inheritedLogs, error) {
	var found inheritedLogs
	roots, err := textedit.Parse(content)
	if err != nil {
		return found, err
	}
	b := topBlock(roots, block)
	if b == nil {
		return found, nil
	}
	hasLog, off, complete := false, false, true
	var collect func(statements []*textedit.Statement, edited bool, depth int)
	collect = func(statements []*textedit.Statement, edited bool, depth int) {
		for _, st := range statements {
			switch {
			case st.HasBody():
			case st.Name == "access_log":
				hasLog = true
				switch line, exact := logLine(st); {
				case len(st.Args) == 1 && st.Args[0] == "off":
					off = true
				case isInspectLog(st):
				default:
					found.lines = append(found.lines, line)
					if exact && !edited {
						found.inEffect = append(found.inEffect, line)
					}
				}
			case st.Name == "include" && len(st.Args) == 1:
				if from.read == nil || depth == maxIncludeDepth {
					complete = false
					continue
				}
				files, err := from.read(st.Args[0])
				complete = complete && err == nil
				for _, file := range files {
					included, err := textedit.Parse(file.content)
					if err != nil {
						complete = false
						continue
					}
					collect(included, edited || file.edited, depth+1)
				}
			}
		}
	}
	collect(b.Children, false, 0)

	if off {
		return inheritedLogs{}, nil
	}
	if !hasLog && block == "http" && from.defaultLog != "" {
		line, exact := defaultLine(from.defaultLog)
		found.lines = append(found.lines, line)
		if exact && from.compiled {
			found.inEffect = append(found.inEffect, line)
		}
	}
	if !complete {
		found.inEffect = nil
	}
	return found, nil
}

// logLine writes an access_log directive on one line and reports whether nginx
// reads the line exactly as it reads the directive.
func logLine(st *textedit.Statement) (string, bool) {
	line := "access_log " + strings.Join(st.RawArgs, " ") + ";"
	return line, readsAs(line, st.Args)
}

// defaultLine is the access_log directive for nginx's default log, and whether
// nginx reads it as that path. A path with a "$" cannot be written, since nginx
// has no escape for it.
func defaultLine(path string) (string, bool) {
	word := path
	if strings.ContainsAny(path, " \t;{}\"'\\#") {
		word = `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(path) + `"`
	}
	line := "access_log " + word + " combined;"
	return line, !strings.Contains(path, "$") && readsAs(line, []string{path, "combined"})
}

// readsAs reports whether line is one access_log directive with these
// arguments. A line break is refused: the line is also kept in a comment, which
// would end there.
func readsAs(line string, args []string) bool {
	if strings.ContainsAny(line, "\r\n") {
		return false
	}
	roots, err := textedit.Parse(line)
	return err == nil && len(roots) == 1 && !roots[0].HasBody() &&
		roots[0].Name == "access_log" && slices.Equal(roots[0].Args, args)
}
