package lexer

import (
	"fmt"
	"strings"

	compilerdiagnostics "sec/internal/diagnostics"
)

const (
	// MLIR is the contextual `mlir` that introduces a function body. The same
	// spelling is an ordinary IDENT everywhere else.
	MLIR TokenType = "MLIR"
	// MLIR_BODY is the uninterpreted text between the braces of an MLIR body.
	MLIR_BODY TokenType = "MLIR_BODY"
)

// contextualMLIR is the spelling that may introduce an MLIR function body.
const contextualMLIR = "mlir"

// callableHeaderPhase says how much of a callable signature the lexer has seen.
type callableHeaderPhase uint8

const (
	noCallableHeader callableHeaderPhase = iota
	callableParameters
	callableResult
)

// callableHeader follows one callable signature from `fn` to its body, which is
// the only place where `mlir {` introduces an MLIR body. It holds no pointers,
// so a lexer snapshot copies it.
type callableHeader struct {
	phase callableHeaderPhase
	// named separates a function declaration from a lambda or function type.
	named bool
	// depth counts open delimiters, and bit n of callable says that the
	// delimiter at depth n opened the parameters of a function type.
	depth    int
	callable uint64
	previous TokenType
	// needsType says that the previous token was the end of parameters, after
	// which a result type must follow.
	needsType bool
	lastLine  int
	// marked is set after the contextual marker, and open after its brace.
	marked bool
	open   Token
}

// follow advances the header over one token.
//
// Rules:
//   - rules/foundations/grammar.md — § 32
//   - rules/foundations/lexical_structure.md — § 17
func (h *callableHeader) follow(token Token) {
	if token.Type == COMMENT {
		return
	}
	previous, neededType := h.previous, h.needsType
	h.previous, h.needsType, h.lastLine = token.Type, false, token.EndLine
	if h.marked {
		*h = callableHeader{previous: token.Type}
		if token.Type == LBRACE {
			h.open = token
		}
		return
	}
	switch {
	case previous == FN && token.Type == IDENT:
		// Only a declaration names its callable, so this also ends the header
		// of a preceding signature without a body.
		*h = callableHeader{phase: callableParameters, named: true, previous: token.Type}
		return
	case h.phase == noCallableHeader:
		if previous == FN && token.Type == LPAREN {
			*h = callableHeader{phase: callableParameters, depth: 1, callable: 1, previous: token.Type}
		}
		return
	}
	switch token.Type {
	case LPAREN, LBRACKET:
		if h.depth >= 64 {
			*h = callableHeader{previous: token.Type}
			return
		}
		bit := uint64(1) << h.depth
		h.callable &^= bit
		if token.Type == LPAREN && (previous == FN || neededType || h.phase == callableParameters && h.depth == 0) {
			h.callable |= bit
		}
		h.depth++
	case RPAREN, RBRACKET:
		if h.depth == 0 {
			*h = callableHeader{previous: token.Type}
			return
		}
		h.depth--
		if token.Type == RPAREN && h.callable&(1<<h.depth) != 0 {
			h.needsType = true
			if h.depth == 0 {
				h.phase = callableResult
			}
		}
	case LBRACE, RBRACE, SEMICOLON, COMMA, ASSIGN, DECLARE, MOVE_ASSIGN, MOVE_DECLARE, ARROW, LET, RETURN, EOF:
		if h.depth == 0 || token.Type == EOF {
			*h = callableHeader{previous: token.Type}
		}
	}
}

// admitsBody reports whether a complete result type or execution clause ends
// directly before the next token, so that `mlir` there cannot be a type name.
//
// Rules:
//   - rules/foundations/grammar.md — §§ 32(5), 32(6)
//   - rules/memory/unsafe.md — § 56.2(2)
func (h *callableHeader) admitsBody(line int) bool {
	if h.phase != callableResult || h.depth != 0 || h.needsType || !h.named && line != h.lastLine {
		return false
	}
	switch h.previous {
	case IDENT, VOID, SELF, NULL, RPAREN, RBRACKET, QUESTION, GT, INT, FLOAT, STRING, CHAR:
		return true
	}
	return false
}

// braceFollows reports whether the next token after whitespace and comments is
// an opening brace. It consumes nothing.
//
// Rules: rules/foundations/lexical_structure.md — § 17
func (l *Lexer) braceFollows() bool {
	for i := l.pos; i < len(l.input); i++ {
		switch ch := l.input[i]; {
		case ch == ' ' || ch == '\t' || isPhysicalLineEnding(ch):
		case ch == '/' && i+1 < len(l.input) && l.input[i+1] == '/':
			for i < len(l.input) && !isPhysicalLineEnding(l.input[i]) {
				i++
			}
		case ch == '/' && i+1 < len(l.input) && l.input[i+1] == '*':
			i += 2
			for i+1 < len(l.input) && (l.input[i] != '*' || l.input[i+1] != '/') {
				i++
			}
			i++
		default:
			return ch == '{'
		}
	}
	return false
}

// readMLIRBody reads the text up to the brace that closes an MLIR body. Braces
// in MLIR strings and `//` comments do not count. The text is never tokenized
// as Sec. A body without a closing brace ends before the first following line
// that starts a Sec declaration, or at the end of the file.
//
// Rules:
//   - rules/foundations/lexical_structure.md — § 17
//   - rules/compiler/parser_recovery.md — § 85
func (l *Lexer) readMLIRBody(open Token) (Token, bool) {
	start, line, column := l.pos, l.line, l.column
	recovery := l.Snapshot()
	canRecover := false
	depth := 0
	lineStart := false
	content := l.Snapshot()
	for !l.atEnd() {
		if lineStart && !canRecover && startsSecDeclaration(l.input[l.pos:]) {
			// The text ends after its last visible character.
			recovery, canRecover = content, true
		}
		ch := l.peek()
		lineStart = isPhysicalLineEnding(ch) || lineStart && (ch == ' ' || ch == '\t')
		switch {
		case ch == '"':
			l.skipMLIRString()
		case ch == '/' && l.peekNext() == '/':
			for !l.atEnd() && !isPhysicalLineEnding(l.peek()) {
				l.advance()
			}
		case ch == '}' && depth == 0:
			return l.mlirText(start, line, column)
		default:
			if ch == '{' {
				depth++
			} else if ch == '}' {
				depth--
			}
			l.advance()
		}
		if ch != ' ' && ch != '\t' && !isPhysicalLineEnding(ch) {
			content = l.Snapshot()
		}
	}
	if canRecover {
		l.Restore(recovery)
	}
	l.diagnostics = append(l.diagnostics, Diagnostic{
		ID:      compilerdiagnostics.LexerUnterminatedMLIRBody,
		Message: fmt.Sprintf("unterminated MLIR function body starting at %d:%d", open.Line, open.Column),
		Primary: open,
	})
	return l.mlirText(start, line, column)
}

// mlirText returns the token for the text from start to the current position,
// or false when that text is empty.
//
// Rules: rules/foundations/lexical_structure.md — § 17
func (l *Lexer) mlirText(start, line, column int) (Token, bool) {
	if l.pos == start {
		return Token{}, false
	}
	return l.token(MLIR_BODY, string(l.input[start:l.pos]), line, column), true
}

// skipMLIRString skips one MLIR string literal. It ends at its closing quote or,
// when that is missing, at the end of its line.
//
// Rules: rules/foundations/lexical_structure.md — § 17
func (l *Lexer) skipMLIRString() {
	l.advance()
	for !l.atEnd() && !isPhysicalLineEnding(l.peek()) {
		switch l.advance() {
		case '"':
			return
		case '\\':
			if !l.atEnd() && !isPhysicalLineEnding(l.peek()) {
				l.advance()
			}
		}
	}
}

// startsSecDeclaration recognizes the first words of a Sec declaration at the
// start of a line. It is asked only to recover from an unterminated MLIR body.
//
// Rules: rules/compiler/parser_recovery.md — § 85
func startsSecDeclaration(input []rune) bool {
	end := 0
	for end < len(input) && end < 16 && isLetter(input[end]) {
		end++
	}
	gap := end
	for gap < len(input) && (input[gap] == ' ' || input[gap] == '\t') {
		gap++
	}
	if gap == end || gap == len(input) {
		return false
	}
	next := input[gap]
	switch strings.ToLower(string(input[:end])) {
	case "fn", "unsafe", "static", "struct", "type", "enum", "union", "interface", "impl", "let", "unit", "property", "mut":
		return isLetter(next)
	case "extern", "test", "import":
		return isLetter(next) || next == '"'
	}
	return false
}
