package parser

import (
	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// nextStartsIndependentStatement recognizes a reliable following statement,
// excluding tokens which also begin ordinary expression operands. Top-level
// declaration boundaries use the existing enclosing-declaration rule.
// Rules: rules/compiler/parser_recovery.md §§7.2,21,63; rules/foundations/grammar.md — Expressions.
func (p *Parser) nextStartsIndependentStatement(anchor lexer.Token) bool {
	return p.peekStartsEnclosingDeclaration(anchor) ||
		startsLaterSourceLine(anchor, p.peekToken) && p.isStatementStart(p.peekToken.Type) && !p.isExpressionStart(p.peekToken.Type)
}

// retainFailedExpression turns an internal failure sentinel into the public
// invalid-expression contract. It preserves the primary diagnostic, consumed
// real source and an explicit recovery event without consuming lookahead or
// inventing a replacement operand. Speculative callers still roll back their
// parser state and diagnostics before committing another grammar alternative.
// Rules: rules/compiler/parser_recovery.md §§7,11,14.4,14.7,17,63.
func (p *Parser) retainFailedExpression(start lexer.Token, diagnosticStart int) *ast.InvalidExpression {
	id, message := diagnostics.ParserInvalidExpression, "invalid expression"
	if diagnosticStart < len(p.diagnostics) {
		id, message = p.diagnostics[diagnosticStart].ID, p.diagnostics[diagnosticStart].Message
	} else {
		p.addDiagnostic(id, start, nil, nil, "%s", message)
	}
	end, consumed := start, 0
	for _, token := range p.sourceTokens {
		if token.ByteStart >= start.ByteStart && token.ByteStart <= p.curToken.ByteStart && token.Type != lexer.EOF {
			end = token
			consumed++
		}
	}
	recovery := p.recordSkippedRecovery(start, end, consumed, RecoveryProbable)
	// A specialized child may already have ended its recovery episode. Keep
	// the enclosing invalid expression tied to its selected primary anyway.
	if len(p.diagnostics) > 0 {
		index := min(diagnosticStart, len(p.diagnostics)-1)
		diagnostic := p.diagnostics[index]
		event := &p.recovery[len(p.recovery)-1]
		event.DiagnosticID, event.Context, event.Episode = diagnostic.ID, diagnostic.Context, diagnostic.Episode
		event.diagnosticIndex = index
	}
	invalid := p.invalidExpression(start, message, id)
	invalid.Recovery.Start = start
	invalid.Recovery.End = end
	invalid.Recovery.Skipped = recovery.Skipped
	invalid.Recovery.Reported = true
	return invalid
}

// recoverLiteralItem skips only an invalid item's remainder, preserving the
// next list separator, owned closer, sibling field and enclosing statement.
// Rules: rules/compiler/parser_recovery.md §§7.2,20,32,37.2,63.
func (p *Parser) recoverLiteralItem(open lexer.Token, closer lexer.TokenType) {
	delimiters := newDelimiterStack()
	scan := p.beginRecoveryScan(false)
	for p.peekToken.Type != lexer.EOF {
		if delimiters.empty() && (p.peekToken.Type == lexer.COMMA || p.peekToken.Type == closer || p.nextStartsIndependentStatement(open) ||
			p.peekToken.Type == lexer.IDENT && p.tokenAfterPeek() == lexer.COLON) {
			break
		}
		if !delimiters.consume(p.peekToken.Type) {
			break
		}
		scan.advance()
	}
	scan.finish()
}
