package nginx

import (
	"fmt"
	"slices"
	"strings"

	"github.com/0xJacky/Nginx-UI/internal/ngxconf/ast"
	"github.com/0xJacky/Nginx-UI/internal/ngxconf/dumper"
	"github.com/0xJacky/Nginx-UI/internal/ngxconf/parser"
)

const (
	Server   = "server"
	Location = "location"
	Upstream = "upstream"
	Http     = "http"
	Stream   = "stream"
)

func (s *NgxServer) ParseServer(directive *ast.Directive) {
	s.parseServer(directive)
}

func (s *NgxServer) parseServer(directive *ast.Directive) {
	if directive == nil || directive.Block == nil {
		return
	}
	for _, d := range directive.Block.Directives {
		switch d.Name {
		case Location:
			// The comment after "}" joins the ones above the location: the
			// content holds only what is inside the block.
			comments := append(openingComments(d), footerComment(d.Block)...)
			location := &NgxLocation{
				Path:     strings.Join(d.ParamRaws(), " "),
				Comments: buildComment(comments),
			}
			location.parseLocation(d, 0)
			s.Locations = append(s.Locations, location)
		default:
			dir := &NgxDirective{
				Directive: d.SourceName(),
				Comments:  buildDirectiveComment(d),
			}
			dir.parseDirective(d, 0)
			if dir.Params == "" && !isFilledInLater(dir.Directive) {
				// BuildConfig leaves out a server directive without a value,
				// which is a field the user has not filled in. One written
				// without arguments, such as "stub_status;", is kept as a
				// whole statement.
				dir.Directive, dir.Params = "", dir.Directive+";"
			}
			s.Directives = append(s.Directives, dir)
		}
	}
	s.TrailingComments = buildComment(closingComments(directive.Block))
}

func (l *NgxLocation) ParseLocation(directive *ast.Directive, deep int) {
	l.parseLocation(directive, deep)
}

func (l *NgxLocation) parseLocation(directive *ast.Directive, deep int) {
	if directive == nil || directive.Block == nil {
		return
	}
	if directive.IsLuaBlock() {
		style := *dumper.IndentedStyle
		style.StartIndent = strings.Repeat(style.Indent, deep)
		if code := dumper.DumpLuaCode(directive.Block.LuaCode, &style); code != "" {
			l.Content += code + "\n"
		}
		return
	}
	for _, child := range directive.Block.Directives {
		for _, c := range child.LeadingComments {
			l.Content += strings.Repeat("\t", deep) + c.Raw + "\n"
		}
		if child.Block != nil {
			// Comments between the name of a block and its "{".
			for _, c := range child.InlineComments {
				l.Content += strings.Repeat("\t", deep) + c.Raw + "\n"
			}
		}
		params := child.ParamRaws()
		l.Content += strings.Repeat("\t", deep) + child.SourceName()
		if len(params) > 0 {
			l.Content += " " + strings.Join(params, " ")
		}
		if child.Block != nil {
			l.Content += " {"
			if child.Block.HeaderComment != "" {
				l.Content += " " + child.Block.HeaderComment
			}
			l.Content += "\n"
			l.parseLocation(child, deep+1)
			l.Content += strings.Repeat("\t", deep) + "}"
			if child.Block.FooterComment != "" {
				l.Content += " " + child.Block.FooterComment
			}
			l.Content += "\n"
		} else {
			l.Content += ";" + inlineComment(child) + "\n"
		}
	}
	for _, c := range directive.Block.TrailingComments {
		l.Content += strings.Repeat("\t", deep) + c.Raw + "\n"
	}
}

func (d *NgxDirective) ParseDirective(directive *ast.Directive, deep int) {
	d.parseDirective(directive, deep)
}

// isFilledInLater reports the directives Nginx UI creates without a value, for
// the user or the HTTPS setup to fill in. Nginx never accepts them without one.
func isFilledInLater(name string) bool {
	switch name {
	case "", "server_name", "root", "index", "ssl_certificate", "ssl_certificate_key":
		return true
	}
	return false
}

func (d *NgxDirective) parseDirective(directive *ast.Directive, deep int) {
	if directive == nil {
		return
	}
	if directive.Block != nil {
		d.Directive = ""
		style := *dumper.IndentedStyle
		style.StartIndent = strings.Repeat(style.Indent, deep)
		blockDir := *directive
		blockDir.LeadingComments = nil
		blockDir.InlineComments = nil
		d.Params += dumper.DumpDirective(&blockDir, &style) + "\n"
		return
	}

	d.Params += strings.Join(directive.ParamRaws(), " ")
}

func (u *NgxUpstream) parseUpstream(directive *ast.Directive) {
	if directive == nil || directive.Block == nil {
		return
	}
	for _, us := range directive.Block.Directives {
		d := &NgxDirective{
			Directive: us.SourceName(),
			Comments:  buildDirectiveComment(us),
		}
		d.parseDirective(us, 0)
		u.Directives = append(u.Directives, d)
	}
	u.TrailingComments = buildComment(closingComments(directive.Block))
}

// openingComments returns the comments above a block and on its opening line.
// That line is written from the fields of the block, so they all go above it.
func openingComments(d *ast.Directive) []ast.Comment {
	comments := slices.Clone(d.LeadingComments)
	for _, inline := range d.InlineComments {
		comments = append(comments, ast.Comment{Raw: inline.Raw})
	}
	if d.Block != nil && d.Block.HeaderComment != "" {
		comments = append(comments, ast.Comment{Raw: d.Block.HeaderComment})
	}
	return comments
}

// closingComments returns the comments at the end of a block and the one after
// its "}".
func closingComments(b *ast.Block) []ast.Comment {
	return append(slices.Clone(b.TrailingComments), footerComment(b)...)
}

func footerComment(b *ast.Block) []ast.Comment {
	if b == nil || b.FooterComment == "" {
		return nil
	}
	return []ast.Comment{{Raw: b.FooterComment}}
}

// buildComment drops the leading marker only. buildComments re-adds one when
// the config is written back, so a # inside the body has to survive.
func buildComment(c []ast.Comment) string {
	lines := make([]string, 0, len(c))
	for _, line := range c {
		lines = append(lines, strings.TrimLeft(line.Raw, "#"))
	}
	return strings.Join(lines, "\n")
}

// buildDirectiveComment folds the inline comment of a directive into its
// comments, so it is written back on its own line above the directive.
func buildDirectiveComment(d *ast.Directive) string {
	lines := make([]string, 0, len(d.LeadingComments)+len(d.InlineComments))
	for _, c := range d.LeadingComments {
		lines = append(lines, strings.TrimLeft(c.Raw, "#"))
	}
	for _, inline := range d.InlineComments {
		lines = append(lines, strings.TrimLeft(inline.Raw, "#"))
	}
	return strings.Join(lines, "\n")
}

// inlineComment returns the inline comments of a directive, each prefixed
// with a space, to be written back on the same line.
func inlineComment(d *ast.Directive) string {
	var comment strings.Builder
	for _, inline := range d.InlineComments {
		comment.WriteString(" " + inline.Raw)
	}
	return comment.String()
}

func shouldUnwrapRootBlock(block *ast.Block) *ast.Directive {
	if block == nil {
		return nil
	}

	directives := block.Directives
	if len(directives) != 1 {
		return nil
	}

	directive := directives[0]
	if directive.Block == nil {
		return nil
	}

	switch directive.Name {
	case Http, Stream:
		return directive
	default:
		return nil
	}
}

func parse(block *ast.Block, ngxConfig *NgxConfig) (err error) {
	if block == nil {
		err = ErrBlockIsNil
		return
	}

	if ngxConfig.RootBlock == "" {
		if rootBlock := shouldUnwrapRootBlock(block); rootBlock != nil {
			ngxConfig.RootBlock = rootBlock.Name
			ngxConfig.RootBlockComments = buildComment(openingComments(rootBlock))
			ngxConfig.OuterTrailingComments = buildComment(append(footerComment(rootBlock.Block), block.TrailingComments...))
			return parse(rootBlock.Block, ngxConfig)
		}
	}

	custom := &ast.Block{}
	for _, v := range block.Directives {
		comments := buildComment(openingComments(v))
		switch v.Name {
		case Server:
			server := NewNgxServer()
			server.Comments = comments
			server.parseServer(v)
			ngxConfig.Servers = append(ngxConfig.Servers, server)
		case Upstream:
			upstream := &NgxUpstream{
				Name:     strings.Join(v.ParamRaws(), " "),
				Comments: comments,
			}
			upstream.parseUpstream(v)
			ngxConfig.Upstreams = append(ngxConfig.Upstreams, upstream)
		default:
			custom.Directives = append(custom.Directives, v)
		}
	}
	ngxConfig.TrailingComments = buildComment(block.TrailingComments)
	ngxConfig.Custom = dumper.DumpBlock(custom, dumper.IndentedStyle)
	return
}

func ParseNgxConfigByContent(content string) (ngxConfig *NgxConfig, err error) {
	c, err := parser.ParseString(content)
	if err != nil {
		return
	}
	ngxConfig = NewNgxConfig("")
	ngxConfig.c = c
	err = parse(c.Block, ngxConfig)
	return
}

func ParseNgxConfig(filename string) (ngxConfig *NgxConfig, err error) {
	content, err := ReadFile(filename)
	if err != nil {
		return nil, fmt.Errorf("error ParseNgxConfig: %w", err)
	}
	return ParseNgxConfigContent(filename, content)
}

// ParseNgxConfigContent parses content read from filename, so a caller that
// checked the content it read parses exactly that content.
func ParseNgxConfigContent(filename string, content []byte) (ngxConfig *NgxConfig, err error) {
	c, err := parser.ParseBytes(content, parser.Options{FilePath: filename})
	if err != nil {
		return
	}
	ngxConfig = NewNgxConfig(filename)
	ngxConfig.c = c
	err = parse(c.Block, ngxConfig)
	return
}
