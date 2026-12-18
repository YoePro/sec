package cst

import (
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// Suppressed secondary messages do not erase the enclosing missing-delimiter
// repair, source tokens or the diagnostic which owns the invalid subtree.
// Rules: rules/compiler/parser_recovery.md §§11,14,16–17; rules/tooling/formatter.md §25.
func TestCausalRecoveryPreservesLosslessRepair(t *testing.T) {
	const source = "module main\nfn Work() void {\n let x := foo[)\n let y := 1\n}\nfn Next() void {}\n"
	document := recoveredDocument(t, source)
	found := false
	for _, repair := range document.Recovery {
		if repair.Kind != MissingToken || len(repair.Expected) != 1 || repair.Expected[0] != lexer.RBRACKET {
			continue
		}
		found = true
		if !repair.Located || repair.AnchorExact || repair.DiagnosticID != diagnostics.ParserInvalidExpression ||
			repair.Episode == 0 || repair.Confidence != parser.RecoveryProbable ||
			document.Elements[repair.First].Text != "let" {
			t.Fatalf("lost causal repair provenance: %+v", repair)
		}
	}
	if !found {
		t.Fatal("dependent delimiter repair omitted", document.Recovery)
	}
}
