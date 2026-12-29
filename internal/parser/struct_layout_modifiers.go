package parser

import (
	"sec/internal/ast"
	"sec/internal/lexer"
)

// parseStructLayoutModifiers parses the type-level modifiers between `struct`
// and `{`. Every identifier in that position is a modifier occurrence; Sema
// validates the name, attachment and argument. A name without `(` is a parse
// error and is kept argument-less so later modifiers and the body survive.
//
// Rules:
//   - rules/foundations/grammar.md — "Struct type declaration", § 19(1)
//   - rules/declarations/struct.md — § 15A(1)
func (p *Parser) parseStructLayoutModifiers() []*ast.LayoutModifier {
	var modifiers []*ast.LayoutModifier
	for p.peekToken.Type == lexer.IDENT {
		p.nextToken()
		modifiers = append(modifiers, p.parseLayoutModifier())
	}
	return modifiers
}

// parseStructFieldLayoutModifiers parses `minAlign(N)` / `byteOffset(N)`
// after a field type (and contract), before an optional tag. An identifier
// followed by `(` is a modifier across ordinary whitespace; a following
// `name:` field remains a distinct recovery boundary.
//
// Rules:
//   - rules/foundations/grammar.md — StructField, § 19(1)
//   - rules/declarations/struct.md — § 15A(1)
func (p *Parser) parseStructFieldLayoutModifiers() []*ast.LayoutModifier {
	var modifiers []*ast.LayoutModifier
	for p.peekToken.Type == lexer.IDENT && p.peekFollowedBy(lexer.LPAREN) {
		p.nextToken()
		modifiers = append(modifiers, p.parseLayoutModifier())
	}
	return modifiers
}

// parseBitfieldWidth parses the C bitfield width `bit[N]` after a field type.
// `bit` is contextual: only a following `[` makes it a declarator, so a field
// named bit stays a field. An empty `[]` keeps a nil width for Sema.
// Rules: rules/platform/ffi.md — § 20; rules/foundations/grammar.md — § 35(5).
func (p *Parser) parseBitfieldWidth() *ast.BitfieldWidth {
	if p.peekToken.Type != lexer.IDENT || p.peekToken.Lexeme != contextualBit || !p.peekFollowedBy(lexer.LBRACKET) {
		return nil
	}
	p.nextToken()
	width := &ast.BitfieldWidth{Token: p.curToken}
	p.nextToken()
	if p.peekToken.Type != lexer.RBRACKET {
		p.nextToken()
		width.Width = p.parseExpression(LOWEST)
	}
	width.EndToken = p.curToken
	if p.expectPeek(lexer.RBRACKET) {
		width.EndToken = p.curToken
	}
	return width
}

// peekFollowedBy reports whether the token after the peek token has type t,
// without consuming input.
// Rules: rules/foundations/grammar.md §19(1); rules/declarations/struct.md §15A(1).
func (p *Parser) peekFollowedBy(t lexer.TokenType) bool {
	state := p.l.Snapshot()
	defer p.l.Restore(state)
	return p.l.NextToken().Type == t
}

// parseLayoutModifier parses `name(Expression)` with curToken on the name.
// An empty `()` keeps a nil argument for Sema's invalid-argument diagnostic.
// Rules: rules/foundations/grammar.md — § 19(1); rules/declarations/struct.md — § 15A.
func (p *Parser) parseLayoutModifier() *ast.LayoutModifier {
	modifier := &ast.LayoutModifier{Token: p.curToken, Name: p.curToken.Lexeme, EndToken: p.curToken}
	if p.peekToken.Type != lexer.LPAREN {
		p.addError("expected '(' after struct layout modifier %q at %d:%d", modifier.Name, modifier.Token.Line, modifier.Token.Column)
		return modifier
	}
	p.nextToken()
	if p.peekToken.Type == lexer.RPAREN {
		p.nextToken()
		modifier.EndToken = p.curToken
		return modifier
	}
	p.nextToken()
	modifier.Argument = p.parseExpression(LOWEST)
	modifier.EndToken = p.curToken
	if p.expectPeek(lexer.RPAREN) {
		modifier.EndToken = p.curToken
	}
	return modifier
}

// layoutModifierAttributeHint points `@pack`, `@minAlign` and `@byteOffset`
// at the inline MD-019 spelling; the closed `@` attribute set is unchanged.
//
// Rules:
//   - rules/foundations/grammar.md — § 19(1)
//   - rules/foundations/attributes.md — § 1(4)
func layoutModifierAttributeHint(name string) string {
	switch name {
	case "pack":
		return "; struct packing is the inline modifier `struct pack(N) {`, not an attribute"
	case "minAlign":
		return "; minimum alignment is the inline modifier `minAlign(N)` after `struct` or a field type, not an attribute"
	case "byteOffset":
		return "; a field offset is the inline modifier `byteOffset(N)` after the field type, not an attribute"
	}
	return ""
}
