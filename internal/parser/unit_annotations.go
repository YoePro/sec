package parser

import (
	"strings"

	"sec/internal/ast"
	"sec/internal/lexer"
)

// parseUnit scans a whitespace-separated unit annotation without consuming a following
// statement or a foreign delimiter when its closing angle bracket is absent.
// Rules: rules/types/units.md — Structural unit expressions; rules/compiler/parser_recovery.md §§7.2,33,63.
func (p *Parser) parseUnit() (string, *ast.UnitExpression) {
	defer p.withRecoveryContext(RecoveryContextUnit)()
	if p.curToken.Type != lexer.LT {
		p.addError("expected unit to start with '<', got %q", p.curToken.Lexeme)
		return "", nil
	}

	if isUnitScanBoundary(p.peekToken.Type) {
		p.addError("unterminated unit type")
		return "", nil
	}
	p.nextToken()

	// A builder keeps this linear when a speculative scan runs far ahead.
	var spelling strings.Builder
	tokens := []lexer.Token{}

	// A unit expression never contains a block or statement delimiter, so
	// the scan stops there instead of reaching a later `>` (BUG-000032): a
	// speculative unit conversion then falls back to a comparison. A unit
	// expression admits ordinary whitespace; only expression suffixes have a
	// same-line restriction (handled by parseAdjacentUnitAnnotation).
	depth := 0
	for p.curToken.Type != lexer.GT && p.curToken.Type != lexer.EOF && !isUnitScanBoundary(p.curToken.Type) {
		if p.curToken.Type == lexer.LPAREN {
			depth++
		} else if p.curToken.Type == lexer.RPAREN {
			depth--
		}
		spelling.WriteString(p.curToken.Lexeme)
		tokens = append(tokens, p.curToken)
		// A `)` without its `(` closes the list around the type.
		if isUnitScanBoundary(p.peekToken.Type) || p.peekToken.Type == lexer.RPAREN && depth == 0 {
			p.addError("unterminated unit type")
			return "", nil
		}
		p.nextToken()
	}
	unit := spelling.String()

	if p.curToken.Type != lexer.GT {
		p.addError("unterminated unit type")
		return "", nil
	}

	expression, err := parseUnitExpressionTokens(tokens)
	if err != nil {
		p.addError("invalid unit expression %s: %s", unit, err)
		return unit, nil
	}
	expression.Source = unit
	return unit, expression
}

// isUnitScanBoundary reports tokens that end a statement, block, arm or
// list, or are comparison/logical operators, and therefore cannot occur
// inside a unit expression.
// Rules: rules/types/units.md — "Structural unit expressions"; rules/foundations/grammar.md — "Unit conversion expression".
func isUnitScanBoundary(tokenType lexer.TokenType) bool {
	switch tokenType {
	case lexer.IDENT, lexer.INT, lexer.ASTERISK, lexer.SLASH, lexer.BIT_XOR,
		lexer.PLUS, lexer.MINUS, lexer.LPAREN, lexer.RPAREN, lexer.DOT, lexer.GT:
		return false
	default:
		return true
	}
}
