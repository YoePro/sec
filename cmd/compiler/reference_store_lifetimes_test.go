package main

import (
	"os"
	"path/filepath"
	"testing"

	"sec/internal/diagnostics"
)

// TestReferenceStoreLifetimesCLI keeps the lifetime proof failure mandatory at
// every emission boundary and never creates an artifact for the invalid source.
// Rules: rules/memory/references.md §§7,10; rules/tooling/diagnostics.md §§9,14.
func TestReferenceStoreLifetimesCLI(t *testing.T) {
	for _, command := range []string{"check", "emit-ir", "emit-mlir", "emit-llvm"} {
		t.Run(command, func(t *testing.T) {
			output := filepath.Join(t.TempDir(), "invalid.out")
			args := []string{command, "../../testdata/sema/reference_stores/invalid.sec", "--diagnostic-format=json"}
			if command != "check" {
				args = append(args, "-o", output)
			}
			_, text, code := runCLIForDiagnostics(t, args...)
			if code != 3 {
				t.Fatal(code, text)
			}
			doc := decodeOccurrenceDocument(t, text)
			if doc.Summary.Errors != 11 {
				t.Fatalf("got %d errors, want 11", doc.Summary.Errors)
			}
			for _, d := range doc.Occurrences {
				if d.Severity != diagnostics.SeverityError {
					continue
				}
				if d.ID == nil || *d.ID != diagnostics.EscapeOuterPlace || d.Unregistered || len(d.Help) == 0 || len(d.Related) == 0 {
					t.Fatal(d)
				}
			}
			if _, err := os.Stat(output); !os.IsNotExist(err) {
				t.Fatal("invalid store emitted an artifact", err)
			}
		})
	}
}
