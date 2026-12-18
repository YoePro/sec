package main

import (
	"path/filepath"
	"testing"

	"sec/internal/diagnostics"
)

// The unsaved editor buffer uses the compiler's causal parser diagnostic and
// keeps later declarations available for navigation.
// Rules: rules/compiler/parser_recovery.md §§16–17,72–75,82.3; rules/tooling/lsp.md §5.
func TestCausalRecoveryPublishesOneLSPPrimary(t *testing.T) {
	const source = "module main\nfn Work() void {\n let x := foo[)\n let y := 1\n}\nfn Next() void {}\n"
	uri := uriFromPath(filepath.Join(t.TempDir(), "main.sec"))
	reports := analyze(uri, source)
	if len(reports) != 1 || reports[0].Code != diagnostics.ParserInvalidExpression || reports[0].Severity != 1 ||
		reports[0].Range.Start.Line != 2 {
		t.Fatalf("causal syntax primary = %+v", reports)
	}
	assertDocumentSymbolNames(t, documentSymbolsForSource(uri, source), []string{"Work", "Next"})
}
