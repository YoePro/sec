package parser

import (
	"sec/internal/ast"
	compilerdiagnostics "sec/internal/diagnostics"
	"sec/internal/lexer"
)

// braceOpensStatementBlock classifies the braces at the current `{` in a
// general expression position without consuming input. The contents form a
// statement block when, at the top level of these braces, they contain
// statement-only syntax: a `return`, a declaration, an assignment or another
// statement keyword. Tokens inside nested delimiters (a lambda body, a nested
// block or set, a match arm, a call) never classify the outer braces. `{}`
// and complete comma-separated element sequences are set literals. The
// decision is purely syntactic.
//
// Rules:
//   - rules/foundations/grammar.md — § 67A(3) brace disambiguation, § 72A(4)
func (p *Parser) braceOpensStatementBlock() bool {
	curToken := p.curToken
	peekToken := p.peekToken
	lexerState := p.l.Snapshot()
	errorCount := len(p.errors)
	warningCount := len(p.warnings)
	defer func() {
		p.curToken = curToken
		p.peekToken = peekToken
		p.l.Restore(lexerState)
		p.rollbackErrors(errorCount)
		p.warnings = p.warnings[:warningCount]
	}()

	depth := 0
	for p.peekToken.Type != lexer.EOF {
		p.nextToken()
		token := p.curToken
		switch token.Type {
		case lexer.LBRACE, lexer.LPAREN, lexer.LBRACKET:
			depth++
			continue
		case lexer.RPAREN, lexer.RBRACKET:
			depth--
			continue
		case lexer.RBRACE:
			if depth == 0 {
				return false
			}
			depth--
			continue
		}
		if depth != 0 {
			continue
		}
		if statementOnlyToken(token.Type) {
			return true
		}
		// `fn Name(` declares a function; `fn(` is a lambda expression.
		if token.Type == lexer.FN && p.peekToken.Type == lexer.IDENT {
			return true
		}
	}
	return false
}

// statementOnlyToken reports tokens that can only begin or continue a
// statement, never an element expression.
// Rules: rules/foundations/grammar.md — § 67A(3).
func statementOnlyToken(t lexer.TokenType) bool {
	switch t {
	case lexer.RETURN, lexer.LET, lexer.STATIC, lexer.TYPE, lexer.UNIT, lexer.ENUM,
		lexer.STRUCT, lexer.UNION, lexer.INTERFACE, lexer.IMPL, lexer.EXTERN, lexer.IMPORT,
		lexer.MODULE, lexer.PROPERTY, lexer.DEFER, lexer.DISCARD, lexer.ASSERT, lexer.PANIC,
		lexer.IF, lexer.FOR, lexer.WHILE, lexer.SWITCH, lexer.SELECT, lexer.BREAK,
		lexer.CONTINUE, lexer.FALLTHROUGH, lexer.ASM, lexer.CANCEL,
		lexer.ASSIGN, lexer.DECLARE, lexer.INCREMENT, lexer.DECREMENT,
		lexer.PLUS_ASSIGN, lexer.MINUS_ASSIGN, lexer.ASTERISK_ASSIGN, lexer.SLASH_ASSIGN,
		lexer.PERCENT_ASSIGN, lexer.BIT_AND_ASSIGN, lexer.BIT_OR_ASSIGN, lexer.BIT_XOR_ASSIGN,
		lexer.SEMICOLON:
		return true
	}
	return false
}

// parseBraceExpression parses a `{` in a general expression position. A set
// literal is parsed in full. A statement block is a Sec 0.1.1 block
// expression (§ 67A), which this compiler does not parse yet: it is reported
// once as an implementation boundary and skipped as one balanced region.
//
// Rules:
//   - rules/foundations/grammar.md — §§ 67A(3), 72A
//   - rules/compiler/parser_recovery.md — "Bounded damage"
func (p *Parser) parseBraceExpression() ast.Expression {
	if p.braceOpensStatementBlock() {
		return p.parseBlockExpression(lexer.Token{})
	}
	literal := &ast.SetLiteral{Token: p.curToken, Open: p.curToken}
	return p.parseSetLiteralBody(literal)
}

// parseSetCollectionLiteral parses `set[T] { ... }` and
// `set[T, Capacity] { ... }` with the canonical collection type argument
// grammar. It returns nil when the bracket is not followed by a literal body,
// letting the caller roll back to ordinary indexing of a value named set.
//
// Rules:
//   - rules/foundations/grammar.md — § 72A(1), (3)
func (p *Parser) parseSetCollectionLiteral(identifier *ast.Identifier, bracketToken lexer.Token) ast.Expression {
	defer p.withRecoveryContext(RecoveryContextArrayLiteral)()
	ref := &ast.TypeReference{Token: identifier.Token, Name: identifier.Value}
	ref = p.parseCollectionShapedTypeReferenceArgs(ref, bracketToken)
	if ref == nil || ref.Invalid || p.curToken.Type != lexer.RBRACKET || p.peekToken.Type != lexer.LBRACE {
		return nil
	}
	p.nextToken()
	literal := &ast.SetLiteral{Token: identifier.Token, Type: ref, Open: p.curToken}
	return p.parseSetLiteralBody(literal)
}

// parseSetLiteralBody parses the comma-separated elements after the opening
// brace (the current token). Commas separate elements and a trailing comma
// is allowed after a nonempty list; newlines never replace commas. `{,}`,
// consecutive commas and a missing comma get one focused diagnostic; recovery
// skips to the matching closing brace but stops before a declaration that
// starts a new line, so the following declaration or enclosing body is kept.
//
// Rules:
//   - rules/foundations/grammar.md — § 72A(1)–(2)
//   - rules/compiler/parser_recovery.md — "Bounded damage"
func (p *Parser) parseSetLiteralBody(literal *ast.SetLiteral) ast.Expression {
	defer p.withRecoveryContext(RecoveryContextArrayLiteral)()
	p.skipPeekComments()
	if p.peekToken.Type == lexer.RBRACE {
		p.nextToken()
		literal.Close = p.curToken
		return literal
	}
	for {
		p.skipPeekComments()
		if p.peekToken.Type == lexer.COMMA {
			comma := p.peekToken
			p.addDiagnostic(compilerdiagnostics.ParserSetLiteralSeparator, comma, nil, &comma,
				"expected a set literal element before ',' at %d:%d", comma.Line, comma.Column)
			return p.recoverSetLiteral(literal)
		}
		if p.peekToken.Type == lexer.EOF {
			return p.recoverSetLiteral(literal)
		}
		p.nextToken()
		element := p.parseExpression(LOWEST)
		if element == nil {
			return p.recoverSetLiteral(literal)
		}
		literal.Elements = append(literal.Elements, element)
		p.skipPeekComments()
		switch p.peekToken.Type {
		case lexer.RBRACE:
			p.nextToken()
			literal.Close = p.curToken
			return literal
		case lexer.COMMA:
			p.nextToken()
			literal.Commas = append(literal.Commas, p.curToken)
			p.skipPeekComments()
			if p.peekToken.Type == lexer.RBRACE {
				literal.TrailingComma = true
				p.nextToken()
				literal.Close = p.curToken
				return literal
			}
		default:
			unexpected := p.peekToken
			p.addDiagnostic(compilerdiagnostics.ParserSetLiteralSeparator, unexpected, nil, &unexpected,
				"expected ',' between set literal elements, got %q at %d:%d", unexpected.Lexeme, unexpected.Line, unexpected.Column)
			return p.recoverSetLiteral(literal)
		}
	}
}

// recoverSetLiteral marks the literal invalid and skips to its matching
// closing brace, stopping before a declaration on a new line or EOF so the
// following declaration is retained.
// Rules: rules/compiler/parser_recovery.md — "Bounded damage".
func (p *Parser) recoverSetLiteral(literal *ast.SetLiteral) ast.Expression {
	literal.Invalid = true
	depth := 0
	for p.peekToken.Type != lexer.EOF {
		if depth == 0 && p.peekToken.Line > p.curToken.Line && isDeclarationStart(p.peekToken.Type) && p.peekToken.Type != lexer.LET {
			return literal
		}
		p.nextToken()
		switch p.curToken.Type {
		case lexer.LBRACE:
			depth++
		case lexer.RBRACE:
			if depth == 0 {
				literal.Close = p.curToken
				return literal
			}
			depth--
		}
	}
	return literal
}

// parseBlockExpression parses `{ statements }` with the current token on the
// opening brace (after `unsafe` when unsafeToken is set) as one block
// expression, then links every return that completes it: returns directly in
// its body or in nested statement blocks, but not returns inside a nested
// lambda, spawn body or block expression, which keep their own boundaries.
//
// Rules:
//   - rules/foundations/grammar.md — § 67A(1)–(4), § 48
func (p *Parser) parseBlockExpression(unsafeToken lexer.Token) ast.Expression {
	open := p.curToken
	body := p.parseStatementBlock("block expression")
	if body == nil {
		return &ast.InvalidExpression{Token: open}
	}
	block := &ast.BlockExpression{Token: open, Unsafe: unsafeToken, Open: open, Body: body}
	if unsafeToken.Type != "" {
		block.Token = unsafeToken
	}
	linkBlockExpressionReturns(body, open)
	return block
}

// linkBlockExpressionReturns marks the returns that complete the block
// expression opened at target. Nested callables (lambdas, spawn bodies) and
// nested block expressions are separate return boundaries.
// Rules: rules/foundations/grammar.md — § 67A(4).
func linkBlockExpressionReturns(body *ast.BlockStatement, target lexer.Token) {
	ast.Visit(body, func(node any) bool {
		switch node := node.(type) {
		case *ast.LambdaExpression, *ast.SpawnExpression, *ast.BlockExpression, *ast.FunctionDeclaration:
			return false
		case *ast.ReturnStatement:
			if node.BlockTarget.Type == "" {
				node.BlockTarget = target
			}
		}
		return true
	})
}
