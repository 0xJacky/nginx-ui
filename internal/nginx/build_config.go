package nginx

import (
	"bufio"
	"fmt"
	"strings"

	"github.com/0xJacky/Nginx-UI/internal/ngxconf/dumper"
	"github.com/0xJacky/Nginx-UI/internal/ngxconf/parser"
)

func buildComments(orig string, indent int) (content string) {
	scanner := bufio.NewScanner(strings.NewReader(orig))
	prefix := strings.Repeat("\t", indent)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			content += prefix + "#\n"
		} else {
			content += prefix + "# " + line + "\n"
		}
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
		content += strings.TrimRight(c.Custom, "\n") + "\n"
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
			if directive.Raw != "" {
				upstream += comments + directive.Raw + "\n"
				continue
			}
			if isBlockDirective(directive) {
				upstream += comments + strings.TrimSpace(directive.Orig()) + "\n"
				continue
			}
			upstream += fmt.Sprintf("%s\t%s;\n", comments, directive.Orig())
		}
		if u.TrailingComments != "" {
			upstream += buildComments(u.TrailingComments, 1)
		}
		var comments string
		if u.Comments != "" {
			comments = buildComments(u.Comments, 0)
		}
		content += fmt.Sprintf("%supstream %s {\n%s}\n\n", comments, u.Name, upstream)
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
				if isBlockDirective(directive) {
					server += comments + strings.TrimSpace(directive.Orig()) + "\n"
				} else {
					server += fmt.Sprintf("%s\t%s;\n", comments, directive.Orig())
				}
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

		if s.TrailingComments != "" {
			server += buildComments(s.TrailingComments, 1)
		}

		var comments string
		if s.Comments != "" {
			comments = buildComments(s.Comments, 0)
		}

		content += fmt.Sprintf("%sserver {\n%s}\n\n", comments, server)
	}

	if c.TrailingComments != "" {
		content += buildComments(c.TrailingComments, 0)
	}

	if c.RootBlock != "" {
		content = wrapRootBlock(c.RootBlock, content)
		if c.RootBlockComments != "" {
			content = buildComments(c.RootBlockComments, 0) + content
		}
		if c.OuterTrailingComments != "" {
			content += buildComments(c.OuterTrailingComments, 0)
		}
	}

	cfg, err := parser.ParseString(content)
	if err != nil {
		return
	}

	content = dumper.DumpConfig(cfg, dumper.IndentedStyle)
	return
}

// isBlockDirective reports whether d already holds a complete "{ ... }" block
// directive (such as an if block or *_by_lua_block produced by parseDirective)
// and therefore must not have a trailing semicolon appended.
func isBlockDirective(d *NgxDirective) bool {
	if d == nil {
		return false
	}
	trimmed := strings.TrimSpace(d.Orig())
	if trimmed == "" || !strings.Contains(trimmed, "{") {
		return false
	}
	cfg, err := parser.ParseString(trimmed)
	return err == nil && cfg != nil && cfg.Block != nil && len(cfg.Block.Directives) == 1 && cfg.Block.Directives[0].Block != nil
}
