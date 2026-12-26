package parser

import (
	"fmt"

	"sec/internal/ast"
	compilerdiagnostics "sec/internal/diagnostics"
	"sec/internal/lexer"
)

// Rules: rules/foundations/grammar.md — TypeContract; rules/compiler/parser_recovery.md §34.
func (p *Parser) parseContractSequence() ast.Contract {
	defer p.withRecoveryContext(RecoveryContextContract)()
	contracts := []ast.Contract{}
	var firstToken lexer.Token
	for p.isContractStart(p.peekToken) {
		p.nextToken()
		if len(contracts) == 0 {
			firstToken = p.curToken
		}
		contract := p.parseCurrentContract()
		if contract == nil {
			return nil
		}
		contracts = append(contracts, contract)
	}
	if len(contracts) == 0 {
		return nil
	}
	if len(contracts) == 1 {
		return contracts[0]
	}
	return &ast.ContractList{Token: firstToken, Contracts: contracts}
}

// Recovery audit: Unknown-contract failure propagates through parseContractSequence
// to the declaration/member owner, which retains invalid source. Contract
// dispatch is normally entered only after isContractStart succeeds.
// Rules: rules/compiler/parser_recovery.md §§7,11,14,24–27,33–34,55–56.
func (p *Parser) parseCurrentContract() ast.Contract {
	defer p.withRecoveryContext(RecoveryContextContract)()
	switch {
	case p.curToken.Type == lexer.RANGE_KW:
		return p.parseRangeContract()
	case p.curToken.Type == lexer.IN:
		return p.parseMembershipContract()
	case p.curToken.Type == lexer.IDENT:
		switch lexer.ContractWordRoleOf(p.curToken.Lexeme) {
		case lexer.ValueContractWord:
			return p.parseValueContract(p.curToken.Lexeme)
		case lexer.MarkerContractWord:
			return &ast.MarkerContract{Token: p.curToken, Name: p.curToken.Lexeme}
		case lexer.PatternContractWord:
			return p.parseRegexContract()
		case lexer.ScaleContractWord:
			return p.parseScaleContract()
		}
	}
	p.addError("unknown contract %q at %d:%d", p.curToken.Lexeme, p.curToken.Line, p.curToken.Column)
	return nil
}

// parseContractArgument parses one contract argument. `in` after a complete
// argument is the head of a membership contract, not the membership operator;
// inside parentheses, calls and indexes it keeps its operator meaning.
// Rules: rules/foundations/grammar.md — §§ 17(1), 17(3); rules/types/contracts.md — § 7.
func (p *Parser) parseContractArgument() ast.Expression {
	previous := p.contractArgument
	p.contractArgument = true
	argument := p.parseExpression(LOWEST)
	p.contractArgument = previous
	return argument
}

// parseRegexContract parses `regex Pattern`, retaining the pattern as an
// ordinary constant expression. Whether it is a compile-time string is a Sema
// decision; the parser does not interpret the regular-expression syntax.
//
// Rules:
//   - rules/types/contracts.md — "String and collection contracts"
//   - rules/foundations/grammar.md — "Type contracts" (sequential contracts)
//
// A pattern missing at the end of the type declaration (end of file or a following
// statement start) is retained as an invalid expression
// so the declaration and its later siblings survive. A following contract
// word or `default` is a synchronization point, never a pattern.
//
// Recovery: rules/compiler/parser_recovery.md — "Type-contract recovery", "Bounded damage"
func (p *Parser) parseRegexContract() ast.Contract {
	defer p.withRecoveryContext(RecoveryContextContract)()
	contract := &ast.RegexContract{Token: p.curToken}
	if p.isAtTypeDeclEnd() || p.isContractStart(p.peekToken) || !p.isExpressionStart(p.peekToken.Type) {
		unexpected := p.peekToken
		message := fmt.Sprintf("missing regex contract pattern at %d:%d", unexpected.Line, unexpected.Column)
		p.addDiagnostic(compilerdiagnostics.ParserInvalidExpression, unexpected, nil, &unexpected, "%s", message)
		contract.Pattern = p.invalidExpression(unexpected, message, compilerdiagnostics.ParserInvalidExpression)
		return contract
	}
	p.nextToken()
	contract.Pattern = p.parseContractArgument()
	if contract.Pattern == nil {
		return nil
	}
	return contract
}

// parseMembershipContract retains the complete ordered membership syntax,
// including an empty list, so Sema can issue the canonical type diagnostic
// instead of collapsing the declaration into a generic parser failure.
//
// Rules:
//   - rules/foundations/grammar.md — "Type contracts", MembershipContract
//   - rules/types/contracts.md — "Ordered membership"
//   - rules/types/default_values.md — "Empty in [...] list"
//
// Recovery audit: Failure is propagated through parseContractSequence to the owning
// declaration/member recovery; the malformed contract is not silently
// removed from an otherwise valid declaration.
// Rules: rules/compiler/parser_recovery.md §§7,11,14,24–27,33–34,55–56.
func (p *Parser) parseMembershipContract() ast.Contract {
	defer p.withRecoveryContext(RecoveryContextContract)()
	contract := &ast.MembershipContract{Token: p.curToken}
	if !p.expectPeek(lexer.LBRACKET) {
		return nil
	}
	for p.peekToken.Type != lexer.RBRACKET && p.peekToken.Type != lexer.EOF {
		if !p.expectPeekExpressionStart() {
			return nil
		}
		value := p.parseExpression(LOWEST)
		if value == nil {
			return nil
		}
		contract.Values = append(contract.Values, value)
		if p.peekToken.Type == lexer.COMMA {
			p.nextToken()
			continue
		}
	}
	if !p.expectPeek(lexer.RBRACKET) {
		return nil
	}
	return contract
}

// parseScaleContract parses `scale Expression` (MD-049). A missing argument
// is kept as an invalid expression without consuming a following `range`,
// `default` or other contract, so the declaration survives recovery.
//
// Rules:
//   - rules/foundations/grammar.md — § 17(10)
//   - rules/foundations/lexical_structure.md — § 7.3.1
func (p *Parser) parseScaleContract() ast.Contract {
	defer p.withRecoveryContext(RecoveryContextContract)()
	contract := &ast.MarkerContract{Token: p.curToken, Name: p.curToken.Lexeme}
	if p.isAtTypeDeclEnd() || p.peekToken.Type == lexer.DEFAULT ||
		p.peekToken.Type == lexer.RANGE_KW || p.isContractStart(p.peekToken) || !p.isExpressionStart(p.peekToken.Type) {
		unexpected := p.peekToken
		message := fmt.Sprintf("missing scale contract argument at %d:%d", unexpected.Line, unexpected.Column)
		p.addDiagnostic(compilerdiagnostics.ParserInvalidExpression, unexpected, nil, &unexpected, "%s", message)
		contract.Value = p.invalidExpression(unexpected, message, compilerdiagnostics.ParserInvalidExpression)
		return contract
	}
	p.nextToken()
	contract.Value = p.parseContractArgument()
	if contract.Value == nil {
		return nil
	}
	return contract
}

// parseValueContract retains a missing contract value as invalid syntax and
// leaves following contracts and declarations available to their owners.
// Rules: rules/compiler/parser_recovery.md §§7.2,14.4,34.3.
// Recovery audit: Missing values are explicit InvalidExpression children. A deeper
// expression failure propagates via parseContractSequence to the declaration
// owner, which retains the malformed source rather than dropping a constraint.
// Rules: rules/compiler/parser_recovery.md §§7,11,14,24–27,33–34,55–56.
func (p *Parser) parseValueContract(name string) ast.Contract {
	defer p.withRecoveryContext(RecoveryContextContract)()
	contract := &ast.MarkerContract{Token: p.curToken, Name: name}
	if p.peekStartsEnclosingDeclaration(contract.Token) || p.peekToken.Type == lexer.DEFAULT || p.isContractStart(p.peekToken) || !p.isExpressionStart(p.peekToken.Type) {
		unexpected := p.peekToken
		message := fmt.Sprintf("missing %s contract argument at %d:%d", name, unexpected.Line, unexpected.Column)
		p.addDiagnostic(compilerdiagnostics.ParserInvalidExpression, unexpected, nil, &unexpected, "%s", message)
		contract.Value = p.invalidExpression(unexpected, message, compilerdiagnostics.ParserInvalidExpression)
		return contract
	}
	p.nextToken()
	contract.Value = p.parseContractArgument()
	if contract.Value == nil {
		return nil
	}
	return contract
}

// parseRangeContract parses `range [Expression] RangeOperator [Expression]`.
// Each bound is an ordinary expression; the owning semantic rule evaluates it
// in a SemanticCompileTimeRequiredContext. Expression parsing stops at the
// range operator because ranges are not infix operators, so
// `MinimumPort..MaximumPort` yields two bounds. An upper bound must start on
// the operator's line and cannot be `default` or a following contract word,
// which keeps an open-ended range (`range 1..`) unambiguous.
//
// Rules:
//   - rules/corrections/applied/missing-decisions-md010-md014-correction-20261003.md — §§ 3.11–3.14, 3.40
//   - rules/foundations/grammar.md — "Type contracts", RangeContract
//   - rules/compiler/parser_recovery.md — "Type-contract recovery", "Range contract"
//
// Recovery audit: A failed required range operator or bound invalidates the owning
// declaration via parseContractSequence. The owner retains invalid source;
// recovery does not invent numeric endpoints or a valid empty range.
// Rules: rules/compiler/parser_recovery.md §§7,11,14,24–27,33–34,55–56.
func (p *Parser) parseRangeContract() ast.Contract {
	defer p.withRecoveryContext(RecoveryContextContract)()
	contract := &ast.RangeContract{
		Token: p.curToken,
	}

	if !p.peekStartsEnclosingDeclaration(contract.Token) && p.isRangeContractBoundStart(p.peekToken) {
		p.nextToken()
		contract.Min = p.parseContractArgument()
		if contract.Min == nil {
			return nil
		}
		// `1...` is a misspelled range operator, not a spread bound.
		if spread, ok := contract.Min.(*ast.SpreadExpression); ok {
			p.addError("expected range operator ('..' or '..<'), got %q at %d:%d", spread.Token.Lexeme, spread.Token.Line, spread.Token.Column)
			return nil
		}
	}

	if !p.expectPeekRangeOperator() {
		return nil
	}

	contract.Exclusive = p.curToken.Type == lexer.RANGE_EXCLUSIVE

	if !p.isAtTypeDeclEnd() && allowsGrammarLayout(layoutRangeUpperBound, p.curToken, p.peekToken) && p.isRangeContractBoundStart(p.peekToken) {
		p.nextToken()
		contract.Max = p.parseContractArgument()
		if contract.Max == nil {
			return nil
		}
	}

	if !p.requireRangeBound(contract) {
		return nil
	}

	return contract
}

// Rules: rules/foundations/grammar.md — TypeContract; rules/compiler/parser_recovery.md §34.
// isRangeContractBoundStart reports whether token starts a range bound
// expression rather than the range operator, `default`, or another contract.
func (p *Parser) isRangeContractBoundStart(token lexer.Token) bool {
	// MD-049 § 14(4): an identifier spelled `scale` that can be a bound
	// expression is one (`range 0..scale`); write `scale N range 0..` for an
	// open bound with a scale contract.
	if token.Type == lexer.IDENT && lexer.ContractWordRoleOf(token.Lexeme) == lexer.ScaleContractWord {
		return true
	}
	if token.Type == lexer.RANGE || token.Type == lexer.RANGE_EXCLUSIVE || token.Type == lexer.DEFAULT || p.isContractStart(token) {
		return false
	}
	return p.isExpressionStart(token.Type)
}
