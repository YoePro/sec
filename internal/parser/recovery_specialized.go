package parser

import (
	"slices"

	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// skipTestParameterList consumes the balanced source-visible parameter list
// forbidden on a test declaration and leaves the following header/body token
// available to the owning parser.
//
// Rules:
//   - rules/tooling/testing.md — §5.5 "No parameters"
//   - rules/compiler/parser_recovery.md — "Recovery goals"
func (p *Parser) skipTestParameterList() {
	scan := p.beginRecoveryScan(true)
	defer scan.finish()
	delimiters := newDelimiterStack(lexer.RPAREN)
	for !delimiters.empty() && p.peekToken.Type != lexer.EOF {
		if !delimiters.canConsume(p.peekToken.Type) {
			return
		}
		scan.advance()
		delimiters.consume(p.curToken.Type)
	}
}

// recoverTestBodyStart skips an invalid test header up to its owned body while
// refusing to consume a later top-level declaration on a following line.
//
// Rules:
//   - rules/tooling/testing.md — §§5.4–5.6 test declaration shape
//   - rules/compiler/parser_recovery.md — "Declaration-header recovery"
func (p *Parser) recoverTestBodyStart() bool {
	scan := p.beginRecoveryScan(false)
	defer scan.finish()
	startLine := p.curToken.Line
	delimiters := newDelimiterStack()
	for p.peekToken.Type != lexer.EOF {
		if delimiters.empty() {
			if p.peekToken.Type == lexer.LBRACE {
				return true
			}
			if p.peekToken.Line > startLine && (isDeclarationStart(p.peekToken.Type) ||
				p.peekToken.Type == lexer.IDENT && p.peekToken.Lexeme == contextualTest) {
				return false
			}
		}
		if !delimiters.canConsume(p.peekToken.Type) {
			return false
		}
		scan.advance()
		delimiters.consume(p.curToken.Type)
	}
	return false
}

// skipConditionPatternPayload consumes the balanced payload list that starts at
// the current token so the condition can resynchronize at the body brace.
// Rules: rules/compiler/parser_recovery.md — "Recovery event", "Enclosing-boundary safety".
func (p *Parser) skipConditionPatternPayload() {
	scan := p.beginRecoveryScan(true)
	defer scan.finish()
	delimiters := newDelimiterStack()
	delimiters.consume(p.curToken.Type)
	for !delimiters.empty() && p.peekToken.Type != lexer.EOF {
		if !delimiters.canConsume(p.peekToken.Type) {
			return
		}
		scan.advance()
		delimiters.consume(p.curToken.Type)
	}
}

// skipRestOfStatementLine consumes the remaining tokens of the current line,
// keeping delimiters balanced and leaving a closing brace that ends the
// enclosing block for its owner.
// Rules: rules/compiler/parser_recovery.md — "Recovery event", "Enclosing-boundary safety".
func (p *Parser) skipRestOfStatementLine() {
	scan := p.beginRecoveryScan(false)
	defer p.endRecoveryEpisode()
	defer scan.finish()
	line := p.curToken.Line
	delimiters := newDelimiterStack()
	for p.peekToken.Type != lexer.EOF {
		if delimiters.empty() && p.peekToken.Line != line {
			return
		}
		if !delimiters.canConsume(p.peekToken.Type) {
			return
		}
		scan.advance()
		delimiters.consume(p.curToken.Type)
	}
}

// skipUntilBlockStart preserves foreign closers and later declarations while
// locating the owned body opener.
// Rules: rules/compiler/parser_recovery.md — "Declaration-header recovery", "Enclosing-boundary safety".
func (p *Parser) skipUntilBlockStart() {
	scan := p.beginRecoveryScan(false)
	defer scan.finish()
	delimiters := newDelimiterStack()
	if p.curToken.Type == lexer.LBRACE {
		return
	}
	for p.curToken.Type != lexer.EOF {
		if delimiters.empty() && (p.peekToken.Type == lexer.LBRACE) {
			p.nextToken() // the body opener belongs to the caller, not the skipped range
			return
		}
		if delimiters.empty() && startsLaterSourceLine(p.curToken, p.peekToken) && isDeclarationStart(p.peekToken.Type) {
			return
		}
		if !delimiters.canConsume(p.peekToken.Type) {
			return
		}
		scan.advance()
		delimiters.consume(p.curToken.Type)
	}
}

// skipRejectedMatchPayload keeps the invalid arm as one recovery episode. The
// outer payload '(' was already consumed, so the first unmatched ')' is its
// boundary; nested delimiters are balanced while scanning toward it, and
// unowned closers or the arm arrow remain available to the caller.
//
// Rule: rules/compiler/parser_recovery.md, match-arm synchronization.
func (p *Parser) skipRejectedMatchPayload() {
	scan := p.beginRecoveryScan(true)
	defer scan.finish()
	delimiters := newDelimiterStack(lexer.RPAREN)
	if _, opens := delimiterCloser(p.curToken.Type); opens {
		delimiters.consume(p.curToken.Type)
	}
	for !delimiters.empty() && p.peekToken.Type != lexer.EOF {
		if delimiters.depth() == 1 && p.peekToken.Type == lexer.ARROW {
			return
		}
		if !delimiters.canConsume(p.peekToken.Type) {
			return
		}
		scan.advance()
		delimiters.consume(p.curToken.Type)
	}
}

// recoverAttributeArguments skips to the `)` that closes the current argument
// list so the following declaration still parses. Foreign closing delimiters
// remain unconsumed.
// Rules: rules/compiler/parser_recovery.md — "Compiler-directive recovery", "Token and trivia retention", "Enclosing-boundary safety".
func (p *Parser) recoverAttributeArguments() {
	scan := p.beginRecoveryScan(false)
	defer scan.finish()
	delimiters := newDelimiterStack(lexer.RPAREN)
	for !delimiters.empty() && p.peekToken.Type != lexer.EOF {
		if !delimiters.canConsume(p.peekToken.Type) {
			return
		}
		// A later declaration proves the attribute list cannot own these tokens.
		if delimiters.depth() == 1 && startsLaterSourceLine(p.curToken, p.peekToken) && isDeclarationStart(p.peekToken.Type) {
			return
		}
		scan.advance()
		delimiters.consume(p.curToken.Type)
	}
}

// closeDeclarationBody consumes the closing brace of a declaration body. When
// the next declaration begins instead, the missing brace is reported once and
// that declaration stays available to the program.
// Rules: rules/compiler/parser_recovery.md — §§ 7.2, 33, 34, 37.3.
func (p *Parser) closeDeclarationBody(open lexer.Token, name string) {
	if p.peekToken.Type == lexer.RBRACE || !p.peekStartsEnclosingDeclaration(open) {
		p.expectPeek(lexer.RBRACE)
		return
	}
	p.reportMissingBodyClose(open, name)
}

// reportMissingBodyClose reports the missing brace of a declaration body at
// the declaration that follows it.
// Rules: rules/compiler/parser_recovery.md — §§ 7.2, 37.3.
func (p *Parser) reportMissingBodyClose(open lexer.Token, name string) {
	next := p.peekToken
	p.addDiagnostic(diagnostics.ParserUnterminatedDelimiter, next, []lexer.TokenType{lexer.RBRACE}, &next,
		"missing '}' to close the %s opened at %d:%d", name, open.Line, open.Column)
	p.endRecoveryEpisode()
}

// skipToParameterBoundary skips what stands where a parameter type belongs, up
// to the comma or parenthesis that ends the parameter on the same line.
// Rules: rules/compiler/parser_recovery.md — §§ 7.2, 28, 30.
func (p *Parser) skipToParameterBoundary() bool {
	return p.skipOnLineTo(lexer.COMMA, lexer.RPAREN)
}

// skipToBodyOnLine skips the rest of a rejected signature up to the brace of
// its body on the same line.
// Rules: rules/compiler/parser_recovery.md — §§ 7.2, 46.2.
func (p *Parser) skipToBodyOnLine() bool {
	return p.skipOnLineTo(lexer.LBRACE)
}

// skipOnLineTo leaves the first unnested target on the current line as the next
// token and reports whether there is one.
// Rules: rules/compiler/parser_recovery.md — §§ 7.2, 28.
func (p *Parser) skipOnLineTo(targets ...lexer.TokenType) bool {
	delimiters := newDelimiterStack()
	for p.peekToken.Type != lexer.EOF && sameSourceLine(p.curToken, p.peekToken) {
		if delimiters.empty() && slices.Contains(targets, p.peekToken.Type) {
			return true
		}
		if !delimiters.canConsume(p.peekToken.Type) {
			// A closer that no opener inside the list matches ends it.
			if slices.Contains(targets, p.peekToken.Type) {
				return true
			}
			if !delimiters.empty() || p.peekToken.Type != lexer.RPAREN {
				return false
			}
		} else {
			delimiters.consume(p.peekToken.Type)
		}
		p.nextToken()
	}
	return false
}

// closeParameterList keeps the parameters of a list whose `)` is missing when
// a return type, the body, or a later line follows.
// Rules: rules/compiler/parser_recovery.md — §§ 7.2, 30.
func (p *Parser) closeParameterList(open lexer.Token) bool {
	next := p.peekToken
	if next.Type != lexer.LBRACE && next.Type != lexer.RBRACE && next.Type != lexer.EOF &&
		!isTypeStart(next.Type) && !startsLaterSourceLine(p.curToken, next) {
		return false
	}
	p.addDiagnostic(diagnostics.ParserUnterminatedDelimiter, next, []lexer.TokenType{lexer.RPAREN}, &next,
		"missing ')' to close the parameter list opened at %d:%d", open.Line, open.Column)
	p.unclosedParameters = next
	p.endRecoveryEpisode()
	return true
}

// unclosedParametersEndAt reports whether the token is where a parameter list
// without its `)` was closed.
// Rules: rules/compiler/parser_recovery.md — §§ 4.7, 30.
func (p *Parser) unclosedParametersEndAt(token lexer.Token) bool {
	return p.unclosedParameters.Line != 0 && p.unclosedParameters.Line == token.Line && p.unclosedParameters.Column == token.Column
}

// peekEndsInterface reports whether the next line begins a declaration that
// no interface requirement can be. A function counts only when a body opens
// on its line, since an unindented requirement is also written in column one.
// Rules: rules/compiler/parser_recovery.md — §§ 37.3, 42;
// rules/declarations/interfaces.md — § 2.
func (p *Parser) peekEndsInterface(open lexer.Token) bool {
	if !p.peekStartsEnclosingDeclaration(open) {
		return false
	}
	if p.peekToken.Type != lexer.FN {
		return true
	}
	state := p.l.Snapshot()
	defer p.l.Restore(state)
	for next := p.l.NextToken(); next.Type != lexer.EOF && next.Line == p.peekToken.Line; next = p.l.NextToken() {
		if next.Type == lexer.LBRACE {
			return true
		}
	}
	return false
}

// skipImportEntry leaves a reported import entry for the next one or the end
// of the group.
// Rules: rules/compiler/parser_recovery.md — §§ 7.2, 14.
func (p *Parser) skipImportEntry() {
	for p.peekToken.Type != lexer.EOF && p.peekToken.Type != lexer.RPAREN && sameSourceLine(p.curToken, p.peekToken) {
		p.nextToken()
	}
	p.endRecoveryEpisode()
}

// skipRegisterField leaves a reported register field for the next one, which
// follows a comma or begins a later line.
// Rules: rules/compiler/parser_recovery.md — §§ 7.2, 14; rules/foundations/grammar.md — § 46.
func (p *Parser) skipRegisterField() {
	start, skipped := p.curToken, 1
	for p.peekToken.Type != lexer.EOF && p.peekToken.Type != lexer.RBRACE && !p.peekStartsEnclosingDeclaration(p.curToken) {
		if startsLaterSourceLine(p.curToken, p.peekToken) && (p.peekToken.Type == lexer.IDENT || p.peekToken.Type == lexer.UNDERSCORE) {
			break
		}
		p.nextToken()
		skipped++
		if p.curToken.Type == lexer.COMMA {
			break
		}
	}
	p.recordSkippedRecovery(start, p.curToken, skipped, RecoveryProbable)
	p.endRecoveryEpisode()
}

// skipEventRemainder leaves the rest of a reported event header on its line.
// Rules: rules/compiler/parser_recovery.md — §§ 7.2, 14.
func (p *Parser) skipEventRemainder() {
	for p.peekToken.Type != lexer.EOF && p.peekToken.Type != lexer.RBRACE && p.peekToken.Type != lexer.LBRACE && sameSourceLine(p.curToken, p.peekToken) {
		p.nextToken()
	}
}
