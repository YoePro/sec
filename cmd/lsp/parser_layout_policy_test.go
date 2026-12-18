package main

import (
	"path/filepath"
	"testing"
)

// Unsaved source admits the compiler grammar's whitespace continuations and
// keeps stable declarations visible after multiline callable signatures.
// Rules: rules/foundations/lexical_structure.md §§3–4;
// rules/foundations/grammar.md §§19,32,48,101; rules/tooling/lsp.md §5.
func TestParserLayoutLSPContinuations(t *testing.T) {
	for _, source := range []string{
		"module main\nfn Make() fn() int { return\nfn() int { return 1 } }\nfn Next() void {}\n",
		"module main\nfn Identity\n[T](value: T) T { return value }\nfn Next() void {}\n",
		"module main\ntype Box struct { value: int\nminAlign(8) }\nfn Next() void {}\n",
	} {
		uri := uriFromPath(filepath.Join(t.TempDir(), "main.sec"))
		if reports := analyze(uri, source); len(reports) != 0 {
			t.Fatal(source, reports)
		}
		assertDocumentSymbolNames(t, documentSymbolsForSource(uri, source), []string{"Next"})
	}
}
