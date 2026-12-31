package inspect

import (
	"errors"
	"strings"

	"github.com/0xJacky/Nginx-UI/internal/inspect/inherit"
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
	b := inherit.TopBlock(roots, block)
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
		b := inherit.TopBlock(roots, block)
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
