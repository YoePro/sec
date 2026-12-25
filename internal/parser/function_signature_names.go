package parser

import (
	"sec/internal/ast"
	"sec/internal/lexer"
)

// functionDisplayName is the declared name a signature diagnostic uses.
// Rules: rules/declarations/functions.md — § 44.
func functionDisplayName(fn *ast.FunctionDeclaration) string {
	if fn == nil || fn.Name == nil || fn.Name.Value == "" {
		return "declaration"
	}
	return fn.Name.Value
}

// nextParameterIsVariadic reports whether the parameter that starts at the
// peeked token is another `name: ...T`, without consuming input.
// Rules: rules/declarations/functions.md — §§ 28, 44.
func (p *Parser) nextParameterIsVariadic() bool {
	state := p.l.Snapshot()
	defer p.l.Restore(state)
	return p.peekToken.Type == lexer.IDENT && p.l.NextToken().Type == lexer.COLON && p.l.NextToken().Type == lexer.SPREAD
}
