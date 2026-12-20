package nginx

import (
	"bufio"
	"fmt"
	"github.com/tufanbarisyildirim/gonginx/dumper"
	"github.com/tufanbarisyildirim/gonginx/parser"
	"strings"
)

func buildComments(orig string, indent int) (content string) {
	scanner := bufio.NewScanner(strings.NewReader(orig))
	for scanner.Scan() {
		content += strings.Repeat("\t", indent) + "# " + strings.TrimSpace(scanner.Text()) + "\n"
	}
	content = strings.TrimLeft(content, "\n")
	return
}

func wrapRootBlock(name, content string) string {
	trimmedContent := strings.TrimSpace(content)
	if trimmedContent == "" {
		return fmt.Sprintf("%s {\n}\n", name)
	}

	return fmt.Sprintf("%s {\n%s\n}\n", name, strings.TrimRight(content, "\n"))
}

// BuildConfig writes the config back. The dumper indents the result, so the
// bodies are inserted as they are: indenting them here would also change the
// lines of a quoted parameter that spans more than one line.
func (c *NgxConfig) BuildConfig() (content string, err error) {
	// Custom
	if c.Custom != "" {
		content += c.Custom
		content += "\n\n"
	}

	// Upstreams
	for _, u := range c.Upstreams {

		upstream := ""
		for _, directive := range u.Directives {
			// Scope the comment to a single directive. Hoisting it out of the
			// loop would re-emit the previous directive's comment on every
			// following directive that has none.
			var comments string
			if directive.Comments != "" {
				comments = buildComments(directive.Comments, 1)
			}
			upstream += fmt.Sprintf("%s\t%s;\n", comments, directive.Orig())
		}
		comments := buildComments(u.Comments, 1)
		content += fmt.Sprintf("upstream %s {\n%s%s}\n\n", u.Name, comments, upstream)
	}

	// Servers
	for _, s := range c.Servers {
		server := ""

		// directives
		for _, directive := range s.Directives {
			var comments string
			if directive.Comments != "" {
				comments = buildComments(directive.Comments, 1)
			}
			if directive.Raw != "" {
				server += comments + directive.Raw + "\n"
				continue
			}
			if directive.Params != "" {
				server += fmt.Sprintf("%s\t%s;\n", comments, directive.Orig())
			}
		}

		if len(s.Directives) > 0 {
			server += "\n"
		}

		// locations
		locations := ""
		for _, location := range s.Locations {
			var comments string
			if location.Comments != "" {
				comments = buildComments(location.Comments, 1)
			}
			locations += fmt.Sprintf("%s\tlocation %s {\n%s\n\t}\n\n", comments, location.Path, location.Content)
		}

		server += locations

		var comments string
		if s.Comments != "" {
			comments = buildComments(s.Comments, 0) + "\n"
		}

		content += fmt.Sprintf("%sserver {\n%s}\n\n", comments, server)
	}

	if c.RootBlock != "" {
		content = wrapRootBlock(c.RootBlock, content)
	}

	p := parser.NewStringParser(content, parser.WithSkipValidDirectivesErr())
	cfg, err := p.Parse()
	if err != nil {
		return
	}

	content = dumper.DumpConfig(cfg, dumper.IndentedStyle)
	return
}
