package main

import (
	"os"
	"path/filepath"
	"testing"

	"sec/internal/diagnostics"
)

// The standalone public compiler recognizes the exact typed union and reuses
// registered generic constraints for invalid initializer error categories.
// Rules: rules/memory/owner.md — §9(4); rules/declarations/generics.md — §15A.
func TestOwnerCreationErrorCLI(t *testing.T) {
	path := filepath.Join(t.TempDir(), "main.sec")
	source := `module main
 fn Wrap(cause: AllocationError) OwnerCreationError[AllocationError] {
  return OwnerCreationError[AllocationError].Initialization(cause)
 }
 `
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	if _, output, code := runCLIForDiagnostics(t, "check", path); code != 0 {
		t.Fatal(code, output)
	}
	if err := os.WriteFile(path, []byte("module main\ntype Bad OwnerCreationError[int]\n"), 0600); err != nil {
		t.Fatal(err)
	}
	stdout, output, code := runCLIForDiagnostics(t, "check", path, "--diagnostic-format=json")
	doc := decodeOccurrenceDocument(t, output)
	if code != 3 || stdout != "" || len(doc.Occurrences) != 1 {
		t.Fatal(code, stdout, output)
	}
	d := doc.Occurrences[0]
	if d.ID == nil || *d.ID != diagnostics.GenericTypeConstraintUnsatisfied || d.Unregistered || d.Primary == nil || len(d.Help) == 0 {
		t.Fatal(output)
	}
}
