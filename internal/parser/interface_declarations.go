package parser

import (
	"sec/internal/ast"
	compilerdiagnostics "sec/internal/diagnostics"
	"sec/internal/lexer"
)

// Recovery audit: Only an unrecognized header/body opener returns nil to the enclosing
// declaration owner. Once the interface body opens, failed requirements are retained in
// InvalidMembers and later requirements survive.
// Rules: rules/compiler/parser_recovery.md §§7,11,14,25,28,30,38,42–46.
func (p *Parser) parseInterfaceDeclaration() ast.Statement {
	defer p.withRecoveryContext(RecoveryContextInterface)()
	stmt := &ast.InterfaceDeclaration{Token: p.curToken}

	if !p.expectPeek(lexer.IDENT) {
		return nil
	}
	stmt.Name = &ast.Identifier{Token: p.curToken, Value: p.curToken.Lexeme}

	if p.isAttachedGenericListStart(stmt.Name) {
		p.nextToken()
		stmt.GenericParameters = p.parseGenericParameters(false)
		if stmt.GenericParameters == nil {
			return nil
		}
	}

	if p.peekToken.Type == lexer.IMPLEMENTS {
		p.nextToken()
		stmt.Implements = p.parseImplementsList()
		if stmt.Implements == nil {
			return nil
		}
	}

	if !p.expectPeek(lexer.LBRACE) {
		return nil
	}
	open := p.curToken
	previousContext := p.recoveryContext
	p.recoveryContext = RecoveryContextMember
	defer func() { p.recoveryContext = previousContext }()

	for p.peekToken.Type != lexer.RBRACE && p.peekToken.Type != lexer.EOF && !p.peekEndsInterface(open) {
		p.endRecoveryEpisode()
		p.nextToken()
		var documentation []lexer.Token
		if p.curToken.Type == lexer.COMMENT {
			documentation = p.collectLeadingDocumentation()
			if p.curToken.Type == lexer.COMMENT && (p.peekToken.Type == lexer.RBRACE || p.peekToken.Type == lexer.EOF) {
				break
			}
			if p.curToken.Type == lexer.RBRACE || p.curToken.Type == lexer.EOF {
				break
			}
		}
		start, diagnosticStart := p.curToken, len(p.diagnostics)
		if !p.parseInterfaceRequirement(stmt, documentation) {
			recovery := p.recoverDeclarationMember(start, false)
			stmt.InvalidMembers = append(stmt.InvalidMembers, p.invalidMember(start, diagnosticStart, recovery, "invalid interface requirement"))
		}
	}

	if p.peekEndsInterface(open) {
		p.reportMissingBodyClose(open, "interface")
		return stmt
	}
	p.expectPeek(lexer.RBRACE)
	return stmt
}

// parseInterfaceRequirement parses one requirement; failure is retained by
// the interface owner as an InvalidMember before resuming at its next sibling.
// Rules: rules/compiler/parser_recovery.md §§14,42; rules/declarations/interfaces.md §2.
func (p *Parser) parseInterfaceRequirement(stmt *ast.InterfaceDeclaration, documentation []lexer.Token) bool {
	switch p.curToken.Type {
	case lexer.FN:
		fn := p.parseFunctionSignature(true)
		if fn == nil {
			return false
		}
		stmt.Methods = append(stmt.Methods, fn)
		p.attachDocumentation(documentation, fn)
	case lexer.MUT:
		if !p.expectPeek(lexer.FN) {
			return false
		}
		fn := p.parseFunctionSignature(true)
		if fn == nil {
			return false
		}
		fn.ReceiverCapability = ast.ReceiverMutable
		stmt.Methods = append(stmt.Methods, fn)
		p.attachDocumentation(documentation, fn)
	case lexer.AT:
		attributes, attached := p.parseAttributeSet()
		if !attached {
			return false
		}
		if !p.parseAttributedInterfaceMethod(stmt, attributes, documentation) {
			return false
		}
	case lexer.CONSUME_ARROW:
		invalid := p.parseConsumingInterfaceReceiver()
		if invalid == nil {
			return false
		}
		if invalid != nil {
			stmt.InvalidMembers = append(stmt.InvalidMembers, invalid)
		}
	case lexer.STATIC:
		// rules/declarations/static.md, sections 11-12; properties.md,
		// section 10. Interfaces preserve the static/instance category.
		if p.peekToken.Type == lexer.FN {
			p.nextToken()
			fn := p.parseFunctionSignature(true)
			if fn == nil {
				return false
			}
			fn.Static = true
			stmt.Methods = append(stmt.Methods, fn)
			p.attachDocumentation(documentation, fn)
			break
		}
		if p.peekToken.Type == lexer.PROPERTY {
			p.nextToken()
			property := p.parseInterfaceProperty()
			if property == nil {
				return false
			}
			property.Static = true
			stmt.Properties = append(stmt.Properties, property)
			p.attachDocumentation(documentation, property)
			break
		}
		p.addError("static inside interface must modify fn or property at %d:%d", p.curToken.Line, p.curToken.Column)
		return false
	case lexer.PROPERTY:
		property := p.parseInterfaceProperty()
		if property == nil {
			return false
		}
		stmt.Properties = append(stmt.Properties, property)
		p.attachDocumentation(documentation, property)
	case lexer.IDENT:
		if p.curToken.Lexeme != contextualEvent {
			if p.peekToken.Type == lexer.COLON {
				p.addError("interfaces cannot require stored field %q; use a property or method at %d:%d", p.curToken.Lexeme, p.curToken.Line, p.curToken.Column)
				line := p.curToken.Line
				for p.peekToken.Type != lexer.EOF && p.peekToken.Type != lexer.RBRACE && p.peekToken.Line == line {
					p.nextToken()
				}
				return false
			} else {
				p.addError("interface block may only contain method, property and event requirements at %d:%d", p.curToken.Line, p.curToken.Column)
			}
			p.skipCurrentBlock()
			return false
		}
		event := p.parseInterfaceEvent()
		if event == nil {
			return false
		}
		stmt.Events = append(stmt.Events, event)
		p.attachDocumentation(documentation, event)
	default:
		p.addError("interface block may only contain method, property and event requirements at %d:%d", p.curToken.Line, p.curToken.Column)
		p.skipCurrentBlock()
		return false
	}
	return true
}

// parseAttributedInterfaceMethod attaches an attribute set to the following
// shared, mutable or static interface method requirement. Only the verified
// effect, stack-bound and reentry guarantees are accepted there; a set before any other member is
// reported and that member is then parsed by the ordinary member loop. It
// returns false when the method signature itself cannot be parsed.
//
// Rules:
//   - rules/foundations/grammar.md — § 27 InterfaceMethod, § 27(7–8) (MD-053, MD-045)
//   - rules/foundations/attributes.md — § 68(7–9)
//   - rules/declarations/interfaces.md — § 2 Amendment MD-053
func (p *Parser) parseAttributedInterfaceMethod(stmt *ast.InterfaceDeclaration, attributes []*ast.Attribute, documentation []lexer.Token) bool {
	receiver := ast.ReceiverShared
	static := false
	switch {
	case p.peekToken.Type == lexer.FN:
	case p.peekToken.Type == lexer.MUT && p.tokenAfterPeek() == lexer.FN:
		p.nextToken()
		receiver = ast.ReceiverMutable
	case p.peekToken.Type == lexer.STATIC && p.tokenAfterPeek() == lexer.FN:
		p.nextToken()
		static = true
	default:
		for _, attribute := range attributes {
			p.addDiagnostic(compilerdiagnostics.AttributeNotAllowedOnTarget, attribute.Token, nil, nil,
				"@%s may only precede an interface method requirement inside an interface, not a property, event or the interface itself at %d:%d",
				attribute.Name.Value, attribute.Token.Line, attribute.Token.Column)
		}
		return true
	}
	p.nextToken()
	start := p.curToken
	fn := p.parseFunctionSignature(true)
	if fn == nil {
		return false
	}
	if receiver == ast.ReceiverMutable {
		fn.ReceiverCapability = ast.ReceiverMutable
	}
	fn.Static = static
	fn.Attributes = p.acceptAttributes(attributes, attributeOnInterfaceMethod, start)
	stmt.Methods = append(stmt.Methods, fn)
	p.attachDocumentation(documentation, fn)
	return true
}

// parseInterfaceEvent parses an interface event requirement and retains an
// invalid payload TypeReference when the committed bracketed payload is empty
// or malformed, preserving later interface members.
//
// Rules:
//   - rules/foundations/grammar.md — "Interface declaration", InterfaceEvent production
//   - rules/compiler/parser_recovery.md — "Interface recovery"
//   - rules/compiler/parser_recovery.md — "Invalid AST nodes"
//
// Recovery audit: A missing event name returns nil to parseInterfaceRequirement, whose interface
// owner retains InvalidMember. Recognized event payload failures retain the event with an
// invalid type.
// Rules: rules/compiler/parser_recovery.md §§7,11,14,25,28,30,38,42–46.
func (p *Parser) parseInterfaceEvent() *ast.InterfaceEvent {
	defer p.withRecoveryContext(RecoveryContextInterface)()
	event := &ast.InterfaceEvent{Token: p.curToken}
	if p.peekToken.Type != lexer.IDENT {
		p.addError("event requirement missing name at %d:%d", p.curToken.Line, p.curToken.Column)
		return nil
	}
	p.nextToken()
	event.Name = &ast.Identifier{Token: p.curToken, Value: p.curToken.Lexeme}
	if !p.expectPeek(lexer.LBRACKET) {
		return event
	}
	if !p.expectPeekTypeStart() {
		event.Payload = p.invalidTypeReference(p.peekToken, "")
		p.recoverInterfaceEventPayload()
		return event
	}
	event.Payload = p.parseTypeReference()
	if !p.expectPeek(lexer.RBRACKET) {
		return event
	}
	return event
}

// parseInterfaceProperty parses an interface property requirement and retains
// the committed property with an invalid type when its declared type is
// missing or malformed, preserving its accessors and later interface members.
//
// Rules:
//   - rules/foundations/grammar.md — "Interface declaration", InterfaceProperty production
//   - rules/declarations/properties.md — "Interface property requirements"
//   - rules/compiler/parser_recovery.md — "Interface recovery", "Property recovery"
//
// Recovery audit: An unrecognized header or accessor grammar returns nil to the interface member
// owner, which records InvalidMember. A committed missing type is instead retained as invalid
// TypeReference on the property.
// Rules: rules/compiler/parser_recovery.md §§7,11,14,25,28,30,38,42–46.
func (p *Parser) parseInterfaceProperty() *ast.InterfaceProperty {
	defer p.withRecoveryContext(RecoveryContextInterface)()
	property := &ast.InterfaceProperty{Token: p.curToken}
	if !p.expectPeek(lexer.IDENT) {
		return nil
	}
	property.Name = &ast.Identifier{Token: p.curToken, Value: p.curToken.Lexeme}

	if !p.expectPeek(lexer.COLON) {
		return nil
	}
	if !p.expectPeekTypeStart() {
		property.Type = p.invalidTypeReference(p.peekToken, "")
		if !p.recoverInterfacePropertyBodyStart() {
			return property
		}
	} else {
		property.Type = p.parseTypeReference()
	}

	if !p.expectPeek(lexer.LBRACE) {
		return property
	}
	previousContext := p.recoveryContext
	p.recoveryContext = RecoveryContextMember
	defer func() { p.recoveryContext = previousContext }()

	for p.peekToken.Type != lexer.RBRACE && p.peekToken.Type != lexer.EOF {
		p.endRecoveryEpisode()
		p.nextToken()
		switch p.curToken.Type {
		case lexer.GET:
			if property.RequiresGet {
				p.addError("duplicate get in interface property %q", property.Name.Value)
				return nil
			}
			property.RequiresGet = true
		case lexer.IDENT:
			if p.curToken.Lexeme != contextualSet {
				p.addError("unexpected token %q in interface property %s at %d:%d", p.curToken.Lexeme, property.Name.Value, p.curToken.Line, p.curToken.Column)
				return nil
			}
			if !p.parseInterfacePropertySetter(property, false) {
				continue
			}
		case lexer.TRY:
			if !p.expectPeekContextualSet() {
				return nil
			}
			if !p.parseInterfacePropertySetter(property, true) {
				continue
			}
		case lexer.COMMENT:
			continue
		default:
			p.addError("unexpected token %q in interface property %s at %d:%d", p.curToken.Lexeme, property.Name.Value, p.curToken.Line, p.curToken.Column)
			return nil
		}
	}

	if !property.RequiresGet && !property.RequiresSet {
		p.addError("interface property %q must require get or set", property.Name.Value)
		return nil
	}

	if !p.expectPeek(lexer.RBRACE) {
		return property
	}
	return property
}

// recoverInterfacePropertyBodyStart skips a malformed declared-type tail up
// to the property's body brace without consuming a later interface member or
// the interface's own closing brace.
//
// Rules:
//   - rules/compiler/parser_recovery.md — "Interface recovery", "Property recovery"
func (p *Parser) recoverInterfacePropertyBodyStart() bool {
	if p.peekToken.Type == lexer.LBRACE {
		return true
	}
	start, end, skipped := p.peekToken, p.peekToken, 0
	delimiters := newDelimiterStack()
	record := func() {
		if skipped > 0 {
			p.recordSkippedRecovery(start, end, skipped, RecoveryProbable)
		}
	}
	for p.peekToken.Type != lexer.EOF {
		if delimiters.empty() {
			if p.peekToken.Type == lexer.LBRACE {
				record()
				return true
			}
			if p.peekToken.Type == lexer.RBRACE || (startsLaterSourceLine(p.curToken, p.peekToken) && p.isInterfaceMemberStart(p.peekToken)) {
				record()
				return false
			}
		}
		if !delimiters.canConsume(p.peekToken.Type) {
			record()
			return false
		}
		p.nextToken()
		end = p.curToken
		skipped++
		delimiters.consume(p.curToken.Type)
	}
	record()
	return false
}

func (p *Parser) parseInterfacePropertySetter(property *ast.InterfaceProperty, fallible bool) bool {
	defer p.withRecoveryContext(RecoveryContextInterface)()
	if property.RequiresSet {
		p.addError("duplicate set in interface property %q", property.Name.Value)
		if p.peekToken.Type == lexer.IDENT {
			p.nextToken()
		}
		return false
	}
	property.RequiresSet = true
	property.SetterFallible = fallible
	property.SetToken = p.curToken
	if p.peekToken.Type != lexer.IDENT {
		p.addError(
			"setter for %s must declare value parameter at %d:%d",
			property.Name.Value,
			property.SetToken.Line,
			property.SetToken.Column,
		)
		return false
	}
	p.nextToken()
	property.SetterParameter = &ast.Identifier{Token: p.curToken, Value: p.curToken.Lexeme}
	// rules/errors/errorhandling.md — §24.1: `try set value ErrorType`.
	if fallible && p.isTypeNameToken(p.peekToken.Type) {
		p.nextToken()
		property.SetterErrorType = p.parseTypeReference()
	}
	return true
}
