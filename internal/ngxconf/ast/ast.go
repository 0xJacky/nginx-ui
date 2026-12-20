// Package ast defines the concrete, lossless-capable Abstract Syntax Tree for
// Nginx and OpenResty configuration files.
package ast

// Span represents a 0-based half-open byte range [Start, End) in the source text.
type Span struct {
	Start int
	End   int
}

// Len returns the byte length of the span, or 0 if End <= Start.
func (s Span) Len() int {
	if s.End <= s.Start {
		return 0
	}
	return s.End - s.Start
}

// IsZero reports whether both Start and End are zero.
func (s Span) IsZero() bool {
	return s.Start == 0 && s.End == 0
}

// Position identifies a location within a source buffer.
type Position struct {
	Offset int // 0-based byte offset
	Line   int // 1-based line number
	Column int // 1-based byte column
}

// Comment represents a standalone comment line (without trailing '\r' or '\n').
type Comment struct {
	Raw            string // Verbatim comment starting with '#', e.g. "# primary node"
	Span           Span
	Line           int
	BlankLineAfter bool // True if an empty line separated this comment from what follows
}

// InlineComment represents a comment attached to a directive's own line or one
// of its wrapped parameter lines.
type InlineComment struct {
	Raw            string // Verbatim comment starting with '#', e.g. "# managed by Certbot"
	RelativeLine   int    // 0 = same line as directive start; >0 = wrapped line offset
	AfterSemicolon bool   // True if the comment appeared after the terminating ';' on the same line
	Span           Span
}

// Parameter represents one argument of an Nginx directive.
type Parameter struct {
	Value        string // Semantic unquoted and Nginx-unescaped value
	Raw          string // Verbatim source spelling, including outer quotes when quoted
	Quote        byte   // 0, '"', or '\''
	RelativeLine int    // token.Line - directive.Line (0 = same line as directive name)
	Span         Span

	rawSynced bool
	rawValue  string
}

// NewParameter constructs a Parameter from a semantic value, formatting Raw
// automatically so that SourceText always emits valid Nginx syntax.
func NewParameter(value string) Parameter {
	raw := FormatWord(value)
	return Parameter{
		Value:     value,
		Raw:       raw,
		Quote:     quoteByteOf(raw),
		rawSynced: true,
		rawValue:  value,
	}
}

// NewParsedParameter constructs a Parameter from lexer token details. It is
// intended for use by the parser so original source quoting is preserved while
// still detecting direct mutations to Value.
func NewParsedParameter(value, raw string, quote byte, relativeLine int, span Span) Parameter {
	return Parameter{
		Value:        value,
		Raw:          raw,
		Quote:        quote,
		RelativeLine: relativeLine,
		Span:         span,
		rawSynced:    true,
		rawValue:     value,
	}
}

// SetValue updates Value and refreshes Raw and Quote so Raw never becomes stale.
func (p *Parameter) SetValue(value string) {
	if p == nil {
		return
	}
	raw := FormatWord(value)
	p.Value = value
	p.Raw = raw
	p.Quote = quoteByteOf(raw)
	p.rawSynced = true
	p.rawValue = value
}

// SourceText returns the valid Nginx source representation of the parameter.
// Original verbatim quoting is preserved unless Value was mutated since Raw was
// recorded or Raw cannot stand alone after whitespace (e.g. an unquoted token
// starting with '#', '"', or '\” immediately following a closing quote), in
// which case FormatWord(Value) is returned.
func (p Parameter) SourceText() string {
	if p.Raw != "" {
		if !p.rawSynced {
			return p.Raw
		}
		if p.Value == p.rawValue && isSafeStandaloneRaw(p.Raw, p.Quote) {
			return p.Raw
		}
	}
	return FormatWord(p.Value)
}

func isSafeStandaloneRaw(raw string, quote byte) bool {
	if raw == "" {
		return false
	}
	if quote != 0 {
		return true
	}
	switch raw[0] {
	case '#', '"', '\'', ';', '{', '}':
		return false
	}
	return true
}

// Directive represents a single Nginx directive (either simple ';'-terminated
// or a '{ ... }' block directive, including OpenResty *_by_lua_block).
type Directive struct {
	Name            string          // Semantic unquoted directive name (may be "" in map blocks)
	RawName         string          // Verbatim source token (e.g. "server", "''", "\"\"")
	Quote           byte            // 0, '"', or '\''
	Parameters      []Parameter     // Directive arguments
	Block           *Block          // Nil for simple directives; non-nil for block directives
	LeadingComments []Comment       // Comments immediately preceding this directive in its block
	InlineComments  []InlineComment // Inline comments on parameter lines or after ';'
	Parent          *Directive      // Enclosing directive, or nil for top-level directives
	Included        []*Config       // Populated on 'include' directives when ParseIncludes is enabled
	Span            Span            // [Start, End) from directive name through ';' or '}'
	Line            int             // 1-based starting line
	Column          int             // 1-based starting column

	rawNameSynced bool
	rawNameValue  string
}

// NewDirective constructs a simple Directive with the given name and parameter
// values.
func NewDirective(name string, values ...string) *Directive {
	rawName := FormatWord(name)
	params := make([]Parameter, len(values))
	for i, v := range values {
		params[i] = NewParameter(v)
	}
	return &Directive{
		Name:          name,
		RawName:       rawName,
		Quote:         quoteByteOf(rawName),
		Parameters:    params,
		rawNameSynced: true,
		rawNameValue:  name,
	}
}

// NewParsedDirective constructs a Directive from lexer token details.
func NewParsedDirective(name, rawName string, quote byte, span Span, line, column int) *Directive {
	return &Directive{
		Name:          name,
		RawName:       rawName,
		Quote:         quote,
		Span:          span,
		Line:          line,
		Column:        column,
		rawNameSynced: true,
		rawNameValue:  name,
	}
}

// SetName updates the directive's Name and refreshes RawName and Quote.
func (d *Directive) SetName(name string) {
	if d == nil {
		return
	}
	rawName := FormatWord(name)
	d.Name = name
	d.RawName = rawName
	d.Quote = quoteByteOf(rawName)
	d.rawNameSynced = true
	d.rawNameValue = name
}

// SourceName returns the valid Nginx source spelling of the directive name.
// For a zero-value Directive with empty Name, RawName, and Quote, it returns "".
func (d *Directive) SourceName() string {
	if d == nil {
		return ""
	}
	if d.RawName != "" {
		if !d.rawNameSynced {
			return d.RawName
		}
		if d.Name == d.rawNameValue && isSafeStandaloneRaw(d.RawName, d.Quote) {
			return d.RawName
		}
	}
	if d.Name == "" && d.RawName == "" && d.Quote == 0 {
		return ""
	}
	return FormatWord(d.Name)
}

// SetParam updates the parameter at index with value (keeping Raw in sync).
// It returns false when d is nil or index is out of bounds.
func (d *Directive) SetParam(index int, value string) bool {
	if d == nil || index < 0 || index >= len(d.Parameters) {
		return false
	}
	d.Parameters[index].SetValue(value)
	return true
}

// AddParam appends a new parameter constructed via NewParameter.
func (d *Directive) AddParam(value string) {
	if d == nil {
		return
	}
	d.Parameters = append(d.Parameters, NewParameter(value))
}

// ParamValues returns the semantic Value of every parameter.
func (d *Directive) ParamValues() []string {
	if d == nil || len(d.Parameters) == 0 {
		return nil
	}
	out := make([]string, len(d.Parameters))
	for i, p := range d.Parameters {
		out[i] = p.Value
	}
	return out
}

// ParamRaws returns the source representation (SourceText) of every parameter.
func (d *Directive) ParamRaws() []string {
	if d == nil || len(d.Parameters) == 0 {
		return nil
	}
	out := make([]string, len(d.Parameters))
	for i, p := range d.Parameters {
		out[i] = p.SourceText()
	}
	return out
}

// IsLuaBlock reports whether d is an OpenResty *_by_lua_block directive.
func (d *Directive) IsLuaBlock() bool {
	return d != nil && d.Block != nil && d.Block.IsLuaBlock
}

// FindDirectives recursively searches d.Block (and any expanded Included
// configs inside it) for directives matching name.
func (d *Directive) FindDirectives(name string) []*Directive {
	if d == nil || d.Block == nil {
		return nil
	}
	return d.Block.FindDirectives(name)
}

// Block represents the body of either a configuration file or a '{ ... }' block
// directive.
type Block struct {
	Directives       []*Directive
	TrailingComments []Comment  // Comments after the last directive before '}' or EOF
	HeaderComment    string     // Optional inline comment immediately after '{' on the same line
	FooterComment    string     // Optional inline comment immediately after '}' on the same line
	IsLuaBlock       bool       // True when this block belongs to a *_by_lua_block directive
	LuaCode          string     // Raw Lua source when IsLuaBlock is true
	BodySpan         Span       // [BodyStart, BodyEnd): after '{' to '}', or [0, len(src)) for root
	Parent           *Directive // Owning directive, or nil for the root config block
}

// AddDirective appends d to b.Directives and sets d.Parent to b.Parent.
func (b *Block) AddDirective(d *Directive) {
	if b == nil || d == nil {
		return
	}
	d.Parent = b.Parent
	b.Directives = append(b.Directives, d)
}

// RemoveDirectives removes all direct child directives matching name and
// returns the number of removed directives.
func (b *Block) RemoveDirectives(name string) int {
	if b == nil || len(b.Directives) == 0 {
		return 0
	}
	removed := 0
	kept := b.Directives[:0]
	for _, d := range b.Directives {
		if d != nil && d.Name == name {
			removed++
			continue
		}
		kept = append(kept, d)
	}
	// Clear trailing references for GC.
	for i := len(kept); i < len(b.Directives); i++ {
		b.Directives[i] = nil
	}
	b.Directives = kept
	return removed
}

// UpsertDirective updates the first direct child directive matching name with
// new parameter values, or appends a new directive if none exists. It returns
// the updated or newly created directive.
func (b *Block) UpsertDirective(name string, values ...string) *Directive {
	if b == nil {
		return nil
	}
	for _, d := range b.Directives {
		if d != nil && d.Name == name {
			params := make([]Parameter, len(values))
			for i, v := range values {
				params[i] = NewParameter(v)
			}
			d.Parameters = params
			return d
		}
	}
	d := NewDirective(name, values...)
	b.AddDirective(d)
	return d
}

// DirectivesByName returns direct child directives of b whose Name equals name.
func (b *Block) DirectivesByName(name string) []*Directive {
	if b == nil || len(b.Directives) == 0 {
		return nil
	}
	var out []*Directive
	for _, d := range b.Directives {
		if d != nil && d.Name == name {
			out = append(out, d)
		}
	}
	return out
}

// FindDirectives recursively searches b and all descendant blocks (including
// expanded Included configurations) in pre-order for directives whose Name
// equals name.
func (b *Block) FindDirectives(name string) []*Directive {
	if b == nil {
		return nil
	}
	var out []*Directive
	b.findDirectivesInto(name, &out)
	return out
}

func (b *Block) findDirectivesInto(name string, out *[]*Directive) {
	if b == nil || b.IsLuaBlock {
		return
	}
	for _, d := range b.Directives {
		if d == nil {
			continue
		}
		if d.Name == name {
			*out = append(*out, d)
		}
		if d.Block != nil {
			d.Block.findDirectivesInto(name, out)
		}
		for _, inc := range d.Included {
			if inc != nil && inc.Block != nil {
				inc.Block.findDirectivesInto(name, out)
			}
		}
	}
}

// Walk invokes fn on every directive in b and its descendant blocks in
// pre-order. If fn returns false, traversal stops immediately.
func (b *Block) Walk(fn func(*Directive) bool) bool {
	if b == nil || b.IsLuaBlock || fn == nil {
		return true
	}
	for _, d := range b.Directives {
		if d == nil {
			continue
		}
		if !fn(d) {
			return false
		}
		if d.Block != nil && !d.Block.Walk(fn) {
			return false
		}
	}
	return true
}

// Config represents a parsed Nginx configuration file.
type Config struct {
	FilePath string
	Block    *Block
	Included []*Config // All transitively or directly included configs when ParseIncludes is enabled
}

// DirectivesByName returns top-level directives matching name.
func (c *Config) DirectivesByName(name string) []*Directive {
	if c == nil || c.Block == nil {
		return nil
	}
	return c.Block.DirectivesByName(name)
}

// FindDirectives recursively searches c.Block for directives matching name.
func (c *Config) FindDirectives(name string) []*Directive {
	if c == nil || c.Block == nil {
		return nil
	}
	return c.Block.FindDirectives(name)
}
