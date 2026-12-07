package main

import (
	"os"
	"testing"
)

// TestDeclarationDropAuditLSP preserves later declaration symbols and mandatory
// syntax diagnostics for a malformed interface member and property accessor.
// Rules: rules/compiler/parser_recovery.md §§7.7,14,42–44,75–78.
func TestDeclarationDropAuditLSP(t *testing.T) {
	data, err := os.ReadFile("../../testdata/parser/declaration_drop_audit_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	const uri = "file:///tmp/sec-declaration-drop-audit/main.sec"
	source := string(data)
	assertDocumentSymbolNames(t, documentSymbolsForSource(uri, source), []string{"Requirements", "Next"})
	errors := 0
	for _, diagnostic := range analyze(uri, source) {
		if diagnostic.Severity == 1 {
			errors++
		}
	}
	if errors < 2 {
		t.Fatalf("missing independent member/accessor errors: %d", errors)
	}
}
