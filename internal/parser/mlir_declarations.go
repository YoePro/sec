package parser

import (
	"sec/internal/ast"
	compilerdiagnostics "sec/internal/diagnostics"
	"sec/internal/lexer"
)

// parseMLIRFunctionBody consumes `mlir { ... }` after a complete signature. The
// lexer frames the text, so no MLIR is read as Sec. A missing closing brace is
// already reported and leaves Close empty.
//
// Rules:
//   - rules/foundations/grammar.md — § 32(6)
//   - rules/compiler/parser_recovery.md — § 85
func (p *Parser) parseMLIRFunctionBody() *ast.MLIRFunctionBody {
	p.nextToken()
	body := &ast.MLIRFunctionBody{Marker: p.curToken}
	p.skipPeekComments()
	p.nextToken()
	body.Open = p.curToken
	if p.peekToken.Type == lexer.MLIR_BODY {
		p.nextToken()
		body.Text = p.curToken
	}
	if p.peekToken.Type == lexer.RBRACE {
		p.nextToken()
		body.Close = p.curToken
	}
	return body
}

// rejectMLIRFunctionBody reports and consumes an MLIR body on a callable that
// cannot have one. The message ends with the line and column.
//
// Rules:
//   - rules/foundations/grammar.md — § 32(6)
//   - rules/memory/unsafe.md — § 56.2(2)
func (p *Parser) rejectMLIRFunctionBody(message string, arguments ...any) bool {
	if p.peekToken.Type != lexer.MLIR {
		return false
	}
	p.reportMLIRBodyPlacement(message, append(arguments, p.peekToken.Line, p.peekToken.Column)...)
	p.parseMLIRFunctionBody()
	return true
}

// reportMLIRBodyPlacement reports the MLIR marker that comes next.
//
// Rules: rules/foundations/grammar.md — §§ 32(6), 36(3)
func (p *Parser) reportMLIRBodyPlacement(message string, arguments ...any) {
	marker := p.peekToken
	p.addDiagnostic(compilerdiagnostics.ParserMLIRBodyPlacement, marker, nil, &marker, message, arguments...)
}

// parseMLIRImportStatement parses `mlir import "dialect"`, which depends on a
// dialect and binds no Sec name.
// Recovery audit: A missing dialect string is reported by expectPeek, and the
// enclosing top-level owner retains the source as an invalid declaration.
//
// Rules:
//   - rules/foundations/grammar.md — § 9(5)
//   - rules/projects/modules.md — § 28
//   - rules/compiler/parser_recovery.md — §§ 7, 11, 14
func (p *Parser) parseMLIRImportStatement() ast.Statement {
	if p.recoveryContext != RecoveryContextTopLevel {
		p.addError("mlir import belongs at module scope at %d:%d", p.curToken.Line, p.curToken.Column)
	}
	defer p.withRecoveryContext(RecoveryContextImport)()
	statement := &ast.MLIRImportStatement{Token: p.curToken}
	p.nextToken()
	statement.ImportToken = p.curToken
	if !p.expectPeek(lexer.STRING) {
		return nil
	}
	statement.PathToken = p.curToken
	statement.Dialect = trimStringQuotes(p.curToken.Lexeme)
	if statement.Dialect == "" {
		p.addError("mlir import needs the name of a dialect at %d:%d", p.curToken.Line, p.curToken.Column)
	}
	return statement
}
