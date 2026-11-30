package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

// LSP and CLI share generic substitution and per-specialization contracts;
// signature help selects the actual concrete callable, not an arbitrary node
// sharing the declaration, and context-free generic callbacks cannot erase task.
// Rules: rules/concurrency/cancellation.md — §24A(9),§59(8);
// rules/tooling/lsp.md — §13(3).
func TestGenericExecutionRequirementsLSP(t *testing.T) {
	uri := uriFromPath(filepath.Join(t.TempDir(), "main.sec"))
	for _, fixture := range []string{"valid", "invalid", "valid"} {
		source, err := os.ReadFile("../../testdata/sema/generic_execution_requirements/" + fixture + "/main.sec")
		if err != nil {
			t.Fatal(err)
		}
		errors, roots := 0, 0
		for _, diagnostic := range analyze(uri, string(source)) {
			if diagnostic.Severity != 1 {
				continue
			}
			errors++
			if diagnostic.Code == diagnostics.LogicalTaskContextRequired {
				roots++
			}
		}
		if fixture == "invalid" {
			if roots != 4 {
				t.Fatalf("roots=%d errors=%d", roots, errors)
			}
			continue
		}
		if errors != 0 {
			t.Fatalf("valid generic contracts have %d errors", errors)
		}
		text := string(source)
		for _, item := range []struct {
			marker, result string
			inferred       bool
		}{
			{"discard Echo(1)", "int", true},
			{"discard Echo(true)", "bool", true},
			{"discard Declared(3)", "int", false},
			{"discard Declared(true)", "bool", false},
		} {
			offset := strings.Index(text, item.marker) + strings.Index(item.marker, "(") + 1
			help, ok := signatureHelpForSource(uri, text, offsetPosition(text, offset))
			if !ok || len(help.Signatures) != 1 {
				t.Fatal(item.marker, help)
			}
			signature := help.Signatures[0]
			if !strings.Contains(signature.Label, ") "+item.result) {
				t.Fatal(item.marker, signature)
			}
			if item.inferred {
				if !strings.Contains(signature.Documentation.Value, "`require(task)` (inferred)") {
					t.Fatal(item.marker, signature)
				}
			} else if !strings.Contains(signature.Label, "require(task)") {
				t.Fatal(item.marker, signature)
			}
		}
	}
}
