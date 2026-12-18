package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// Recovered executable inputs retain their syntax errors without invoking an
// invalid overload, borrowing an unknown Place or erasing later declarations.
// Rules: rules/compiler/parser_recovery.md §§15,76.2–76.4,82.8;
// rules/tooling/lsp.md — Recovery nodes.
func TestRecoveryAdmissionLSP(t *testing.T) {
	const source = `module main
fn Broken(value:) int { return 1 }
fn Work() void {
 let result := Broken(1)
 discard result
 discard unsafe Unknown(ref missing, +)
 let independent: int := false
}
fn Later() void {}
`
	uri := uriFromPath(filepath.Join(t.TempDir(), "main.sec"))
	reports := analyze(uri, source)
	syntax, independent := 0, 0
	for _, report := range reports {
		if report.Severity != 1 {
			continue
		}
		if report.Range.Start.Line == 6 && strings.Contains(report.Message, "bool") {
			independent++
			continue
		}
		if report.Range.Start.Line == 1 || report.Range.Start.Line == 5 {
			syntax++
			continue
		}
		t.Fatalf("dependent or misplaced diagnostic: %+v", report)
	}
	if syntax != 2 || independent != 1 {
		t.Fatalf("syntax=%d independent=%d: %+v", syntax, independent, reports)
	}
	assertDocumentSymbolNames(t, documentSymbolsForSource(uri, source), []string{"Broken", "Work", "Later"})
}
