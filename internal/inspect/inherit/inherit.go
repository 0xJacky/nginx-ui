// Package inherit reads the access_log directives a server inherits from
// nginx.conf, which traffic inspection copies into the servers of a site or
// stream, and decides when another edit of that file may keep such a copy. It
// is a package of its own because the site and stream packages, which
// inspection builds on, use it too.
package inherit

import (
	"errors"
	"slices"
	"strings"

	"github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/internal/nginx/textedit"
)

const (
	// SyslogTag is the tag of the logs that send to inspection.
	SyslogTag = "nginx_ui_inspect"
	// CopyMarker starts the comment above a copied directive. What follows
	// it is that directive.
	CopyMarker = "# nginx-ui inspect: inherited, removed with inspection: "
)

// IsInspectLog reports whether st is an access_log that sends to inspection.
func IsInspectLog(st *textedit.Statement) bool {
	return st.Name == "access_log" && len(st.Args) > 0 &&
		strings.HasPrefix(st.Args[0], "syslog:") &&
		strings.Contains(st.Args[0], "tag="+SyslogTag)
}

// TopBlock returns the top-level block of nginx.conf with that name.
func TopBlock(roots []*textedit.Statement, name string) *textedit.Statement {
	for _, st := range roots {
		if st.Name == name && st.HasBody() {
			return st
		}
	}
	return nil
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

// inheritance is what inherited reads besides nginx.conf.
type inheritance struct {
	// read returns the files an include pattern names. Files it could read
	// come with an error when it could not read all of them.
	read func(pattern string) ([]includedFile, error)
	// defaultLog is the log of an http server when no access_log applies to
	// it, and compiled whether it is known to be the one built into nginx.
	defaultLog string
	compiled   bool
}

// Logs are the access_log directives a server inherits.
type Logs struct {
	// Lines are the directives, one each, as they are copied.
	Lines []string
	// InEffect are the lines nginx certainly has in effect already for a
	// server without an access_log. Copying one of these into a server lets
	// nginx write to no path it does not write to anyway, so the save accepts
	// them wherever they point; the other lines have to pass its rules.
	InEffect []string
}

// inherited returns the access_log directives a server of the http or stream
// block of nginx.conf inherits while it has none of its own: those of the
// block itself and of the files included in it, at any depth. With "access_log
// off" the server inherits nothing; without any access_log an http server uses
// nginx's default, and a stream server logs nothing.
//
// Nothing counts as in effect when an included file could not be read or
// parsed, since that file may hold an "access_log off" or replace the default.
// What the edited file itself adds to the block never does.
func inherited(content, block string, from inheritance) (Logs, error) {
	var found Logs
	roots, err := textedit.Parse(content)
	if err != nil {
		return found, err
	}
	b := TopBlock(roots, block)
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
				case IsInspectLog(st):
				default:
					found.Lines = append(found.Lines, line)
					if exact && !edited {
						found.InEffect = append(found.InEffect, line)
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
		return Logs{}, nil
	}
	if !hasLog && block == "http" && from.defaultLog != "" {
		line, exact := defaultLine(from.defaultLog)
		found.Lines = append(found.Lines, line)
		if exact && from.compiled {
			found.InEffect = append(found.InEffect, line)
		}
	}
	if !complete {
		found.InEffect = nil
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

// Read reads what the servers of the file at path, in the http or
// stream block, inherit from nginx.conf and the files it includes, as they are
// on disk now.
func Read(path, block string) (Logs, error) {
	entry := nginx.GetConfEntryPath()
	raw, err := nginx.ReadFile(entry)
	if err != nil {
		return Logs{}, err
	}
	var reader config.IncludeReader
	from := inheritance{read: func(pattern string) ([]includedFile, error) {
		read, err := reader.Read(pattern)
		files := make([]includedFile, 0, len(read))
		for _, file := range read {
			edited, sameErr := config.IsSameFile(file.Path, path)
			err = errors.Join(err, sameErr)
			files = append(files, includedFile{content: file.Content, edited: edited})
		}
		return files, err
	}}
	if block == "http" {
		from.defaultLog, from.compiled = nginx.GetCompiledAccessLogPath(), true
		if from.defaultLog == "" {
			from.defaultLog, from.compiled = nginx.GetAccessLogPath(), false
		}
	}
	found, err := inherited(string(raw), block, from)
	if !config.SeesNginxConfig(entry) {
		// The files may not be the ones nginx reads.
		found.InEffect = nil
	}
	return found, err
}
