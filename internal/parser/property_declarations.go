package parser

import (
	"fmt"
	"sec/internal/ast"
	compilerdiagnostics "sec/internal/diagnostics"
	"sec/internal/lexer"
)

// Recovery audit: Missing name/colon or an empty accessor set propagates to the impl member
// owner as InvalidMember. After the body opener, malformed accessors are retained in
// InvalidAccessors while independent valid accessors survive.
// Rules: rules/compiler/parser_recovery.md §§7,11,14,25,28,30,38,42–46.
func (p *Parser) parsePropertyDeclaration() *ast.PropertyDeclaration {
	defer p.withRecoveryContext(RecoveryContextProperty)()
	property := &ast.PropertyDeclaration{Token: p.curToken}

	if p.peekToken.Type != lexer.IDENT {
		if !p.nextStartsIndependentStatement(p.curToken) && !p.isImplMemberStart(p.peekToken) {
			p.nextToken()
		}
		if p.curToken.Type == lexer.NEW {
			p.reportNewKeywordName(p.curToken, "a property name")
		} else {
			p.addError("property declaration missing name at %d:%d", p.curToken.Line, p.curToken.Column)
		}
		if p.curToken.Type == lexer.LBRACE {
			p.skipCurrentBlock()
		}
		return nil
	}
	p.nextToken()
	property.Name = &ast.Identifier{Token: p.curToken, Value: p.curToken.Lexeme}

	if p.peekToken.Type != lexer.COLON {
		if !p.nextStartsIndependentStatement(p.curToken) && !p.isImplMemberStart(p.peekToken) {
			p.nextToken()
		}
		p.addError(
			"expected ':' after property name %s at %d:%d",
			property.Name.Value,
			p.curToken.Line,
			p.curToken.Column,
		)
		if p.curToken.Type == lexer.LBRACE {
			p.skipCurrentBlock()
		} else if p.peekToken.Type == lexer.LBRACE {
			p.nextToken()
			p.skipCurrentBlock()
		}
		return nil
	}
	p.nextToken()

	if !isTypeStart(p.peekToken.Type) || p.peekToken.Type == lexer.FN && p.tokenAfterPeek() == lexer.IDENT {
		unexpected := p.peekToken
		p.addDiagnostic(
			compilerdiagnostics.ParserInvalidTypeReference,
			unexpected,
			nil,
			&unexpected,
			"property %s missing type after ':' at %d:%d",
			property.Name.Value,
			unexpected.Line,
			unexpected.Column,
		)
		property.Type = p.invalidTypeReference(unexpected, "")
	} else {
		p.nextToken()
		property.Type = p.parseTypeReference()
	}

	if !p.expectPeek(lexer.LBRACE) {
		return property
	}

	// pending is an attachment set written before the next accessor
	// (MD-030); it annotates exactly that get, set or try set.
	var pending []*ast.Attribute
	attachPending := func(token lexer.Token) []*ast.Attribute {
		accepted := p.acceptAttributes(pending, attributeOnAccessor, token)
		pending = nil
		return accepted
	}
	for p.peekToken.Type != lexer.RBRACE && p.peekToken.Type != lexer.EOF {
		p.endRecoveryEpisode()
		p.nextToken()
		start, diagnosticStart := p.curToken, len(p.diagnostics)
		switch p.curToken.Type {
		case lexer.AT:
			attributes, attached := p.parseAttributeSet()
			if !attached {
				return property
			}
			pending = append(pending, attributes...)
			continue
		case lexer.GET:
			if property.Getter != nil {
				p.addError("duplicate get in property %q", property.Name.Value)
				if p.peekToken.Type == lexer.LBRACE {
					p.nextToken()
					p.skipCurrentBlock()
				}
				p.recoverPropertyAccessor(property, start, diagnosticStart)
				continue
			}
			if !p.expectPeek(lexer.LBRACE) {
				p.recoverPropertyAccessor(property, start, diagnosticStart)
				continue
			}
			getterToken := p.curToken
			property.Getter = p.parseStatementBlock("property getter")
			if property.Getter == nil {
				p.recoverPropertyAccessor(property, start, diagnosticStart)
				continue
			}
			property.GetterAttributes = attachPending(getterToken)
		case lexer.IDENT:
			if p.curToken.Lexeme != contextualSet {
				p.addError("unexpected token %q in property %s at %d:%d", p.curToken.Lexeme, property.Name.Value, p.curToken.Line, p.curToken.Column)
				p.recoverPropertyAccessor(property, start, diagnosticStart)
				continue
			}
			if property.Setter != nil {
				p.addError("duplicate set in property %q", property.Name.Value)
				if p.peekToken.Type == lexer.IDENT {
					p.nextToken()
				}
				if p.peekToken.Type == lexer.LBRACE {
					p.nextToken()
					p.skipCurrentBlock()
				}
				p.recoverPropertyAccessor(property, start, diagnosticStart)
				continue
			}
			property.Setter = p.parsePropertySetter(property.Name.Value, false)
			if property.Setter == nil {
				p.recoverPropertyAccessor(property, start, diagnosticStart)
				continue
			}
			property.Setter.Attributes = attachPending(property.Setter.Token)
		case lexer.TRY:
			if !p.expectPeekContextualSet() {
				p.recoverPropertyAccessor(property, start, diagnosticStart)
				continue
			}
			if property.Setter != nil {
				p.addError("duplicate set in property %q", property.Name.Value)
				if p.peekToken.Type == lexer.IDENT {
					p.nextToken()
				}
				if p.peekToken.Type == lexer.LBRACE {
					p.nextToken()
					p.skipCurrentBlock()
				}
				p.recoverPropertyAccessor(property, start, diagnosticStart)
				continue
			}
			property.Setter = p.parsePropertySetter(property.Name.Value, true)
			if property.Setter == nil {
				p.recoverPropertyAccessor(property, start, diagnosticStart)
				continue
			}
			property.Setter.Attributes = attachPending(property.Setter.Token)
		case lexer.COMMENT:
			continue
		default:
			p.addError("unexpected token %q in property block at %d:%d", p.curToken.Lexeme, p.curToken.Line, p.curToken.Column)
			p.recoverPropertyAccessor(property, start, diagnosticStart)
			continue
		}
	}

	for _, attribute := range pending {
		p.addDiagnostic(compilerdiagnostics.UnattachedAttribute, attribute.Name.Token, nil, nil,
			"attribute @%s is not attached to a get, set or try set accessor at %d:%d", attribute.Name.Value, attribute.Name.Token.Line, attribute.Name.Token.Column)
	}
	if property.Getter == nil && property.Setter == nil && len(property.InvalidAccessors) == 0 {
		if property.Type != nil && property.Type.Invalid {
			if p.peekToken.Type == lexer.RBRACE {
				p.nextToken()
			}
			return property
		}
		p.addError("property %q must have get or set", property.Name.Value)
		if p.peekToken.Type == lexer.RBRACE {
			p.nextToken()
		}
		return nil
	}

	if !p.expectPeek(lexer.RBRACE) {
		return property
	}

	return property
}

// Recovery audit: An absent body opener/body returns nil to the property accessor owner, which
// retains InvalidAccessors. Missing parameter names retain an explicitly invalid setter without
// inventing a parameter.
// Rules: rules/compiler/parser_recovery.md §§7,11,14,25,28,30,38,42–46.
func (p *Parser) parsePropertySetter(propertyName string, fallible bool) *ast.PropertySetter {
	defer p.withRecoveryContext(RecoveryContextProperty)()
	setter := &ast.PropertySetter{Token: p.curToken, Fallible: fallible}

	if p.peekToken.Type != lexer.IDENT {
		unexpected := p.peekToken
		message := fmt.Sprintf(
			"setter for %s must declare value parameter at %d:%d",
			propertyName,
			unexpected.Line,
			unexpected.Column,
		)
		p.addDiagnostic(
			compilerdiagnostics.ParserUnexpectedToken,
			unexpected,
			[]lexer.TokenType{lexer.IDENT},
			&unexpected,
			"%s",
			message,
		)
		setter.Invalid = true
		setter.Recovery = &ast.RecoveryInfo{
			DiagnosticID: compilerdiagnostics.ParserUnexpectedToken,
			Message:      message,
			Start:        unexpected,
			End:          unexpected,
		}
		if p.peekToken.Type == lexer.LBRACE {
			p.nextToken()
			setter.Body = p.parseStatementBlock("property setter")
		}
		return setter
	}
	p.nextToken()
	setter.Parameter = &ast.Identifier{Token: p.curToken, Value: p.curToken.Lexeme}
	// rules/errors/errorhandling.md — §24: `try set value ErrorType { ... }`.
	if fallible && p.peekToken.Type != lexer.LBRACE && p.isTypeNameToken(p.peekToken.Type) {
		p.nextToken()
		setter.ErrorType = p.parseTypeReference()
	}

	if !p.expectPeek(lexer.LBRACE) {
		return nil
	}
	setter.Body = p.parseStatementBlock("property setter")
	if setter.Body == nil {
		return nil
	}

	return setter
}
