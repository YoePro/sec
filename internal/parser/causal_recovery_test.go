package parser

import (
	"fmt"
	"reflect"
	"testing"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// A child diagnostic may be anchored before the token which blocked it. The
// enclosing expectation must follow that causal token, even across contexts,
// rather than requiring identical primary positions or hiding every error in
// the episode. Repairs remain attached to the original diagnostic.
// Rules: rules/compiler/parser_recovery.md §§11,16–18,82.2–82.3.
func TestCausalRecoveryDelimiterDependencies(t *testing.T) {
	for _, causeID := range []string{diagnostics.ParserInvalidExpression, diagnostics.ParserInvalidTypeReference, diagnostics.ParserMissingToken} {
		for _, closer := range []lexer.TokenType{lexer.RPAREN, lexer.RBRACKET, lexer.RBRACE} {
			for _, consumed := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/%s/consumed=%t", causeID, closer, consumed), func(t *testing.T) {
					p := New(lexer.NewWithFile("+\n) next", "causal.sec"))
					p.diagnosticContext = RecoveryContextType
					boundary := p.peekToken
					p.addDiagnostic(causeID, p.curToken, nil, &boundary, "child failed at boundary")
					if consumed {
						p.nextToken()
					}
					primary := p.peekToken
					p.diagnosticContext = RecoveryContextFunction
					// Repeated callers do not duplicate either the primary or repair.
					for range 2 {
						p.addDiagnostic(diagnostics.ParserMissingToken, primary, []lexer.TokenType{closer}, &primary, "dependent closer")
					}
					if len(p.Diagnostics()) != 1 || len(p.Errors()) != 1 || len(p.RecoveryEvents()) != 1 {
						t.Fatalf("diagnostics=%+v errors=%v repairs=%+v", p.Diagnostics(), p.Errors(), p.RecoveryEvents())
					}
					cause, repair := p.Diagnostics()[0], p.RecoveryEvents()[0]
					if sameRecoveryToken(cause.Primary, repair.Start) || repair.diagnosticIndex != 0 ||
						repair.Episode != cause.Episode || repair.Context != cause.Context || repair.DiagnosticID != cause.ID ||
						repair.Kind != RecoveryInsertMissingToken || repair.Confidence != RecoveryProbable ||
						!sameRecoveryToken(repair.Start, primary) || len(repair.Expected) != 1 || repair.Expected[0] != closer {
						t.Fatalf("cause=%+v repair=%+v", cause, repair)
					}
				})
			}
		}
	}
}

// Truncation has an exact EOF identity, not a guessed source range. Its
// dependent delimiter expectation remains a repair of the same primary.
// Rules: rules/compiler/parser_recovery.md §§16–17,82.5.
func TestCausalRecoveryEOFBoundary(t *testing.T) {
	p := New(lexer.NewWithFile("+\n", "causal.sec"))
	boundary := p.peekToken
	if boundary.Type != lexer.EOF {
		t.Fatal(boundary)
	}
	p.missingOperandExpression(p.curToken, boundary)
	if p.expectPeek(lexer.RPAREN) || len(p.Diagnostics()) != 1 || len(p.RecoveryEvents()) != 1 {
		t.Fatalf("diagnostics=%+v repairs=%+v", p.Diagnostics(), p.RecoveryEvents())
	}
	if repair := p.RecoveryEvents()[0]; repair.Start.Type != lexer.EOF || repair.diagnosticIndex != 0 {
		t.Fatalf("lost EOF repair: %+v", repair)
	}
}

// Episode membership, source proximity and token spelling are insufficient to
// erase a diagnostic. In particular lexical errors and independent punctuation
// failures remain visible, including after synchronization and caller return.
// Rules: rules/compiler/parser_recovery.md §§4.7,7.2,16–18,82.3.
func TestCausalRecoveryKeepsIndependentDiagnostics(t *testing.T) {
	for _, name := range []string{
		"no unexpected token", "non-delimiter boundary", "lexer error", "migration diagnostic",
		"different source", "different token", "not immediate lookahead", "advanced past boundary",
		"synchronized", "independent missing name", "independent expression", "multiple expectations",
	} {
		t.Run(name, func(t *testing.T) {
			p := New(lexer.NewWithFile("+\n) next later", "causal.sec"))
			boundary := p.peekToken
			unexpected := &boundary
			causeID, secondaryID := diagnostics.ParserInvalidExpression, diagnostics.ParserMissingToken
			expected := []lexer.TokenType{lexer.RBRACKET}
			if name == "no unexpected token" {
				unexpected = nil
			}
			if name == "non-delimiter boundary" {
				boundary.Type = lexer.COMMA
			}
			if name == "lexer error" {
				causeID = diagnostics.LexerMalformedEscape
			}
			if name == "migration diagnostic" {
				causeID = diagnostics.ParserReservedSyntax
			}
			p.addDiagnostic(causeID, p.curToken, nil, unexpected, "primary")
			primary := p.peekToken
			switch name {
			case "different source":
				primary.File = "other.sec"
			case "different token":
				primary.Column++
			case "not immediate lookahead":
				p.nextToken()
				primary = p.peekToken
				primary.Column++
			case "advanced past boundary":
				p.nextToken()
				p.nextToken()
				primary = p.peekToken
			case "synchronized":
				p.endRecoveryEpisode()
			case "independent missing name":
				expected[0] = lexer.IDENT
			case "independent expression":
				secondaryID = diagnostics.ParserInvalidExpression
			case "multiple expectations":
				expected = append(expected, lexer.COMMA)
			}
			p.addDiagnostic(secondaryID, primary, expected, &primary, "independent")
			if len(p.Diagnostics()) != 2 || len(p.Errors()) != 2 {
				t.Fatalf("independent diagnostic suppressed: %+v", p.Diagnostics())
			}
		})
	}
}

// Speculation can add repairs without adding a diagnostic. A full checkpoint
// must remove these repairs while retaining the committed parent's episode;
// pure token lookahead must preserve that same episode.
// Rules: rules/compiler/parser_recovery.md §§7.3,16–18.
func TestCausalRecoveryCheckpointRestoresCommittedCause(t *testing.T) {
	p := New(lexer.NewWithFile("+\n) next", "causal.sec"))
	boundary := p.peekToken
	p.addDiagnostic(diagnostics.ParserInvalidExpression, p.curToken, nil, &boundary, "committed")
	checkpoint := p.checkpointRecovery()
	if p.tokenAfterPeek() != lexer.IDENT || p.checkpointRecovery() != checkpoint {
		t.Fatal("pure lookahead changed committed recovery state")
	}
	p.addDiagnostic(diagnostics.ParserMissingToken, boundary, []lexer.TokenType{lexer.RBRACKET}, &boundary, "speculative repair")
	if len(p.RecoveryEvents()) != 1 {
		t.Fatal(p.RecoveryEvents())
	}
	p.restoreRecovery(checkpoint)
	if len(p.RecoveryEvents()) != 0 || p.checkpointRecovery() != checkpoint || len(p.Diagnostics()) != 1 {
		t.Fatalf("speculation leaked: %+v %+v", p.RecoveryEvents(), p.checkpointRecovery())
	}
	p.addDiagnostic(diagnostics.ParserMissingToken, boundary, []lexer.TokenType{lexer.RPAREN}, &boundary, "committed repair")
	if len(p.Diagnostics()) != 1 || len(p.RecoveryEvents()) != 1 {
		t.Fatal(p.Diagnostics(), p.RecoveryEvents())
	}
	p.rollbackErrors(0)
	if len(p.Diagnostics()) != 0 || len(p.RecoveryEvents()) != 0 || p.activeEpisode != 0 {
		t.Fatal("abandoned cause retained diagnostics, repairs or active ownership")
	}
	p.addDiagnostic(diagnostics.ParserInvalidExpression, p.curToken, nil, &boundary, "new branch")
	if p.Diagnostics()[0].Episode != 1 {
		t.Fatal(p.Diagnostics())
	}
}

// Causal suppression does not spend the diagnostic budget, but a real next
// error still produces exactly one terminal limit diagnostic.
// Rules: rules/compiler/parser_recovery.md §§16–18.
func TestCausalRecoveryPreservesDiagnosticBudget(t *testing.T) {
	p := New(lexer.NewWithFile("+\n) next", "causal.sec"))
	for i := 0; i < maxParserDiagnostics-2; i++ {
		p.endRecoveryEpisode()
		primary := p.curToken
		primary.Line = i + 10
		p.addDiagnostic(diagnostics.ParserSyntaxError, primary, nil, nil, "independent")
	}
	p.endRecoveryEpisode()
	boundary := p.peekToken
	p.addDiagnostic(diagnostics.ParserInvalidExpression, p.curToken, nil, &boundary, "cause")
	p.addDiagnostic(diagnostics.ParserMissingToken, boundary, []lexer.TokenType{lexer.RBRACKET}, &boundary, "secondary")
	if len(p.Diagnostics()) != maxParserDiagnostics-1 || p.limitReached {
		t.Fatal(p.Diagnostics())
	}
	p.endRecoveryEpisode()
	p.addDiagnostic(diagnostics.ParserSyntaxError, boundary, nil, nil, "real next error")
	p.addDiagnostic(diagnostics.ParserSyntaxError, boundary, nil, nil, "after cap")
	if len(p.Diagnostics()) != maxParserDiagnostics || p.Diagnostics()[maxParserDiagnostics-1].ID != diagnostics.ParserRecoveryLimit {
		t.Fatal(p.Diagnostics())
	}
}

// Public parsing retains invalid source and later siblings while publishing
// only the causal primary for an index whose wrong closer was consumed.
// Rules: rules/compiler/parser_recovery.md §§7,11,16–17,31,37,82.2–82.3.
func TestCausalRecoveryRetainsInvalidIndexAndFollowingDeclarations(t *testing.T) {
	const source = "module main\nfn Work() void {\n let x := foo[)\n let y := 1\n}\nfn Next() void {}\n"
	parse := func() ParseResult { return New(lexer.NewWithFile(source, "causal.sec")).Parse() }
	result := parse()
	if !result.HasErrors || result.Fatal || len(result.Diagnostics) != 1 || result.Diagnostics[0].ID != diagnostics.ParserInvalidExpression {
		t.Fatalf("result=%+v", result)
	}
	if !reflect.DeepEqual(result.Diagnostics, parse().Diagnostics) || !reflect.DeepEqual(result.Recovery, parse().Recovery) {
		t.Fatal("nondeterministic causal recovery")
	}
	if len(result.Program.Statements) != 3 {
		t.Fatal(result.Program.Statements)
	}
	fn, ok := result.Program.Statements[1].(*ast.FunctionDeclaration)
	if !ok || fn.Name.Value != "Work" || fn.Body == nil || len(fn.Body.Statements) != 2 {
		t.Fatal(result.Program.Statements[1])
	}
	binding, ok := fn.Body.Statements[0].(*ast.LetStatement)
	if !ok {
		t.Fatal(fn.Body.Statements[0])
	}
	invalid, ok := binding.Value.(*ast.InvalidExpression)
	if !ok || invalid.Recovery == nil || !invalid.Recovery.Reported || invalid.Recovery.DiagnosticID != result.Diagnostics[0].ID {
		t.Fatalf("invalid child lost: %+v", binding.Value)
	}
	following, ok := fn.Body.Statements[1].(*ast.LetStatement)
	if !ok || following.Name.Value != "y" {
		t.Fatal(fn.Body.Statements[1])
	}
	next, ok := result.Program.Statements[2].(*ast.FunctionDeclaration)
	if !ok || next.Name.Value != "Next" {
		t.Fatal(result.Program.Statements[2])
	}
	found := false
	for _, event := range result.Recovery {
		if event.Kind == RecoveryInsertMissingToken && len(event.Expected) == 1 && event.Expected[0] == lexer.RBRACKET {
			found = event.DiagnosticID == result.Diagnostics[0].ID && event.diagnosticIndex == 0 && event.Episode == result.Diagnostics[0].Episode
		}
	}
	if !found {
		t.Fatal("dependent delimiter repair lost", result.Recovery)
	}
}
