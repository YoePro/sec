package parser

import (
	"sec/internal/ast"
	compilerdiagnostics "sec/internal/diagnostics"
	"sec/internal/lexer"
)

// parseAsmStatement parses the existing string and structured assembly statement forms.
// Rules: rules/platform/inline_assembly.md — §§15,17–18,30,35–37.
// Recovery audit: Failure propagates to the enclosing statement recovery, which
// records the complete directive/attribute/asm source as invalid. Invalid
// syntax is never committed as target selection or executable assembly.
// Rules: rules/compiler/parser_recovery.md §§7,11,14,24–27,33–34,55–56.
func (p *Parser) parseAsmStatement() ast.Statement {
	defer p.withRecoveryContext(RecoveryContextAsm)()
	stmt := &ast.AsmStatement{Token: p.curToken}

	switch p.peekToken.Type {
	case lexer.LBRACE:
		p.nextToken()
		opener, diagnosticStart := p.curToken, len(p.diagnostics)
		block := p.parseAsmBlock()
		if block == nil {
			recovery := p.recoverAsmStatement(stmt.Token, opener)
			return p.invalidStatement(stmt.Token, diagnosticStart, recovery)
		}
		stmt.Block = block
		return stmt
	case lexer.STRING:
		p.nextToken()
		stmt.Template = &ast.StringLiteral{Token: p.curToken, Value: trimStringQuotes(p.curToken.Lexeme)}
		return stmt
	case lexer.LPAREN:
		p.nextToken()
		if !p.expectPeek(lexer.STRING) {
			return nil
		}
		stmt.Template = &ast.StringLiteral{Token: p.curToken, Value: trimStringQuotes(p.curToken.Lexeme)}
		if !p.expectPeek(lexer.RPAREN) {
			return nil
		}
		return stmt
	default:
		p.addError("asm statement requires string template at %d:%d", p.peekToken.Line, p.peekToken.Column)
		return nil
	}
}

// parseAsmBlock retains the template and the sections, which stand in any
// order. A repeated list section continues the list; stack and noreturn say one
// thing and stand once.
// Rules: rules/platform/inline_assembly.md — §§15,17–18,30,35–37,158.
// Recovery audit: A failed section invalidates the enclosing asm statement; the
// statement owner retains its source as invalid. Partial operands must not
// be published as valid executable assembly after dropping a bad section.
// Rules: rules/compiler/parser_recovery.md §§7,11,14,24–27,33–34,55–56.
func (p *Parser) parseAsmBlock() *ast.AsmBlock {
	defer p.withRecoveryContext(RecoveryContextAsm)()
	block := &ast.AsmBlock{Token: p.curToken}

	p.nextToken()
	if p.curToken.Type != lexer.STRING {
		p.addError("asm block requires string template at %d:%d", p.curToken.Line, p.curToken.Column)
		p.skipCurrentBlock()
		return nil
	}
	block.Template = &ast.StringLiteral{Token: p.curToken, Value: trimStringQuotes(p.curToken.Lexeme)}

	p.nextToken()
	for p.curToken.Type != lexer.RBRACE && p.curToken.Type != lexer.EOF {
		if p.curToken.Type == lexer.COMMENT {
			p.nextToken()
			continue
		}
		if p.curToken.Type != lexer.IDENT {
			p.addError("expected asm section at %d:%d", p.curToken.Line, p.curToken.Column)
			p.skipCurrentBlock()
			return nil
		}

		section := p.curToken
		ok := false
		switch section.Lexeme {
		case contextualInputs:
			ok = p.parseAsmSection("input", func() bool { return p.parseAsmInput(block) })
		case contextualOutputs:
			ok = p.parseAsmSection("output", func() bool { return p.parseAsmOutput(block) })
		case contextualClobbers:
			ok = p.parseAsmSection("clobber", func() bool {
				block.Clobbers = append(block.Clobbers, p.curToken.Lexeme)
				block.ClobberTokens = append(block.ClobberTokens, p.curToken)
				return true
			})
		case contextualSymbols:
			ok = p.parseAsmSection("symbol", func() bool { return p.parseAsmSymbol(block) })
		case contextualMemory:
			ok = p.parseAsmSection("memory access", func() bool { return p.parseAsmFootprint(block) })
		case contextualStack:
			if block.Stack != nil {
				p.addError("asm declares stack twice at %d:%d; the first is at %d:%d", section.Line, section.Column, block.Stack.Token.Line, block.Stack.Token.Column)
				return nil
			}
			ok = p.parseAsmStack(block)
		case contextualNoReturn:
			if block.NoReturn != nil {
				p.addError("asm declares noreturn twice at %d:%d; the first is at %d:%d", section.Line, section.Column, block.NoReturn.Line, block.NoReturn.Column)
				return nil
			}
			block.NoReturn, ok = &section, true
			p.nextToken()
		default:
			p.addError("unknown asm section %q at %d:%d", p.curToken.Lexeme, p.curToken.Line, p.curToken.Column)
			p.skipCurrentBlock()
			return nil
		}
		if !ok {
			return nil
		}
	}

	return block
}

// parseAsmSection parses the entries of one list section. The next section, or
// the noreturn marker, ends the list.
// Rules: rules/platform/inline_assembly.md — §§15,158; rules/foundations/grammar.md — § 65.
func (p *Parser) parseAsmSection(entry string, parse func() bool) bool {
	defer p.withRecoveryContext(RecoveryContextAsm)()
	if !p.expectPeek(lexer.COLON) {
		return false
	}
	p.nextToken()
	for p.curToken.Type != lexer.RBRACE && p.curToken.Type != lexer.EOF {
		if p.curToken.Type == lexer.COMMENT || p.curToken.Type == lexer.COMMA {
			p.nextToken()
			continue
		}
		if p.atAsmSection() {
			return true
		}
		if p.curToken.Type != lexer.IDENT {
			p.addError("expected asm %s at %d:%d", entry, p.curToken.Line, p.curToken.Column)
			return false
		}
		if !parse() {
			return false
		}
		p.nextToken()
	}
	return true
}

// atAsmSection says whether the current token starts a section.
// Rules: rules/platform/inline_assembly.md — §158.4; rules/foundations/grammar.md — § 65.
func (p *Parser) atAsmSection() bool {
	return p.curToken.Type == lexer.IDENT &&
		(p.peekToken.Type == lexer.COLON || p.curToken.Lexeme == contextualNoReturn && p.peekToken.Type != lexer.LPAREN)
}

// parseAsmInput parses rax(value), or rax(name: value) with a template alias.
// Rules: rules/platform/inline_assembly.md — §§17–18,158.7.
func (p *Parser) parseAsmInput(block *ast.AsmBlock) bool {
	input := ast.AsmOperand{Register: p.curToken.Lexeme, RegisterToken: p.curToken}
	if !p.expectPeek(lexer.LPAREN) {
		return false
	}
	p.nextToken()
	if p.curToken.Type == lexer.IDENT && p.peekToken.Type == lexer.COLON {
		input.Name, input.NameToken = p.curToken.Lexeme, p.curToken
		p.nextToken()
		p.nextToken()
	}
	if input.Value = p.parseExpression(LOWEST); input.Value == nil {
		return false
	}
	if !p.expectPeek(lexer.RPAREN) {
		return false
	}
	block.Inputs = append(block.Inputs, input)
	return true
}

// parseAsmOutput parses rax(name: Type), or a bare register whose value the
// program does not see. Sema reports a name without a type.
// Rules: rules/platform/inline_assembly.md — §§30,158.1.
func (p *Parser) parseAsmOutput(block *ast.AsmBlock) bool {
	output := ast.AsmOutput{Register: p.curToken.Lexeme, RegisterToken: p.curToken}
	if p.peekToken.Type == lexer.LPAREN {
		p.nextToken()
		if !p.expectPeek(lexer.IDENT) {
			return false
		}
		output.Name, output.Token = p.curToken.Lexeme, p.curToken
		if p.peekToken.Type == lexer.COLON {
			p.nextToken()
			p.nextToken()
			if output.Type = p.parseTypeReference(); output.Type == nil {
				return false
			}
		}
		if !p.expectPeek(lexer.RPAREN) {
			return false
		}
	}
	block.Outputs = append(block.Outputs, output)
	return true
}

// parseAsmSymbol parses alias(Declaration).
// Rules: rules/platform/inline_assembly.md — §158.2.
func (p *Parser) parseAsmSymbol(block *ast.AsmBlock) bool {
	symbol := ast.AsmSymbol{Name: p.curToken.Lexeme, Token: p.curToken}
	if !p.expectPeek(lexer.LPAREN) {
		return false
	}
	p.nextToken()
	if symbol.Reference = p.parseExpression(LOWEST); symbol.Reference == nil {
		return false
	}
	if !p.expectPeek(lexer.RPAREN) {
		return false
	}
	block.Symbols = append(block.Symbols, symbol)
	return true
}

// parseAsmFootprint parses read(address, bytes), write or readwrite.
// Rules: rules/platform/inline_assembly.md — §158.6.
func (p *Parser) parseAsmFootprint(block *ast.AsmBlock) bool {
	footprint := ast.AsmFootprint{Access: p.curToken.Lexeme, Token: p.curToken}
	switch footprint.Access {
	case "read", "write", "readwrite":
	default:
		p.addError("asm memory access %q at %d:%d is not read, write or readwrite", footprint.Access, p.curToken.Line, p.curToken.Column)
		return false
	}
	if !p.expectPeek(lexer.LPAREN) {
		return false
	}
	p.nextToken()
	if footprint.Address = p.parseExpression(LOWEST); footprint.Address == nil {
		return false
	}
	if !p.expectPeek(lexer.COMMA) {
		return false
	}
	p.nextToken()
	if footprint.Size = p.parseExpression(LOWEST); footprint.Size == nil {
		return false
	}
	if !p.expectPeek(lexer.RPAREN) {
		return false
	}
	block.Memory = append(block.Memory, footprint)
	return true
}

// parseAsmStack parses the one value of the stack section.
// Rules: rules/platform/inline_assembly.md — §158.3.
func (p *Parser) parseAsmStack(block *ast.AsmBlock) bool {
	stack := &ast.AsmStack{Token: p.curToken}
	if !p.expectPeek(lexer.COLON) {
		return false
	}
	p.nextToken()
	if stack.Bytes = p.parseExpression(LOWEST); stack.Bytes == nil {
		return false
	}
	block.Stack = stack
	p.nextToken()
	return true
}

// parseUnsupportedVolatileAsm diagnoses C-style modifiers without reserving
// volatile as a Sec keyword. The existing asm parser consumes the rejected
// statement, so recovery preserves the following declaration and closing block.
// Rules: rules/platform/inline_assembly.md — §46;
// rules/compiler/parser_recovery.md — Invalid AST nodes, Diagnostic deduplication.
func (p *Parser) parseUnsupportedVolatileAsm() (ast.Statement, bool) {
	defer p.withRecoveryContext(RecoveryContextAsm)()
	start := p.curToken
	postfix := start.Type == lexer.ASM && p.peekToken.Type == lexer.IDENT && p.peekToken.Lexeme == "volatile"
	prefix := start.Type == lexer.IDENT && start.Lexeme == "volatile" && p.peekToken.Type == lexer.ASM
	attribute := start.Type == lexer.AT && p.peekToken.Type == lexer.IDENT && p.peekToken.Lexeme == "volatile" && p.tokenAfterPeek() == lexer.ASM
	if !postfix && !prefix && !attribute {
		return nil, false
	}
	message := "C-style volatile asm syntax is not supported; use ordinary asm inside an explicit unsafe context"
	p.addDiagnostic(compilerdiagnostics.ParserReservedSyntax, start, nil, nil, "%s", message)
	if attribute {
		p.nextToken()
	}
	p.nextToken()
	if postfix {
		p.curToken = start
	}
	p.parseAsmStatement()
	return &ast.InvalidStatement{Token: start, Message: message, Recovery: &ast.RecoveryInfo{
		DiagnosticID: compilerdiagnostics.ParserReservedSyntax, Message: message,
		Start: start, End: p.curToken, Reported: true,
	}}, true
}

// recoverAsmStatement finishes only the failed asm block. Reconstructing brace
// ownership from retained real tokens includes already consumed operand regions;
// a child parser may have stopped at a nested brace, not the asm closer. The
// enclosing statement loop must not mistake the asm brace for the function's.
// Rules: rules/compiler/parser_recovery.md §§7.2,11,14,24; rules/platform/inline_assembly.md §15.
func (p *Parser) recoverAsmStatement(start, opener lexer.Token) RecoveryEvent {
	depth, skipped := 0, 0
	for _, token := range p.sourceTokens {
		if token.ByteStart < start.ByteStart || token.ByteStart > p.curToken.ByteStart || token.Type == lexer.EOF {
			continue
		}
		skipped++
		if token.ByteStart < opener.ByteStart {
			continue
		}
		switch token.Type {
		case lexer.LBRACE:
			depth++
		case lexer.RBRACE:
			depth--
		}
	}
	for depth > 0 && p.peekToken.Type != lexer.EOF && !p.peekStartsEnclosingDeclaration(opener) {
		p.nextToken()
		skipped++
		switch p.curToken.Type {
		case lexer.LBRACE:
			depth++
		case lexer.RBRACE:
			depth--
		}
	}
	return p.recordSkippedRecovery(start, p.curToken, skipped, RecoveryProbable)
}
