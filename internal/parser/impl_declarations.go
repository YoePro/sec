package parser

import (
	"sec/internal/ast"
	compilerdiagnostics "sec/internal/diagnostics"
	"sec/internal/lexer"
)

// Recovery audit: Missing target/conformance/header opener propagates to the program owner as an
// invalid declaration. Inside a recognized body, every failed member is retained by the member
// loop rather than omitted.
// Rules: rules/compiler/parser_recovery.md §§7,11,14,25,28,30,38,42–46.
func (p *Parser) parseImplStatement() ast.Statement {
	defer p.withRecoveryContext(RecoveryContextImpl)()
	stmt := &ast.ImplStatement{Token: p.curToken}

	if p.peekToken.Type == lexer.EXTENDS {
		p.nextToken()
		stmt.Extends = true
	}
	if p.expectPeekTypeStart() {
		stmt.Target = p.parseTypeReference()
	} else if p.peekToken.Type == lexer.LBRACE {
		// The members of an impl without a target stay inside it.
		stmt.Target = p.invalidTypeReference(p.peekToken, "")
	} else {
		return nil
	}
	if stmt.Target != nil && stmt.Target.UnitOnly && stmt.Target.UnitExpression != nil && stmt.Target.UnitExpression.Kind == ast.UnitExpressionName {
		// MD-040: `impl <Unit>` names the unit; Name carries its spelling.
		stmt.Target.Name = stmt.Target.Unit
	}
	if p.peekToken.Type == lexer.IMPLEMENTS {
		p.nextToken()
		implementsToken := p.curToken
		stmt.Implements = p.parseImplementsList()
		if stmt.Implements == nil {
			return nil
		}
		if stmt.Extends {
			p.addInterfacePlacementDiagnostic(implementsToken, "impl extends %s cannot declare interface conformance; place implements on the primary impl at %d:%d", stmt.Target.Name, implementsToken.Line, implementsToken.Column)
			stmt.ConformanceRecovery = &ast.RecoveryInfo{Reported: true, DiagnosticID: compilerdiagnostics.ParserInterfaceConformancePlacement, Start: implementsToken, End: p.curToken}
		}
	}

	if p.peekToken.Type == lexer.FOR {
		p.nextToken()
		invalid := &ast.InvalidStatement{
			Token:   p.curToken,
			Message: "separate impl Interface for Type syntax is not supported; use impl Type implements Interface",
		}
		p.addInterfacePlacementDiagnostic(p.curToken, "%s at %d:%d", invalid.Message, p.curToken.Line, p.curToken.Column)
		invalid.Recovery = &ast.RecoveryInfo{Reported: true, DiagnosticID: compilerdiagnostics.ParserInterfaceConformancePlacement, Start: p.curToken, Message: invalid.Message}
		p.skipUntilBlockStart()
		p.skipCurrentBlock()
		return invalid
	}

	if !p.expectPeek(lexer.LBRACE) {
		return nil
	}
	previousContext := p.recoveryContext
	p.recoveryContext = RecoveryContextMember
	defer func() { p.recoveryContext = previousContext }()

	for p.peekToken.Type != lexer.RBRACE && p.peekToken.Type != lexer.EOF {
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

		if p.curToken.Type == lexer.MUT && p.peekToken.Type == lexer.FN {
			p.reportMutFnInImpl()
			p.nextToken()
		}
		start, diagnosticStart, memberCount, nestedCount := p.curToken, len(p.diagnostics), len(stmt.Members), len(p.nestedImpls)
		p.parseImplRequirement(stmt, documentation)
		if len(stmt.Members) == memberCount && len(p.nestedImpls) == nestedCount {
			recovery := p.recoverDeclarationMember(start, false)
			p.appendImplMember(stmt, documentation, p.invalidMember(start, diagnosticStart, recovery, "invalid impl member"))
		}
	}

	if !p.expectPeek(lexer.RBRACE) {
		return stmt
	}

	return stmt
}

// parseNestedImpl parses an impl inside owner's impl. It implements
// `Owner.Name`, so it is kept as the qualified impl the module could write
// itself; ParseProgram places it after its owner's.
// Rules: rules/declarations/impl.md — § 10.
func (p *Parser) parseNestedImpl(owner *ast.ImplStatement) {
	first, start, diagnostics := len(p.nestedImpls), p.curToken, len(p.diagnostics)
	nested, ok := p.parseImplStatement().(*ast.ImplStatement)
	if !ok || nested == nil || nested.Target == nil || owner.Target == nil {
		return
	}
	p.recordSyntaxRange(nested, start, p.curToken, diagnostics)
	nested.NestedOwner, nested.NestedDepth = owner.Target.Name, 1
	qualifyNestedTarget(nested.Target, owner.Target)
	// An impl nested deeper was qualified by the name written here.
	deeper := append([]*ast.ImplStatement(nil), p.nestedImpls[first:]...)
	for _, impl := range deeper {
		impl.NestedOwner = owner.Target.Name + "." + impl.NestedOwner
		impl.NestedDepth++
		qualifyNestedTarget(impl.Target, owner.Target)
	}
	p.nestedImpls = append(append(p.nestedImpls[:first], nested), deeper...)
}

// qualifyNestedTarget names a nested impl's target from the module, under the
// parameters of its owner: `impl Mark` in `impl Box[T]` is `impl Box[T].Mark`.
// Rules: rules/declarations/impl.md — § 10; rules/declarations/generics.md — §§ 5, 8.
func qualifyNestedTarget(target, owner *ast.TypeReference) {
	target.Name = owner.Name + "." + target.Name
	if len(owner.TypeArgs) == 0 {
		return
	}
	own := len(owner.TypeArgs) - ast.OwnerArgumentCount(owner.OwnerArguments)
	target.TypeArgs = append(append([]*ast.TypeReference(nil), owner.TypeArgs...), target.TypeArgs...)
	target.OwnerArguments = append(ast.NestedOwnerArguments(owner.OwnerArguments, own), target.OwnerArguments...)
}

// takeNestedImpls places the impls written inside the last statement after it,
// under the same source selection.
// Rules: rules/declarations/impl.md — § 10; rules/declarations/attributes.md — § 16.
func (p *Parser) takeNestedImpls(program *ast.Program) {
	if len(p.nestedImpls) == 0 {
		return
	}
	if owner, ok := program.Statements[len(program.Statements)-1].(*ast.ImplStatement); ok {
		for _, nested := range p.nestedImpls {
			nested.Attributes = owner.Attributes
			program.Statements = append(program.Statements, nested)
		}
	}
	p.nestedImpls = nil
}

// parseImplRequirement parses a single impl member. Its caller retains an
// InvalidMember whenever a subordinate declaration returns a failure sentinel.
// Rules: rules/compiler/parser_recovery.md §§14,43; rules/declarations/impl.md §13.
func (p *Parser) parseImplRequirement(stmt *ast.ImplStatement, documentation []lexer.Token) {
	switch p.curToken.Type {
	case lexer.TYPE:
		parsed := p.parseTypeDeclStatement()
		typeDecl, ok := parsed.(*ast.TypeDeclStatement)
		if !ok {
			return
		}
		p.appendImplMember(stmt, documentation, typeDecl)
	case lexer.UNIT:
		parsed := p.parseUnitDeclStatement()
		unitDecl, ok := parsed.(*ast.UnitDeclStatement)
		if !ok {
			return
		}
		p.appendImplMember(stmt, documentation, unitDecl)
	case lexer.ENUM:
		enum := p.parseEnumDeclaration()
		if enum == nil {
			return
		}
		p.appendImplMember(stmt, documentation, enum)
	case lexer.IMPL:
		p.parseNestedImpl(stmt)
	case lexer.UNSAFE:
		if member := p.parseUnsafeImplMethod(); member != nil {
			p.appendImplMember(stmt, documentation, member)
		}
	case lexer.FN:
		fn := p.parseFunctionDeclaration()
		if fn == nil {
			return
		}
		p.appendImplMember(stmt, documentation, fn)
	case lexer.AT:
		if member := p.parseAttributedImplMember(); member != nil {
			p.appendImplMember(stmt, documentation, member)
		}
	case lexer.IDENT:
		if p.curToken.Lexeme == contextualInit && p.peekToken.Type == lexer.LPAREN {
			initializer := p.parseInitDeclaration()
			if initializer != nil {
				p.appendImplMember(stmt, documentation, initializer)
			}
			return
		}
		if p.curToken.Lexeme == contextualEvent {
			event := p.parseEventDeclaration()
			if event == nil {
				return
			}
			p.appendImplMember(stmt, documentation, event)
			return
		}
		message := "impl block may only contain type, unit, enum, property, event, init, and fn declarations"
		if p.peekToken.Type == lexer.COLON {
			if p.isUnitMetadataName(p.curToken.Lexeme) {
				p.appendImplMember(stmt, documentation, p.parseUnitMetadataDeclaration())
				return
			}
			message = unitImplFieldMessage(stmt.Target, p.curToken.Lexeme)
		} else if p.peekToken.Type == lexer.LBRACKET && p.isUnitMetadataName(p.curToken.Lexeme) {
			// units.md § 22.2(1): there is no `Reference[T]:` metadata form.
			message = unitMetadataTypeArgumentMessage(p.curToken.Lexeme)
		} else if p.isAssignmentOperator(p.peekToken.Type) {
			message = "executable statements are not allowed inside impl"
		}
		start, diagnosticStart := p.curToken, len(p.diagnostics)
		p.addDiagnostic(compilerdiagnostics.ParserInvalidBlockMember, start, nil, nil, "%s", message)
		recovery := p.skipInvalidImplMember()
		p.appendImplMember(stmt, documentation, p.invalidMember(start, diagnosticStart, recovery, message))
	case lexer.STATIC:
		if p.peekToken.Type == lexer.FN {
			p.nextToken()
			fn := p.parseFunctionDeclaration()
			if fn == nil {
				return
			}
			fn.Static = true
			p.appendImplMember(stmt, documentation, fn)
			return
		}
		if p.peekToken.Type == lexer.LET {
			parsed := p.parseStaticStatement()
			if let, ok := parsed.(*ast.LetStatement); ok {
				p.appendImplMember(stmt, documentation, let)
			}
			return
		}
		if p.peekToken.Type == lexer.PROPERTY {
			// rules/declarations/static.md, sections 11-12. A static
			// property is an impl member with no implicit receiver.
			p.nextToken()
			property := p.parsePropertyDeclaration()
			if property == nil {
				return
			}
			property.Static = true
			p.appendImplMember(stmt, documentation, property)
			return
		}
		start, diagnosticStart := p.curToken, len(p.diagnostics)
		message := "static inside impl must modify fn, let, or property"
		p.addDiagnostic(compilerdiagnostics.ParserInvalidBlockMember, start, nil, nil, "%s", message)
		recovery := p.skipInvalidImplMember()
		p.appendImplMember(stmt, documentation, p.invalidMember(start, diagnosticStart, recovery, message))
	case lexer.FREE:
		// rules/declarations/impl.md §19 and grammar.md FreeDeclaration:
		// `free` Block, with no parameters, return type, or name.
		if p.peekToken.Type == lexer.LBRACE {
			free := &ast.FreeDeclaration{Token: p.curToken}
			free.Body = p.parseFunctionBlockStatement()
			if free.Body != nil {
				p.appendImplMember(stmt, documentation, free)
			}
			return
		}
		start, diagnosticStart := p.curToken, len(p.diagnostics)
		message := "free declarations take no parameters or return type; write free { ... }"
		p.addDiagnostic(compilerdiagnostics.ParserInvalidBlockMember, start, nil, nil, "%s", message)
		recovery := p.skipInvalidImplMember()
		p.appendImplMember(stmt, documentation, p.invalidMember(start, diagnosticStart, recovery, message))
	case lexer.PROPERTY:
		property := p.parsePropertyDeclaration()
		if property == nil {
			return
		}
		p.appendImplMember(stmt, documentation, property)
	case lexer.STRUCT:
		start, diagnosticStart := p.curToken, len(p.diagnostics)
		message := "struct declarations inside impl must use type Name struct"
		p.addDiagnostic(compilerdiagnostics.ParserInvalidBlockMember, start, nil, nil, "%s", message)
		recovery := p.skipInvalidImplMember()
		p.appendImplMember(stmt, documentation, p.invalidMember(start, diagnosticStart, recovery, message))
	case lexer.LET:
		// rules/declarations/static.md section 6 and
		// rules/declarations/impl.md section 13 make a direct immutable let
		// the canonical associated-value spelling. Sema retains let mut so
		// it can issue the dedicated mutable-storage diagnostic.
		parsed := p.parseLetStatement()
		switch declaration := parsed.(type) {
		case *ast.LetStatement:
			p.appendImplMember(stmt, documentation, declaration)
		case *ast.LetGroupStatement:
			for index, member := range declaration.Lets {
				if index > 0 {
					documentation = nil
				}
				p.appendImplMember(stmt, documentation, member)
			}
		}
	default:
		message := "impl block may only contain type, unit, enum, property, event, and fn declarations"
		if p.curToken.Type == lexer.IDENT && p.peekToken.Type == lexer.COLON {
			if p.isUnitMetadataName(p.curToken.Lexeme) {
				p.appendImplMember(stmt, documentation, p.parseUnitMetadataDeclaration())
				return
			}
			message = unitImplFieldMessage(stmt.Target, p.curToken.Lexeme)
		} else if p.curToken.Type == lexer.IDENT && p.peekToken.Type == lexer.LBRACKET && p.isUnitMetadataName(p.curToken.Lexeme) {
			message = unitMetadataTypeArgumentMessage(p.curToken.Lexeme)
		} else if p.curToken.Type == lexer.IDENT && p.isAssignmentOperator(p.peekToken.Type) {
			message = "executable statements are not allowed inside impl"
		}
		start, diagnosticStart := p.curToken, len(p.diagnostics)
		p.addDiagnostic(compilerdiagnostics.ParserInvalidBlockMember, start, nil, nil, "%s", message)
		recovery := p.skipInvalidImplMember()
		p.appendImplMember(stmt, documentation, p.invalidMember(start, diagnosticStart, recovery, message))
	}
}

// unitMetadataTypeArgumentMessage rejects `Key[T]:` unit metadata: a typed
// value spells its carrier in the ordinary expression instead.
// Rules: rules/types/units.md — § 22.2(1)–(2).
func unitMetadataTypeArgumentMessage(name string) string {
	return "unit metadata " + name + " takes no [T] type argument; write the carrier in the value, for example Reference: decimal128<W>(0.001)"
}
