package parser

import (
	"fmt"
	"strconv"
	"strings"

	"sec/internal/ast"
	compilerdiagnostics "sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/operators"
)

type precedence = operators.Precedence

const (
	LOWEST  = operators.Lowest
	OR      = operators.LogicalOr
	AND     = operators.LogicalAnd
	BIT_OR  = operators.BitwiseOr
	BIT_XOR = operators.BitwiseXor
	BIT_AND = operators.BitwiseAnd
	EQUALS  = operators.Equality
	COMPARE = operators.Comparison
	SHIFT   = operators.Shift
	SUM     = operators.Additive
	PRODUCT = operators.Multiplicative
	PREFIX  = operators.Prefix
	CALL    = operators.Postfix
	MEMBER  = operators.Member
)

// parseExpression parses a value-producing expression using Pratt parsing.
//
// The parser starts by parsing the expression prefix found at curToken.
// Examples of prefix expressions are:
//   - integer literals: 10
//   - float literals: 10.5
//   - string literals: "hello"
//   - boolean literals: true
//   - identifiers: value
//   - unary expressions: -value, !ok
//
// After the prefix expression has been parsed, the parser continues while the
// next token has stronger precedence than the current precedence level.
// This lets the parser correctly group expressions such as:
//
//	10 + 5 * 3
//
// as:
//
//	10 + (5 * 3)
//
// rather than:
//
//	(10 + 5) * 3
//
// This function should only validate expression syntax. It should not check
// whether identifiers exist, whether operators are valid for a type, or whether
// the resulting expression is type-correct. Those checks belong in semantic
// analysis.
// Rules: rules/foundations/grammar.md — Expressions; rules/tooling/formatter.md — §5.
func (p *Parser) parseExpressionCore(currentPrecedence precedence) ast.Expression {
	var left ast.Expression
	// Every intermediate operand of the Pratt loop (the prefix expression and
	// each infix, member, call, index and conversion node built on it) gets
	// its own syntax range, so the CST knows the complete expression tree and
	// not only the outermost envelope. Ranges are recorded only when a
	// formatter enabled them.
	start, diagnostics := p.curToken, len(p.diagnostics)

	switch p.curToken.Type {
	case lexer.IDENT, lexer.SELF:
		left = p.parseIdentifierExpression()

	case lexer.INT:
		left = p.parseQuantitySuffix(p.parseIntegerLiteral())

	case lexer.FLOAT:
		left = p.parseQuantitySuffix(p.parseFloatLiteral())

	case lexer.LT:
		left = p.parseUnitReferenceExpression()

	case lexer.STRING:
		left = p.parseStringLiteral()
	case lexer.RAW_STRING:
		left = p.parseRawStringLiteral()

	case lexer.CHAR:
		left = p.parseCharLiteral()

	case lexer.INTERPSTRING:
		left = p.parseInterpolatedStringLiteral()

	case lexer.TRUE, lexer.FALSE:
		left = p.parseBooleanLiteral()

	case lexer.NULL:
		// rules/platform/ffi.md §11; MD-024: the reserved raw-pointer sentinel
		// keeps its identifier-shaped AST so Sema validates its unsafe-only,
		// target-typed use in one place.
		left = &ast.Identifier{Token: p.curToken, Value: p.curToken.Lexeme}

	case lexer.PLUS, lexer.MINUS, lexer.NOT, lexer.BIT_NOT, lexer.MOVE_ASSIGN:
		left = p.parsePrefixExpression()

	case lexer.ASTERISK:
		// MD-063: prefix `*` dereferences a safe reference to its referent
		// Place; infix `*` stays multiplication. Postfix member, index and
		// call operators bind tighter, so `*r.Field` is `*(r.Field)`.
		left = p.parsePrefixExpression()

	case lexer.TRY:
		left = p.parseTryExpression()

	case lexer.NEW:
		left = p.parseNewExpression()

	case lexer.SPAWN:
		left = p.parseSpawnExpression()

	case lexer.AWAIT:
		left = p.parseAwaitExpression()

	case lexer.UNSAFE:
		left = p.parseUnsafeCallExpression()

	case lexer.MATCH:
		match := p.parseMatchExpression()
		if match == nil {
			return nil
		}
		left = match

	case lexer.FN:
		left = p.parseLambdaExpression(nil, lexer.Token{})

	case lexer.LBRACE:
		// grammar.md §§ 67A(3), 72A: a bare brace in a value position is a
		// set literal or, when it contains statements, a block expression.
		left = p.parseBraceExpression()

	case lexer.CAPTURE:
		left = p.parseCaptureLambdaExpression()

	case lexer.AT:
		// MD-030 § 5(2): an attribute is never an expression prefix; a
		// lambda's @noPanic is written on its own line before its `let`.
		if p.peekToken.Type == lexer.IDENT && (p.tokenAfterPeek() == lexer.FN || p.tokenAfterPeek() == lexer.CAPTURE) {
			attribute := p.peekToken
			if attribute.Lexeme == "noPanic" {
				p.addDiagnostic(compilerdiagnostics.AttributeNotAllowedOnTarget, p.curToken, nil, nil,
					"@%s cannot prefix a lambda expression; write it on its own line before the let that directly initializes the lambda at %d:%d", attribute.Lexeme, p.curToken.Line, p.curToken.Column)
			} else {
				// lambda-functions.md § 32: lambda expressions take no
				// attributes; only @noPanic attaches through its let.
				p.addDiagnostic(compilerdiagnostics.AttributeNotAllowedOnTarget, p.curToken, nil, nil,
					"lambda expressions do not accept attributes; remove @%s (only @noPanic may annotate a lambda, on its own line before the let that initializes it) at %d:%d", attribute.Lexeme, p.curToken.Line, p.curToken.Column)
			}
			p.nextToken()
			p.nextToken()
			if p.curToken.Type == lexer.CAPTURE {
				left = p.parseCaptureLambdaExpression()
			} else {
				left = p.parseLambdaExpression(nil, lexer.Token{})
			}
			break
		}
		left = p.parseRuntimeCallExpression()

	case lexer.LBRACKET:
		left = p.parseArrayLiteral()

	case lexer.REF:
		left = p.parseRefExpression()

	case lexer.LPAREN:
		left = p.parseGroupedExpression()

	case lexer.QUESTION:
		return p.parseReservedQuestionMarkExpression()

	case lexer.SWITCH, lexer.WHILE:
		return p.parseStatementInExpressionPosition()

	default:
		if p.curToken.Type == lexer.ILLEGAL {
			if diagnostic, ok := p.lexerDiagnosticForToken(p.curToken); ok {
				return p.invalidExpression(p.curToken, diagnostic.Message, diagnostic.ID)
			}
			if message, ok := numericSuffixMigrationMessage(p.curToken); ok {
				p.addDiagnostic(compilerdiagnostics.ParserInvalidExpression, p.curToken, nil, nil, "%s", message)
				return p.invalidExpression(p.curToken, message, compilerdiagnostics.ParserInvalidExpression)
			}
		}
		message := fmt.Sprintf(
			"no prefix parse function for %q at %d:%d",
			p.curToken.Type,
			p.curToken.Line,
			p.curToken.Column,
		)
		p.addDiagnostic(compilerdiagnostics.ParserInvalidExpression, p.curToken, nil, nil, "%s", message)
		invalid := p.invalidExpression(p.curToken, message, compilerdiagnostics.ParserInvalidExpression)
		if p.curToken.Type == lexer.IF {
			recovery := p.skipUnsupportedConditionalExpression()
			invalid.Recovery.Start = recovery.Start
			invalid.Recovery.End = recovery.End
			invalid.Recovery.Skipped = recovery.Skipped
		}
		return invalid
	}

	for p.peekToken.Type != lexer.EOF && currentPrecedence < p.peekPrecedence() {
		p.recordSyntaxRange(left, start, p.curToken, diagnostics)
		if left == nil {
			// A failed postfix form (such as `a[]`) yields no expression; a
			// following `.member` must not build on a missing receiver
			// (rules/compiler/parser_recovery.md — "Postfix expression").
			return nil
		}
		if p.stopBeforeBrace && p.peekToken.Type == lexer.LBRACE {
			return left
		}
		if p.dereferenceAssignmentLineAhead() {
			return left
		}
		if p.peekToken.Type == lexer.SPREAD {
			return p.parsePostfixSpread(left)
		}

		switch p.peekToken.Type {
		case lexer.LPAREN:
			p.nextToken()
			argumentsOpen := p.curToken
			left = p.parseConversionExpression(left)
			ast.SetArgumentsOpen(left, argumentsOpen)

		case lexer.IDENT:
			if p.contextualIsAhead() {
				p.nextToken()
				left = p.parseIsExpression(left)
				continue
			}
			if p.peekToken.Lexeme != contextualX && !p.contextualNotInAhead() {
				return left
			}
			p.nextToken()
			if p.curToken.Lexeme == contextualNot {
				left = p.parseNotInExpression(left)
			} else {
				left = p.parseInfixExpression(left)
			}

		case lexer.LBRACKET:
			p.nextToken()
			left = p.parseBracketExpression(left)

		case lexer.LBRACE:
			p.nextToken()
			left = p.parseStructLiteralExpression(left)

		case lexer.DOT:
			p.nextToken()
			left = p.parseMemberExpression(left)
			if _, invalid := left.(*ast.InvalidExpression); invalid {
				return left
			}

		case lexer.PLUS,
			lexer.MINUS,
			lexer.SLASH,
			lexer.ASTERISK,
			lexer.PERCENT,
			lexer.BIT_AND,
			lexer.BIT_OR,
			lexer.BIT_XOR,
			lexer.SHIFT_LEFT,
			lexer.SHIFT_RIGHT,
			lexer.EQ,
			lexer.NEQ,
			lexer.AND,
			lexer.OR,
			lexer.LT,
			lexer.LTE,
			lexer.GT,
			lexer.GTE,
			lexer.IN:

			p.nextToken()
			if p.curToken.Type == lexer.IN {
				left = p.parseInExpression(left)
			} else {
				left = p.parseInfixExpression(left)
			}

		default:
			return left
		}
	}

	return left
}

// skipUnsupportedConditionalExpression keeps a currently unsupported `if`
// expression from breaking the surrounding statement and declaration shape.
// It consumes the complete if/else-if/else chain but leaves the next sibling
// statement untouched.
func (p *Parser) skipUnsupportedConditionalExpression() RecoveryEvent {
	start := p.curToken
	end := start
	skipped := 1
	delimiters := newDelimiterStack()
	seenBody := false
	allowContinuation := false

	for p.peekToken.Type != lexer.EOF {
		if delimiters.empty() && seenBody {
			if p.peekToken.Type == lexer.ELSE {
				p.nextToken()
				end = p.curToken
				skipped++
				allowContinuation = true
				continue
			}
			if !allowContinuation {
				break
			}
		}

		if !delimiters.canConsume(p.peekToken.Type) {
			break
		}
		p.nextToken()
		end = p.curToken
		skipped++
		if p.curToken.Type == lexer.LBRACE {
			seenBody = true
			allowContinuation = false
		}
		delimiters.consume(p.curToken.Type)
	}

	return p.recordSkippedRecovery(start, end, skipped, RecoveryProbable)
}

// parseNewExpression parses committed lifecycle construction syntax and keeps
// the NewExpression when its target type or argument list is recoverably
// invalid, allowing later statements to remain in the tree.
//
// Rules:
//   - rules/foundations/grammar.md — "Impl declaration", NewExpression production
//   - rules/compiler/parser_recovery.md — "Invalid AST nodes", "Nil use"
func (p *Parser) parseNewExpression() ast.Expression {
	defer p.withRecoveryContext(RecoveryContextNew)()
	expr := &ast.NewExpression{Token: p.curToken}
	if !p.expectPeekTypeStart() {
		expr.Type = p.invalidTypeReference(p.peekToken, "")
		return expr
	}
	expr.Type = p.parseTypeReference()
	if expr.Type == nil {
		expr.Type = p.invalidTypeReference(p.curToken, "")
	}
	if !p.expectPeek(lexer.LPAREN) {
		p.addError("new construction requires an argument list at %d:%d", p.peekToken.Line, p.peekToken.Column)
		return expr
	}
	expr.ArgumentsOpen = p.curToken
	arguments, ok := p.parseCallArguments()
	if !ok {
		return expr
	}
	expr.Arguments = arguments
	expr.ArgumentsClose = p.curToken
	return expr
}

func numericSuffixMigrationMessage(token lexer.Token) (string, bool) {
	if token.Lexeme == "" {
		return "", false
	}
	replacements := map[byte]struct {
		newSuffix string
		family    string
	}{
		'c': {newSuffix: "t", family: "char"},
		'd': {newSuffix: "m", family: "decimal"},
		'f': {newSuffix: "g", family: "binary float"},
	}
	replacement, ok := replacements[token.Lexeme[len(token.Lexeme)-1]]
	if !ok {
		return "", false
	}
	return fmt.Sprintf(
		"literal suffix '%c' was replaced by '%s' for %s at %d:%d",
		token.Lexeme[len(token.Lexeme)-1], replacement.newSuffix,
		replacement.family, token.Line, token.Column,
	), true
}

// parseCaptureLambdaExpression parses copy, `<-` move, `ref` shared-borrow
// and `ref mut` mutable-borrow captures while diagnosing the removed
// `-> name` consuming spelling.
//
// Rules:
//   - rules/declarations/lambda-functions.md — §§15–20 "Capture forms"
//   - rules/foundations/grammar.md — "CaptureEntry"
//   - rules/corrections/applied/grammar-ownership-v2-correction-20260826.md — "Capture syntax"
func (p *Parser) parseCaptureLambdaExpression() ast.Expression {
	defer p.withRecoveryContext(RecoveryContextLambda)()
	captures := []ast.LambdaCapture{}

	if !p.expectPeek(lexer.LPAREN) {
		return nil
	}
	captureOpen := p.curToken

	for p.peekToken.Type != lexer.RPAREN && p.peekToken.Type != lexer.EOF {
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
		return nil
	}

	if !isTypeStart(p.peekToken.Type) {
		unexpected := p.peekToken
		p.addDiagnostic(compilerdiagnostics.ParserInvalidTypeReference, unexpected, nil, &unexpected,
			"lambda return type is required at %d:%d", unexpected.Line, unexpected.Column)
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
		p.nextToken()
		value := p.parseExpression(LOWEST)
		if value == nil {
			return nil
		}
		expr.Body = &ast.BlockStatement{Token: arrow, EndToken: p.curToken, Statements: []ast.Statement{&ast.ReturnStatement{Token: arrow, Value: value}}}
		return expr
	}
	expr.Body = p.parseFunctionBlockStatement()
	if expr.Body == nil {
		return nil
	}

	return expr
}

func (p *Parser) parseMatchExpression() *ast.MatchExpression {
	defer p.withRecoveryContext(RecoveryContextMatch)()
	expr := &ast.MatchExpression{Token: p.curToken}
	previousArmsProduceValue := p.matchArmsProduceValue
	p.matchArmsProduceValue = !p.nextMatchIsStatement
	p.nextMatchIsStatement = false
	defer func() { p.matchArmsProduceValue = previousArmsProduceValue }()
	p.nextToken()

	previousStopBeforeBrace := p.stopBeforeBrace
	p.stopBeforeBrace = true
	expr.Subject = p.parseExpression(PREFIX)
	p.stopBeforeBrace = previousStopBeforeBrace
	if expr.Subject == nil {
		return nil
	}

	if p.peekToken.Type != lexer.LBRACE {
		p.addError("expected '{' after match expression at %d:%d", p.peekToken.Line, p.peekToken.Column)
		return nil
	}
	p.nextToken()

	expr.Arms = p.parseMatchArmBlock()
	if expr.Arms == nil {
		return nil
	}
	return expr
}

// parseMatchArmBlock retains every parsed or recovered arm when the closing
// brace is missing at EOF. The diagnostic still makes the ParseResult invalid;
// the partial slice exists for tooling and later recovery-aware consumers.
//
// Rules:
//   - rules/compiler/parser_recovery.md — "Block recovery"
//   - rules/compiler/parser_recovery.md — "Nil use"
//   - rules/foundations/grammar.md — "Match expression"
func (p *Parser) parseMatchArmBlock() []*ast.MatchArm {
	defer p.withRecoveryContext(RecoveryContextBlock)()
	arms := []*ast.MatchArm{}
	previousContext := p.recoveryContext
	p.recoveryContext = RecoveryContextMatchArm
	defer func() { p.recoveryContext = previousContext }()

	for {
		p.endRecoveryEpisode()
		p.nextToken()
		if p.curToken.Type == lexer.RBRACE {
			return arms
		}
		if p.curToken.Type == lexer.EOF {
			p.addError("unterminated match block")
			return arms
		}
		if p.curToken.Type == lexer.COMMENT {
			continue
		}

		start := p.curToken
		diagnosticStart := len(p.diagnostics)
		arm := p.parseMatchArm()
		if arm == nil {
			recovery := p.skipMatchArm(start)
			pattern := p.invalidMatchPattern(start, diagnosticStart, recovery)
			arms = append(arms, &ast.MatchArm{
				Token: start, Pattern: pattern, Invalid: true, Recovery: pattern.Recovery,
			})
			continue
		}
		arms = append(arms, arm)
		p.endRecoveryEpisode()
	}
}

func (p *Parser) parseMatchArm() *ast.MatchArm {
	defer p.withRecoveryContext(RecoveryContextMatchArm)()
	arm := &ast.MatchArm{Token: p.curToken}
	arm.Pattern = p.parseMatchPattern()
	if arm.Pattern == nil {
		return nil
	}

	if p.peekToken.Type == lexer.WHERE {
		p.nextToken()
		arm.WhereToken = p.curToken
		p.nextToken()
		previousConditionContext := p.conditionContext
		p.conditionContext = "match guard"
		guard := p.parseExpression(LOWEST)
		p.conditionContext = previousConditionContext
		if guard == nil {
			return nil
		}
		if p.peekToken.Type == lexer.ASSIGN {
			// diagnostics.md § 23(5): a match guard is a bool condition.
			guard = p.assignmentConditionPlaceholder(guard)
			p.reportAssignmentInCondition("match guard", p.peekToken, []lexer.TokenType{lexer.ARROW})
			p.skipAssignmentConditionRest(lexer.ARROW)
		}
		arm.Guard = guard
	}

	if p.peekToken.Type != lexer.ARROW {
		p.addError("expected '=>' after match pattern at %d:%d", p.peekToken.Line, p.peekToken.Column)
		return nil
	}
	p.nextToken()
	arm.ArrowToken = p.curToken

	switch p.peekToken.Type {
	case lexer.LBRACE:
		p.nextToken()
		// In expression-match result position a block arm ends with its
		// contextual value expression, including forms that start no
		// statement such as a literal, a sign or a move expression.
		// Rules: rules/foundations/grammar.md — § 56(2) "Match arms",
		// § 87(1) "Move expression".
		p.allowFinalBlockValue = p.matchArmsProduceValue
		arm.BlockBody = p.parseStatementBlock("match arm")
		p.allowFinalBlockValue = false
	case lexer.RETURN:
		p.nextToken()
		returnStmt := p.parseReturnStatement()
		if returnStmt == nil {
			return nil
		}
		arm.ReturnBody = returnStmt.(*ast.ReturnStatement)
	default:
		p.nextToken()
		body := p.parseExpression(LOWEST)
		if body == nil {
			return nil
		}
		arm.Body = body
	}

	return arm
}

// parseMatchPattern parses Sec's closed match-pattern grammar and rejects
// expression-like spellings before semantic variant resolution.
//
// Rules:
//   - rules/control-flow/flowcontrol_match.md — "Variant patterns"
//   - rules/control-flow/flowcontrol_match.md — "Whole-payload binding"
//   - rules/declarations/unions.md — "match"
func (p *Parser) parseMatchPattern() *ast.MatchPattern {
	start := p.curToken
	if start.Type == lexer.UNDERSCORE {
		return &ast.MatchPattern{Token: start, Kind: ast.MatchPatternCatchAll}
	}
	if start.Type != lexer.IDENT {
		p.addCanonicalMatchPatternError(start)
		return nil
	}
	if start.Lexeme == contextualEmpty {
		if p.peekToken.Type == lexer.DOT || p.peekToken.Type == lexer.LPAREN || p.peekToken.Type == lexer.LBRACE {
			p.addError("the compiler-known empty match pattern cannot be qualified or bind a payload at %d:%d", start.Line, start.Column)
			return nil
		}
		return &ast.MatchPattern{Token: start, Kind: ast.MatchPatternEmpty, Name: contextualEmpty}
	}

	parts := []string{start.Lexeme}
	for p.peekToken.Type == lexer.DOT {
		p.nextToken()
		if !p.expectPeek(lexer.IDENT) {
			p.addError("expected variant name after '.' in match pattern at %d:%d", p.peekToken.Line, p.peekToken.Column)
			return nil
		}
		parts = append(parts, p.curToken.Lexeme)
	}
	pattern := &ast.MatchPattern{Token: start, Kind: ast.MatchPatternVariant, Name: strings.Join(parts, "."), NameToken: p.curToken}
	switch p.peekToken.Type {
	case lexer.LPAREN:
		p.nextToken()
		p.nextToken()
		if p.curToken.Type == lexer.RPAREN {
			p.addError(
				"match variant %s cannot use empty payload parentheses; write %s for a payload-less variant or %s(binding) for a payload-bearing variant at %d:%d",
				pattern.Name,
				pattern.Name,
				pattern.Name,
				p.curToken.Line,
				p.curToken.Column,
			)
			return nil
		}
		// Error selection: `Err(ErrorType.Variant)`, `Err(.Variant)` and their
		// shallow payload forms; Sema decides whether the subject's error
		// channel permits them.
		if pattern.Name == "Err" && (p.curToken.Type == lexer.DOT || p.curToken.Type == lexer.IDENT && p.peekToken.Type == lexer.DOT) {
			if !p.parseErrorSelection(pattern) {
				p.skipRejectedMatchPayload()
				return nil
			}
			return pattern
		}
		pattern.Binding = p.parseMatchPatternBinding()
		if pattern.Binding == nil {
			p.skipRejectedMatchPayload()
			return nil
		}
		if p.peekToken.Type != lexer.RPAREN {
			if p.peekToken.Type == lexer.LPAREN || p.peekToken.Type == lexer.DOT {
				p.addError("nested match patterns are not part of Sec 0.1; bind the payload and use a where guard or another match at %d:%d", p.peekToken.Line, p.peekToken.Column)
			} else {
				p.addError("match variant payload must contain exactly one binding at %d:%d", p.peekToken.Line, p.peekToken.Column)
			}
			p.skipRejectedMatchPayload()
			return nil
		}
		p.nextToken()
	case lexer.LBRACE:
		p.nextToken()
		pattern.Kind = ast.MatchPatternFields
		pattern.Fields = p.parseMatchFieldPatterns()
		if pattern.Fields == nil {
			return nil
		}
	}
	return pattern
}

// parseErrorSelection parses the ErrorSelection of an ErrPattern after
// `Err(`, with the current token at its first token: a qualified
// `ErrorType.Variant` or contextual `.Variant`, an optional single payload
// binding `(binding)` or shallow field pattern `{ ... }`, and the closing `)`.
// The braces of a field pattern are not a handler list, match body or arm
// body.
//
// Rules:
//   - rules/foundations/grammar.md — "Try expression" (ErrPattern, MD-029)
//   - rules/errors/errorhandling.md — § 15.3
//   - rules/compiler/parser_recovery.md — "Match recovery", "Error patterns"
func (p *Parser) parseErrorSelection(pattern *ast.MatchPattern) bool {
	if p.curToken.Type == lexer.DOT {
		if !p.expectPeek(lexer.IDENT) {
			return false
		}
		pattern.ContextualErrorVariant = &ast.Identifier{Token: p.curToken, Value: p.curToken.Lexeme}
	} else {
		owner := &ast.Identifier{Token: p.curToken, Value: p.curToken.Lexeme}
		p.nextToken()
		if !p.expectPeek(lexer.IDENT) {
			return false
		}
		pattern.ErrorVariant = &ast.MemberExpression{Token: owner.Token, Object: owner, Property: &ast.Identifier{Token: p.curToken, Value: p.curToken.Lexeme}}
	}
	variant := p.curToken
	switch p.peekToken.Type {
	case lexer.LPAREN:
		p.nextToken()
		p.nextToken()
		payload := &ast.MatchPattern{Token: variant, Kind: ast.MatchPatternVariant, Name: variant.Lexeme, NameToken: variant}
		payload.Binding = p.parseMatchPatternBinding()
		if payload.Binding == nil {
			return false
		}
		if p.peekToken.Type != lexer.RPAREN {
			p.addError("an error variant payload pattern contains exactly one binding; nested patterns are not part of Sec 0.1 at %d:%d", p.peekToken.Line, p.peekToken.Column)
			return false
		}
		p.nextToken()
		pattern.ErrorPayload = payload
	case lexer.LBRACE:
		p.nextToken()
		payload := &ast.MatchPattern{Token: variant, Kind: ast.MatchPatternFields, Name: variant.Lexeme, NameToken: variant}
		payload.Fields = p.parseMatchFieldPatterns()
		if payload.Fields == nil {
			return false
		}
		pattern.ErrorPayload = payload
	}
	return p.expectPeek(lexer.RPAREN)
}

// looksLikeStructuredErrPattern reports, at `Err` with `(` as the peek token,
// an MD-029 selection that the expression grammar cannot carry: a leading
// `.Variant`, or `ErrorType.Variant` followed by `(` or `{`.
func (p *Parser) looksLikeStructuredErrPattern() bool {
	if p.curToken.Type != lexer.IDENT || p.curToken.Lexeme != "Err" || p.peekToken.Type != lexer.LPAREN {
		return false
	}
	state := p.l.Snapshot()
	defer p.l.Restore(state)
	first := p.l.NextToken()
	if first.Type == lexer.DOT {
		return true
	}
	if first.Type != lexer.IDENT || p.l.NextToken().Type != lexer.DOT || p.l.NextToken().Type != lexer.IDENT {
		return false
	}
	next := p.l.NextToken().Type
	return next == lexer.LPAREN || next == lexer.LBRACE
}

func (p *Parser) parseMatchPatternBinding() *ast.MatchPatternBinding {
	binding := &ast.MatchPatternBinding{Token: p.curToken, Mode: ast.MatchBindingValue}
	if p.curToken.Type == lexer.LPAREN {
		p.addError("nested match patterns are not part of Sec 0.1; bind the payload and use another match at %d:%d", p.curToken.Line, p.curToken.Column)
		return nil
	}
	if p.curToken.Type == lexer.REF {
		binding.Mode = ast.MatchBindingSharedRef
		if p.peekToken.Type == lexer.MUT {
			p.nextToken()
			binding.Mode = ast.MatchBindingMutableRef
		}
		if p.peekToken.Type == lexer.NEW {
			p.reportNewKeywordName(p.peekToken, "a match binding name")
			return nil
		}
		if p.peekToken.Type != lexer.IDENT {
			p.addError("match payload reference must bind an identifier at %d:%d", p.peekToken.Line, p.peekToken.Column)
			return nil
		}
		p.nextToken()
	}
	if p.curToken.Type == lexer.NEW {
		p.reportNewKeywordName(p.curToken, "a match binding name")
		return nil
	}
	if p.curToken.Type != lexer.IDENT && p.curToken.Type != lexer.UNDERSCORE {
		p.addError("match payload must bind an identifier, ref identifier, ref mut identifier, or _ at %d:%d", p.curToken.Line, p.curToken.Column)
		return nil
	}
	binding.Name = &ast.Identifier{Token: p.curToken, Value: p.curToken.Lexeme}
	return binding
}

func (p *Parser) parseMatchFieldPatterns() []*ast.MatchFieldPattern {
	fields := []*ast.MatchFieldPattern{}
	for p.peekToken.Type != lexer.RBRACE && p.peekToken.Type != lexer.EOF {
		p.nextToken()
		if p.curToken.Type != lexer.IDENT {
			p.addError("expected field name in shallow match pattern at %d:%d", p.curToken.Line, p.curToken.Column)
			return nil
		}
		fieldName := &ast.Identifier{Token: p.curToken, Value: p.curToken.Lexeme}
		field := &ast.MatchFieldPattern{Token: p.curToken, Field: fieldName}
		if p.peekToken.Type == lexer.COLON {
			p.nextToken()
			p.nextToken()
			field.Binding = p.parseMatchPatternBinding()
			if field.Binding == nil {
				return nil
			}
		} else {
			field.Binding = &ast.MatchPatternBinding{Token: fieldName.Token, Name: &ast.Identifier{Token: fieldName.Token, Value: fieldName.Value}, Mode: ast.MatchBindingValue}
		}
		fields = append(fields, field)
		switch p.peekToken.Type {
		case lexer.COMMA:
			p.nextToken()
		case lexer.RBRACE:
		default:
			if p.peekToken.Line <= p.curToken.Line {
				p.addError("expected ',' or '}' after match field pattern at %d:%d", p.peekToken.Line, p.peekToken.Column)
				return nil
			}
		}
	}
	if p.peekToken.Type != lexer.RBRACE {
		p.addError("unterminated shallow match field pattern")
		return nil
	}
	p.nextToken()
	return fields
}

func (p *Parser) addCanonicalMatchPatternError(token lexer.Token) {
	switch token.Type {
	case lexer.TRUE, lexer.FALSE:
		p.addError("boolean match patterns are not part of Sec 0.1; use if/else at %d:%d", token.Line, token.Column)
	case lexer.INT, lexer.FLOAT, lexer.STRING, lexer.CHAR:
		p.addError("literal and range match patterns are not part of Sec 0.1; use switch at %d:%d", token.Line, token.Column)
	default:
		p.addError("expected _, empty, or a variant pattern at %d:%d", token.Line, token.Column)
	}
}

func (p *Parser) skipMatchArm(start lexer.Token) RecoveryEvent {
	return p.skipPatternEntry(start)
}

func (p *Parser) parseAwaitExpression() ast.Expression {
	defer p.withRecoveryContext(RecoveryContextAwait)()
	expr := &ast.AwaitExpression{Token: p.curToken}
	p.nextToken()
	expr.Value = p.parseExpression(PREFIX)
	if expr.Value == nil {
		return nil
	}
	return expr
}

// parseUnsafeCallExpression parses the direct single-call authorization
// `unsafe Call(...)`. The prefix binds to the following complete call at
// prefix precedence, so `unsafe p.Read() + Other()` authorizes only
// `p.Read()`; any other operand is rejected instead of widening the scope.
//
// Rules:
//   - rules/foundations/grammar.md — UnsafeCallExpression (MD-079)
//   - rules/memory/unsafe.md — § 4 single-operation syntax
func (p *Parser) parseUnsafeCallExpression() ast.Expression {
	defer p.withRecoveryContext(RecoveryContextUnsafe)()
	marker := p.curToken
	if p.peekToken.Type == lexer.EOF || p.peekToken.Type == lexer.SEMICOLON || p.peekToken.Type == lexer.RBRACE || p.peekToken.Line != marker.Line {
		message := "`unsafe` must be followed by a block or by the single call it authorizes"
		p.addDiagnostic(compilerdiagnostics.ParserInvalidExpression, marker, nil, nil, "%s", message)
		return p.invalidExpression(marker, message, compilerdiagnostics.ParserInvalidExpression)
	}
	if p.peekToken.Type == lexer.LBRACE {
		// grammar.md § 67A(2), (3): `unsafe {` in an expression position is
		// always an unsafe block expression, never a set literal.
		p.nextToken()
		return p.parseBlockExpression(marker)
	}
	p.nextToken()
	value := p.parseExpression(PREFIX)
	if value == nil {
		return nil
	}
	call, ok := value.(*ast.CallExpression)
	if !ok || call.HasUnsafePrefix() {
		message := "`unsafe` without a block authorizes exactly one call; write `unsafe Call(...)` or use `unsafe { ... }` for other operations"
		p.addDiagnostic(compilerdiagnostics.ParserInvalidExpression, marker, nil, nil, "%s", message)
		return p.invalidExpression(marker, message, compilerdiagnostics.ParserInvalidExpression)
	}
	call.Unsafe = marker
	return call
}

func (p *Parser) parseConversionExpression(left ast.Expression) ast.Expression {
	defer p.withRecoveryContext(RecoveryContextExpression)()
	ident, ok := left.(*ast.Identifier)
	if !ok {
		member, memberOK := left.(*ast.MemberExpression)
		if memberOK {
			args, ok := p.parseCallArguments()
			if !ok {
				return nil
			}
			return &ast.CallExpression{
				Token:     member.Token,
				Callee:    member,
				Arguments: args,
			}
		}

		args, ok := p.parseCallArguments()
		if !ok {
			return nil
		}
		return &ast.CallExpression{
			Token:     expressionToken(left),
			Callee:    left,
			Arguments: args,
		}
	}

	args, ok := p.parseCallArguments()
	if !ok {
		return nil
	}

	if ident.Value == "Ok" || ident.Value == "Err" {
		if ident.Value == "Ok" && len(args) == 0 {
			return &ast.OkExpression{Token: ident.Token, Arguments: args}
		}
		if ident.Value == "Ok" {
			var value ast.Expression
			if len(args) > 0 {
				value = args[0]
			}
			return &ast.OkExpression{Token: ident.Token, Value: value, Arguments: args}
		}
		var value ast.Expression
		if len(args) > 0 {
			value = args[0]
		}
		return &ast.ErrExpression{Token: ident.Token, Value: value, Arguments: args}
	}

	return &ast.CallExpression{
		Token:     ident.Token,
		Callee:    ident,
		Function:  ident,
		Arguments: args,
	}
}

// parseExplicitGenericCallExpression parses attached generic call arguments and
// concrete generic nominal owners used by member values such as E[T].Member.
//
// Rules:
//   - rules/declarations/generics.md — "Generic arguments"
//   - rules/declarations/generics.md — §§9,18,20 (owner and method argument lists)
//   - rules/declarations/generics.md — "Generic enums"
//   - rules/compiler/parser_recovery.md — "Generic argument recovery"
func (p *Parser) parseExplicitGenericCallExpression(left ast.Expression) ast.Expression {
	defer p.withRecoveryContext(RecoveryContextGenericArguments)()
	bracketToken := p.curToken
	if identifier, ok := left.(*ast.Identifier); ok && identifier.Value == "list" {
		return p.parseListCollectionLiteral(identifier, bracketToken)
	}
	if identifier, ok := left.(*ast.Identifier); ok && identifier.Value == "set" {
		// grammar.md § 72A(3): `set[T] { ... }` is a set literal, never
		// struct construction; without a body it stays ordinary indexing.
		if literal := p.parseSetCollectionLiteral(identifier, bracketToken); literal != nil {
			return literal
		}
		return nil
	}
	if identifier, ok := left.(*ast.Identifier); ok && isShapedMetadataLiteralType(identifier.Value) {
		// MD-016: `Shape[3] { 2, 0, 4 }` — the bracket carries the
		// compile-time cardinality, parsed like the type form.
		ref := p.parseCollectionShapedTypeReferenceArgs(&ast.TypeReference{Token: identifier.Token, Name: identifier.Value}, bracketToken)
		if ref.Invalid || p.peekToken.Type != lexer.LBRACE {
			return nil
		}
		p.nextToken()
		return p.parseStructLiteralWithType(ref)
	}
	typeArgs := p.parseTypeArgs()
	if p.curToken.Type != lexer.RBRACKET {
		// A bracket expression is parsed speculatively because an ordinary
		// expression index has the same opening syntax. Let the caller roll the
		// attempt back unless a complete type-argument list established generic
		// ownership.
		return nil
	}

	if p.peekToken.Type == lexer.LBRACE {
		ref, ok := typeReferenceFromExpression(left)
		if !ok {
			p.addError(
				"expected struct literal type before generic arguments at %d:%d",
				p.curToken.Line,
				p.curToken.Column,
			)
			return nil
		}
		ref.TypeArgs = typeArgs
		ref.TypeArgumentOpen = bracketToken
		ref.TypeArgumentClose = p.curToken
		p.nextToken()
		return p.parseStructLiteralWithType(ref)
	}

	if p.peekToken.Type == lexer.DOT {
		for _, typeArg := range typeArgs {
			if typeArg == nil || typeArg.Invalid {
				// An invalid bracket payload followed by member access remains
				// ambiguous with indexing or slicing. Do not claim generic
				// ownership until Sema has a structurally valid type list.
				return nil
			}
		}
		p.nextToken()
		member := p.parseMemberExpression(left)
		if member == nil {
			return nil
		}
		if p.peekToken.Type != lexer.LPAREN {
			// Generic enum members and payload-less generic union variants are
			// values rather than calls. The token sequence is ambiguous with an
			// indexed value member, so retain both interpretations for Sema.
			memberExpr, ok := member.(*ast.MemberExpression)
			if !ok {
				return nil
			}
			memberExpr.OwnerGenericArguments = typeArgs
			if len(typeArgs) == 1 && typeArgs[0] != nil && len(typeArgs[0].TypeArgs) == 0 && typeArgs[0].ElementType == nil {
				memberExpr.Object = &ast.IndexExpression{
					Token: bracketToken,
					Left:  left,
					Index: &ast.Identifier{Token: typeArgs[0].Token, Value: typeArgs[0].Name},
				}
			}
			return memberExpr
		}
		p.nextToken()
		argumentsOpen := p.curToken
		// The bracket list before the dot belongs to the owner; a later
		// Method[U] list belongs to the method (generics.md §§9,18,20).
		if selected, ok := member.(*ast.MemberExpression); ok {
			selected.OwnerGenericArguments = typeArgs
		}
		args, ok := p.parseCallArguments()
		if !ok {
			return nil
		}
		return &ast.CallExpression{
			ArgumentsOpen: argumentsOpen,
			Token:         expressionToken(member),
			Callee:        member,
			Arguments:     args,
		}
	}

	if p.peekToken.Type != lexer.LPAREN {
		p.addError(
			"generic arguments must be followed by call at %d:%d",
			p.peekToken.Line,
			p.peekToken.Column,
		)
		return nil
	}
	p.nextToken()
	argumentsOpen := p.curToken

	args, ok := p.parseCallArguments()
	if !ok {
		return nil
	}

	switch callee := left.(type) {
	case *ast.Identifier:
		return &ast.CallExpression{
			ArgumentsOpen:    argumentsOpen,
			Token:            callee.Token,
			Callee:           callee,
			Function:         callee,
			GenericArguments: typeArgs,
			Arguments:        args,
		}
	case *ast.MemberExpression:
		return &ast.CallExpression{
			ArgumentsOpen:    argumentsOpen,
			Token:            callee.Token,
			Callee:           callee,
			GenericArguments: typeArgs,
			Arguments:        args,
		}
	default:
		p.addError(
			"expected callable before generic arguments at %d:%d",
			p.curToken.Line,
			p.curToken.Column,
		)
		return nil
	}
}

func (p *Parser) parseBracketExpression(left ast.Expression) ast.Expression {
	defer p.withRecoveryContext(RecoveryContextIndexSlice)()
	curToken := p.curToken
	peekToken := p.peekToken
	lexerState := p.l.Snapshot()
	errorCount := len(p.errors)
	warningCount := len(p.warnings)

	if identifier, ok := left.(*ast.Identifier); ok && identifier.Value == contextualBit {
		if extraction := p.parseBitExtractionExpression(identifier); extraction != nil {
			return extraction
		}
		p.curToken = curToken
		p.peekToken = peekToken
		p.l.Restore(lexerState)
		p.rollbackErrors(errorCount)
		p.warnings = p.warnings[:warningCount]
	}

	generic := p.parseExplicitGenericCallExpression(left)
	if generic != nil {
		return generic
	}
	if p.curToken.Type != lexer.RBRACKET || p.peekToken.Type != lexer.LPAREN {
		p.curToken = curToken
		p.peekToken = peekToken
		p.l.Restore(lexerState)
		p.rollbackErrors(errorCount)
		p.warnings = p.warnings[:warningCount]
		return p.parseIndexOrSliceExpression(left)
	}
	return generic
}

// parseArrayLiteral retains completed array elements when EOF provides a safe
// synchronization boundary. The missing bracket is still emitted as a
// structured virtual-token repair, so recovery helps tooling without making
// the incomplete literal valid source.
//
// Rules:
//   - rules/compiler/parser_recovery.md — "Array-literal recovery"
//   - rules/compiler/parser_recovery.md — "Recovery goals"
func (p *Parser) parseArrayLiteral() ast.Expression {
	defer p.withRecoveryContext(RecoveryContextArrayLiteral)()
	lit := &ast.ArrayLiteral{Token: p.curToken}

	p.skipPeekComments()
	if p.peekToken.Type == lexer.RBRACKET {
		p.nextToken()
		return lit
	}

	for {
		p.nextToken()
		element := p.parseExpression(LOWEST)
		if element == nil {
			return nil
		}
		if p.peekToken.Type == lexer.RANGE || p.peekToken.Type == lexer.RANGE_EXCLUSIVE {
			element = p.parseRangeSegment(element)
		}
		if _, alreadySpread := element.(*ast.SpreadExpression); !alreadySpread && p.peekToken.Type == lexer.SPREAD {
			p.nextToken()
			element = &ast.SpreadExpression{Token: p.curToken, Value: element}
		}
		lit.Elements = append(lit.Elements, element)
		elementEnd := p.curToken
		p.skipPeekComments()

		switch p.peekToken.Type {
		case lexer.COMMA:
			p.nextToken()
			p.skipPeekComments()
			if p.peekToken.Type == lexer.RBRACKET {
				p.nextToken()
				return lit
			}
		case lexer.RBRACKET:
			p.nextToken()
			return lit
		case lexer.EOF:
			// The failed expectation records a virtual ] at EOF while the
			// retained literal keeps all elements parsed before that boundary.
			p.expectPeek(lexer.RBRACKET)
			return lit
		default:
			if p.isExpressionStart(p.peekToken.Type) && nextItemOnLaterLine(elementEnd, p.peekToken) {
				p.recoverMissingSeparator(elementEnd, p.peekToken, "]", "array literal element")
				continue
			}
			p.addError("expected ',' or ']' after array literal element at %d:%d", p.peekToken.Line, p.peekToken.Column)
			return nil
		}
	}
}

// parseIndexOrSliceExpression retains a completed or explicitly invalid index
// when EOF is the unambiguous boundary for a missing closing bracket. The
// parser error and virtual closer remain authoritative, so the partial node is
// tooling input and never turns malformed source into valid compilation input.
//
// Rules:
//   - rules/compiler/parser_recovery.md — "Index and slice recovery"
//   - rules/compiler/parser_recovery.md — "Postfix expression"
//   - rules/compiler/parser_recovery.md — "Recovery goals"
func (p *Parser) parseIndexOrSliceExpression(left ast.Expression) ast.Expression {
	defer p.withRecoveryContext(RecoveryContextIndexSlice)()
	token := p.curToken

	if p.peekToken.Type == lexer.RANGE || p.peekToken.Type == lexer.RANGE_EXCLUSIVE {
		p.nextToken()
		return p.parseSliceExpressionAfterRange(left, token, nil)
	}

	if p.peekToken.Type == lexer.RBRACKET {
		if p.inRefExpression {
			p.addError("expected expression after ref; %s[] is a type, not storage at %d:%d", left.String(), token.Line, token.Column)
		} else {
			p.addError("empty index expression at %d:%d", p.peekToken.Line, p.peekToken.Column)
		}
		p.nextToken()
		return nil
	}
	if p.peekToken.Type == lexer.EOF {
		// At EOF both the required index position and the closing bracket are
		// absent. Retain an explicit invalid child, but use the missing bracket
		// as the single primary recovery diagnostic for this episode.
		end := p.peekToken
		p.expectPeek(lexer.RBRACKET)
		message := fmt.Sprintf("missing index expression before end of file at %d:%d", end.Line, end.Column)
		invalid := p.invalidExpression(end, message, compilerdiagnostics.ParserInvalidExpression)
		return &ast.IndexExpression{Token: token, Left: left, Index: invalid}
	}

	p.nextToken()
	start := p.parseExpression(LOWEST)
	if start == nil {
		return nil
	}

	if p.peekToken.Type == lexer.RANGE || p.peekToken.Type == lexer.RANGE_EXCLUSIVE {
		p.nextToken()
		return p.parseSliceExpressionAfterRange(left, token, start)
	}

	if !p.expectPeek(lexer.RBRACKET) && p.peekToken.Type != lexer.EOF {
		return nil
	}
	return &ast.IndexExpression{Token: token, Left: left, Index: start}
}

// parseSliceExpressionAfterRange preserves the available slice bounds when a
// missing closing bracket is repaired at EOF. Open-ended bounds remain valid
// slice syntax; only the absent delimiter is recovered.
//
// Rules:
//   - rules/compiler/parser_recovery.md — "Index and slice recovery"
//   - rules/compiler/parser_recovery.md — "Postfix expression"
//   - rules/compiler/parser_recovery.md — "Recovery goals"
func (p *Parser) parseSliceExpressionAfterRange(left ast.Expression, token lexer.Token, start ast.Expression) ast.Expression {
	defer p.withRecoveryContext(RecoveryContextIndexSlice)()
	expr := &ast.SliceExpression{
		Token:      token,
		Left:       left,
		RangeToken: p.curToken,
		Start:      start,
		Exclusive:  p.curToken.Type == lexer.RANGE_EXCLUSIVE,
	}
	if p.isExpressionStart(p.peekToken.Type) {
		p.nextToken()
		expr.End = p.parseExpression(LOWEST)
		if expr.End == nil {
			return nil
		}
	}
	if !p.expectPeek(lexer.RBRACKET) && p.peekToken.Type != lexer.EOF {
		return nil
	}
	return expr
}

// parseRuntimeCallExpression preserves the intrinsic call and its real argument opener.
// Rules: rules/foundations/grammar.md — "Runtime or compiler call expression";
// rules/tooling/lsp.md — "Signature help".
func (p *Parser) parseRuntimeCallExpression() ast.Expression {
	defer p.withRecoveryContext(RecoveryContextCall)()
	expr := &ast.RuntimeCallExpression{Token: p.curToken}

	if !p.expectPeek(lexer.IDENT) {
		return nil
	}
	name := p.curToken.Lexeme

	for p.peekToken.Type == lexer.DOT {
		p.nextToken()
		if !p.expectPeek(lexer.IDENT) {
			return nil
		}
		name += "." + p.curToken.Lexeme
	}
	expr.Name = name

	if !p.expectPeek(lexer.LPAREN) {
		return nil
	}

	expr.ArgumentsOpen = p.curToken
	args, ok := p.parseCallArguments()
	if !ok {
		return nil
	}
	expr.Arguments = args
	return expr
}

// parseCallArguments retains comma-delimited empty positions as explicit
// InvalidExpression nodes. Consuming the comma guarantees progress while the
// placeholder preserves positional information for diagnostics and tooling.
// At EOF, completed arguments survive behind a virtual closing parenthesis;
// the missing-token diagnostic still makes the parse unsuccessful.
//
// Rules:
//   - rules/compiler/parser_recovery.md — "Argument-list recovery"
//   - rules/compiler/parser_recovery.md — "Progress"
func (p *Parser) parseCallArguments() ([]ast.Expression, bool) {
	defer p.withRecoveryContext(RecoveryContextCall)()
	args := []ast.Expression{}
	open := p.curToken

	p.skipPeekComments()
	if p.peekToken.Type == lexer.RPAREN {
		p.nextToken()
		return args, true
	}
	for {
		p.skipPeekComments()
		if p.peekToken.Type == lexer.EOF {
			p.expectPeek(lexer.RPAREN)
			return args, true
		}
		if p.callArgumentsEndWithoutParen(open) {
			return args, true
		}
		if p.peekToken.Type == lexer.COMMA {
			missing := p.peekToken
			message := fmt.Sprintf("missing argument expression at %d:%d", missing.Line, missing.Column)
			p.addDiagnostic(compilerdiagnostics.ParserInvalidExpression, missing, nil, &missing, "%s", message)
			args = append(args, p.invalidExpression(missing, message, compilerdiagnostics.ParserInvalidExpression))
			p.nextToken() // consume the empty position's separator
			if p.peekToken.Type == lexer.RPAREN {
				p.nextToken()
				return args, true
			}
			continue
		}
		p.nextToken()
		var arg ast.Expression
		if p.curToken.Type == lexer.UNDERSCORE {
			arg = &ast.Identifier{Token: p.curToken, Value: "_"}
		} else {
			// A try expression stops before a brace at its own expression level so
			// the brace can introduce handlers. That decision must not leak into a
			// nested call argument: Type { ... } here is a struct literal, while a
			// handler brace following the completed call is still seen by the outer
			// try parser after this flag is restored.
			previousStopBeforeBrace := p.stopBeforeBrace
			p.stopBeforeBrace = false
			arg = p.parseExpression(LOWEST)
			p.stopBeforeBrace = previousStopBeforeBrace
			if arg == nil {
				return nil, false
			}
			if legacy, ok := p.rejectLegacyWordMoveArgument(arg); ok {
				arg = legacy
			}
			if p.peekToken.Type == lexer.RANGE || p.peekToken.Type == lexer.RANGE_EXCLUSIVE {
				arg = p.parseRangeSegment(arg)
			}
		}
		if _, alreadySpread := arg.(*ast.SpreadExpression); !alreadySpread && p.peekToken.Type == lexer.SPREAD {
			p.nextToken()
			arg = &ast.SpreadExpression{Token: p.curToken, Value: arg}
		}
		args = append(args, arg)
		argumentEnd := p.curToken
		p.skipPeekComments()

		switch p.peekToken.Type {
		case lexer.COMMA:
			p.nextToken()
			p.skipPeekComments()
			if p.peekToken.Type == lexer.RPAREN {
				p.nextToken()
				return args, true
			}
		case lexer.RPAREN:
			p.nextToken()
			return args, true
		case lexer.EOF:
			p.expectPeek(lexer.RPAREN)
			return args, true
		default:
			if p.callArgumentsEndWithoutParen(open) {
				return args, true
			}
			if p.isExpressionStart(p.peekToken.Type) && nextItemOnLaterLine(argumentEnd, p.peekToken) {
				p.recoverMissingSeparator(argumentEnd, p.peekToken, ")", "argument")
				continue
			}
			p.addError("expected ',' or ')' after argument at %d:%d", p.peekToken.Line, p.peekToken.Column)
			return nil, false
		}
	}
}

// callArgumentsEndWithoutParen recognizes an argument list that the source
// leaves open: the next token closes the enclosing block, or starts a new
// statement on a later line than the opening parenthesis. The completed
// arguments survive behind a virtual closing parenthesis, the diagnostic names
// the unclosed call, and the boundary token stays with its owner so the block
// and the following declarations are kept.
//
// Rules:
//   - rules/compiler/parser_recovery.md — "Argument-list recovery", "Delimiter tracking", "Recovery goals"
func (p *Parser) callArgumentsEndWithoutParen(open lexer.Token) bool {
	next := p.peekToken
	boundary := next.Type == lexer.RBRACE ||
		next.Line > open.Line && p.isStatementStart(next.Type) && !p.isExpressionStart(next.Type)
	if !boundary {
		return false
	}
	p.addDiagnostic(compilerdiagnostics.ParserUnterminatedDelimiter, next, []lexer.TokenType{lexer.RPAREN}, &next,
		"missing ')' to close the call opened at %d:%d", open.Line, open.Column)
	p.endRecoveryEpisode()
	return true
}

// parseTryExpression retains the operand and the real optional handler-list
// opener without confusing an enclosing control header's body with handlers.
// Rules: rules/errors/errorhandling.md — §15;
// rules/tooling/formatter.md — §§5,19(2–6).
func (p *Parser) parseTryExpression() ast.Expression {
	defer p.withRecoveryContext(RecoveryContextTry)()
	expr := &ast.TryExpression{Token: p.curToken}
	p.nextToken()

	previousStopBeforeBrace := p.stopBeforeBrace
	p.stopBeforeBrace = true
	// try applies to the complete following expression. stopBeforeBrace keeps a
	// handler block distinct from postfix expression syntax.
	expr.Expression = p.parseExpression(LOWEST)
	p.stopBeforeBrace = previousStopBeforeBrace
	if expr.Expression == nil {
		return nil
	}

	// In an if, while, for, switch, or match header the enclosing construct
	// owns the following brace, so a try there is bodyless; its handler set is
	// empty and failures propagate (flowcontrol_if.md §11,
	// flowcontrol_while.md §7). Call arguments reset the flag, so handled try
	// expressions remain available inside nested calls.
	if p.peekToken.Type == lexer.LBRACE && !previousStopBeforeBrace {
		p.nextToken()
		expr.HandlersOpen = p.curToken
		expr.Handlers = p.parseTryHandlerBlock()
		if expr.Handlers == nil {
			return nil
		}
	}
	return expr
}

// parseTryHandlerBlock retains every parsed or recovered handler when the
// closing brace is missing at EOF. It does not treat recovery as successful
// syntax: the unterminated diagnostic continues to block code generation.
//
// Rules:
//   - rules/compiler/parser_recovery.md — "Block recovery"
//   - rules/compiler/parser_recovery.md — "Nil use"
//   - rules/foundations/grammar.md — "TryHandler"
//   - rules/errors/errorhandling.md — §15.2 "No nested match wrapper syntax"
func (p *Parser) parseTryHandlerBlock() []*ast.TryHandler {
	defer p.withRecoveryContext(RecoveryContextTry)()
	handlers := []*ast.TryHandler{}
	previousContext := p.recoveryContext
	p.recoveryContext = RecoveryContextTryHandler
	defer func() { p.recoveryContext = previousContext }()

	for {
		p.endRecoveryEpisode()
		p.nextToken()
		if p.curToken.Type == lexer.RBRACE {
			return handlers
		}
		if p.curToken.Type == lexer.EOF {
			p.addError("unterminated try handler block")
			return handlers
		}
		if p.curToken.Type == lexer.COMMENT {
			continue
		}
		if p.curToken.Type == lexer.MATCH {
			return p.recoverObsoleteTryMatchHandlerBlock()
		}

		start := p.curToken
		diagnosticStart := len(p.diagnostics)
		handler := p.parseTryHandler()
		if handler == nil {
			recovery := p.skipTryHandler(start)
			pattern := p.invalidPattern(start, diagnosticStart, recovery)
			handlers = append(handlers, &ast.TryHandler{
				Token: start, Pattern: pattern, Invalid: true, Recovery: pattern.Recovery,
			})
			continue
		}
		handlers = append(handlers, handler)
		p.endRecoveryEpisode()

		if p.isTryHandlerBlockRecoveryStart(p.peekToken.Type) {
			p.addError("expected '}' after try handler block before %q at %d:%d", p.peekToken.Lexeme, p.peekToken.Line, p.peekToken.Column)
			return handlers
		}
	}
}

// recoverObsoleteTryMatchHandlerBlock diagnoses the removed wrapper while
// retaining its inner handlers as partial syntax for IDE consumers. The parse
// diagnostic still makes the source invalid for compilation.
//
// Rules:
//   - rules/errors/errorhandling.md — §15.2 "No nested match wrapper syntax"
//   - rules/compiler/parser_recovery.md — "Recovery goals"
func (p *Parser) recoverObsoleteTryMatchHandlerBlock() []*ast.TryHandler {
	wrapper := p.curToken
	before := len(p.diagnostics)
	p.addDiagnostic(compilerdiagnostics.ParserLegacyTryMatchWrapper, wrapper, nil, &wrapper,
		"try handlers use direct Err(...) arms; remove the nested match { ... } wrapper")
	if len(p.diagnostics) > before {
		p.diagnostics[len(p.diagnostics)-1].Help = "write the handler arms directly inside the try block: `try value { Err(error) => ... }`"
	}
	if !p.expectPeek(lexer.LBRACE) {
		return nil
	}

	handlers := p.parseTryHandlerBlock()
	if handlers == nil {
		return nil
	}

	if p.peekToken.Type != lexer.RBRACE {
		p.addError("expected '}' after try match handler block at %d:%d", p.peekToken.Line, p.peekToken.Column)
		return handlers
	}
	p.nextToken()
	return handlers
}

func (p *Parser) isTryHandlerBlockRecoveryStart(t lexer.TokenType) bool {
	switch t {
	case lexer.RETURN,
		lexer.LET,
		lexer.IF,
		lexer.FOR,
		lexer.MATCH,
		lexer.TRY:
		return true
	default:
		return false
	}
}

func (p *Parser) parseTryHandler() *ast.TryHandler {
	defer p.withRecoveryContext(RecoveryContextTryHandler)()
	handler := &ast.TryHandler{Token: p.curToken}
	if p.looksLikeStructuredErrPattern() {
		// MD-029: payload, field and contextual `.Variant` error patterns use
		// the closed ErrPattern grammar shared with match arms.
		errPattern := p.parseMatchPattern()
		if errPattern == nil {
			return nil
		}
		handler.ErrPattern = errPattern
		handler.Pattern = errPattern.Expression()
	} else {
		pattern := p.parseExpression(LOWEST)
		if pattern == nil {
			return nil
		}
		handler.Pattern = pattern
	}

	// rules/errors/errorhandling.md — §19: `Pattern where condition => body`.
	if p.peekToken.Type == lexer.WHERE {
		p.nextToken()
		handler.GuardToken = p.curToken
		p.nextToken()
		handler.Guard = p.parseExpression(LOWEST)
		if handler.Guard == nil {
			return nil
		}
	}

	if p.peekToken.Type != lexer.ARROW {
		p.addError("expected '=>' after try handler pattern at %d:%d", p.peekToken.Line, p.peekToken.Column)
		return nil
	}
	p.nextToken()
	handler.ArrowToken = p.curToken

	switch p.peekToken.Type {
	case lexer.LBRACE:
		p.nextToken()
		// rules/errors/errorhandling.md — §21.1: a handler block may end with a
		// contextual recovery-value expression.
		p.allowFinalBlockValue = true
		handler.BlockBody = p.parseStatementBlock("try handler")
		p.allowFinalBlockValue = false
	case lexer.RETURN:
		p.nextToken()
		returnStmt := p.parseReturnStatement()
		if returnStmt == nil {
			return nil
		}
		handler.ReturnBody = returnStmt.(*ast.ReturnStatement)
	default:
		p.nextToken()
		body := p.parseExpression(LOWEST)
		if body == nil {
			return nil
		}
		handler.Body = body
	}

	return handler
}

func (p *Parser) skipTryHandler(start lexer.Token) RecoveryEvent {
	return p.skipPatternEntry(start)
}

// skipPatternEntry synchronizes before the next line's pattern or the closing
// brace. Delimiter depth prevents a malformed nested call or literal from
// being mistaken for a sibling arm.
func (p *Parser) skipPatternEntry(start lexer.Token) RecoveryEvent {
	skipStart, end := p.curToken, p.curToken
	skipped := 1
	delimiters := newDelimiterStack()
	for p.curToken.Type != lexer.EOF {
		atTop := delimiters.empty()
		if atTop && p.peekToken.Type == lexer.RBRACE {
			break
		}
		if atTop && p.peekToken.Line > start.Line && (p.peekToken.Type == lexer.UNDERSCORE || p.isExpressionStart(p.peekToken.Type)) {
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
	return p.recordSkippedRecovery(skipStart, end, skipped, RecoveryProbable)
}

func (p *Parser) parseStructLiteralExpression(left ast.Expression) ast.Expression {
	defer p.withRecoveryContext(RecoveryContextStructLiteral)()
	ref, ok := typeReferenceFromExpression(left)
	if !ok {
		p.addError("expected struct literal type before '{' at %d:%d", p.curToken.Line, p.curToken.Column)
		return nil
	}

	return p.parseStructLiteralWithType(ref)
}

// parseStructLiteralWithType parses a typed struct literal and retains its
// completed fields when EOF supplies a reliable recovery boundary. The
// missing closing brace remains a structured parser error and virtual-token
// recovery event, so batch compilation stays blocked while tooling keeps the
// partial expression and its enclosing declarations.
//
// A direct switch case with shorthand/destructuring fields is rejected as a
// pattern and recovered as one balanced region instead of emitting colon errors.
//
// Rules:
//   - rules/control-flow/flowcontrol_switch.md — §§28, 35, 40
//   - rules/foundations/grammar.md — "StructLiteralItem"
//   - rules/concurrency/threads.md — §7(2), positional CpuSet indices
//   - rules/compiler/parser_recovery.md — "Struct literal recovery"
//   - rules/compiler/parser_recovery.md — "Missing closing brace"
func (p *Parser) parseStructLiteralWithType(ref *ast.TypeReference) ast.Expression {
	defer p.withRecoveryContext(RecoveryContextStructLiteral)()
	switchCase := ref.Token == p.switchCaseStart && ref.Token.Type != ""
	lit := &ast.StructLiteral{
		Token: ref.Token,
		Type:  ref,
	}
	if p.curToken.Type == lexer.LBRACE {
		lit.Open = p.curToken
	}

	for {
		for p.peekToken.Type == lexer.COMMENT {
			p.nextToken()
		}
		if p.peekToken.Type == lexer.RBRACE || p.peekToken.Type == lexer.EOF {
			break
		}
		p.nextToken()
		if switchCase && p.curToken.Type == lexer.UNDERSCORE {
			return p.recoverSwitchStructPattern(ref)
		}
		value := p.parseExpression(LOWEST)
		if value == nil {
			return nil
		}

		field := &ast.StructLiteralField{Token: expressionToken(value)}
		_, namedField := value.(*ast.Identifier)
		namedField = namedField && p.peekToken.Type == lexer.COLON
		if (isShapedMetadataLiteralType(ref.Name) || ref.Name == "CpuSet") && !namedField {
			// MD-016: shaped metadata literals list their components in
			// order; threads.md §7(2) likewise defines CpuSet { indices }.
			// Ordinary structs do not gain positional literal syntax.
			field.Value = value
			field.Positional = true
			// A synthetic, never-public component name keeps every analysis
			// that keys literal fields by name well defined.
			field.Name = &ast.Identifier{Token: field.Token, Value: "_" + strconv.Itoa(len(lit.Fields))}
		} else if spread, ok := value.(*ast.SpreadExpression); ok {
			field.Token = spread.Token
			field.Value = spread.Value
			field.Spread = true
		} else if p.peekToken.Type == lexer.SPREAD {
			p.nextToken()
			field.Token = p.curToken
			field.Value = value
			field.Spread = true
		} else {
			name, ok := value.(*ast.Identifier)
			if !ok {
				if switchCase {
					return p.recoverSwitchStructPattern(ref)
				}
				p.addError("expected struct literal field name or spread expression at %d:%d", expressionToken(value).Line, expressionToken(value).Column)
				return nil
			}
			field.Name = name
			if switchCase && p.peekToken.Type != lexer.COLON {
				return p.recoverSwitchStructPattern(ref)
			}
			if !p.expectPeek(lexer.COLON) {
				return nil
			}
			p.nextToken()
			field.Value = p.parseExpression(LOWEST)
			if field.Value == nil {
				return nil
			}
		}

		lit.Fields = append(lit.Fields, field)
		for p.peekToken.Type == lexer.COMMENT {
			p.nextToken()
		}

		switch p.peekToken.Type {
		case lexer.COMMA:
			p.nextToken()
			if p.peekToken.Type == lexer.RBRACE {
				break
			}
		case lexer.EOF:
			// Let the loop terminate at its EOF guard. expectPeek below
			// records the virtual closing brace at the reliable boundary.
			continue
		case lexer.IDENT:
			// Multiline struct literals may separate fields by line layout
			// without commas. Newlines are trivia to the lexer, so the next
			// field identifier and its source line are the separator visible
			// to the parser.
			if p.peekToken.Line > expressionToken(field.Value).Line {
				continue
			}
			p.addError("expected ',' or '}' after struct literal field")
			return nil
		case lexer.RBRACE:
			break
		default:
			p.addError("expected ',' or '}' after struct literal field")
			return nil
		}
	}

	if !p.expectPeek(lexer.RBRACE) {
		if p.peekToken.Type == lexer.EOF {
			return lit
		}
		return nil
	}

	return lit
}

// typeReferenceFromExpression retains nominal source identity when a parsed
// identifier/member chain becomes a type constructor or conversion target.
// Rules: rules/foundations/grammar.md — TypeReference, postfix expressions;
// rules/tooling/lsp.md — "Navigation and references".
func typeReferenceFromExpression(expr ast.Expression) (*ast.TypeReference, bool) {
	switch expr := expr.(type) {
	case *ast.Identifier:
		return &ast.TypeReference{Token: expr.Token, NameToken: expr.Token, Name: expr.Value}, true
	case *ast.MemberExpression:
		left, ok := typeReferenceFromExpression(expr.Object)
		if !ok {
			return nil, false
		}
		return &ast.TypeReference{Token: left.Token, NameToken: expr.Property.Token, Name: left.Name + "." + expr.Property.Value}, true
	default:
		return nil, false
	}
}

// parseMemberExpression retains the valid receiver in an InvalidExpression
// when a dot is not followed by a member identifier. The parser does not
// invent a name and stops this Pratt expression before an adjacent dot can be
// silently reinterpreted as another member access.
//
// Rules:
//   - rules/compiler/parser_recovery.md — "Member-access recovery"
//   - rules/compiler/parser_recovery.md — "Postfix expression"
//   - rules/compiler/parser_recovery.md — "Invalid expression"
func (p *Parser) parseMemberExpression(left ast.Expression) ast.Expression {
	defer p.withRecoveryContext(RecoveryContextMemberAccess)()
	if left == nil {
		return nil
	}
	expr := &ast.MemberExpression{
		Token:  p.curToken,
		Object: left,
	}

	if p.peekToken.Type != lexer.IDENT && p.peekToken.Type != lexer.UNDERSCORE {
		message := fmt.Sprintf("missing member name after '.' at %d:%d", p.curToken.Line, p.curToken.Column)
		if p.peekToken.Type == lexer.FREE {
			// rules/declarations/impl.md §19 and destruction.md §15.2(2):
			// free is a lifecycle member, never an addressable member.
			message = fmt.Sprintf("free is a lifecycle member and cannot be called or accessed at %d:%d; destruction invokes it automatically", p.peekToken.Line, p.peekToken.Column)
		}
		p.addDiagnostic(compilerdiagnostics.ParserInvalidExpression, p.curToken, nil, &p.peekToken, "%s", message)
		invalid := p.invalidExpression(p.curToken, message, compilerdiagnostics.ParserInvalidExpression)
		invalid.Left = left
		invalid.Operator = p.curToken
		invalid.Recovery.End = p.peekToken
		return invalid
	}
	p.nextToken()

	expr.Property = &ast.Identifier{Token: p.curToken, Value: p.curToken.Lexeme}
	return expr
}

func (p *Parser) parseRefExpression() ast.Expression {
	defer p.withRecoveryContext(RecoveryContextExpression)()
	expr := &ast.RefExpression{Token: p.curToken}
	if p.peekToken.Type == lexer.MUT {
		p.nextToken()
		expr.Mutable = true
	}
	if !p.isExpressionStart(p.peekToken.Type) {
		p.addError("expected expression after ref at %d:%d", p.peekToken.Line, p.peekToken.Column)
		return nil
	}
	p.nextToken()
	previousInRefExpression := p.inRefExpression
	p.inRefExpression = true
	expr.Value = p.parseExpression(PREFIX)
	p.inRefExpression = previousInRefExpression
	if expr.Value == nil {
		return nil
	}
	return expr
}

func (p *Parser) parseIdentifierExpression() ast.Expression {
	// rules/platform/ffi.md §8: c::int(value) is an explicit conversion whose
	// callee is the foreign-qualified type name.
	if p.atForeignQualifier() {
		foreign := p.parseForeignQualifiedName()
		if !foreign.Valid {
			return &ast.InvalidExpression{Token: foreign.Token}
		}
		return &ast.Identifier{Token: foreign.Token, Value: foreign.Name, ForeignSeparators: foreign.Separators}
	}
	return &ast.Identifier{
		Token: p.curToken,
		Value: p.curToken.Lexeme,
	}
}

func (p *Parser) parseIntegerLiteral() ast.Expression {
	bigValue, ok := ast.ParseIntegerLiteralLexeme(p.curToken.Lexeme)
	if !ok {
		p.addError("could not parse integer %q", p.curToken.Lexeme)
		return nil
	}

	var value int64
	if bigValue.IsInt64() {
		value = bigValue.Int64()
	}

	return &ast.IntegerLiteral{
		Token:    p.curToken,
		Value:    value,
		BigValue: bigValue,
	}
}

func (p *Parser) parseFloatLiteral() ast.Expression {
	value, ok := ast.ParseFloatLiteralFloat64(p.curToken.Lexeme)
	if !ok {
		p.addError("could not parse float %q", p.curToken.Lexeme)
		return nil
	}

	return &ast.FloatLiteral{
		Token: p.curToken,
		Value: value,
	}
}

// parseQuantitySuffix attaches a unit annotation written immediately after a
// numeric literal, as in `5<s>`.
//
// Rules:
//   - rules/foundations/grammar.md — "Quantity literals"
//   - rules/types/units.md — "Quantity literals"
func (p *Parser) parseQuantitySuffix(literal ast.Expression) ast.Expression {
	if literal == nil {
		return literal
	}
	annotation, ok := p.parseAdjacentUnitAnnotation()
	if !ok {
		return literal
	}
	return &ast.QuantityLiteral{
		Token: expressionTokenOf(literal), Value: literal, UnitToken: annotation.open,
		Unit: annotation.unit, UnitExpression: annotation.expression, EndToken: annotation.close,
	}
}

type adjacentUnitAnnotation struct {
	open, close lexer.Token
	unit        string
	expression  *ast.UnitExpression
}

// parseAdjacentUnitAnnotation consumes a `<UnitExpression>` that touches the
// current token and closes on the same line. Otherwise it consumes nothing
// and `<` stays an ordinary comparison (`5 < s`, `5<count && ...`,
// `bit[8](x) < limit`).
//
// Rules:
//   - rules/foundations/grammar.md — "Quantity literals", "Bit extraction"
func (p *Parser) parseAdjacentUnitAnnotation() (adjacentUnitAnnotation, bool) {
	if p.peekToken.Type != lexer.LT {
		return adjacentUnitAnnotation{}, false
	}
	endLine, endColumn := p.curToken.EndPosition()
	if p.peekToken.Line != endLine || p.peekToken.Column != endColumn {
		return adjacentUnitAnnotation{}, false
	}
	curToken, peekToken := p.curToken, p.peekToken
	lexerState := p.l.Snapshot()
	restore := func() (adjacentUnitAnnotation, bool) {
		p.curToken, p.peekToken = curToken, peekToken
		p.l.Restore(lexerState)
		return adjacentUnitAnnotation{}, false
	}
	p.nextToken()
	open := p.curToken
	var tokens []lexer.Token
	unit := ""
	for {
		p.nextToken()
		if p.curToken.Line != open.Line {
			return restore()
		}
		if p.curToken.Type == lexer.GT {
			break
		}
		switch p.curToken.Type {
		case lexer.IDENT, lexer.INT, lexer.ASTERISK, lexer.SLASH, lexer.BIT_XOR, lexer.PLUS, lexer.MINUS, lexer.LPAREN, lexer.RPAREN:
		default:
			return restore()
		}
		unit += p.curToken.Lexeme
		tokens = append(tokens, p.curToken)
	}
	expression, err := parseUnitExpressionTokens(tokens)
	if err != nil {
		return restore()
	}
	expression.Source = unit
	return adjacentUnitAnnotation{open: open, close: p.curToken, unit: unit, expression: expression}, true
}

// parseUnitReferenceExpression parses the qualified unit reference `<U>` in
// expression position. It is only valid as the callee of a unit conversion
// `<U>(value)` or the object of a unit member access `<U>.Member` (MD-040).
//
// Rules:
//   - rules/types/units.md — "Unit names and compiler-known names" (qualified unit references)
//   - rules/foundations/grammar.md — "Qualified unit references"
func (p *Parser) parseUnitReferenceExpression() ast.Expression {
	open := p.curToken
	unit, expression := p.parseUnit()
	if unit == "" || expression == nil {
		return nil
	}
	reference := &ast.UnitReferenceExpression{Token: open, Unit: unit, UnitExpression: expression, EndToken: p.curToken}
	if p.peekToken.Type != lexer.LPAREN && p.peekToken.Type != lexer.DOT {
		p.addError("unit reference <%s> must be called as <%s>(value) or accessed as <%s>.Member at %d:%d", unit, unit, unit, open.Line, open.Column)
		return nil
	}
	return reference
}

func expressionTokenOf(literal ast.Expression) lexer.Token {
	switch literal := literal.(type) {
	case *ast.IntegerLiteral:
		return literal.Token
	case *ast.FloatLiteral:
		return literal.Token
	}
	return lexer.Token{}
}

func (p *Parser) parseStringLiteral() ast.Expression {
	return &ast.StringLiteral{
		Token: p.curToken,
		Value: trimStringQuotes(p.curToken.Lexeme),
	}
}

// parseRawStringLiteral retains raw content without interpreting escapes.
// Rules: rules/foundations/lexical_structure.md — "14.2 Raw strings".
func (p *Parser) parseRawStringLiteral() ast.Expression {
	return &ast.StringLiteral{Token: p.curToken, Value: p.curToken.Lexeme[1 : len(p.curToken.Lexeme)-1]}
}

func (p *Parser) parseCharLiteral() ast.Expression {
	return &ast.CharLiteral{
		Token: p.curToken,
		Value: trimCharQuotes(p.curToken.Lexeme),
	}
}

func (p *Parser) parseBooleanLiteral() ast.Expression {
	return &ast.BooleanLiteral{
		Token: p.curToken,
		Value: p.curToken.Type == lexer.TRUE,
	}
}

// parsePrefixExpression preserves the operator and an explicit invalid right
// operand when a reliable expression boundary follows immediately. The
// boundary remains unconsumed for its owning list, block, or arm parser.
//
// Rules:
//   - rules/compiler/parser_recovery.md — "Missing prefix operand"
//   - rules/compiler/parser_recovery.md — "Expression recovery"
func (p *Parser) parsePrefixExpression() ast.Expression {
	defer p.withRecoveryContext(RecoveryContextExpression)()
	expr := &ast.PrefixExpression{
		Token:    p.curToken,
		Operator: p.curToken.Lexeme,
	}
	if isMissingOperandBoundary(p.peekToken.Type) {
		expr.Right = p.missingOperandExpression(p.curToken, p.peekToken)
		return expr
	}

	p.nextToken()

	expr.Right = p.parseExpression(PREFIX)
	// MD-006 § 7.24: `!(option is Some(value))` cannot bind on its true path.
	if binding, ok := expr.Right.(*ast.OptionBindingTestExpression); ok && expr.Operator == "!" && !binding.Rejected {
		p.reportNegatedOptionBinding(binding)
	}

	return expr
}

// parseGroupedExpression retains a completed inner expression when EOF is the
// reliable boundary for a missing closing parenthesis. expectPeek still emits
// the structured missing-token diagnostic and virtual-token recovery event, so
// the partial AST remains tooling-only and cannot reach code generation.
//
// Rules:
//   - rules/compiler/parser_recovery.md — "Grouped expression"
//   - rules/compiler/parser_recovery.md — "Recovery goals"
func (p *Parser) parseGroupedExpression() ast.Expression {
	defer p.withRecoveryContext(RecoveryContextGroupedExpression)()
	open := p.curToken
	p.nextToken()

	// Parentheses own their closing delimiter: an inner try handler cannot
	// consume the surrounding condition's body brace. Restore the header
	// boundary before continuing after the group.
	// Rules: rules/foundations/grammar.md — GroupedExpression;
	// rules/control-flow/flowcontrol_if.md — §11;
	// rules/errors/errorhandling.md — local try handlers.
	previousStopBeforeBrace := p.stopBeforeBrace
	p.stopBeforeBrace = false
	expr := p.parseExpression(LOWEST)
	p.stopBeforeBrace = previousStopBeforeBrace
	if expr == nil {
		return nil
	}
	if p.conditionContext != "" && p.peekToken.Type == lexer.ASSIGN {
		// A parenthesized assignment inside a condition (`if (ready = true)`)
		// is the same S3201 error; the group keeps its closing delimiter.
		// Rules: rules/tooling/diagnostics.md — § 23(5).
		expr = p.assignmentConditionPlaceholder(expr)
		p.reportAssignmentInCondition(p.conditionContext, p.peekToken, []lexer.TokenType{lexer.RPAREN})
		p.skipAssignmentConditionRest(lexer.RPAREN)
	}

	if !p.expectPeek(lexer.RPAREN) {
		if p.peekToken.Type == lexer.EOF {
			return expr
		}
		return nil
	}
	p.lastGroupOpen, p.lastGroupClose = open, p.curToken
	// MD-006: grouping decides chaining and enables the explicit corrections
	// of `(test) == true` and `!(test)`.
	if _, _, _, isTest := ast.StateTestOf(expr); isTest {
		ast.SetStateTestGroup(expr, &ast.StateTestGroup{Open: open, Close: p.curToken})
	}

	return expr
}

// parseInfixExpression preserves the valid left operand and operator when a
// reliable expression boundary proves that the right operand is absent. The
// boundary remains available to the enclosing grammar production.
//
// Rules:
//   - rules/compiler/parser_recovery.md — "Missing infix right operand"
//   - rules/compiler/parser_recovery.md — "Expression recovery"
func (p *Parser) parseInfixExpression(left ast.Expression) ast.Expression {
	defer p.withRecoveryContext(RecoveryContextExpression)()
	if p.curToken.Type == lexer.LT {
		if conversion := p.parseUnitConversionExpression(left); conversion != nil {
			return conversion
		}
	}

	expr := &ast.InfixExpression{
		Token:    p.curToken,
		Left:     left,
		Operator: p.curToken.Lexeme,
	}

	prec := p.curPrecedence()
	if isMissingOperandBoundary(p.peekToken.Type) {
		expr.Right = p.missingOperandExpression(p.curToken, p.peekToken)
		return expr
	}

	p.nextToken()

	expr.Right = p.parseExpression(prec)

	return expr
}

// missingOperandExpression creates the syntax-only placeholder for an absent
// prefix or infix operand and anchors recovery through the untouched boundary.
//
// Rules:
//   - rules/compiler/parser_recovery.md — "Invalid expression"
//   - rules/compiler/parser_recovery.md — "Missing prefix operand"
//   - rules/compiler/parser_recovery.md — "Missing infix right operand"
func (p *Parser) missingOperandExpression(operator lexer.Token, boundary lexer.Token) *ast.InvalidExpression {
	message := fmt.Sprintf("missing operand after %q at %d:%d", operator.Lexeme, operator.Line, operator.Column)
	p.addDiagnostic(compilerdiagnostics.ParserInvalidExpression, operator, nil, &boundary, "%s", message)
	invalid := p.invalidExpression(operator, message, compilerdiagnostics.ParserInvalidExpression)
	invalid.Operator = operator
	invalid.Recovery.End = boundary
	return invalid
}

// isMissingOperandBoundary identifies tokens that cannot begin the missing
// operand and belong to an enclosing expression, list, block, arm, assignment,
// or statement production.
//
// Rules:
//   - rules/compiler/parser_recovery.md — "Expression recovery"
func isMissingOperandBoundary(tokenType lexer.TokenType) bool {
	switch tokenType {
	case lexer.COMMA,
		lexer.RPAREN,
		lexer.RBRACKET,
		lexer.RBRACE,
		lexer.COLON,
		lexer.ASSIGN,
		lexer.ARROW,
		lexer.CASE,
		lexer.DEFAULT,
		lexer.SEMICOLON,
		lexer.EOF:
		return true
	default:
		return false
	}
}

// parseUnitConversionExpression retains unit conversion syntax and its argument opener
// independently of any parentheses inside the unit expression.
// Rules: rules/foundations/grammar.md — "Unit conversion expression";
// rules/tooling/lsp.md — "Signature help".
func (p *Parser) parseUnitConversionExpression(left ast.Expression) ast.Expression {
	defer p.withRecoveryContext(RecoveryContextUnit)()
	ident, ok := left.(*ast.Identifier)
	if !ok {
		return nil
	}

	curToken := p.curToken
	peekToken := p.peekToken
	lexerState := p.l.Snapshot()
	errorCount := len(p.errors)
	warningCount := len(p.warnings)

	unit, unitExpression := p.parseUnit()
	if unit == "" || p.peekToken.Type != lexer.LPAREN {
		p.curToken = curToken
		p.peekToken = peekToken
		p.l.Restore(lexerState)
		p.rollbackErrors(errorCount)
		p.warnings = p.warnings[:warningCount]
		return nil
	}

	p.nextToken()
	argumentsOpen := p.curToken
	args, ok := p.parseCallArguments()
	if !ok {
		return nil
	}
	if len(args) != 1 && len(args) != 2 {
		p.addError("conversion to %s<%s> expects a value and an optional RoundingMode at %d:%d", ident.Value, unit, ident.Token.Line, ident.Token.Column)
		return nil
	}

	conversion := &ast.ConversionExpression{
		Token: ident.Token, ArgumentsOpen: argumentsOpen,
		Type: &ast.TypeReference{
			Token:          ident.Token,
			Name:           ident.Value,
			Unit:           unit,
			UnitExpression: unitExpression,
		},
		Value: args[0],
	}
	if len(args) == 2 {
		conversion.Rounding = args[1]
	}
	return conversion
}

func (p *Parser) parseInExpression(left ast.Expression) ast.Expression {
	expr := &ast.InfixExpression{
		Token:    p.curToken,
		Left:     left,
		Operator: p.curToken.Lexeme,
	}

	p.nextToken()
	expr.Right = p.parseRangeOrExpression()
	if expr.Right == nil {
		return nil
	}

	return expr
}

// parseNotInExpression consumes contextual `not` plus the following hard `in`
// token as one membership operator while retaining `not` as an identifier in
// every other lexical context.
//
// Rules:
//   - rules/foundations/operators.md — "Membership operators `in` and `not in`"
//   - rules/foundations/lexical_structure.md — §10.1 "Contextual compound operator `not in`"
func (p *Parser) parseNotInExpression(left ast.Expression) ast.Expression {
	expr := &ast.InfixExpression{Token: p.curToken, Left: left, Operator: "not in"}
	if p.peekToken.Type != lexer.IN {
		return left
	}
	p.nextToken()
	p.nextToken()
	expr.Right = p.parseRangeOrExpression()
	if expr.Right == nil {
		return nil
	}
	return expr
}

// parseRangeSegment completes `lower..upper` or `lower..<upper` after its
// parsed lower bound in an array literal element or a call argument. Both
// bounds are required; Sema decides whether the position permits a range
// (an array literal or Append on an owning dynamic array).
//
// Rules:
//   - rules/collections/collections.md — § 5.6a "Range segments in array literals", § 6.7 "Append"
//   - rules/foundations/grammar.md — "Range expression in contextual positions"
func (p *Parser) parseRangeSegment(lower ast.Expression) ast.Expression {
	defer p.withRecoveryContext(RecoveryContextRange)()
	p.nextToken()
	segment := &ast.RangeExpression{Token: p.curToken, Start: lower, Exclusive: p.curToken.Type == lexer.RANGE_EXCLUSIVE}
	if !p.isExpressionStart(p.peekToken.Type) {
		missing := p.peekToken
		p.addDiagnostic(compilerdiagnostics.ParserInvalidExpression, missing, nil, &missing,
			"range segment requires an upper bound at %d:%d", missing.Line, missing.Column)
		segment.End = p.invalidExpression(missing, "missing range upper bound", compilerdiagnostics.ParserInvalidExpression)
		return segment
	}
	p.nextToken()
	segment.End = p.parseExpression(COMPARE)
	if segment.End == nil {
		segment.End = p.invalidExpression(p.curToken, "missing range upper bound", compilerdiagnostics.ParserInvalidExpression)
	}
	return segment
}

func (p *Parser) parseRangeOrExpression() ast.Expression {
	if p.curToken.Type == lexer.RANGE || p.curToken.Type == lexer.RANGE_EXCLUSIVE {
		rangeExpr := &ast.RangeExpression{
			Token:     p.curToken,
			Exclusive: p.curToken.Type == lexer.RANGE_EXCLUSIVE,
		}
		if p.isExpressionStart(p.peekToken.Type) {
			p.nextToken()
			rangeExpr.End = p.parseExpression(COMPARE)
		}
		return rangeExpr
	}

	start := p.parseExpression(COMPARE)
	if start == nil {
		return nil
	}

	if p.peekToken.Type != lexer.RANGE && p.peekToken.Type != lexer.RANGE_EXCLUSIVE {
		return start
	}

	p.nextToken()
	rangeExpr := &ast.RangeExpression{
		Token:     p.curToken,
		Start:     start,
		Exclusive: p.curToken.Type == lexer.RANGE_EXCLUSIVE,
	}
	if p.isExpressionStart(p.peekToken.Type) {
		p.nextToken()
		rangeExpr.End = p.parseExpression(COMPARE)
	}
	return rangeExpr
}

// dereferenceAssignmentLineAhead reports whether a `*` that begins a later
// line starts a new `*target = value` or `*target op= value` statement rather
// than continuing a leading-operator multiplication. The decision is purely
// syntactic: after the `*` (and any further prefix `*`) there must be one
// complete postfix assignment target — an identifier, `self` or parenthesized
// expression followed by member, index and call steps, whose brackets may
// span lines — and the token directly after it must be an assignment
// operator or `++`/`--`. Anything else, including a following standalone
// statement, keeps the multiplication.
//
// Rules: rules/foundations/operators.md — "Line-start dereference statements"
// (MD-063); rules/tooling/formatter.md — § 9(13) leading operators.
func (p *Parser) dereferenceAssignmentLineAhead() bool {
	if p.peekToken.Type != lexer.ASTERISK || p.peekToken.Line <= p.curToken.Line {
		return false
	}
	state := p.l.Snapshot()
	defer p.l.Restore(state)
	token := p.l.NextToken()
	for token.Type == lexer.ASTERISK {
		token = p.l.NextToken()
	}
	switch token.Type {
	case lexer.IDENT, lexer.SELF:
	case lexer.LPAREN:
		if !p.skipBalancedAhead(lexer.LPAREN, lexer.RPAREN) {
			return false
		}
	default:
		return false
	}
	for {
		token = p.l.NextToken()
		switch token.Type {
		case lexer.DOT:
			if next := p.l.NextToken(); next.Type != lexer.IDENT {
				return false
			}
		case lexer.LBRACKET:
			if !p.skipBalancedAhead(lexer.LBRACKET, lexer.RBRACKET) {
				return false
			}
		case lexer.LPAREN:
			if !p.skipBalancedAhead(lexer.LPAREN, lexer.RPAREN) {
				return false
			}
		case lexer.INCREMENT, lexer.DECREMENT:
			return true
		default:
			return p.isAssignmentOperator(token.Type)
		}
	}
}

// skipBalancedAhead consumes lookahead tokens through the close that matches
// an already consumed open token, across lines, and reports whether it was
// found before end of input.
func (p *Parser) skipBalancedAhead(open, close lexer.TokenType) bool {
	depth := 1
	for {
		token := p.l.NextToken()
		switch token.Type {
		case lexer.EOF:
			return false
		case open:
			depth++
		case close:
			depth--
			if depth == 0 {
				return true
			}
		}
	}
}

func (p *Parser) peekPrecedence() precedence {
	if p.contextualMatrixMultiplyAhead() {
		return contextualOperatorPrecedence(contextualX)
	}
	if p.contextualIsAhead() {
		return contextualOperatorPrecedence(contextualIs)
	}
	if p.contextualNotInAhead() {
		return contextualOperatorPrecedence("not in")
	}
	if precedence, ok := operators.TokenPrecedence(p.peekToken.Type); ok {
		return precedence
	}

	return LOWEST
}

// contextualNotInAhead recognizes the two-token membership operator without
// globally reserving the otherwise ordinary identifier spelling `not`.
//
// Rules:
//   - rules/foundations/operators.md — canonical precedence and membership expressions
//   - rules/foundations/lexical_structure.md — §10.1 "Contextual compound operator `not in`"
func (p *Parser) contextualNotInAhead() bool {
	if p.peekToken.Type != lexer.IDENT || p.peekToken.Lexeme != contextualNot {
		return false
	}
	state := p.l.Snapshot()
	next := p.l.NextToken()
	p.l.Restore(state)
	return next.Type == lexer.IN
}

// contextualIsAhead recognizes the `is` state-test operator at the
// equality level without reserving the identifier spelling `is`: it is an
// operator only when a state designator, `not`, or a variant name follows.
//
// Rules:
//   - rules/corrections/applied/missing-decisions-md001-md009-correction-20261003.md — §§ 7.1–7.5
//   - rules/foundations/operators.md — "Canonical precedence"
func (p *Parser) contextualIsAhead() bool {
	if p.peekToken.Type != lexer.IDENT || p.peekToken.Lexeme != contextualIs {
		return false
	}
	state := p.l.Snapshot()
	next := p.l.NextToken()
	p.l.Restore(state)
	// MD-024: null is a reserved keyword token, still a valid is-test operand.
	return next.Type == lexer.IDENT || next.Type == lexer.NULL
}

func (p *Parser) contextualMatrixMultiplyAhead() bool {
	if p.peekToken.Type != lexer.IDENT || p.peekToken.Lexeme != contextualX {
		return false
	}
	state := p.l.Snapshot()
	next := p.l.NextToken()
	p.l.Restore(state)
	return p.isExpressionStart(next.Type)
}

func (p *Parser) curPrecedence() precedence {
	if p.curToken.Type == lexer.IDENT && p.curToken.Lexeme == contextualX {
		return contextualOperatorPrecedence(contextualX)
	}
	if p.curToken.Type == lexer.IDENT && p.curToken.Lexeme == contextualNot && p.peekToken.Type == lexer.IN {
		return contextualOperatorPrecedence("not in")
	}
	if precedence, ok := operators.TokenPrecedence(p.curToken.Type); ok {
		return precedence
	}

	return LOWEST
}

// contextualOperatorPrecedence resolves a parser-confirmed contextual
// operator through the shared canonical operator table. Every caller supplies
// a spelling registered by rules/foundations/operators.md.
func contextualOperatorPrecedence(spelling string) precedence {
	level, ok := operators.BinaryPrecedence(spelling)
	if !ok {
		return LOWEST
	}
	return level
}

// parseListCollectionLiteral parses the compiler-known empty list literals
// `list[T] {}` and `list[T, Capacity] {}` with the canonical collection type
// argument grammar, so a capacity constant is accepted in expression position.
// It returns nil when the bracket is not followed by a literal body, letting
// the caller roll back to ordinary indexing. Elements inside the braces are
// not defined syntax: they are reported once and skipped to the matching
// closing brace, retaining an invalid literal for tooling.
//
// Rules:
//   - rules/collections/collections.md — §13.3 canonical explicit empty forms
//   - rules/types/default_values.md — "List defaults"
//   - rules/foundations/grammar.md — "Collection and shaped types"
//   - rules/compiler/parser_recovery.md — "Bounded damage"
func (p *Parser) parseListCollectionLiteral(identifier *ast.Identifier, bracketToken lexer.Token) ast.Expression {
	defer p.withRecoveryContext(RecoveryContextArrayLiteral)()
	ref := &ast.TypeReference{Token: identifier.Token, Name: identifier.Value}
	ref = p.parseCollectionShapedTypeReferenceArgs(ref, bracketToken)
	if ref == nil || ref.Invalid || p.curToken.Type != lexer.RBRACKET || p.peekToken.Type != lexer.LBRACE {
		return nil
	}
	p.nextToken()
	literal := &ast.CollectionLiteral{Token: identifier.Token, Type: ref, Open: p.curToken}
	if p.peekToken.Type == lexer.RBRACE {
		p.nextToken()
		literal.Close = p.curToken
		return literal
	}
	unexpected := p.peekToken
	p.addDiagnostic(
		compilerdiagnostics.ParserInvalidExpression,
		unexpected,
		nil,
		&unexpected,
		"list literal must be empty: only list[T] {} and list[T, Capacity] {} are defined, got %q at %d:%d",
		unexpected.Lexeme,
		unexpected.Line,
		unexpected.Column,
	)
	literal.Invalid = true
	depth := 0
	for p.peekToken.Type != lexer.EOF {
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

// parseBitExtractionExpression parses the contextual call-shaped form
// `bit[Width](Value)` with the current token on `[`. It returns nil when the
// tokens do not form that shape, so the caller rolls back to ordinary
// indexing of a value named bit.
//
// Rules:
//   - rules/foundations/grammar.md — BitExtractionExpression
//   - rules/corrections/applied/md046-md056-bit-extraction-correction-20261012.md — § 8
func (p *Parser) parseBitExtractionExpression(identifier *ast.Identifier) ast.Expression {
	defer p.withRecoveryContext(RecoveryContextIndexSlice)()
	if p.curToken.Type != lexer.LBRACKET || p.peekToken.Type == lexer.RBRACKET {
		return nil
	}
	p.nextToken()
	width := p.parseExpression(LOWEST)
	if width == nil || p.peekToken.Type != lexer.RBRACKET {
		return nil
	}
	p.nextToken()
	if p.peekToken.Type != lexer.LPAREN {
		return nil
	}
	p.nextToken()
	argumentsOpen := p.curToken
	if p.peekToken.Type == lexer.RPAREN {
		return nil
	}
	p.nextToken()
	value := p.parseExpression(LOWEST)
	if value == nil || p.peekToken.Type != lexer.RPAREN {
		return nil
	}
	p.nextToken()
	extraction := &ast.BitExtractionExpression{Token: identifier.Token, Width: width, Value: value, ArgumentsOpen: argumentsOpen}
	if annotation, ok := p.parseAdjacentUnitAnnotation(); ok {
		extraction.UnitToken, extraction.Unit, extraction.UnitExpression, extraction.EndToken = annotation.open, annotation.unit, annotation.expression, annotation.close
	}
	return extraction
}

// isShapedMetadataLiteralType reports the compiler-known shaped metadata types
// whose literal is a positional component list. TensorLayout is an enum and
// has no literal.
//
// Rules:
//   - rules/collections/shaped-types.md — §§ 4.1, 6.0, 15.3 (MD-016)
func isShapedMetadataLiteralType(name string) bool {
	switch name {
	case "Shape", "Strides", "Axes", "AxisList":
		return true
	}
	return false
}

// rejectLegacyWordMoveArgument diagnoses the removed `move source` form in a
// call argument or union payload (`Some(move value)`) and keeps the source
// expression as the argument, so the rest of the list parses normally. `move`
// stays an ordinary identifier everywhere else.
//
// Rules:
//   - rules/memory/copy_move.md — § 10.4(2) "Union construction"
//   - rules/memory/ownership.md — §10 "Explicit move syntax"
func (p *Parser) rejectLegacyWordMoveArgument(arg ast.Expression) (ast.Expression, bool) {
	identifier, ok := arg.(*ast.Identifier)
	if !ok || identifier.Value != contextualMove || p.peekToken.Line != identifier.Token.Line ||
		!p.isExpressionStart(p.peekToken.Type) || p.peekToken.Type == lexer.LPAREN || p.peekToken.Type == lexer.LBRACKET {
		return nil, false
	}
	p.addError(
		"legacy word-form move syntax is not supported; write '<-' before the source, as in '<-%s', at %d:%d",
		p.peekToken.Lexeme, identifier.Token.Line, identifier.Token.Column,
	)
	p.nextToken()
	source := p.parseExpression(LOWEST)
	if source == nil {
		return nil, false
	}
	return source, true
}

// skipBalancedGroup consumes from the current opening token through its
// matching closing token, or stops at end of file.
func (p *Parser) skipBalancedGroup(open, close lexer.TokenType) {
	depth := 1
	for depth > 0 && p.peekToken.Type != lexer.EOF {
		p.nextToken()
		switch p.curToken.Type {
		case open:
			depth++
		case close:
			depth--
		}
	}
}

// skipCaptureEntry consumes the rest of an invalid capture entry up to, but
// not including, the next top-level comma or the closing parenthesis. It
// reports false when the list does not continue there (an unbalanced closer,
// a line break into the next statement, or end of file), so the caller stops
// parsing the capture clause instead of looping.
func (p *Parser) skipCaptureEntry() bool {
	depth := 0
	start := p.curToken.Line
	for p.peekToken.Type != lexer.EOF {
		switch p.peekToken.Type {
		case lexer.LPAREN, lexer.LBRACKET, lexer.LBRACE:
			depth++
		case lexer.RPAREN:
			if depth == 0 {
				return true
			}
			depth--
		case lexer.RBRACKET, lexer.RBRACE:
			if depth == 0 {
				return false
			}
			depth--
		case lexer.COMMA:
			if depth == 0 {
				return true
			}
		}
		if depth == 0 && p.peekToken.Line > start+1 {
			return false
		}
		p.nextToken()
	}
	return false
}
