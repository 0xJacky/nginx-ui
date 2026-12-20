package lua

import "strings"

// DefaultMaxDepth is the default maximum Lua block and delimiter nesting depth
// enforced by Format when Options.MaxDepth is 0.
const DefaultMaxDepth = 128

// Options configures Lua code formatting.
type Options struct {
	// StartIndent is the prefix applied to every non-empty top-level output line
	// (for example, "\t\t" or "        " inside an Nginx *_by_lua_block).
	StartIndent string
	// Indent is one indentation level inside nested Lua blocks and multi-line
	// tables. Defaults to four spaces ("    ") when empty.
	Indent string
	// MaxDepth limits the maximum Lua block and delimiter nesting depth. When 0
	// (default), DefaultMaxDepth is used. A negative value disables the limit.
	MaxDepth int
}

// Reindent reindents raw Lua code without parsing its grammar. It strips the
// longest common leading whitespace prefix across non-empty, non-interior lines
// and prefixes them with startIndent + indentUnit.
//
// Interior lines of multi-line Lua long strings ([=*[...]=*]), long block
// comments (--[=*[...]=*]), and backslash-continued quoted strings are preserved
// verbatim so literal content is never corrupted. Leading and trailing blank
// lines are trimmed, and empty lines contain no trailing whitespace.
func Reindent(code, startIndent, indentUnit string) string {
	if code == "" {
		return ""
	}

	rawLines := splitLines(code)
	interior := findInteriorLines(code, len(rawLines))

	// Trim leading and trailing non-interior blank lines.
	first := 0
	for first < len(rawLines) && !interior[first] && isBlankLine(rawLines[first]) {
		first++
	}
	last := len(rawLines) - 1
	for last >= first && !interior[last] && isBlankLine(rawLines[last]) {
		last--
	}
	if first > last {
		return ""
	}

	rawLines = rawLines[first : last+1]
	interior = interior[first : last+1]

	// Compute the longest common leading whitespace prefix of all non-empty,
	// non-interior lines.
	commonPrefix := ""
	hasCommon := false
	for i, line := range rawLines {
		if interior[i] || isBlankLine(line) {
			continue
		}
		ws := leadingWhitespace(line)
		if !hasCommon {
			commonPrefix = ws
			hasCommon = true
		} else {
			commonPrefix = longestCommonPrefix(commonPrefix, ws)
			if commonPrefix == "" {
				break
			}
		}
	}

	prefix := startIndent + indentUnit
	var out strings.Builder
	out.Grow(len(code) + len(rawLines)*len(prefix))
	for i, line := range rawLines {
		if i > 0 {
			out.WriteByte('\n')
		}
		if interior[i] {
			out.WriteString(line)
			continue
		}
		trimmedCR := strings.TrimRight(line, "\r")
		if isBlankLine(trimmedCR) {
			continue
		}
		out.WriteString(prefix)
		out.WriteString(strings.TrimPrefix(trimmedCR, commonPrefix))
	}
	return out.String()
}

func splitLines(s string) []string {
	return strings.Split(s, "\n")
}

func isBlankLine(line string) bool {
	for i := 0; i < len(line); i++ {
		if !isLuaSpace(line[i]) {
			return false
		}
	}
	return true
}

func leadingWhitespace(line string) string {
	i := 0
	for i < len(line) && (line[i] == ' ' || line[i] == '\t') {
		i++
	}
	return line[:i]
}

func longestCommonPrefix(a, b string) string {
	n := len(a)
	if len(b) < n {
		n = len(b)
	}
	i := 0
	for i < n && a[i] == b[i] {
		i++
	}
	return a[:i]
}

// findInteriorLines marks every line index that lies strictly after the opening
// line of a multi-line long string, long comment, or continued quoted string,
// up to and including its closing line.
func findInteriorLines(src string, lineCount int) []bool {
	interior := make([]bool, lineCount)
	pos := 0
	line := 0
	n := len(src)

	markSpan := func(startLine, endLine int) {
		for l := startLine + 1; l <= endLine && l < lineCount; l++ {
			interior[l] = true
		}
	}

	for pos < n {
		c := src[pos]
		switch {
		case c == '\n':
			line++
			pos++
		case c == '-' && pos+1 < n && src[pos+1] == '-':
			pos += 2
			if level, isLong := longBracketLevel(src, pos); isLong {
				startLine := line
				end := skipLongBracket(src, pos, level)
				line += strings.Count(src[pos:end], "\n")
				markSpan(startLine, line)
				pos = end
				continue
			}
			for pos < n && src[pos] != '\n' {
				pos++
			}
		case c == '[':
			if level, isLong := longBracketLevel(src, pos); isLong {
				startLine := line
				end := skipLongBracket(src, pos, level)
				line += strings.Count(src[pos:end], "\n")
				markSpan(startLine, line)
				pos = end
				continue
			}
			pos++
		case c == '"' || c == '\'':
			startLine := line
			end, linesAdded, ok := scanQuotedString(src, pos)
			if ok {
				line += linesAdded
				markSpan(startLine, line)
				pos = end
			} else {
				pos++
			}
		default:
			pos++
		}
	}
	return interior
}

// Format formats Lua 5.1 / LuaJIT / OpenResty source code according to opts.
//
// If code contains malformed or unclosed Lua syntax, Format falls back to
// Reindent(code, opts.StartIndent, "") and returns ErrSyntax. If nesting depth
// exceeds Options.MaxDepth (defaulting to DefaultMaxDepth when 0; disabled when
// negative), Format falls back to Reindent(code, opts.StartIndent, "") and
// returns ErrMaxDepthExceeded so callers can preserve every character safely
// without quadratic indentation growth.
func Format(code string, opts Options) (string, error) {
	indentUnit := opts.Indent
	if indentUnit == "" {
		indentUnit = "    "
	}
	maxDepth := opts.MaxDepth
	if maxDepth == 0 {
		maxDepth = DefaultMaxDepth
	}

	tokens, err := tokenize(code)
	if err != nil {
		return Reindent(code, opts.StartIndent, ""), ErrSyntax
	}
	if len(tokens) == 0 {
		return "", nil
	}

	info, err := analyzeStructure(tokens, maxDepth)
	if err != nil {
		return Reindent(code, opts.StartIndent, ""), err
	}

	return emitFormatted(tokens, info, opts.StartIndent, indentUnit), nil
}

type frameKind uint8

const (
	frameIf frameKind = iota
	frameFor
	frameWhile
	frameDo
	frameFunction
	frameRepeat
	frameBrace
	frameParen
	frameBracket
)

type framePhase uint8

const (
	phaseHeader framePhase = iota // waiting for 'then', 'do', or function '('
	phaseParams                   // inside function parameter list '(' ... ')'
	phaseBody                     // inside block body
	phaseElse                     // inside 'else' branch of an 'if'
)

type parseFrame struct {
	kind         frameKind
	phase        framePhase
	openIdx      int
	isFuncParams bool
}

type structureInfo struct {
	matchIdx         []int  // for opener idx -> closer idx (or -1)
	ownerIdx         []int  // for middle/closer idx (then/do/elseif/else/end/until/}/)/]) -> opener idx (or -1)
	funcOwnerIdx     []int  // for ')' closing function(...) params -> 'function' opener idx (or -1)
	isMultiline      []bool // for opener idx -> true if block/table spans multiple lines or has comments
	hasDirectNewline []bool // for '(' / '[' -> true if a newline occurs directly at this frame's level
	isEmptyBrace     []bool // for '{' -> true if immediately followed by '}' with no comments
	isOpenLabel      []bool // for '::' -> true if opening '::' of ::label::
	isCloseLabel     []bool // for '::' -> true if closing '::' of ::label::
	isUnary          []bool // for '-', '~', '#' -> true if unary operator
}

func analyzeStructure(tokens []token, maxDepth int) (*structureInfo, error) {
	n := len(tokens)
	info := &structureInfo{
		matchIdx:         make([]int, n),
		ownerIdx:         make([]int, n),
		funcOwnerIdx:     make([]int, n),
		isMultiline:      make([]bool, n),
		hasDirectNewline: make([]bool, n),
		isEmptyBrace:     make([]bool, n),
		isOpenLabel:      make([]bool, n),
		isCloseLabel:     make([]bool, n),
		isUnary:          make([]bool, n),
	}
	for i := range n {
		info.matchIdx[i] = -1
		info.ownerIdx[i] = -1
		info.funcOwnerIdx[i] = -1
	}

	var stack []parseFrame
	pushFrame := func(f parseFrame) error {
		stack = append(stack, f)
		if maxDepth > 0 && len(stack) > maxDepth {
			return ErrMaxDepthExceeded
		}
		return nil
	}
	var prevCode *token
	inLabel := false
	labelSawIdent := false

	markCommentsMultiline := func() {
		// Any line comment or multi-line long comment inside an open block or
		// table makes that immediately enclosing block/table multi-line.
		for k := len(stack) - 1; k >= 0; k-- {
			fk := stack[k].kind
			if fk == frameParen || fk == frameBracket {
				continue
			}
			info.isMultiline[stack[k].openIdx] = true
			break
		}
	}

	for i := range n {
		tok := &tokens[i]

		// Track direct newlines inside '(' and '[' frames.
		if tok.newlinesBefore > 0 && len(stack) > 0 {
			top := &stack[len(stack)-1]
			if top.kind == frameParen || top.kind == frameBracket {
				info.hasDirectNewline[top.openIdx] = true
			}
		}

		if tok.kind == tokComment || tok.kind == tokLongComment {
			if tok.kind == tokComment || tok.endLine > tok.line {
				markCommentsMultiline()
			}
			continue
		}

		// Validate ::label:: sequence.
		if inLabel {
			if !labelSawIdent {
				if tok.kind != tokIdent {
					return nil, ErrSyntax
				}
				labelSawIdent = true
				prevCode = tok
				continue
			}
			if tok.kind != tokOp || tok.raw != "::" {
				return nil, ErrSyntax
			}
			info.isCloseLabel[i] = true
			inLabel = false
			labelSawIdent = false
			prevCode = tok
			continue
		}

		// Classify unary operators.
		if tok.kind == tokOp {
			switch tok.raw {
			case "#":
				info.isUnary[i] = true
			case "-", "~":
				if !canEndExpression(prevCode) {
					info.isUnary[i] = true
				}
			}
		}

		// Validate function header tokens before '(': only ident, '.', ':', or '(' allowed.
		if len(stack) > 0 && stack[len(stack)-1].kind == frameFunction && stack[len(stack)-1].phase == phaseHeader {
			isHeaderTok := tok.kind == tokIdent || (tok.kind == tokOp && (tok.raw == "." || tok.raw == ":" || tok.raw == "("))
			if !isHeaderTok {
				return nil, ErrSyntax
			}
		}

		switch tok.kind {
		case tokKeyword:
			switch tok.raw {
			case "if":
				if err := pushFrame(parseFrame{kind: frameIf, phase: phaseHeader, openIdx: i}); err != nil {
					return nil, err
				}
			case "then":
				if len(stack) == 0 || stack[len(stack)-1].kind != frameIf || stack[len(stack)-1].phase != phaseHeader {
					return nil, ErrSyntax
				}
				top := &stack[len(stack)-1]
				top.phase = phaseBody
				info.ownerIdx[i] = top.openIdx
			case "elseif":
				if len(stack) == 0 || stack[len(stack)-1].kind != frameIf || stack[len(stack)-1].phase != phaseBody {
					return nil, ErrSyntax
				}
				top := &stack[len(stack)-1]
				top.phase = phaseHeader
				info.ownerIdx[i] = top.openIdx
			case "else":
				if len(stack) == 0 || stack[len(stack)-1].kind != frameIf || stack[len(stack)-1].phase != phaseBody {
					return nil, ErrSyntax
				}
				top := &stack[len(stack)-1]
				top.phase = phaseElse
				info.ownerIdx[i] = top.openIdx
			case "for":
				if err := pushFrame(parseFrame{kind: frameFor, phase: phaseHeader, openIdx: i}); err != nil {
					return nil, err
				}
			case "while":
				if err := pushFrame(parseFrame{kind: frameWhile, phase: phaseHeader, openIdx: i}); err != nil {
					return nil, err
				}
			case "do":
				if len(stack) > 0 && (stack[len(stack)-1].kind == frameFor || stack[len(stack)-1].kind == frameWhile) &&
					stack[len(stack)-1].phase == phaseHeader {
					top := &stack[len(stack)-1]
					top.phase = phaseBody
					info.ownerIdx[i] = top.openIdx
				} else {
					if err := pushFrame(parseFrame{kind: frameDo, phase: phaseBody, openIdx: i}); err != nil {
						return nil, err
					}
				}
			case "function":
				if err := pushFrame(parseFrame{kind: frameFunction, phase: phaseHeader, openIdx: i}); err != nil {
					return nil, err
				}
			case "repeat":
				if err := pushFrame(parseFrame{kind: frameRepeat, phase: phaseBody, openIdx: i}); err != nil {
					return nil, err
				}
			case "until":
				if len(stack) == 0 || stack[len(stack)-1].kind != frameRepeat || stack[len(stack)-1].phase != phaseBody {
					return nil, ErrSyntax
				}
				top := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				info.matchIdx[top.openIdx] = i
				info.ownerIdx[i] = top.openIdx
				if tok.line > tokens[top.openIdx].line {
					info.isMultiline[top.openIdx] = true
				}
			case "end":
				if len(stack) == 0 {
					return nil, ErrSyntax
				}
				top := stack[len(stack)-1]
				validClose := false
				switch top.kind {
				case frameIf:
					validClose = top.phase == phaseBody || top.phase == phaseElse
				case frameFor, frameWhile, frameDo, frameFunction:
					validClose = top.phase == phaseBody
				}
				if !validClose {
					return nil, ErrSyntax
				}
				stack = stack[:len(stack)-1]
				info.matchIdx[top.openIdx] = i
				info.ownerIdx[i] = top.openIdx
				if tok.line > tokens[top.openIdx].line {
					info.isMultiline[top.openIdx] = true
				}
			}

		case tokOp:
			switch tok.raw {
			case "::":
				info.isOpenLabel[i] = true
				inLabel = true
				labelSawIdent = false
			case "{":
				if err := pushFrame(parseFrame{kind: frameBrace, phase: phaseBody, openIdx: i}); err != nil {
					return nil, err
				}
			case "}":
				if len(stack) == 0 || stack[len(stack)-1].kind != frameBrace {
					return nil, ErrSyntax
				}
				top := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				info.matchIdx[top.openIdx] = i
				info.ownerIdx[i] = top.openIdx
				if i == top.openIdx+1 {
					info.isEmptyBrace[top.openIdx] = true
					info.isMultiline[top.openIdx] = false
				} else if tok.line > tokens[top.openIdx].line {
					info.isMultiline[top.openIdx] = true
				}
			case "(":
				isParams := false
				if len(stack) > 0 && stack[len(stack)-1].kind == frameFunction && stack[len(stack)-1].phase == phaseHeader {
					stack[len(stack)-1].phase = phaseParams
					isParams = true
				}
				if err := pushFrame(parseFrame{kind: frameParen, phase: phaseBody, openIdx: i, isFuncParams: isParams}); err != nil {
					return nil, err
				}
			case ")":
				if len(stack) == 0 || stack[len(stack)-1].kind != frameParen {
					return nil, ErrSyntax
				}
				top := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				info.matchIdx[top.openIdx] = i
				info.ownerIdx[i] = top.openIdx
				if tok.line > tokens[top.openIdx].line {
					info.isMultiline[top.openIdx] = true
				}
				if top.isFuncParams {
					if len(stack) == 0 || stack[len(stack)-1].kind != frameFunction || stack[len(stack)-1].phase != phaseParams {
						return nil, ErrSyntax
					}
					stack[len(stack)-1].phase = phaseBody
					info.funcOwnerIdx[i] = stack[len(stack)-1].openIdx
				}
			case "[":
				if err := pushFrame(parseFrame{kind: frameBracket, phase: phaseBody, openIdx: i}); err != nil {
					return nil, err
				}
			case "]":
				if len(stack) == 0 || stack[len(stack)-1].kind != frameBracket {
					return nil, ErrSyntax
				}
				top := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				info.matchIdx[top.openIdx] = i
				info.ownerIdx[i] = top.openIdx
				if tok.line > tokens[top.openIdx].line {
					info.isMultiline[top.openIdx] = true
				}
			}
		}

		prevCode = tok
	}

	if inLabel || len(stack) != 0 {
		return nil, ErrSyntax
	}

	return info, nil
}

func canEndExpression(tok *token) bool {
	if tok == nil {
		return false
	}
	switch tok.kind {
	case tokIdent, tokNumber, tokString, tokLongString:
		return true
	case tokKeyword:
		return tok.raw == "true" || tok.raw == "false" || tok.raw == "nil"
	case tokOp:
		return tok.raw == ")" || tok.raw == "]" || tok.raw == "}" || tok.raw == "..."
	}
	return false
}

func emitFormatted(tokens []token, info *structureInfo, startIndent, indentUnit string) string {
	var out strings.Builder

	indent := 0
	atLineStart := true
	wroteAny := false
	forceNewline := false
	justOpenedBlock := false
	inContinuation := false

	// Track active header/cond frames so multi-line if/for/while conditions get
	// continuation indentation.
	var headerDepth int

	var prevOnLine *token
	var prevCodeOnLine *token
	var prevCodeIdx = -1
	var prevCodeGlobal *token
	var prevCodeGlobalIdx = -1

	writeIndent := func(level int) {
		out.WriteString(startIndent)
		for k := 0; k < level; k++ {
			out.WriteString(indentUnit)
		}
	}

	startNewLine := func(blankLine bool, level int) {
		if !wroteAny {
			writeIndent(level)
			atLineStart = false
			return
		}
		if blankLine {
			out.WriteString("\n\n")
		} else {
			out.WriteByte('\n')
		}
		writeIndent(level)
		atLineStart = false
		prevOnLine = nil
		prevCodeOnLine = nil
		prevCodeIdx = -1
	}

	for i := range tokens {
		tok := &tokens[i]

		// Determine if this token closes a multiline construct BEFORE deciding line breaks.
		isClosingMultiline := false
		isMidBlock := false
		isClosingDelim := false

		switch {
		case tok.kind == tokKeyword && (tok.raw == "end" || tok.raw == "until"):
			owner := info.ownerIdx[i]
			if owner >= 0 && info.isMultiline[owner] {
				isClosingMultiline = true
			}
		case tok.kind == tokKeyword && (tok.raw == "elseif" || tok.raw == "else"):
			owner := info.ownerIdx[i]
			if owner >= 0 && info.isMultiline[owner] {
				isMidBlock = true
			}
		case tok.kind == tokOp && tok.raw == "}":
			owner := info.ownerIdx[i]
			if owner >= 0 && info.isMultiline[owner] {
				isClosingMultiline = true
			}
		case tok.kind == tokOp && (tok.raw == ")" || tok.raw == "]"):
			owner := info.ownerIdx[i]
			if owner >= 0 && info.hasDirectNewline[owner] {
				isClosingDelim = true
			}
		}

		// Handle comments first.
		if tok.kind == tokComment || tok.kind == tokLongComment {
			isInline := wroteAny && !atLineStart && tok.newlinesBefore == 0
			if isInline {
				// Inline trailing comment or inline block comment stays on the current line.
				if prevOnLine != nil {
					needSpace := true
					if tok.kind == tokLongComment && prevOnLine.kind == tokOp && (prevOnLine.raw == "(" || prevOnLine.raw == "[") {
						needSpace = false
					}
					if needSpace {
						out.WriteByte(' ')
					}
				}
				out.WriteString(tok.raw)
				prevOnLine = tok
				if tok.kind == tokComment {
					// A line comment always ends the current line.
					forceNewline = true
				}
			} else {
				blank := wroteAny && tok.newlinesBefore >= 2 && !justOpenedBlock
				effIndent := indent
				if inContinuation {
					effIndent++
				}
				startNewLine(blank, effIndent)
				out.WriteString(tok.raw)
				wroteAny = true
				prevOnLine = tok
				forceNewline = tok.kind == tokComment || tok.endLine > tok.line
				justOpenedBlock = false
			}
			continue
		}

		// Adjust indentation for dedenting tokens (end, until, elseif, else, multiline }, multiline )/]).
		if isClosingMultiline || isMidBlock {
			if indent > 0 {
				indent--
			}
			inContinuation = false
		} else if isClosingDelim {
			if indent > 0 {
				indent--
			}
			if tok.newlinesBefore > 0 {
				inContinuation = false
			}
		}

		// Decide whether to start a new line before emitting tok.
		wantNewline := false
		wantBlank := false

		if !wroteAny {
			wantNewline = true
		} else if isClosingMultiline || isMidBlock {
			wantNewline = true
			wantBlank = false
		} else if forceNewline {
			wantNewline = true
			wantBlank = tok.newlinesBefore >= 2 && !justOpenedBlock
		} else if tok.newlinesBefore > 0 {
			wantNewline = true
			wantBlank = tok.newlinesBefore >= 2 && !justOpenedBlock && !isClosingDelim
		}

		if wantNewline {
			// Compute continuation indentation for wrapped expressions/headers.
			if wroteAny && !isClosingMultiline && !isMidBlock && !isClosingDelim && !justOpenedBlock {
				inContinuation = isContinuationBreak(prevCodeGlobal, prevCodeGlobalIdx, tok, i, info, headerDepth)
			} else {
				inContinuation = false
			}
			effIndent := indent
			if inContinuation {
				effIndent++
			}
			startNewLine(wantBlank, effIndent)
			forceNewline = false
			justOpenedBlock = false
		} else if prevOnLine != nil {
			if needsSpace(prevOnLine, prevCodeOnLine, prevCodeIdx, tok, i, info) {
				out.WriteByte(' ')
			}
		}

		// Emit token text verbatim.
		out.WriteString(tok.raw)
		wroteAny = true
		prevOnLine = tok
		prevCodeOnLine = tok
		prevCodeIdx = i
		prevCodeGlobal = tok
		prevCodeGlobalIdx = i

		// Update indentation and header state AFTER emitting tok.
		switch tok.kind {
		case tokKeyword:
			switch tok.raw {
			case "if", "for", "while":
				headerDepth++
			case "elseif":
				headerDepth++
			case "then":
				if headerDepth > 0 {
					headerDepth--
				}
				inContinuation = false
				owner := info.ownerIdx[i]
				if owner >= 0 && info.isMultiline[owner] {
					indent++
					forceNewline = true
					justOpenedBlock = true
				}
			case "do":
				owner := info.ownerIdx[i]
				if owner >= 0 {
					// 'do' closing a 'for' or 'while' header.
					if headerDepth > 0 {
						headerDepth--
					}
					inContinuation = false
					if info.isMultiline[owner] {
						indent++
						forceNewline = true
						justOpenedBlock = true
					}
				} else if info.isMultiline[i] {
					// Standalone 'do ... end' block.
					indent++
					forceNewline = true
					justOpenedBlock = true
				}
			case "else":
				owner := info.ownerIdx[i]
				if owner >= 0 && info.isMultiline[owner] {
					indent++
					forceNewline = true
					justOpenedBlock = true
				}
			case "repeat":
				if info.isMultiline[i] {
					indent++
					forceNewline = true
					justOpenedBlock = true
				}
			}

		case tokOp:
			switch tok.raw {
			case "{":
				if info.isMultiline[i] {
					indent++
					forceNewline = true
					justOpenedBlock = true
				}
			case "(", "[":
				if info.hasDirectNewline[i] {
					indent++
				}
			case ")":
				if funcOwner := info.funcOwnerIdx[i]; funcOwner >= 0 && info.isMultiline[funcOwner] {
					indent++
					forceNewline = true
					justOpenedBlock = true
				}
			}
		}
	}

	return out.String()
}

func isContinuationBreak(prev *token, prevIdx int, curr *token, currIdx int, info *structureInfo, headerDepth int) bool {
	if prev == nil {
		return false
	}
	// Never treat the closing keyword of a header ('then', 'do') as continuation.
	if curr.kind == tokKeyword && (curr.raw == "then" || curr.raw == "do") {
		return false
	}
	if headerDepth > 0 {
		return true
	}
	if isLineEndingContinuation(prev, prevIdx, info) {
		return true
	}
	if isLineStartingContinuation(curr, currIdx, info) {
		return true
	}
	return false
}

func isLineEndingContinuation(tok *token, idx int, info *structureInfo) bool {
	if tok.kind == tokKeyword {
		switch tok.raw {
		case "and", "or", "not":
			return true
		}
		return false
	}
	if tok.kind == tokOp {
		switch tok.raw {
		case "+", "-", "*", "/", "//", "%", "^", "..",
			"==", "~=", "<", "<=", ">", ">=", "=",
			"&", "|", "~", "<<", ">>", ".", ":":
			return true
		}
	}
	return false
}

func isLineStartingContinuation(tok *token, idx int, info *structureInfo) bool {
	if tok.kind == tokKeyword {
		return tok.raw == "and" || tok.raw == "or"
	}
	if tok.kind == tokOp {
		if info.isUnary[idx] {
			return false
		}
		switch tok.raw {
		case "+", "-", "*", "/", "//", "%", "^", "..",
			"==", "~=", "<", "<=", ">", ">=", "=",
			"&", "|", "~", "<<", ">>", ".", ":":
			return true
		}
	}
	return false
}

func needsSpace(prevAny, prevCode *token, prevCodeIdx int, curr *token, currIdx int, info *structureInfo) bool {
	// After an inline block comment --[[...]], insert a space unless followed
	// by closing/separating punctuation.
	if prevAny.kind == tokLongComment {
		if curr.kind == tokOp && (curr.raw == "," || curr.raw == ";" || curr.raw == ")" || curr.raw == "]") {
			return false
		}
		return true
	}

	prev := prevAny

	// Token-merging guards: never glue two tokens that would re-lex differently.
	if prev.kind == tokOp && prev.raw == "-" && curr.kind == tokOp && curr.raw == "-" {
		return true
	}
	if prev.kind == tokOp && prev.raw == "~" && curr.kind == tokOp && (curr.raw == "=" || curr.raw == "==") {
		return true
	}
	if prev.kind == tokOp && prev.raw == "[" && (curr.kind == tokLongString || (curr.kind == tokOp && (curr.raw == "[" || curr.raw == "=" || curr.raw == "=="))) {
		return true
	}
	if prev.kind == tokLongString && curr.kind == tokOp && curr.raw == "]" {
		return true
	}
	if prev.kind == tokNumber && curr.kind == tokOp && (curr.raw == "." || curr.raw == ".." || curr.raw == "...") {
		return true
	}
	if prev.kind == tokOp && (prev.raw == "." || prev.raw == "..") && (curr.kind == tokNumber || (curr.kind == tokOp && (curr.raw == "." || curr.raw == ".." || curr.raw == "..."))) {
		return true
	}
	if prev.kind == tokOp && (prev.raw == ":" || prev.raw == "::") && curr.kind == tokOp && (curr.raw == ":" || curr.raw == "::") {
		return true
	}

	// Empty table constructor: {}
	if prev.kind == tokOp && prev.raw == "{" && curr.kind == tokOp && curr.raw == "}" {
		return false
	}

	// Tight after opening/prefix punctuation and unary operators.
	if prev.kind == tokOp {
		switch prev.raw {
		case "(", "[", ".", ":":
			return false
		case "::":
			if prevCodeIdx >= 0 && info.isOpenLabel[prevCodeIdx] {
				return false
			}
		case "#", "-", "~":
			if prevCodeIdx >= 0 && info.isUnary[prevCodeIdx] {
				return false
			}
		}
	}

	// Tight before closing/postfix punctuation.
	if curr.kind == tokOp {
		switch curr.raw {
		case ",", ";", ")", "]", ".", ":":
			return false
		case "::":
			if info.isCloseLabel[currIdx] {
				return false
			}
		case "(":
			if prevCode != nil {
				if prevCode.kind == tokIdent || (prevCode.kind == tokKeyword && prevCode.raw == "function") {
					return false
				}
				if prevCode.kind == tokOp && (prevCode.raw == ")" || prevCode.raw == "]" || prevCode.raw == "}") {
					return false
				}
			}
			return true
		case "[":
			if prevCode != nil {
				if prevCode.kind == tokIdent {
					return false
				}
				if prevCode.kind == tokOp && (prevCode.raw == ")" || prevCode.raw == "]" || prevCode.raw == "}") {
					return false
				}
			}
			return true
		}
	}

	return true
}
