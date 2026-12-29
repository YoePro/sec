package parser

import (
	"sec/internal/ast"
	compilerdiagnostics "sec/internal/diagnostics"
	"sec/internal/lexer"
)

// parseCaptureLambdaExpression parses copy, `<-` move, `ref` shared-borrow
// and `ref mut` mutable-borrow captures while diagnosing the removed
// `-> name` consuming spelling.
//
// Rules:
//   - rules/declarations/lambda-functions.md — §§15–20 "Capture forms"
//   - rules/foundations/grammar.md — "CaptureEntry"
//   - rules/corrections/applied/grammar-ownership-v2-correction-20260826.md — "Capture syntax"
//
// Recovery audit: Internal failures are retained by parseExpression as InvalidExpression
// with the primary diagnostic, real source region and recovery event; no
// committed source expression is published as an absent AST child.
// Rules: rules/compiler/parser_recovery.md §§7,11,14,31–32,37,63–66.
func (p *Parser) parseCaptureLambdaExpression() ast.Expression {
	defer p.withRecoveryContext(RecoveryContextLambda)()
	captures := []ast.LambdaCapture{}

	if !p.expectPeek(lexer.LPAREN) {
		return nil
	}
	captureOpen := p.curToken

	for p.peekToken.Type != lexer.RPAREN && p.peekToken.Type != lexer.EOF {
		if p.nextStartsIndependentStatement(captureOpen) {
			p.expectPeek(lexer.RPAREN)
			return nil
		}
		capture := ast.LambdaCapture{Mode: ast.LambdaCaptureCopy}
		switch p.peekToken.Type {
		case lexer.IDENT:
			p.nextToken()
			capture.Token = p.curToken
		case lexer.MOVE_ASSIGN:
			p.nextToken()
			capture.Token = p.curToken
			capture.Mode = ast.LambdaCaptureMove
			if !p.expectPeek(lexer.IDENT) {
				return nil
			}
		case lexer.REF:
			p.nextToken()
			capture.Token = p.curToken
			capture.Mode = ast.LambdaCaptureSharedBorrow
			if p.peekToken.Type == lexer.MUT {
				p.nextToken()
				capture.MutToken = p.curToken
				capture.Mode = ast.LambdaCaptureMutableBorrow
			}
			if !p.expectPeek(lexer.IDENT) {
				return nil
			}
		case lexer.CONSUME_ARROW:
			p.nextToken()
			capture.Token = p.curToken
			capture.Mode = ast.LambdaCaptureMove
			p.addError(
				"legacy consuming capture syntax '->' is not supported; use '<-' at %d:%d",
				p.curToken.Line,
				p.curToken.Column,
			)
			if !p.expectPeek(lexer.IDENT) {
				return nil
			}
		default:
			p.addError(
				"capture entry must be an identifier, '<-' identifier, 'ref' identifier or 'ref mut' identifier at %d:%d",
				p.peekToken.Line,
				p.peekToken.Column,
			)
			if !p.skipCaptureEntry() {
				return nil
			}
			if p.peekToken.Type == lexer.COMMA {
				p.nextToken()
			}
			continue
		}
		capture.Name = &ast.Identifier{Token: p.curToken, Value: p.curToken.Lexeme}
		if p.peekToken.Type != lexer.COMMA && p.peekToken.Type != lexer.RPAREN && p.peekToken.Type != lexer.EOF {
			// lambda-functions.md § 14: captures name bindings only.
			p.addError("capture entries name a local binding; arbitrary capture expressions are not part of Sec 0.1: bind the value first (`let value := ...`) and capture that binding at %d:%d", p.peekToken.Line, p.peekToken.Column)
			if !p.skipCaptureEntry() {
				return nil
			}
		} else {
			captures = append(captures, capture)
		}

		if p.peekToken.Type == lexer.COMMA {
			p.nextToken()
			continue
		}
	}

	if !p.expectPeek(lexer.RPAREN) {
		return nil
	}
	if !p.expectPeek(lexer.FN) {
		p.addError("capture must be followed by lambda at %d:%d", p.peekToken.Line, p.peekToken.Column)
		return nil
	}

	return p.parseLambdaExpression(captures, captureOpen)
}

// parseLambdaExpression retains the committed callable and its body when a
// missing return type can be represented by an invalid type before a real body.
// It never infers void or treats the invalid signature as a valid callable.
// Rules: rules/declarations/lambda-functions.md §2;
// rules/compiler/parser_recovery.md §§14.5,14.7,15,46.2.
// Recovery audit: Internal failures are retained by parseExpression as InvalidExpression
// with the primary diagnostic, real source region and recovery event; no
// committed source expression is published as an absent AST child.
// Rules: rules/compiler/parser_recovery.md §§7,11,14,31–32,37,63–66.
func (p *Parser) parseLambdaExpression(captures []ast.LambdaCapture, captureOpen lexer.Token) ast.Expression {
	defer p.withRecoveryContext(RecoveryContextLambda)()
	expr := &ast.LambdaExpression{Token: p.curToken, CaptureOpen: captureOpen, Captures: captures}

	if p.peekToken.Type == lexer.LBRACKET {
		// lambda-functions.md § 31: a lambda is one concrete callable; a
		// generic one would be a template. Skip the parameter list and keep
		// parsing the lambda.
		p.nextToken()
		p.addError("generic lambdas are not part of Sec 0.1; declare a named generic function and use a concrete specialization as the callable value at %d:%d", p.curToken.Line, p.curToken.Column)
		p.skipBalancedGroup(lexer.LBRACKET, lexer.RBRACKET)
	}
	if !p.expectPeek(lexer.LPAREN) {
		return nil
	}
	expr.ParameterOpen = p.curToken

	// Lambdas share the ordinary native typed pack grammar.
	// Rules: rules/declarations/lambda-functions.md — §§4,30.
	expr.Parameters = p.parseParameters(true)
	if expr.Parameters == nil {
		// The reported list is over. A body on the same line still belongs to
		// this lambda, so it is kept under an invalid signature.
		if !p.skipToBodyOnLine() {
			return nil
		}
		expr.Parameters = []*ast.Parameter{}
		expr.ReturnType = p.invalidTypeReference(p.peekToken, "")
	} else if !isTypeStart(p.peekToken.Type) {
		unexpected := p.peekToken
		if !p.unclosedParametersEndAt(unexpected) {
			p.addDiagnostic(compilerdiagnostics.ParserInvalidTypeReference, unexpected, nil, &unexpected,
				"lambda return type is required at %d:%d", unexpected.Line, unexpected.Column)
		}
		if unexpected.Type != lexer.LBRACE {
			return nil
		}
		expr.ReturnType = p.invalidTypeReference(unexpected, "")
	} else {
		p.nextToken()
		expr.ReturnType = p.parseTypeReference()
	}

	expr.ExecutionRequirements = p.parseExecutionRequirements()
	if p.peekToken.Type == lexer.ARROW {
		// lambda-functions.md § 2: a lambda always has a block body; the
		// expression shorthand is recovered as a block returning it.
		p.nextToken()
		arrow := p.curToken
		p.addError("lambda expression bodies are not part of Sec 0.1; write a block such as `{ return ... }` at %d:%d", arrow.Line, arrow.Column)
		var value ast.Expression
		if p.nextStartsIndependentStatement(arrow) {
			value = p.missingOperandExpression(arrow, p.peekToken)
		} else {
			p.nextToken()
			value = p.parseExpression(LOWEST)
		}
		if value == nil {
			return nil
		}
		expr.Body = &ast.BlockStatement{Token: arrow, EndToken: p.curToken, Statements: []ast.Statement{&ast.ReturnStatement{Token: arrow, Value: value}}}
		return expr
	}
	if p.rejectMLIRFunctionBody("a lambda cannot have an MLIR body; write it on a named unsafe function at %d:%d") {
		expr.Body = &ast.BlockStatement{Token: p.curToken, EndToken: p.curToken}
		return expr
	}
	expr.Body = p.parseFunctionBlockStatement()
	if expr.Body == nil {
		return nil
	}

	return expr
}
