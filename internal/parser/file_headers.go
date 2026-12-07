package parser

import (
	"strings"

	"sec/internal/ast"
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

// Recovery audit: Failure propagates to the enclosing statement recovery, which
// records the complete directive/attribute/asm source as invalid. Invalid
// syntax is never committed as target selection or executable assembly.
// Rules: rules/compiler/parser_recovery.md §§7,11,14,24–27,33–34,55–56.
func (p *Parser) parseTargetDirective(hashToken lexer.Token) ast.Statement {
	defer p.withRecoveryContext(RecoveryContextDirective)()
	stmt := &ast.TargetDirective{Token: hashToken}

	if !p.expectPeek(lexer.LPAREN) {
		return nil
	}

	seen := map[string]bool{}
	for p.peekToken.Type != lexer.RPAREN && p.peekToken.Type != lexer.EOF {
		if !p.expectPeek(lexer.IDENT) {
			p.skipCompilerDirective()
			return nil
		}
		name := p.curToken.Lexeme
		if name != "os" && name != "arch" {
			p.addError("unknown #target argument %q at %d:%d", name, p.curToken.Line, p.curToken.Column)
			p.skipCompilerDirective()
			return nil
		}
		if seen[name] {
			p.addError("duplicate #target argument %q at %d:%d", name, p.curToken.Line, p.curToken.Column)
			p.skipCompilerDirective()
			return nil
		}
		seen[name] = true

		if !p.expectPeek(lexer.COLON) {
			p.skipCompilerDirective()
			return nil
		}
		if p.peekToken.Type != lexer.STRING {
			p.addError("#target arguments must be compile-time string literals at %d:%d", p.peekToken.Line, p.peekToken.Column)
			p.skipCompilerDirective()
			return nil
		}
		p.nextToken()

		value := trimStringQuotes(p.curToken.Lexeme)
		switch name {
		case "os":
			stmt.OS = value
		case "arch":
			stmt.Arch = value
		}

		switch p.peekToken.Type {
		case lexer.COMMA:
			p.nextToken()
		case lexer.RPAREN:
		default:
			p.addError("expected ',' or ')' in #target directive at %d:%d", p.peekToken.Line, p.peekToken.Column)
			p.skipCompilerDirective()
			return nil
		}
	}

	if !p.expectPeek(lexer.RPAREN) {
		return nil
	}
	if stmt.OS == "" || stmt.Arch == "" {
		p.addError("#target requires os and arch arguments at %d:%d", hashToken.Line, hashToken.Column)
		return nil
	}

	// `arch: "any"` in the compatibility form places no arch restriction.
	stmt.Selectors = []ast.TargetSelector{{Token: hashToken, Name: "os", Value: stmt.OS}}
	if stmt.Arch != "any" {
		stmt.Selectors = append(stmt.Selectors, ast.TargetSelector{Token: hashToken, Name: "arch", Value: stmt.Arch})
	}
	p.fileTarget = stmt
	return stmt
}

// skipCompilerDirective stops at a reliable following declaration even if the
// compatibility directive omitted its closing parenthesis.
// Rules: rules/compiler/parser_recovery.md §§7.2,27(5).
func (p *Parser) skipCompilerDirective() RecoveryEvent {
	start, end, skipped := p.curToken, p.curToken, 1
	delimiters := newDelimiterStack(lexer.RPAREN)
	for p.peekToken.Type != lexer.EOF && !delimiters.empty() {
		if p.peekStartsEnclosingDeclaration(start) {
			break
		}
		if !delimiters.canConsume(p.peekToken.Type) {
			break
		}
		p.nextToken()
		end = p.curToken
		skipped++
		delimiters.consume(p.curToken.Type)
	}
	return p.recordSkippedRecovery(start, end, skipped, RecoveryProbable)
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
