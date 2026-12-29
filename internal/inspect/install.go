package inspect

import (
	"errors"
	"strings"

	"github.com/0xJacky/Nginx-UI/internal/nginx/textedit"
)

// The log formats are files of their own in the nginx configuration
// directory, included at the top of the http and stream blocks of nginx.conf:
// a log_format has to be read before the first access_log that names it.
const (
	DirName             = "inspect"
	HTTPFormatFile      = DirName + "/http.conf"
	StreamFile          = DirName + "/stream.conf"
	HTTPInheritedFile   = DirName + "/http-inherited.conf"
	StreamInheritedFile = DirName + "/stream-inherited.conf"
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

// Inherited returns the access_log directives a server of the http or stream
// block of nginx.conf inherits while it has none of its own: those of the
// block itself and of the files it includes directly. readIncluded returns the
// contents of the files an include pattern names. With "access_log off" the
// server inherits nothing; without any access_log an http server uses nginx's
// default, given as defaultLog, and a stream server logs nothing.
func Inherited(content, block string, readIncluded func(pattern string) []string, defaultLog string) ([]string, error) {
	roots, err := textedit.Parse(content)
	if err != nil {
		return nil, err
	}
	b := topBlock(roots, block)
	if b == nil {
		return nil, nil
	}
	var logs []*textedit.Statement
	collect := func(children []*textedit.Statement) {
		for _, st := range children {
			if st.Name == "access_log" && !isInspectLog(st) {
				logs = append(logs, st)
			}
		}
	}
	collect(b.Children)
	for _, st := range b.Children {
		if st.Name != "include" || len(st.Args) != 1 || readIncluded == nil {
			continue
		}
		for _, included := range readIncluded(st.Args[0]) {
			if roots, err := textedit.Parse(included); err == nil {
				collect(roots)
			}
		}
	}

	var out []string
	for _, st := range logs {
		if len(st.Args) == 1 && st.Args[0] == "off" {
			return nil, nil
		}
		out = append(out, "access_log "+strings.Join(st.RawArgs, " ")+";")
	}
	if len(out) == 0 && block == "http" && defaultLog != "" {
		out = append(out, "access_log "+defaultLog+" combined;")
	}
	return out, nil
}
