package parser

import (
	"strconv"

	"sec/internal/ast"
	"sec/internal/lexer"
)

// parseArrayLiteral retains completed array elements when EOF provides a safe
// synchronization boundary. The missing bracket is still emitted as a
// structured virtual-token repair, so recovery helps tooling without making
// the incomplete literal valid source.
//
// Rules:
//   - rules/compiler/parser_recovery.md — "Array-literal recovery"
//   - rules/compiler/parser_recovery.md — "Recovery goals"
//
// Recovery audit: Internal failures are retained by parseExpression as InvalidExpression
// with the primary diagnostic, real source region and recovery event; no
// committed source expression is published as an absent AST child.
// Rules: rules/compiler/parser_recovery.md §§7,11,14,31–32,37,63–66.
func (p *Parser) parseArrayLiteral() ast.Expression {
	defer p.withRecoveryContext(RecoveryContextArrayLiteral)()
	lit := &ast.ArrayLiteral{Token: p.curToken}

	p.skipPeekComments()
	if p.peekToken.Type == lexer.RBRACKET {
		p.nextToken()
		return lit
	}

	for {
		if p.nextStartsIndependentStatement(lit.Token) {
			p.expectPeek(lexer.RBRACKET)
			return lit
		}
		p.nextToken()
		element := p.parseExpression(LOWEST)
		if element == nil {
			return nil
		}
		element = p.rejectMisplacedOperator(element)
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

// Recovery audit: A receiver which is not a type cannot commit a valid struct
// construction. Pratt recovery retains the previous receiver/operator as
// InvalidExpression, rather than inventing a nominal type.
// Rules: rules/compiler/parser_recovery.md §§7,11,14,31–32,37,63–66.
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
//
// Recovery audit: Invalid field positions retain InvalidExpression items separately
// from semantic fields, and list recovery preserves later fields. Remaining
// failures are retained by the committed expression boundary with their base.
// Rules: rules/compiler/parser_recovery.md §§7,11,14,31–32,37,63–66.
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
		if p.nextStartsIndependentStatement(lit.Open) {
			p.expectPeek(lexer.RBRACE)
			return lit
		}
		p.nextToken()
		itemStart, diagnosticStart := p.curToken, len(p.diagnostics)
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
				invalid := p.retainFailedExpression(itemStart, diagnosticStart)
				invalid.Left = value
				lit.InvalidItems = append(lit.InvalidItems, invalid)
				p.recoverLiteralItem(lit.Open, lexer.RBRACE)
				if p.peekToken.Type == lexer.COMMA {
					p.nextToken()
				}
				continue
			}
			field.Name = name
			if switchCase && p.peekToken.Type != lexer.COLON {
				return p.recoverSwitchStructPattern(ref)
			}
			p.expectPeek(lexer.COLON) // A missing colon remains a diagnostic, not source syntax.
			if p.nextStartsIndependentStatement(p.curToken) {
				field.Value = p.missingOperandExpression(p.curToken, p.peekToken)
			} else {
				p.nextToken()
				field.Value = p.parseExpression(LOWEST)
			}
			if field.Value == nil {
				return nil
			}
		}

		fieldEnd := p.curToken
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
			if allowsGrammarLayout(layoutStructLiteralItem, fieldEnd, p.peekToken) {
				continue
			}
			p.addError("expected ',' or '}' after struct literal field")
			continue
		case lexer.RBRACE:
			break
		default:
			if p.nextStartsIndependentStatement(lit.Open) {
				p.expectPeek(lexer.RBRACE)
				return lit
			}
			p.addError("expected ',' or '}' after struct literal field")
			p.nextToken()
			lit.InvalidItems = append(lit.InvalidItems, p.retainFailedExpression(p.curToken, diagnosticStart))
			p.recoverLiteralItem(lit.Open, lexer.RBRACE)
			if p.peekToken.Type == lexer.COMMA {
				p.nextToken()
			}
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
