package nginx

import (
	"strings"

	"github.com/pkg/errors"
	"github.com/tufanbarisyildirim/gonginx/config"
	"github.com/tufanbarisyildirim/gonginx/dumper"
	"github.com/tufanbarisyildirim/gonginx/parser"
)

const (
	Server   = "server"
	Location = "location"
	Upstream = "upstream"
	Http     = "http"
	Stream   = "stream"
)

func (s *NgxServer) ParseServer(directive config.IDirective) {
	s.parseServer(directive)
}

func (s *NgxServer) parseServer(directive config.IDirective) {
	if directive.GetBlock() == nil {
		return
	}
	for _, d := range directive.GetBlock().GetDirectives() {
		switch d.GetName() {
		case Location:
			var params []string
			for _, param := range d.GetParameters() {
				params = append(params, param.Value)
			}
			location := &NgxLocation{
				Path:     strings.Join(params, " "),
				Comments: buildComment(d.GetComment()),
			}
			location.parseLocation(d, 0)
			s.Locations = append(s.Locations, location)
		default:
			dir := &NgxDirective{
				Directive: d.GetName(),
				Comments:  buildDirectiveComment(d),
			}
			dir.parseDirective(d, 0)
			s.Directives = append(s.Directives, dir)
		}
	}
}
func (l *NgxLocation) ParseLocation(directive config.IDirective, deep int) {
	l.parseLocation(directive, deep)
}
func (l *NgxLocation) parseLocation(directive config.IDirective, deep int) {
	if directive.GetBlock() == nil {
		return
	}
	if directive.GetBlock().GetCodeBlock() != "" {
		// deep copy
		style := *dumper.IndentedStyle
		style.StartIndent = deep * style.Indent
		l.Content += dumper.DumpLuaBlock(directive.GetBlock(), &style) + "\n"
		return
	}
	for _, location := range directive.GetBlock().GetDirectives() {
		if len(location.GetComment()) > 0 {
			for _, c := range location.GetComment() {
				l.Content += strings.Repeat("\t", deep) + c + "\n"
			}
		}
		var params []string
		for _, param := range location.GetParameters() {
			params = append(params, param.Value)
		}
		l.Content += strings.Repeat("\t", deep) + location.GetName() + " " + strings.Join(params, " ")
		if location.GetBlock() != nil && location.GetBlock().GetDirectives() != nil {
			l.Content += " { \n"
			l.parseLocation(location, deep+1)
			l.Content += strings.Repeat("\t", deep) + "} \n"
		} else {
			l.Content += ";" + inlineComment(location) + "\n"
		}
	}
}

func (d *NgxDirective) ParseDirective(directive config.IDirective, deep int) {
	d.parseDirective(directive, deep)
}

func (d *NgxDirective) parseDirective(directive config.IDirective, deep int) {
	if directive.GetBlock() != nil {
		d.Params += directive.GetName() + " "
		d.Directive = ""
	}

	var params []string
	for _, param := range directive.GetParameters() {
		params = append(params, param.Value)
	}

	d.Params += strings.Join(params, " ")
	if directive.GetBlock() != nil {
		d.Params += " {\n"
		if directive.GetBlock().GetCodeBlock() != "" {
			style := *dumper.IndentedStyle
			style.StartIndent = (deep + 1) * style.Indent
			d.Params += dumper.DumpLuaBlock(directive.GetBlock(), &style) + "\n}\n"
			return
		}
		for _, location := range directive.GetBlock().GetDirectives() {
			if len(location.GetComment()) > 0 {
				for _, c := range location.GetComment() {
					d.Params += strings.Repeat("\t", deep) + c + "\n"
				}
			}
			var params []string
			for _, param := range location.GetParameters() {
				params = append(params, param.Value)
			}
			d.Params += strings.Repeat("\t", deep+1) + location.GetName() + " " +
				strings.Join(params, " ") + ";" + inlineComment(location) + "\n"
			// d.parseDirective(location, deep+1)
			if location.GetBlock() == nil {
				continue
			}
			for _, v := range location.GetBlock().GetDirectives() {
				d.parseDirective(v, deep+1)
			}
		}
		d.Params += "}\n"
		return
	}
}

func (u *NgxUpstream) parseUpstream(directive config.IDirective) {
	if directive.GetBlock() == nil {
		return
	}
	for _, us := range directive.GetBlock().GetDirectives() {
		d := &NgxDirective{
			Directive: us.GetName(),
			Comments:  buildDirectiveComment(us),
		}
		d.parseDirective(us, 0)
		u.Directives = append(u.Directives, d)
	}
}

// buildComment drops the leading marker only. buildComments re-adds one when
// the config is written back, so a # inside the body has to survive.
func buildComment(c []string) string {
	lines := make([]string, 0, len(c))
	for _, line := range c {
		lines = append(lines, strings.TrimLeft(line, "#"))
	}
	return strings.Join(lines, "\n")
}

// buildDirectiveComment folds the inline comment of a directive into its
// comments, so it is written back on its own line above the directive.
func buildDirectiveComment(d config.IDirective) string {
	lines := append([]string{}, d.GetComment()...)
	for _, inline := range d.GetInlineComment() {
		lines = append(lines, inline.Value)
	}
	return buildComment(lines)
}

// inlineComment returns the inline comments of a directive, each prefixed
// with a space, to be written back on the same line.
func inlineComment(d config.IDirective) string {
	var comment string
	for _, inline := range d.GetInlineComment() {
		comment += " " + inline.Value
	}
	return comment
}

func shouldUnwrapRootBlock(block config.IBlock) config.IDirective {
	if block == nil {
		return nil
	}

	directives := block.GetDirectives()
	if len(directives) != 1 {
		return nil
	}

	directive := directives[0]
	if directive.GetBlock() == nil {
		return nil
	}

	switch directive.GetName() {
	case Http, Stream:
		return directive
	default:
		return nil
	}
}

func parse(block config.IBlock, ngxConfig *NgxConfig) (err error) {
	if block == nil {
		err = ErrBlockIsNil
		return
	}

	if rootBlock := shouldUnwrapRootBlock(block); rootBlock != nil {
		ngxConfig.RootBlock = rootBlock.GetName()
		return parse(rootBlock.GetBlock(), ngxConfig)
	}

	custom := &config.Block{}
	for _, v := range block.GetDirectives() {
		comments := buildComment(v.GetComment())
		switch v.GetName() {
		case Server:
			server := NewNgxServer()
			server.Comments = comments
			server.parseServer(v)
			ngxConfig.Servers = append(ngxConfig.Servers, server)
		case Upstream:
			var params []string
			for _, param := range v.GetParameters() {
				params = append(params, param.Value)
			}
			upstream := &NgxUpstream{
				Name: strings.Join(params, " "),
			}
			upstream.Comments = comments
			upstream.parseUpstream(v)
			ngxConfig.Upstreams = append(ngxConfig.Upstreams, upstream)
		default:
			custom.Directives = append(custom.Directives, v)
		}
	}
	ngxConfig.Custom = dumper.DumpBlock(custom, dumper.IndentedStyle)
	return
}

// endDirective is added after a config so that the comments at its end have a
// directive to belong to.
const endDirective = "nginx_ui_end_of_config"

// parseContent parses a config. The parser hands each comment to the directive
// that follows it and drops the comments that no directive follows. Those are
// kept on a last directive without a name, of which the dumper writes only the
// comments.
func parseContent(content string) (*config.Config, error) {
	c, err := parseString(content + "\n" + endDirective + ";")
	if err == nil && len(c.Directives) > 0 {
		last := len(c.Directives) - 1
		if end, ok := c.Directives[last].(*config.Directive); ok && end.Name == endDirective {
			if len(end.Comment) == 0 {
				c.Directives = c.Directives[:last]
			}
			end.Name = ""
			return c, nil
		}
	}
	// The content is not complete, e.g. its last semicolon is missing
	return parseString(content)
}

func parseString(content string) (*config.Config, error) {
	return parser.NewStringParser(content, parser.WithSkipValidDirectivesErr()).Parse()
}

// splitEndComments separates the comments that parseContent kept from the
// directives.
func splitEndComments(block *config.Block) (*config.Block, []string) {
	last := len(block.Directives) - 1
	if last < 0 || block.Directives[last].GetName() != "" {
		return block, nil
	}
	return &config.Block{Directives: block.Directives[:last]}, block.Directives[last].GetComment()
}

// addEndComments puts the comments from the end of a config above its last
// block, as they mostly come from inside it.
func (c *NgxConfig) addEndComments(comments []string) {
	if len(comments) == 0 {
		return
	}
	var target *string
	switch {
	case len(c.Servers) > 0:
		target = &c.Servers[len(c.Servers)-1].Comments
	case len(c.Upstreams) > 0:
		target = &c.Upstreams[len(c.Upstreams)-1].Comments
	default:
		c.Custom = strings.TrimLeft(c.Custom+"\n"+strings.Join(comments, "\n"), "\n")
		return
	}
	*target = strings.TrimLeft(*target+"\n"+buildComment(comments), "\n")
}

func newParsedConfig(filename, content string) (ngxConfig *NgxConfig, err error) {
	c, err := parseContent(content)
	if err != nil {
		return
	}
	ngxConfig = NewNgxConfig(filename)
	ngxConfig.c = c
	block, endComments := splitEndComments(c.Block)
	err = parse(block, ngxConfig)
	ngxConfig.addEndComments(endComments)
	return
}

func ParseNgxConfigByContent(content string) (ngxConfig *NgxConfig, err error) {
	return newParsedConfig("", content)
}

func ParseNgxConfig(filename string) (ngxConfig *NgxConfig, err error) {
	content, err := ReadFile(filename)
	if err != nil {
		return nil, errors.Wrap(err, "error ParseNgxConfig")
	}
	return newParsedConfig(filename, string(content))
}
