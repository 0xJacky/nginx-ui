package parser

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	pathpkg "path"
	"path/filepath"
	"strings"

	"github.com/0xJacky/Nginx-UI/internal/ngxconf/ast"
	"github.com/0xJacky/Nginx-UI/internal/ngxconf/lexer"
)

const (
	// DefaultMaxDepth is the default maximum block nesting depth enforced by the
	// parser when Options.MaxDepth is 0.
	DefaultMaxDepth = 128
	// DefaultMaxIncludeDepth is the default maximum recursive include depth when
	// Options.ParseIncludes is enabled.
	DefaultMaxIncludeDepth = 16
	// DefaultMaxIncludeFiles is the default maximum total number of included
	// files parsed across an entire include tree.
	DefaultMaxIncludeFiles = 1024
	// DefaultMaxIncludeBytes is the default maximum cumulative bytes read from
	// included files across an entire include tree (64 MiB).
	DefaultMaxIncludeBytes int64 = 64 << 20
)

// Options configures the Nginx configuration parser.
type Options struct {
	// FilePath records the source file path on the returned ast.Config and in
	// syntax error messages.
	FilePath string
	// SkipComments omits all comments from the resulting AST.
	SkipComments bool
	// ParseIncludes recursively parses files referenced by 'include' directives
	// and attaches them to Directive.Included and Config.Included.
	ParseIncludes bool
	// FS is the filesystem used when ParseIncludes is enabled via ParseFS or
	// ParseFile. ParseFile automatically confines includes to an os.OpenRoot
	// filesystem rooted at ConfigRoot (or the directory of the parsed file)
	// when FS is nil. ParseString, ParseBytes, and ParseReader are pure
	// in-memory parsers and do not expand includes (returning an error unless
	// SkipIncludeErrors is set).
	FS fs.FS
	// ConfigRoot is the base directory used to resolve relative 'include'
	// patterns. Defaults to the directory of FilePath (or "." when unset).
	ConfigRoot string
	// SkipIncludeErrors ignores missing/unreadable/invalid included files when
	// ParseIncludes is enabled instead of aborting the parse. Resource limit
	// errors (ErrIncludeLimitExceeded) are never skipped.
	SkipIncludeErrors bool
	// ErrorOnIncludeCycle returns ErrIncludeCycle when a recursive include forms
	// a cycle. When false (default), cyclic branches are skipped safely without
	// infinite recursion.
	ErrorOnIncludeCycle bool
	// MaxDepth limits the maximum block nesting depth. When 0 (default),
	// DefaultMaxDepth is used. A negative value disables the nesting limit.
	MaxDepth int
	// MaxIncludeDepth limits the maximum recursive include depth when
	// ParseIncludes is enabled. Values <= 0 use DefaultMaxIncludeDepth.
	MaxIncludeDepth int
	// MaxIncludeFiles limits the total number of included files parsed across
	// the entire include tree when ParseIncludes is enabled. Values <= 0 use
	// DefaultMaxIncludeFiles.
	MaxIncludeFiles int
	// MaxIncludeBytes limits the cumulative number of bytes read from included
	// files across the entire include tree when ParseIncludes is enabled.
	// Values <= 0 use DefaultMaxIncludeBytes.
	MaxIncludeBytes int64
	// AllowedDirectives optionally restricts allowed directive names. When nil
	// (default), all directive names—including third-party modules, mime.types
	// entries, and quoted map keys such as ''—are accepted.
	AllowedDirectives map[string]struct{}
}

// ParseString parses an Nginx configuration from src in memory without
// accessing any filesystem.
func ParseString(src string, opts ...Options) (*ast.Config, error) {
	var o Options
	if len(opts) > 0 {
		o = opts[0]
	}
	p := newParser(src, o, nil)
	if o.ParseIncludes && !o.SkipIncludeErrors {
		p.onInclude = func(d *ast.Directive) error {
			if d.Parameters[0].Value == "" {
				return nil
			}
			return errors.New("ParseIncludes requires ParseFS or ParseFile")
		}
	}
	return p.parse()
}

// ParseBytes parses an Nginx configuration from a byte slice.
func ParseBytes(src []byte, opts ...Options) (*ast.Config, error) {
	return ParseString(string(src), opts...)
}

// ParseReader reads all data from r and parses it as an Nginx configuration.
func ParseReader(r io.Reader, opts ...Options) (*ast.Config, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	return ParseString(string(data), opts...)
}

// ParseFile reads path from the OS filesystem and parses it. When
// Options.ParseIncludes is enabled and Options.FS is nil, include resolution is
// confined to Options.ConfigRoot (defaulting to filepath.Dir(path)) via
// os.OpenRoot so included files cannot escape the configuration root.
func ParseFile(path string, opts ...Options) (*ast.Config, error) {
	var o Options
	if len(opts) > 0 {
		o = opts[0]
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if o.FilePath == "" {
		o.FilePath = path
	}
	if !o.ParseIncludes {
		return ParseString(string(data), o)
	}
	if o.FS == nil {
		rootDir := o.ConfigRoot
		if rootDir == "" {
			rootDir = filepath.Dir(path)
		}
		root, err := os.OpenRoot(rootDir)
		if err != nil {
			return nil, err
		}
		defer root.Close()

		o.FS = root.FS()
		o.ConfigRoot = "."

		initialPath := ""
		if absRoot, err := filepath.Abs(rootDir); err == nil {
			if absPath, err := filepath.Abs(path); err == nil {
				if rel, err := filepath.Rel(absRoot, absPath); err == nil {
					relSlash := filepath.ToSlash(rel)
					if fs.ValidPath(relSlash) {
						initialPath = relSlash
					}
				}
			}
		}
		return parseWithIncludes(string(data), o, newIncludeState(o, initialPath))
	}
	return parseWithIncludes(string(data), o, newIncludeState(o, o.FilePath))
}

// ParseFS reads path from fsys and parses it, setting Options.FS to fsys.
func ParseFS(fsys fs.FS, path string, opts ...Options) (*ast.Config, error) {
	var o Options
	if len(opts) > 0 {
		o = opts[0]
	}
	data, err := fs.ReadFile(fsys, path)
	if err != nil {
		return nil, err
	}
	o.FS = fsys
	if o.FilePath == "" {
		o.FilePath = path
	}
	if o.ConfigRoot == "" {
		o.ConfigRoot = pathpkg.Dir(path)
	}
	if !o.ParseIncludes {
		return ParseString(string(data), o)
	}
	return parseWithIncludes(string(data), o, newIncludeState(o, o.FilePath))
}

func newParser(src string, opts Options, incState *includeState) *parser {
	return &parser{
		src:          src,
		opts:         opts,
		includeState: incState,
		lex: lexer.New(src, lexer.Options{
			SkipComments: opts.SkipComments,
		}),
	}
}

func (p *parser) maxDepth() int {
	if p.opts.MaxDepth == 0 {
		return DefaultMaxDepth
	}
	return p.opts.MaxDepth
}

func (p *parser) parse() (*ast.Config, error) {
	rootBlock, _, err := p.parseBlock(nil, nil, 0)
	if err != nil {
		return nil, err
	}
	rootBlock.BodySpan = ast.Span{Start: 0, End: len(p.src)}

	return &ast.Config{
		FilePath: p.opts.FilePath,
		Block:    rootBlock,
		Included: p.included,
	}, nil
}

type parser struct {
	src          string
	opts         Options
	includeState *includeState
	onInclude    func(*ast.Directive) error
	lex          *lexer.Lexer

	hasPeek bool
	peekTok lexer.Token
	peekErr error

	included []*ast.Config
}

func (p *parser) next() (lexer.Token, error) {
	if p.hasPeek {
		p.hasPeek = false
		return p.peekTok, p.peekErr
	}
	tok, err := p.lex.Next()
	if err != nil {
		return tok, p.wrapLexError(err)
	}
	return tok, nil
}

func (p *parser) peek() (lexer.Token, error) {
	if !p.hasPeek {
		tok, err := p.lex.Next()
		if err != nil {
			err = p.wrapLexError(err)
		}
		p.peekTok = tok
		p.peekErr = err
		p.hasPeek = true
	}
	return p.peekTok, p.peekErr
}

func (p *parser) wrapLexError(err error) error {
	var lexErr *lexer.SyntaxError
	if errors.As(err, &lexErr) {
		return &SyntaxError{
			Err:     lexErr,
			Message: lexErr.Err.Error(),
			File:    p.opts.FilePath,
			Offset:  lexErr.Offset,
			Line:    lexErr.Line,
			Column:  lexErr.Column,
		}
	}
	return err
}

func (p *parser) syntaxErr(sentinel error, msg string, tok lexer.Token) error {
	return &SyntaxError{
		Err:     sentinel,
		Message: msg,
		File:    p.opts.FilePath,
		Offset:  tok.Start,
		Line:    tok.Line,
		Column:  tok.Column,
	}
}

func cleanCommentRaw(raw string) string {
	return strings.TrimRight(raw, "\r")
}

// consumeSameLineComment consumes the next token if it is a Comment on line.
func (p *parser) consumeSameLineComment(line int) (lexer.Token, bool, error) {
	if p.opts.SkipComments {
		return lexer.Token{}, false, nil
	}
	tok, err := p.peek()
	if err != nil {
		return lexer.Token{}, false, err
	}
	if tok.Kind == lexer.Comment && tok.Line == line {
		_, _ = p.next()
		return tok, true, nil
	}
	return lexer.Token{}, false, nil
}

// parseBlock parses directives until BlockEnd (for nested blocks) or EOF (for
// the root block). For nested blocks, openTok is the opening '{' token and the
// returned lexer.Token is the matching '}' token.
func (p *parser) parseBlock(parent *ast.Directive, openTok *lexer.Token, depth int) (*ast.Block, lexer.Token, error) {
	block := &ast.Block{Parent: parent}
	var pendingComments []ast.Comment
	lastCommentLine := 0

	for {
		tok, err := p.next()
		if err != nil {
			return nil, lexer.Token{}, err
		}

		switch tok.Kind {
		case lexer.EOF:
			if openTok != nil {
				return nil, lexer.Token{}, p.syntaxErr(
					ErrUnexpectedEOF,
					fmt.Sprintf("unclosed block starting at line %d, column %d", openTok.Line, openTok.Column),
					*openTok,
				)
			}
			if len(pendingComments) > 0 {
				block.TrailingComments = pendingComments
			}
			return block, tok, nil

		case lexer.BlockEnd:
			if openTok == nil {
				return nil, lexer.Token{}, p.syntaxErr(ErrUnexpectedToken, `unexpected "}"`, tok)
			}
			if len(pendingComments) > 0 {
				block.TrailingComments = pendingComments
			}
			return block, tok, nil

		case lexer.Comment:
			if len(pendingComments) > 0 && tok.Line-lastCommentLine > 1 {
				pendingComments[len(pendingComments)-1].BlankLineAfter = true
			}
			pendingComments = append(pendingComments, ast.Comment{
				Raw:  cleanCommentRaw(tok.Raw),
				Span: ast.Span{Start: tok.Start, End: tok.End},
				Line: tok.Line,
			})
			lastCommentLine = tok.Line

		case lexer.Word:
			if len(pendingComments) > 0 && tok.Line-lastCommentLine > 1 {
				pendingComments[len(pendingComments)-1].BlankLineAfter = true
			}
			d, err := p.parseDirective(tok, parent, pendingComments, depth)
			if err != nil {
				return nil, lexer.Token{}, err
			}
			pendingComments = nil
			lastCommentLine = 0
			block.Directives = append(block.Directives, d)

		case lexer.Semicolon:
			return nil, lexer.Token{}, p.syntaxErr(ErrUnexpectedToken, `unexpected ";": missing directive name`, tok)

		case lexer.BlockStart:
			return nil, lexer.Token{}, p.syntaxErr(ErrUnexpectedToken, `unexpected "{": missing directive name`, tok)

		default:
			return nil, lexer.Token{}, p.syntaxErr(ErrUnexpectedToken, fmt.Sprintf("unexpected token %s", tok.Kind), tok)
		}
	}
}

func (p *parser) parseDirective(firstTok lexer.Token, parent *ast.Directive, leading []ast.Comment, depth int) (*ast.Directive, error) {
	if p.opts.AllowedDirectives != nil {
		if _, ok := p.opts.AllowedDirectives[firstTok.Value]; !ok {
			return nil, p.syntaxErr(
				ErrDisallowedDirective,
				fmt.Sprintf("disallowed directive %q", firstTok.Value),
				firstTok,
			)
		}
	}

	d := ast.NewParsedDirective(
		firstTok.Value,
		firstTok.Raw,
		firstTok.Quote,
		ast.Span{Start: firstTok.Start, End: firstTok.End},
		firstTok.Line,
		firstTok.Column,
	)
	d.Parent = parent
	d.LeadingComments = leading

	for {
		tok, err := p.next()
		if err != nil {
			return nil, err
		}

		switch tok.Kind {
		case lexer.Word:
			relLine := tok.Line - d.Line
			if relLine < 0 {
				relLine = 0
			}
			d.Parameters = append(d.Parameters, ast.NewParsedParameter(
				tok.Value,
				tok.Raw,
				tok.Quote,
				relLine,
				ast.Span{Start: tok.Start, End: tok.End},
			))

		case lexer.Comment:
			relLine := tok.Line - d.Line
			if relLine < 0 {
				relLine = 0
			}
			d.InlineComments = append(d.InlineComments, ast.InlineComment{
				Raw:          cleanCommentRaw(tok.Raw),
				RelativeLine: relLine,
				Span:         ast.Span{Start: tok.Start, End: tok.End},
			})

		case lexer.Semicolon:
			d.Span.End = tok.End
			if commentTok, ok, err := p.consumeSameLineComment(tok.Line); err != nil {
				return nil, err
			} else if ok {
				relLine := tok.Line - d.Line
				if relLine < 0 {
					relLine = 0
				}
				d.InlineComments = append(d.InlineComments, ast.InlineComment{
					Raw:            cleanCommentRaw(commentTok.Raw),
					RelativeLine:   relLine,
					AfterSemicolon: true,
					Span:           ast.Span{Start: commentTok.Start, End: commentTok.End},
				})
			}
			if p.onInclude != nil && d.Name == "include" && len(d.Parameters) > 0 {
				if err := p.onInclude(d); err != nil {
					return nil, err
				}
			}
			return d, nil

		case lexer.BlockStart:
			if maxDepth := p.maxDepth(); maxDepth > 0 && depth+1 > maxDepth {
				return nil, p.syntaxErr(
					ErrMaxDepthExceeded,
					fmt.Sprintf("block nesting depth exceeds maximum (%d)", maxDepth),
					tok,
				)
			}
			if lexer.IsLuaBlockDirective(d.Name) {
				luaTok, err := p.next()
				if err != nil {
					return nil, err
				}
				if luaTok.Kind != lexer.LuaCode {
					return nil, p.syntaxErr(ErrUnexpectedToken, fmt.Sprintf("expected Lua code block, got %s", luaTok.Kind), luaTok)
				}
				endTok, err := p.next()
				if err != nil {
					return nil, err
				}
				if endTok.Kind != lexer.BlockEnd {
					return nil, p.syntaxErr(ErrUnexpectedToken, `expected "}" to close Lua block`, endTok)
				}
				block := &ast.Block{
					Parent:     d,
					IsLuaBlock: true,
					LuaCode:    luaTok.Raw,
					BodySpan:   ast.Span{Start: luaTok.Start, End: luaTok.End},
				}
				if commentTok, ok, err := p.consumeSameLineComment(endTok.Line); err != nil {
					return nil, err
				} else if ok {
					block.FooterComment = cleanCommentRaw(commentTok.Raw)
				}
				d.Block = block
				d.Span.End = endTok.End
				return d, nil
			}

			var headerComment string
			if commentTok, ok, err := p.consumeSameLineComment(tok.Line); err != nil {
				return nil, err
			} else if ok {
				headerComment = cleanCommentRaw(commentTok.Raw)
			}

			openTok := tok
			block, closeTok, err := p.parseBlock(d, &openTok, depth+1)
			if err != nil {
				return nil, err
			}
			block.HeaderComment = headerComment
			block.BodySpan = ast.Span{Start: openTok.End, End: closeTok.Start}
			if commentTok, ok, err := p.consumeSameLineComment(closeTok.Line); err != nil {
				return nil, err
			} else if ok {
				block.FooterComment = cleanCommentRaw(commentTok.Raw)
			}
			d.Block = block
			d.Span.End = closeTok.End
			return d, nil

		case lexer.BlockEnd:
			return nil, p.syntaxErr(ErrUnexpectedToken, `unexpected "}": missing ";"`, tok)

		case lexer.EOF:
			return nil, p.syntaxErr(ErrUnexpectedEOF, `unexpected end of file: missing ";" or "{"`, tok)

		default:
			return nil, p.syntaxErr(ErrUnexpectedToken, fmt.Sprintf("unexpected token %s", tok.Kind), tok)
		}
	}
}
