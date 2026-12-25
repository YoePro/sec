package parser

import (
	"sec/internal/ast"
	"sec/internal/lexer"
)

// recoverDeclarationMember leaves a sibling requirement/accessor and the owning
// closing brace to their parser. Delimiters opened by the invalid member belong
// to this scan, so their closing braces cannot close the declaration instead.
// Rules: rules/compiler/parser_recovery.md §§7,14,20,42–44.
func (p *Parser) recoverDeclarationMember(start lexer.Token, accessor bool) RecoveryEvent {
	delimiters := newDelimiterStack()
	for _, token := range p.sourceTokens {
		if token.ByteStart >= start.ByteStart && token.ByteStart <= p.curToken.ByteStart {
			delimiters.consume(token.Type)
		}
	}
	for p.peekToken.Type != lexer.EOF {
		next := p.peekToken
		// A declaration keyword inside the invalid member's own line, such as
		// the struct of a nested type, still belongs to that member.
		sibling := p.isInterfaceMemberStart(next) || next.Type == lexer.AT || next.Type == lexer.UNSAFE ||
			p.isImplMemberStart(next) && startsLaterSourceLine(p.curToken, next)
		if accessor {
			sibling = next.Type == lexer.GET || next.Type == lexer.TRY || next.Type == lexer.AT || next.Type == lexer.IDENT && next.Lexeme == contextualSet
		}
		if delimiters.empty() && (next.Type == lexer.RBRACE || sibling) {
			break
		}
		if !delimiters.consume(next.Type) {
			break
		}
		p.nextToken()
	}
	end, consumed := start, 0
	for _, token := range p.sourceTokens {
		if token.ByteStart >= start.ByteStart && token.ByteStart <= p.curToken.ByteStart && token.Type != lexer.EOF {
			end = token
			consumed++
		}
	}
	return p.recordSkippedRecovery(start, end, consumed, RecoveryProbable)
}

// recoverPropertyAccessor retains a failed accessor separately from usable
// getters and setters; no executable accessor is synthesized by recovery.
// Rules: rules/compiler/parser_recovery.md §§14,43–44.
func (p *Parser) recoverPropertyAccessor(property *ast.PropertyDeclaration, start lexer.Token, diagnosticStart int) {
	recovery := p.recoverDeclarationMember(start, true)
	property.InvalidAccessors = append(property.InvalidAccessors, p.invalidMember(start, diagnosticStart, recovery, "invalid property accessor"))
}
