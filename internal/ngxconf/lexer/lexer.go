package lexer

import (
	"strings"

	"github.com/0xJacky/Nginx-UI/internal/ngxconf/lua"
)

// Options configures the behavior of Lexer.
type Options struct {
	// SkipComments omits Comment tokens from the returned token stream.
	SkipComments bool
	// AllowUnterminated emits partial tokens up to EOF without returning
	// ErrUnterminatedQuote or ErrUnterminatedLuaBlock. Useful for security
	// scanners inspecting malformed or truncated configurations.
	AllowUnterminated bool
	// DisableLuaBlocks disables OpenResty *_by_lua_block scanning, causing
	// the body after '{' to be tokenized with normal Nginx rules instead.
	DisableLuaBlocks bool
}

// Lexer scans an Nginx configuration string into tokens using exact
// ngx_conf_read_token rules plus OpenResty *_by_lua_block support.
type Lexer struct {
	src             string
	opts            Options
	pos             int
	line            int
	lineStart       int
	tokenStart      bool
	firstWord       string
	hasFirstWord    bool
	pendingLuaBlock bool
}

// New creates a new Lexer for src. If opts is provided, the first Options value
// is applied.
func New(src string, opts ...Options) *Lexer {
	var o Options
	if len(opts) > 0 {
		o = opts[0]
	}
	return &Lexer{
		src:        src,
		opts:       o,
		line:       1,
		tokenStart: true,
	}
}

// ScanAll scans all tokens from src until EOF or the first error. When an error
// occurs on an unterminated token, the partial token is included in the
// returned slice alongside the error.
func ScanAll(src string, opts ...Options) ([]Token, error) {
	l := New(src, opts...)
	var tokens []Token
	for {
		tok, err := l.Next()
		if err != nil {
			if tok.Kind != EOF {
				tokens = append(tokens, tok)
			}
			return tokens, err
		}
		if tok.Kind == EOF {
			return tokens, nil
		}
		tokens = append(tokens, tok)
	}
}

// isNginxSpace reports the exact four ASCII whitespace bytes recognized by
// Nginx's ngx_conf_read_token. Other spaces such as U+00A0 are ordinary word
// characters in Nginx.
func isNginxSpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\r' || b == '\n'
}

// Next returns the next Token in the stream, or a Token with Kind == EOF when
// the input is exhausted.
func (l *Lexer) Next() (Token, error) {
	if l.pendingLuaBlock {
		l.pendingLuaBlock = false
		return l.scanLuaBlock()
	}

	n := len(l.src)
	for l.pos < n {
		c := l.src[l.pos]
		if isNginxSpace(c) {
			l.pos++
			if c == '\n' {
				l.line++
				l.lineStart = l.pos
			}
			l.tokenStart = true
			continue
		}

		start := l.pos
		startLine := l.line
		startCol := start - l.lineStart + 1

		// '#' begins a comment ONLY at a token start (beginning of file, after
		// whitespace, or after ';', '{', '}'). Inside a word or immediately
		// after a closing quote without intervening whitespace, '#' is an
		// ordinary character. Comments end at LF ('\n') only; a bare CR does
		// not terminate a comment.
		if c == '#' && l.tokenStart {
			for l.pos < n && l.src[l.pos] != '\n' {
				l.pos++
			}
			l.tokenStart = true
			if l.opts.SkipComments {
				continue
			}
			raw := l.src[start:l.pos]
			return Token{
				Kind:   Comment,
				Raw:    raw,
				Value:  raw,
				Start:  start,
				End:    l.pos,
				Line:   startLine,
				Column: startCol,
			}, nil
		}

		// ';', '{', and '}' act as statement/block delimiters here. Note that
		// '}' inside an unquoted word is consumed by readUnquotedWord, so '}'
		// only reaches this branch at tokenStart or immediately after a closing
		// quote (e.g. `return 200 "ok"}`).
		if c == ';' || c == '{' || c == '}' {
			l.pos++
			l.tokenStart = true
			raw := l.src[start:l.pos]

			var kind Kind
			switch c {
			case ';':
				kind = Semicolon
			case '{':
				kind = BlockStart
				if !l.opts.DisableLuaBlocks && l.hasFirstWord && IsLuaBlockDirective(l.firstWord) {
					l.pendingLuaBlock = true
				}
			case '}':
				kind = BlockEnd
			}
			l.firstWord = ""
			l.hasFirstWord = false

			return Token{
				Kind:   kind,
				Raw:    raw,
				Value:  raw,
				Start:  start,
				End:    l.pos,
				Line:   startLine,
				Column: startCol,
			}, nil
		}

		// A single or double quote opens a quoted word ONLY at tokenStart.
		// Backtick ('`') is never a quote in Nginx.
		atTokenStart := l.tokenStart
		l.tokenStart = false
		if atTokenStart && (c == '"' || c == '\'') {
			tok, err := l.readQuotedWord(c, start, startLine, startCol)
			if !l.hasFirstWord {
				l.firstWord = tok.Value
				l.hasFirstWord = true
			}
			return tok, err
		}

		tok := l.readUnquotedWord(start, startLine, startCol)
		if !l.hasFirstWord {
			l.firstWord = tok.Value
			l.hasFirstWord = true
		}
		return tok, nil
	}

	return Token{
		Kind:   EOF,
		Start:  l.pos,
		End:    l.pos,
		Line:   l.line,
		Column: l.pos - l.lineStart + 1,
	}, nil
}

func (l *Lexer) scanLuaBlock() (Token, error) {
	start := l.pos
	startLine := l.line
	startCol := start - l.lineStart + 1

	bodyEnd, _, ok := lua.ScanBlock(l.src, start)
	raw := l.src[start:bodyEnd]

	// Advance line and column tracking accurately across the scanned Lua body.
	for i := 0; i < len(raw); i++ {
		if raw[i] == '\n' {
			l.line++
			l.lineStart = start + i + 1
		}
	}
	l.pos = bodyEnd
	l.tokenStart = true

	tok := Token{
		Kind:   LuaCode,
		Raw:    raw,
		Value:  raw,
		Start:  start,
		End:    bodyEnd,
		Line:   startLine,
		Column: startCol,
	}
	if !ok && !l.opts.AllowUnterminated {
		return tok, &SyntaxError{
			Err:    ErrUnterminatedLuaBlock,
			Offset: start,
			Line:   startLine,
			Column: startCol,
		}
	}
	return tok, nil
}

func (l *Lexer) readQuotedWord(quote byte, start, startLine, startCol int) (Token, error) {
	var b strings.Builder
	l.pos++ // skip opening quote
	n := len(l.src)
	closed := false

	for l.pos < n {
		c := l.src[l.pos]
		l.pos++
		if c == '\n' {
			l.line++
			l.lineStart = l.pos
		}
		if c == quote {
			closed = true
			break
		}
		if c == '\\' && l.pos < n {
			l.writeNginxEscape(&b)
			continue
		}
		b.WriteByte(c)
	}

	tok := Token{
		Kind:   Word,
		Raw:    l.src[start:l.pos],
		Value:  b.String(),
		Quote:  quote,
		Start:  start,
		End:    l.pos,
		Line:   startLine,
		Column: startCol,
	}
	if !closed && !l.opts.AllowUnterminated {
		return tok, &SyntaxError{
			Err:    ErrUnterminatedQuote,
			Offset: start,
			Line:   startLine,
			Column: startCol,
		}
	}
	return tok, nil
}

func (l *Lexer) readUnquotedWord(start, startLine, startCol int) Token {
	var b strings.Builder
	n := len(l.src)
	variable := false

	for l.pos < n {
		c := l.src[l.pos]

		// Matching ngx_conf_read_token: '{' right after '$' stays inside the
		// unquoted word (e.g. "${host}"), and the variable flag remains set
		// across consecutive '{'.
		if c == '{' && variable {
			l.pos++
			b.WriteByte(c)
			continue
		}
		variable = c == '$'

		if isNginxSpace(c) || c == ';' || c == '{' {
			break
		}

		l.pos++
		if c == '\\' && l.pos < n {
			l.writeNginxEscape(&b)
			continue
		}
		b.WriteByte(c)
	}

	return Token{
		Kind:   Word,
		Raw:    l.src[start:l.pos],
		Value:  b.String(),
		Start:  start,
		End:    l.pos,
		Line:   startLine,
		Column: startCol,
	}
}

// writeNginxEscape decodes the byte immediately following a backslash using
// Nginx's ngx_conf_read_token copy-loop rules:
//   - '\"', '\”, '\\' drop the backslash.
//   - '\t', '\r', '\n' become the corresponding ASCII control characters.
//   - Any other '\x' keeps both the backslash and 'x'.
func (l *Lexer) writeNginxEscape(b *strings.Builder) {
	escaped := l.src[l.pos]
	l.pos++
	if escaped == '\n' {
		l.line++
		l.lineStart = l.pos
	}
	switch escaped {
	case '"', '\'', '\\':
		b.WriteByte(escaped)
	case 't':
		b.WriteByte('\t')
	case 'r':
		b.WriteByte('\r')
	case 'n':
		b.WriteByte('\n')
	default:
		b.WriteByte('\\')
		b.WriteByte(escaped)
	}
}
