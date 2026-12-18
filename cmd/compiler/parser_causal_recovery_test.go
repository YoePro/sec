package main

import (
	"os"
	"path/filepath"
	"testing"

	"sec/internal/diagnostics"
)

// Batch parsing publishes the same causal primary as the editor and still
// rejects recovered source. A suppressed expectation is never proof of validity.
// Rules: rules/compiler/parser_recovery.md §§16–17,68–69,82.3; rules/tooling/diagnostics.md §14.
func TestCausalRecoveryCLIPrimary(t *testing.T) {
	const source = "module main\nfn Work() void {\n let x := foo[)\n let y := 1\n}\nfn Next() void {}\n"
	file := filepath.Join(t.TempDir(), "main.sec")
	if err := os.WriteFile(file, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	_, stderr, code := runCLIForDiagnostics(t, "parse", file, "--diagnostic-format", "json")
	document := decodeOccurrenceDocument(t, stderr)
	if code != 2 || len(document.Occurrences) != 1 {
		t.Fatalf("exit=%d document=%+v", code, document)
	}
	primary := document.Occurrences[0]
	if primary.ID == nil || *primary.ID != diagnostics.ParserInvalidExpression || primary.Source != "parser" || primary.Primary.Span.File != file {
		t.Fatalf("primary=%+v", primary)
	}
}
