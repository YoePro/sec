package parser

import (
	"strings"

	"sec/internal/ast"
	compilerdiagnostics "sec/internal/diagnostics"
	"sec/internal/lexer"
)

// Recovery audit: Failure is delegated to the enclosing statement owner: ParseProgram or
// parseStatementBlockCore creates an InvalidDeclaration/InvalidStatement and
// records the skipped source, rather than publishing an absent statement.
// Rules: rules/compiler/parser_recovery.md §§7,11,14,24–27,33–34,55–56.
func (p *Parser) parseModuleStatement() ast.Statement {
	defer p.withRecoveryContext(RecoveryContextModule)()
	stmt := &ast.ModuleStatement{
		Token: p.curToken,
	}

	if p.peekStartsEnclosingDeclaration(stmt.Token) || !isPathSegmentToken(p.peekToken.Type) {
		p.addError("module declaration missing name at %d:%d", p.curToken.Line, p.curToken.Column)
		return nil
	}
	p.nextToken()

	nameToken := p.curToken
	stmt.NameToken = nameToken
	stmt.Path = p.parseDottedPath()
	if strings.Contains(stmt.Path, ".") {
		p.addError("module declaration must contain one identifier, got %q at %d:%d", stmt.Path, nameToken.Line, nameToken.Column)
	}

	return stmt
}

// Recovery audit: Failure propagates to the enclosing statement recovery, which
// records the complete directive/attribute/asm source as invalid. Invalid
// syntax is never committed as target selection or executable assembly.
// Rules: rules/compiler/parser_recovery.md §§7,11,14,24–27,33–34,55–56.
func (p *Parser) parseCompilerDirective() ast.Statement {
	defer p.withRecoveryContext(RecoveryContextDirective)()
	if p.peekToken.Type != lexer.IDENT {
		p.addError("expected compiler directive name after '#' at %d:%d", p.curToken.Line, p.curToken.Column)
		return nil
	}

	hashToken := p.curToken
	p.nextToken()
	switch p.curToken.Lexeme {
	case contextualTarget:
		return p.parseTargetDirective(hashToken)
	default:
		p.addError("unknown compiler directive #%s at %d:%d", p.curToken.Lexeme, p.curToken.Line, p.curToken.Column)
		return nil
	}
}

// parseTargetDirective parses the file directive `#target(...)` with the
// argument list of `@target(...)`: the same selectors and the same checks.
// Recovery audit: Failure propagates to the enclosing statement recovery, which
// records the complete directive/attribute/asm source as invalid. Invalid
// syntax is never committed as target selection or executable assembly.
// Rules: rules/foundations/attributes.md §§15,17(7),25;
// rules/compiler/parser_recovery.md §§7,11,14,24–27,33–34,55–56.
func (p *Parser) parseTargetDirective(hashToken lexer.Token) ast.Statement {
	defer p.withRecoveryContext(RecoveryContextDirective)()
	attribute := &ast.Attribute{Token: hashToken, Name: &ast.Identifier{Token: p.curToken, Value: p.curToken.Lexeme}}
	if p.peekToken.Type != lexer.LPAREN {
		p.expectPeek(lexer.LPAREN)
		return nil
	}
	p.parseKnownAttributeArguments(attribute, compilerKnownAttributes[contextualTarget])
	if attribute.ArgumentsClose.Type != lexer.RPAREN {
		return nil
	}
	return p.targetDirective(attribute)
}

// targetDirective makes the file selection that attribute writes, and the one
// that later statements of the file are checked against.
// Rules: rules/foundations/attributes.md — §§ 15, 17.
func (p *Parser) targetDirective(attribute *ast.Attribute) *ast.TargetDirective {
	directive := &ast.TargetDirective{Token: attribute.Token, Attribute: attribute}
	for _, argument := range attribute.Arguments {
		if argument == nil || argument.Name == nil {
			continue
		}
		literal, ok := argument.Value.(*ast.StringLiteral)
		if !ok {
			p.addDiagnostic(compilerdiagnostics.AttributeInvalidArgument, argument.Token, nil, nil,
				"%s selector values must be string literals at %d:%d", attributeSpelling(attribute), argument.Token.Line, argument.Token.Column)
			continue
		}
		directive.Selectors = append(directive.Selectors, ast.TargetSelector{Token: argument.Token, Name: argument.Name.Value, Value: literal.Value})
		switch argument.Name.Value {
		case "os":
			directive.OS = literal.Value
		case "arch":
			directive.Arch = literal.Value
		}
	}
	p.fileTarget = directive
	return directive
}

// formerFileTarget rejects the old file-level `@target` before a module
// declaration and keeps the selection it meant, so that analysis of the file
// does not change with the spelling. The current token stays on the end of the
// attribute set, and the module declaration parses next.
// Rules: rules/foundations/attributes.md — § 16(4); rules/tooling/formatter.md — § 27(38).
func (p *Parser) formerFileTarget(target *ast.Attribute, attributes []*ast.Attribute) ast.Statement {
	for _, attribute := range attributes {
		if attribute == target {
			p.addDiagnostic(compilerdiagnostics.ParserFormerFileTarget, target.Token, nil, nil,
				"@target does not attach to a module declaration; write #target to select the whole file at %d:%d", target.Token.Line, target.Token.Column)
			continue
		}
		p.addDiagnostic(compilerdiagnostics.AttributeNotAllowedOnTarget, attribute.Token, nil, nil,
			"@%s does not attach to a module declaration at %d:%d", attribute.Name.Value, attribute.Token.Line, attribute.Token.Column)
	}
	directive := p.targetDirective(target)
	directive.Former = true
	return directive
}

// parseTargetGroup parses the braced declarations after `@target(...)` with
// the current token on the end of the attribute set, and leaves it on the
// closing brace. The members become ordinary statements after the group.
// Rules: rules/foundations/attributes.md — § 16.1; rules/foundations/grammar.md — § 10(7);
// rules/compiler/parser_recovery.md — § 27(5).
func (p *Parser) parseTargetGroup(target *ast.Attribute, attributes []*ast.Attribute) ast.Statement {
	for _, attribute := range attributes {
		if attribute != target {
			p.addDiagnostic(compilerdiagnostics.AttributeNotAllowedOnTarget, attribute.Token, nil, nil,
				"@%s cannot annotate a declaration group; only @target selects a group at %d:%d", attribute.Name.Value, attribute.Token.Line, attribute.Token.Column)
		}
	}
	p.checkTargetAgainstEnclosing(target)
	p.nextToken()
	group := &ast.TargetGroup{Token: target.Token, Attribute: target, Open: p.curToken}
	p.targetGroups = append(p.targetGroups, group)
	p.nextToken()
	members := &ast.Program{}
	for p.parseTopLevelItem(members, true, false) {
	}
	p.targetGroups = p.targetGroups[:len(p.targetGroups)-1]
	if p.curToken.Type == lexer.RBRACE {
		group.Close = p.curToken
	} else {
		p.addDiagnostic(compilerdiagnostics.ParserUnterminatedDelimiter, group.Open, []lexer.TokenType{lexer.RBRACE}, &p.curToken,
			"declaration group is missing '}' at %d:%d", group.Open.Line, group.Open.Column)
	}
	p.groupMembers = members.Statements
	return group
}

// Recovery audit: Failure is delegated to the enclosing statement owner: ParseProgram or
// parseStatementBlockCore creates an InvalidDeclaration/InvalidStatement and
// records the skipped source, rather than publishing an absent statement.
// Rules: rules/compiler/parser_recovery.md §§7,11,14,24–27,33–34,55–56.
func (p *Parser) parseImportStatement() ast.Statement {
	defer p.withRecoveryContext(RecoveryContextImport)()
	stmt := &ast.ImportStatement{
		Token: p.curToken,
	}

	if p.peekToken.Type == lexer.IDENT {
		p.nextToken()
		stmt.AliasToken = p.curToken
		stmt.Alias = p.curToken.Lexeme
	}

	if !p.expectPeek(lexer.STRING) {
		return nil
	}

	stmt.PathToken = p.curToken
	stmt.Path = trimStringQuotes(p.curToken.Lexeme)
	p.validateImportPath(stmt.Path, p.curToken)

	return stmt
}
