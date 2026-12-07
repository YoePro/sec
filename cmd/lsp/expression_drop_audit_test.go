package main

import (
	"os"
	"strings"
	"testing"
)

// TestExpressionDropAuditLSP retains later symbols while reporting mandatory
// syntax errors for committed invalid expressions rather than accepting them.
// Rules: rules/compiler/parser_recovery.md §§7.7,14,75–78.
func TestExpressionDropAuditLSP(t *testing.T) {
	data, err := os.ReadFile("../../testdata/parser/expression_drop_audit_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	const uri = "file:///tmp/sec-expression-drop-audit/main.sec"
	source := string(data)
	assertDocumentSymbolNames(t, documentSymbolsForSource(uri, source), []string{"Broken", "After"})
	foundCapture, foundIndex := false, false
	for _, diagnostic := range analyze(uri, source) {
		if diagnostic.Severity != 1 {
			continue
		}
		if diagnostic.Code == "P2002" {
			foundCapture = true
		}
		if strings.Contains(diagnostic.Message, "empty index expression") {
			foundIndex = true
		}
	}
	if !foundCapture || !foundIndex {
		t.Fatalf("missing capture/index diagnostics: capture=%v index=%v", foundCapture, foundIndex)
	}
}
