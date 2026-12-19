package textedit

import (
	"errors"
	"strings"
)

// ErrSyntax is returned when an Nginx configuration cannot be tokenized or
// balanced into statements.
var ErrSyntax = errors.New("nginx configuration syntax error")

// Statement is one directive of an Nginx configuration together with the byte
// offsets it occupies in the source text. Offsets let the text editing helpers
// insert and remove single directives while leaving every other byte of the
// file untouched.
type Statement struct {
	Name string
	Args []string
	// Start is the offset of the directive name, End the offset right after
	// the terminating ';' or '}'.
	Start int
	End   int
	// BodyStart is the offset right after '{' and BodyEnd the offset of the
	// matching '}'. Both are -1 for simple directives.
	BodyStart int
	BodyEnd   int
	// Comments are the comment lines directly above the directive.
	Comments []Comment
	Children []*Statement
}

// Comment is a single comment line directly preceding a statement.
type Comment struct {
	Text  string
	Start int
	End   int
}

// HasBody reports whether the statement is a block directive.
func (s *Statement) HasBody() bool {
	return s.BodyStart >= 0
}

// Arg returns the i-th argument of the statement, or the empty string when out
// of bounds.
func (s *Statement) Arg(i int) string {
	if i < len(s.Args) {
		return s.Args[i]
	}
	return ""
}

type tokenKind int

const (
	tokEOF tokenKind = iota
	tokWord
	tokSemicolon
	tokOpen
	tokClose
	tokComment
)

type token struct {
	kind  tokenKind
	text  string
	start int
	end   int
}

type scanner struct {
	src string
	pos int
}

// Parse parses src into a statement tree whose byte offsets are relative to src.
func Parse(src string) ([]*Statement, error) {
	s := &scanner{src: src}
	children, closed, err := s.parseBlock()
	if err != nil {
		return nil, err
	}
	if closed >= 0 {
		return nil, ErrSyntax
	}
	return children, nil
}

// Walk calls fn for every statement in roots and their descendants in
// pre-order.
func Walk(roots []*Statement, fn func(*Statement)) {
	for _, st := range roots {
		fn(st)
		if st.HasBody() {
			Walk(st.Children, fn)
		}
	}
}

// ServerBlocks returns the server blocks of a site or stream file. Server
// blocks usually sit at the top level, but a file may also wrap them in an
// http or stream block.
func ServerBlocks(roots []*Statement) []*Statement {
	var servers []*Statement
	for _, st := range roots {
		switch st.Name {
		case "server":
			if st.HasBody() {
				servers = append(servers, st)
			}
		case "http", "stream":
			servers = append(servers, ServerBlocks(st.Children)...)
		}
	}
	return servers
}

// LocationBlocks returns the location blocks directly inside a server.
func LocationBlocks(server *Statement) []*Statement {
	var locations []*Statement
	for _, st := range server.Children {
		if st.Name == "location" && st.HasBody() {
			locations = append(locations, st)
		}
	}
	return locations
}

// LocationPath joins the modifier and URI of a location the way the site
// editor displays them.
func LocationPath(location *Statement) string {
	return strings.Join(location.Args, " ")
}

// SkipLuaBlock skips the body of a *_by_lua_block starting at pos (right after
// the opening '{'). Because the body is Lua code, braces inside Lua line
// comments, long comments, quoted strings, and long bracket strings do not
// affect brace depth.
//
// When a matching '}' is found, end is its byte offset, nextPos is end+1, and
// ok is true. Otherwise end and nextPos are len(src) and ok is false.
func SkipLuaBlock(src string, pos int) (end int, nextPos int, ok bool) {
	depth := 1
	for pos < len(src) {
		c := src[pos]
		switch {
		case c == '-' && strings.HasPrefix(src[pos:], "--"):
			pos += 2
			if level, isLong := longBracketLevel(src, pos); isLong {
				pos = skipLongBracket(src, pos, level)
				continue
			}
			for pos < len(src) && src[pos] != '\n' {
				pos++
			}
		case c == '"' || c == '\'':
			pos = luaStringEnd(src, pos)
		case c == '[':
			if level, isLong := longBracketLevel(src, pos); isLong {
				pos = skipLongBracket(src, pos, level)
				continue
			}
			pos++
		case c == '{':
			depth++
			pos++
		case c == '}':
			depth--
			if depth == 0 {
				return pos, pos + 1, true
			}
			pos++
		default:
			pos++
		}
	}
	return len(src), len(src), false
}

// luaStringEnd returns the position after the Lua string that the quote at
// pos opens. ngx_lua reads a quoted string only when it closes on the line it
// opens on, with a backslash keeping any character but a line feed in it. A
// quote that opens no such string is an ordinary character there, and the
// position after the quote is returned.
func luaStringEnd(src string, pos int) int {
	quote := src[pos]
	for i := pos + 1; i < len(src); i++ {
		switch src[i] {
		case quote:
			return i + 1
		case '\n':
			return pos + 1
		case '\\':
			i++
			if i >= len(src) || src[i] == '\n' {
				return pos + 1
			}
		}
	}
	return pos + 1
}

// longBracketLevel reports whether a Lua long bracket ("[[" or "[==[") starts
// at pos, and returns its '=' count.
func longBracketLevel(src string, pos int) (int, bool) {
	if pos >= len(src) || src[pos] != '[' {
		return 0, false
	}
	i := pos + 1
	level := 0
	for i < len(src) && src[i] == '=' {
		level++
		i++
	}
	if i < len(src) && src[i] == '[' {
		return level, true
	}
	return 0, false
}

func skipLongBracket(src string, pos, level int) int {
	closing := "]" + strings.Repeat("=", level) + "]"
	pos += level + 2
	if end := strings.Index(src[pos:], closing); end >= 0 {
		return pos + end + len(closing)
	}
	return len(src)
}

func (s *scanner) next() (token, error) {
	for s.pos < len(s.src) && isSpace(s.src[s.pos]) {
		s.pos++
	}
	if s.pos >= len(s.src) {
		return token{kind: tokEOF, start: s.pos, end: s.pos}, nil
	}

	start := s.pos
	switch c := s.src[s.pos]; c {
	case ';':
		s.pos++
		return token{kind: tokSemicolon, text: ";", start: start, end: s.pos}, nil
	case '{':
		s.pos++
		return token{kind: tokOpen, text: "{", start: start, end: s.pos}, nil
	case '}':
		s.pos++
		return token{kind: tokClose, text: "}", start: start, end: s.pos}, nil
	case '#':
		for s.pos < len(s.src) && s.src[s.pos] != '\n' {
			s.pos++
		}
		return token{kind: tokComment, text: s.src[start:s.pos], start: start, end: s.pos}, nil
	case '"', '\'':
		text, err := s.quoted(c)
		if err != nil {
			return token{}, err
		}
		return token{kind: tokWord, text: text, start: start, end: s.pos}, nil
	}

	var b strings.Builder
	for s.pos < len(s.src) {
		c := s.src[s.pos]
		if isSpace(c) || c == ';' || c == '{' || c == '}' {
			break
		}
		// ${name} is a variable, not a block.
		if c == '$' && s.pos+1 < len(s.src) && s.src[s.pos+1] == '{' {
			closing := strings.IndexByte(s.src[s.pos:], '}')
			if closing < 0 {
				return token{}, ErrSyntax
			}
			b.WriteString(s.src[s.pos : s.pos+closing+1])
			s.pos += closing + 1
			continue
		}
		if c == '\\' && s.pos+1 < len(s.src) {
			b.WriteByte(c)
			b.WriteByte(s.src[s.pos+1])
			s.pos += 2
			continue
		}
		b.WriteByte(c)
		s.pos++
	}
	return token{kind: tokWord, text: b.String(), start: start, end: s.pos}, nil
}

func (s *scanner) quoted(quote byte) (string, error) {
	s.pos++
	var b strings.Builder
	for s.pos < len(s.src) {
		c := s.src[s.pos]
		if c == '\\' && s.pos+1 < len(s.src) {
			b.WriteByte(s.src[s.pos+1])
			s.pos += 2
			continue
		}
		if c == quote {
			s.pos++
			return b.String(), nil
		}
		b.WriteByte(c)
		s.pos++
	}
	return "", ErrSyntax
}

func isSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r'
}

// parseBlock parses statements until EOF or a closing brace. It reports the
// offset of the closing brace, or -1 at EOF.
func (s *scanner) parseBlock() ([]*Statement, int, error) {
	var (
		children []*Statement
		pending  []Comment
		current  *Statement
	)
	lastEnd := 0

	for {
		tok, err := s.next()
		if err != nil {
			return nil, 0, err
		}
		switch tok.kind {
		case tokEOF:
			if current != nil {
				return nil, 0, ErrSyntax
			}
			return children, -1, nil
		case tokComment:
			if current != nil {
				// Inline comments inside a directive are not attached to anything.
				continue
			}
			// A blank line or another directive on the same line separates a
			// comment from the directive below it.
			if len(pending) > 0 && strings.Count(s.src[pending[len(pending)-1].End:tok.start], "\n") > 1 {
				pending = nil
			}
			if len(pending) == 0 && lastEnd > 0 && !strings.Contains(s.src[lastEnd:tok.start], "\n") {
				continue
			}
			pending = append(pending, Comment{Text: tok.text, Start: tok.start, End: tok.end})
		case tokWord:
			if current == nil {
				if len(pending) > 0 && strings.Count(s.src[pending[len(pending)-1].End:tok.start], "\n") > 1 {
					pending = nil
				}
				current = &Statement{Name: tok.text, Start: tok.start, BodyStart: -1, BodyEnd: -1, Comments: pending}
				pending = nil
				continue
			}
			current.Args = append(current.Args, tok.text)
		case tokSemicolon:
			if current == nil {
				return nil, 0, ErrSyntax
			}
			current.End = tok.end
			children = append(children, current)
			lastEnd = current.End
			current = nil
		case tokOpen:
			if current == nil {
				return nil, 0, ErrSyntax
			}
			current.BodyStart = tok.end
			if strings.HasSuffix(current.Name, "_by_lua_block") {
				end, nextPos, ok := SkipLuaBlock(s.src, s.pos)
				if !ok {
					return nil, 0, ErrSyntax
				}
				s.pos = nextPos
				current.BodyEnd = end
			} else {
				body, end, err := s.parseBlock()
				if err != nil {
					return nil, 0, err
				}
				if end < 0 {
					return nil, 0, ErrSyntax
				}
				current.Children = body
				current.BodyEnd = end
			}
			current.End = current.BodyEnd + 1
			children = append(children, current)
			lastEnd = current.End
			current = nil
		case tokClose:
			if current != nil {
				return nil, 0, ErrSyntax
			}
			return children, tok.start, nil
		}
	}
}
