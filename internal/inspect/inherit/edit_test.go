package inherit

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A copy is only what turning inspection off takes out again: the directive on
// a line of its own, below its marker, in an inspected server.
func TestCopiesIn(t *testing.T) {
	const (
		log     = "access_log logs/a.log main;"
		marked  = CopyMarker + log + "\n"
		inspect = "access_log syslog:server=127.0.0.1:51400,tag=" + SyslogTag + " f;\n"
	)
	for name, test := range map[string]struct {
		content string
		copies  int
	}{
		"a copy":                        {"server {\n    " + marked + "    " + log + "\n    " + inspect + "}\n", 1},
		"with CRLF":                     {"server {\r\n    " + CopyMarker + log + "\r\n    " + log + "\r\n    " + inspect + "}\r\n", 1},
		"a comment behind it":           {"server {\n" + marked + log + " # mine\n" + inspect + "}\n", 1},
		"no inspection log":             {"server {\n" + marked + log + "\n}\n", 0},
		"no marker":                     {"server {\n" + log + "\n" + inspect + "}\n", 0},
		"a line between":                {"server {\n" + marked + "\n" + log + "\n" + inspect + "}\n", 0},
		"the marker above the server":   {marked + "server { " + log + "\n" + inspect + "}\n", 0},
		"twice on one line":             {"server {\n" + marked + log + " " + log + "\n" + inspect + "}\n", 1},
		"behind another directive":      {"server {\n" + marked + "listen 80; " + log + "\n" + inspect + "}\n", 0},
		"another log than the marker":   {"server {\n" + marked + "access_log logs/b.log main;\n" + inspect + "}\n", 0},
		"in a location":                 {"server {\n" + inspect + "location / {\n" + marked + log + "\n}\n}\n", 0},
		"on the first line of the file": {"server { " + log + " " + inspect + "}\n", 0},
	} {
		t.Run(name, func(t *testing.T) {
			copies, err := copiesIn(test.content)
			require.NoError(t, err)
			assert.Len(t, copies, test.copies)
			for _, c := range copies {
				assert.Equal(t, log, test.content[c.Start:c.End])
			}
		})
	}
}
