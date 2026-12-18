package parser

import (
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// recordCausalDelimiterRepair retains an enclosing delimiter repair under the
// diagnostic for the boundary which prevented its child from parsing. Unlike
// same-position deduplication, this follows explicit unexpected-token evidence:
// the child's primary may be on an operator on a different line and in a
// different grammar context. An episode alone is never evidence of causality.
// A consumed unexpected closer also explains the immediate failed expectation;
// advancing past it, synchronizing or completing an invalid node ends that link.
// Rules: rules/compiler/parser_recovery.md §§4.7,11,16–18,82.2–82.3.
func (p *Parser) recordCausalDelimiterRepair(id string, primary lexer.Token, expected []lexer.TokenType) bool {
	if p.activeEpisode == 0 || len(expected) != 1 || !isClosingDelimiter(expected[0]) ||
		(id != diagnostics.ParserMissingToken && id != diagnostics.ParserUnterminatedDelimiter) {
		return false
	}
	for index := len(p.diagnostics) - 1; index >= 0; index-- {
		cause := p.diagnostics[index]
		if cause.Episode != p.activeEpisode {
			break
		}
		// Only a malformed expression/type or a missing token supplies this
		// syntax dependency. Lexical, migration and semantic errors must not
		// hide an independently missing enclosing delimiter.
		switch cause.ID {
		case diagnostics.ParserInvalidExpression, diagnostics.ParserInvalidTypeReference, diagnostics.ParserMissingToken:
		default:
			continue
		}
		boundary := cause.Unexpected
		if boundary == nil || (!isClosingDelimiter(boundary.Type) && boundary.Type != lexer.EOF) {
			continue
		}
		if !sameRecoveryToken(*boundary, primary) &&
			!(sameRecoveryToken(*boundary, p.curToken) && sameRecoveryToken(primary, p.peekToken)) {
			continue
		}
		for _, event := range p.recovery {
			if event.Kind == RecoveryInsertMissingToken && event.diagnosticIndex == index &&
				sameRecoveryToken(event.Start, primary) && len(event.Expected) == 1 && event.Expected[0] == expected[0] {
				return true
			}
		}
		// Retain the repair and its original diagnostic index even though no
		// secondary message is published. Rollback then removes precisely the
		// events owned by an abandoned diagnostic, using the existing ledger.
		p.recovery = append(p.recovery, RecoveryEvent{
			Kind: RecoveryInsertMissingToken, Confidence: RecoveryProbable,
			DiagnosticID: cause.ID, diagnosticIndex: index,
			Start: primary, End: primary,
			Expected: append([]lexer.TokenType(nil), expected...),
			Context:  cause.Context, Episode: cause.Episode,
		})
		return true
	}
	return false
}

// sameRecoveryToken compares source identities, not just spelling or line.
// Rules: rules/compiler/parser_recovery.md §§11,14,17.
func sameRecoveryToken(left, right lexer.Token) bool {
	return left.File == right.File && left.ByteStart == right.ByteStart &&
		left.Line == right.Line && left.Column == right.Column &&
		left.Type == right.Type && left.Lexeme == right.Lexeme
}
