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
		var upstream strings.Builder
		for _, directive := range u.Directives {
			upstream.WriteString(buildDirective(directive))
		}
		if u.TrailingComments != "" {
			upstream.WriteString(buildComments(u.TrailingComments, 1))
		}
		var comments string
		if u.Comments != "" {
			comments = buildComments(u.Comments, 0)
		}
		content += fmt.Sprintf("%supstream %s {\n%s}\n\n", comments, u.Name, upstream.String())
	}

	// Servers
	for _, s := range c.Servers {
		var server strings.Builder

		// directives
		for _, directive := range s.Directives {
			// A directive without a value is a field that is not filled in.
			if directive.Raw != "" || directive.Params != "" {
				server.WriteString(buildDirective(directive))
			}
		}

		if len(s.Directives) > 0 {
			server.WriteString("\n")
		}

		// locations
		var locations strings.Builder
		for _, location := range s.Locations {
			var comments string
			if location.Comments != "" {
				comments = buildComments(location.Comments, 1)
			}
			locations.WriteString(fmt.Sprintf("%s\tlocation %s {\n%s\n\t}\n\n", comments, location.Path, location.Content))
		}

		server.WriteString(locations.String())

		if s.TrailingComments != "" {
			server.WriteString(buildComments(s.TrailingComments, 1))
		}

		var comments string
		if s.Comments != "" {
			comments = buildComments(s.Comments, 0)
		}

		content += fmt.Sprintf("%sserver {\n%s}\n\n", comments, server.String())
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

// buildDirective writes a directive of a server or an upstream with its
// comments.
func buildDirective(d *NgxDirective) string {
	var comments string
	if d.Comments != "" {
		comments = buildComments(d.Comments, 1)
	}
	if d.Raw != "" {
		return comments + d.Raw + "\n"
	}
	// Not trimmed: the last argument may end in an escaped space.
	text := d.Orig()
	if isPathDirective(d.Directive) {
		// A path such as the one of a certificate is written as the OS of
		// nginx spells it, which nginx for Windows cannot read as it is.
		text = d.Directive + " " + PathParam(d.Params)
	}
	if strings.TrimSpace(text) == "" {
		return ""
	}
	if !isCompleteStatement(text) {
		// On its own line, because the text may end in a comment.
		text += "\n;"
	}
	return comments + text + "\n"
}

// isCompleteStatement reports whether text needs no ";" after it. That is the
// case for a block directive, and for text typed into the editor that ends its
// last statement itself or holds several blocks.
func isCompleteStatement(text string) bool {
	_, err := parser.ParseString(text)
	return err == nil
}
