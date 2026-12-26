package parser

import (
	"fmt"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/operators"
)

// foreignOperatorSpellings maps adjacent token sequences that other languages
// use as one operator to the Sec spelling a reader most likely wants. `**` is
// absent: `a ** b` multiplies by the referent of b.
// Rules: rules/foundations/operators.md — §§ 92, 93.
var foreignOperatorSpellings = map[string]string{
	"===": "Sec has no identity comparison; write `==`.",
	"!==": "Sec has no identity comparison; write `!=`.",
	"<>":  "Write `!=` for not equal.",
	"<=>": "Sec has no three-way comparison; test `<`, `==` and `>` separately.",
	"|>":  "Sec has no pipeline operator; call the function with the value as its argument.",
	">>>": "`>>` already shifts an unsigned value logically; convert to an unsigned type first.",
	"&^":  "Write `left & ~right` to clear bits.",
}

// foreignOperatorWords maps words that other languages use as binary operators
// to their Sec spelling. They stay ordinary identifiers in Sec.
// Rules: rules/foundations/operators.md — §§ 75, 93; lexical_structure.md — § 10.
var foreignOperatorWords = map[string]string{
	"and": "&&", "or": "||", "mod": "%", "xor": "^", "shl": "<<", "shr": ">>",
}

// isBinaryOnlyOperator lists tokens that join two operands and can never begin
// one, so one of them in an operand position proves that the operand is absent.
// Rules: rules/foundations/operators.md — §§ 7, 15; rules/compiler/parser_recovery.md — § 13.
func isBinaryOnlyOperator(t lexer.TokenType) bool {
	switch t {
	case lexer.SLASH, lexer.PERCENT, lexer.SHIFT_LEFT, lexer.SHIFT_RIGHT, lexer.LTE, lexer.GT, lexer.GTE,
		lexer.EQ, lexer.NEQ, lexer.BIT_AND, lexer.BIT_XOR, lexer.BIT_OR, lexer.AND, lexer.OR, lexer.IN:
		return true
	}
	return false
}

// operandMissingAfter reports that the operator at curToken has no operand: a
// closer or separator follows, a new statement starts on a later line, or the
// brace of the enclosing control statement comes next.
// Rules: rules/foundations/operators.md — § 107; rules/compiler/parser_recovery.md — §§ 7.2, 21, 63.
func (p *Parser) operandMissingAfter(operator lexer.Token) bool {
	return isMissingOperandBoundary(p.peekToken.Type) || p.nextStartsIndependentStatement(operator) ||
		p.stopBeforeBrace && p.peekToken.Type == lexer.LBRACE && !p.braceOperandAhead()
}

// braceOperandAhead distinguishes a set literal operand in a control header
// from the statement body: only an operand is followed by the body or by more
// of the condition on its closing line.
// Rules: rules/foundations/grammar.md — § 67A(3); rules/compiler/parser_recovery.md — § 7.3.
func (p *Parser) braceOperandAhead() bool {
	state := p.l.Snapshot()
	defer p.l.Restore(state)
	if !p.skipBalancedAhead(lexer.LBRACE, lexer.RBRACE) {
		return false
	}
	switch p.l.NextToken().Type {
	case lexer.LBRACE, lexer.AND, lexer.OR:
		return true
	}
	return false
}

// parseOperatorOperand parses the right operand of the operator at curToken. An
// absent operand and a duplicated operator each give one diagnostic and an
// invalid operand; the rest of the expression stays with its owner.
// Rules: rules/foundations/operators.md — § 107; rules/compiler/parser_recovery.md — §§ 13, 14.4, 63.
func (p *Parser) parseOperatorOperand(level precedence) ast.Expression {
	operator := p.curToken
	identity := (operator.Type == lexer.EQ || operator.Type == lexer.NEQ) && p.peekToken.Type == lexer.ASSIGN && sourceTokensTouch(operator, p.peekToken)
	if !identity && p.operandMissingAfter(operator) {
		return p.missingOperandExpression(operator, p.peekToken)
	}
	p.nextToken()
	if !identity && !isBinaryOnlyOperator(p.curToken.Type) {
		return p.parseExpression(level)
	}
	return p.duplicatedOperator(operator, level)
}

// duplicatedOperator reports two operators in a row, or one spelling from
// another language when the tokens touch, and keeps the operand after them.
// Rules: rules/foundations/operators.md — §§ 93, 107; rules/compiler/parser_recovery.md — §§ 7.3, 13.
func (p *Parser) duplicatedOperator(first lexer.Token, level precedence) ast.Expression {
	extra := p.curToken
	spelling, last := first.Lexeme, first
	message := fmt.Sprintf("operator %q has no operand before %q at %d:%d", first.Lexeme, extra.Lexeme, extra.Line, extra.Column)
	help := "Remove one of the operators, or write the operand between them."
	if sourceTokensTouch(last, extra) {
		if known, ok := foreignOperatorSpellings[spelling+extra.Lexeme]; ok {
			message = fmt.Sprintf("Sec has no operator %q at %d:%d", spelling+extra.Lexeme, first.Line, first.Column)
			help = known
		}
	}
	p.addDiagnosticWithHelp(diagnostics.ParserInvalidExpression, extra, &extra, help, message)
	return p.retainOperandAfter(extra, nil, diagnostics.ParserInvalidExpression, message, level)
}

// retainOperandAfter skips the misplaced operator at curToken together with any
// directly following ones, parses the known operand behind it, and publishes
// the invalid expression that holds both operands and the operator.
// Rules: rules/foundations/operators.md — § 107(3); rules/compiler/parser_recovery.md — §§ 7.1, 14.4.
func (p *Parser) retainOperandAfter(operator lexer.Token, left ast.Expression, id, message string, level precedence) *ast.InvalidExpression {
	invalid := p.invalidExpression(operator, message, id)
	invalid.Left, invalid.Operator = left, operator
	invalid.Recovery.Reported = true
	for isBinaryOnlyOperator(p.peekToken.Type) || p.isAssignmentOperator(p.peekToken.Type) && sourceTokensTouch(p.curToken, p.peekToken) {
		p.nextToken()
	}
	alias := operator.Type == lexer.INCREMENT || operator.Type == lexer.DECREMENT
	if p.isExpressionStart(p.peekToken.Type) && !p.operandMissingAfter(operator) && !(alias && startsLaterSourceLine(operator, p.peekToken)) {
		p.nextToken()
		invalid.Right = p.parseExpression(level)
	}
	invalid.Recovery.End = p.curToken
	return invalid
}

// missingLeftOperand reports a binary operator where an operand must begin and
// keeps the operand behind it.
// Rules: rules/foundations/operators.md — § 107; rules/compiler/parser_recovery.md — §§ 13, 14.4.
func (p *Parser) missingLeftOperand() ast.Expression {
	operator := p.curToken
	message := fmt.Sprintf("operator %q has no left operand at %d:%d", operator.Lexeme, operator.Line, operator.Column)
	p.addDiagnosticWithHelp(diagnostics.ParserInvalidExpression, operator, &operator, "Write the left operand before the operator.", message)
	level, _ := operators.TokenPrecedence(operator.Type)
	return p.retainOperandAfter(operator, nil, diagnostics.ParserInvalidExpression, message, level)
}

// rejectMisplacedOperator handles an operator that cannot continue the complete
// expression just parsed inside a delimiter: an assignment, `++`/`--`, a
// reserved question mark, or a comma expression in a group. Each gives one
// diagnostic and one invalid expression which holds the parts, so the owner
// still finds its closing delimiter.
// Rules: rules/foundations/operators.md — §§ 88, 92, 93, 107;
// rules/foundations/grammar.md — "Assignment is not expression syntax";
// rules/compiler/parser_recovery.md — §§ 7.2, 14.4, 63.
func (p *Parser) rejectMisplacedOperator(left ast.Expression) ast.Expression {
	operator := p.peekToken
	if p.stopBeforeBrace && p.conditionContext != "" && operator.Type == lexer.ASSIGN {
		return left
	}
	switch {
	case p.isAssignmentOperator(operator.Type), operator.Type == lexer.DECLARE, operator.Type == lexer.MOVE_DECLARE:
		p.nextToken()
		message := fmt.Sprintf("assignment %q cannot be used as an expression at %d:%d", operator.Lexeme, operator.Line, operator.Column)
		p.addDiagnosticWithHelp(diagnostics.ParserInvalidAssignmentExpr, operator, &operator, "Assignment is a statement and has no value. Assign before the expression, or write `==` to compare.", message)
		return p.retainOperandAfter(operator, left, diagnostics.ParserInvalidAssignmentExpr, message, LOWEST)
	case operator.Type == lexer.INCREMENT || operator.Type == lexer.DECREMENT:
		p.nextToken()
		message := fmt.Sprintf("%s is a statement-only alias and has no value at %d:%d", operator.Lexeme, operator.Line, operator.Column)
		p.addDiagnosticWithHelp(diagnostics.ParserInvalidAssignmentExpr, operator, &operator, "Write `value += 1` or `value -= 1` as its own statement, then use the value.", message)
		return p.retainOperandAfter(operator, left, diagnostics.ParserInvalidAssignmentExpr, message, LOWEST)
	case operator.Type == lexer.QUESTION:
		p.nextToken()
		p.diagnoseReservedQuestionMark()
		invalid := p.invalidExpression(operator, reservedQuestionMarkMessage, diagnostics.ParserReservedSyntax)
		invalid.Left, invalid.Operator, invalid.Recovery.Reported = left, operator, true
		p.skipReservedQuestionMarkTail()
		invalid.Recovery.End = p.curToken
		return invalid
	}
	return left
}

// skipReservedQuestionMarkTail consumes what `a ? b : c`, `a ?? b` and `a?.b`
// place after the reserved token, without giving any of them a meaning.
// Rules: rules/foundations/operators.md — §§ 92, 93; rules/compiler/parser_recovery.md — § 13.
func (p *Parser) skipReservedQuestionMarkTail() {
	delimiters := newDelimiterStack()
	question := p.curToken
	for p.peekToken.Type != lexer.EOF && sameSourceLine(question, p.peekToken) {
		if delimiters.empty() && (p.peekToken.Type == lexer.COMMA || p.peekToken.Type == lexer.LBRACE) {
			return
		}
		if !delimiters.canConsume(p.peekToken.Type) {
			return
		}
		p.nextToken()
		delimiters.consume(p.curToken.Type)
	}
}

// rejectForeignOperatorWord reports `left and right`: a word that Sec reads as
// an identifier, directly between two operands on one line, where no statement
// can begin.
// Rules: rules/foundations/operators.md — §§ 75, 93; rules/compiler/parser_recovery.md — § 7.3.
func (p *Parser) rejectForeignOperatorWord(left ast.Expression, level precedence) (ast.Expression, bool) {
	word := p.peekToken
	replacement, ok := foreignOperatorWords[word.Lexeme]
	if !ok || !sameSourceLine(p.curToken, word) {
		return left, false
	}
	state := p.l.Snapshot()
	next := p.l.NextToken()
	p.l.Restore(state)
	if !sameSourceLine(word, next) {
		return left, false
	}
	switch next.Type {
	case lexer.IDENT, lexer.SELF, lexer.INT, lexer.FLOAT, lexer.STRING, lexer.CHAR, lexer.TRUE, lexer.FALSE, lexer.NOT, lexer.BIT_NOT:
	default:
		return left, false
	}
	p.nextToken()
	message := fmt.Sprintf("%q is not an operator in Sec at %d:%d", word.Lexeme, word.Line, word.Column)
	p.addDiagnosticWithHelp(diagnostics.ParserInvalidExpression, word, &word, "Write `"+replacement+"`.", message)
	return p.retainOperandAfter(word, left, diagnostics.ParserInvalidExpression, message, level), true
}

// contextualOperatorWithoutOperand recognizes `left x` and `left is` at the end
// of an expression: the word follows an operand on its line and only a boundary
// comes next, so it cannot begin a statement.
// Rules: rules/foundations/operators.md — §§ 10.4, 32, 107; rules/compiler/parser_recovery.md — § 63.
func (p *Parser) contextualOperatorWithoutOperand() bool {
	word := p.peekToken
	if p.conditionContext != "" || word.Type != lexer.IDENT || word.Lexeme != contextualX && word.Lexeme != contextualIs || !sameSourceLine(p.curToken, word) {
		return false
	}
	state := p.l.Snapshot()
	next := p.l.NextToken()
	p.l.Restore(state)
	return isMissingOperandBoundary(next.Type) && next.Type != lexer.ASSIGN && next.Type != lexer.COLON || startsLaterSourceLine(word, next)
}

// closeUnfinishedGroup keeps the content of a group whose closing parenthesis
// is missing before the enclosing block ends or a later statement starts.
// Rules: rules/compiler/parser_recovery.md — §§ 7.2, 20; rules/foundations/operators.md — § 107.
func (p *Parser) closeUnfinishedGroup(open lexer.Token, closer lexer.TokenType, name, construct string) bool {
	if p.peekToken.Type == closer {
		return false
	}
	if p.peekToken.Type == lexer.EOF || p.peekToken.Type != lexer.RBRACE && !startsLaterSourceLine(p.curToken, p.peekToken) {
		return false
	}
	next, index := p.peekToken, len(p.diagnostics)
	p.addDiagnostic(diagnostics.ParserUnterminatedDelimiter, next, []lexer.TokenType{closer}, &next,
		"missing '%s' to close the %s opened at %d:%d", name, construct, open.Line, open.Column)
	if len(p.diagnostics) > index {
		// The insertion point is the reported boundary; whether the closer
		// belonged earlier in the group is not proven.
		p.recovery = append(p.recovery, RecoveryEvent{
			Kind: RecoveryInsertMissingToken, Confidence: RecoveryProbable,
			DiagnosticID: diagnostics.ParserUnterminatedDelimiter, diagnosticIndex: index,
			Start: next, End: next, Expected: []lexer.TokenType{closer},
			Context: p.diagnostics[index].Context, Episode: p.diagnostics[index].Episode,
		})
	}
	p.endRecoveryEpisode()
	return true
}

// addDiagnosticWithHelp records one parser diagnostic with its correction.
// Rules: rules/compiler/parser_recovery.md — §§ 9, 16, 17.
func (p *Parser) addDiagnosticWithHelp(id string, at lexer.Token, unexpected *lexer.Token, help, message string) {
	before := len(p.diagnostics)
	p.addDiagnostic(id, at, nil, unexpected, "%s", message)
	if len(p.diagnostics) > before {
		p.diagnostics[len(p.diagnostics)-1].Help = help
	}
}

// rejectCommaExpression reports `(a, b)`: Sec has neither a comma expression
// nor tuples. The first value and the others stay in one invalid expression.
// Rules: rules/foundations/operators.md — § 93; rules/compiler/parser_recovery.md — § 14.4.
func (p *Parser) rejectCommaExpression(first ast.Expression) ast.Expression {
	p.nextToken()
	comma := p.curToken
	message := fmt.Sprintf("parentheses hold one expression in Sec, got a comma at %d:%d", comma.Line, comma.Column)
	p.addDiagnosticWithHelp(diagnostics.ParserInvalidExpression, comma, &comma, "Sec has no comma expression or tuple. Use a struct, or separate statements.", message)
	invalid := p.retainOperandAfter(comma, first, diagnostics.ParserInvalidExpression, message, LOWEST)
	for p.peekToken.Type == lexer.COMMA {
		p.nextToken()
		if !p.isExpressionStart(p.peekToken.Type) {
			break
		}
		p.nextToken()
		p.parseExpression(LOWEST)
	}
	return invalid
}

// rejectNegationWord reports the prefix word `not`, which Sec reads as an
// identifier: directly before an operand on its line it can only be a negation.
// Rules: rules/foundations/operators.md — §§ 15.3, 93; rules/compiler/parser_recovery.md — § 7.3.
func (p *Parser) rejectNegationWord() (ast.Expression, bool) {
	word := p.curToken
	if word.Lexeme != contextualNot || !sameSourceLine(word, p.peekToken) {
		return nil, false
	}
	switch p.peekToken.Type {
	case lexer.IDENT, lexer.SELF, lexer.TRUE, lexer.FALSE, lexer.NOT:
	default:
		return nil, false
	}
	message := fmt.Sprintf("%q is not an operator in Sec at %d:%d", word.Lexeme, word.Line, word.Column)
	p.addDiagnosticWithHelp(diagnostics.ParserInvalidExpression, word, &word, "Write `!` before the condition.", message)
	return p.retainOperandAfter(word, nil, diagnostics.ParserInvalidExpression, message, PREFIX), true
}
