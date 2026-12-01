package main

import (
	"os"
	"path/filepath"
	"sec/internal/diagnostics"
	"testing"
)

// The public compiler resolves opaque type-only uses without allocation or a
// fabricated runtime representation, and rejects invalid ownership fabrication
// with a mandatory source-mapped diagnostic before any IR output.
// Rules: rules/memory/owner.md — §§2-3,9(1),(6) (Sec 0.1.1).
func TestOwnerTypesCLI(t *testing.T) {
	path := filepath.Join(t.TempDir(), "main.sec")
	valid := `module main
 fn Pass(-> value: Owner[int]) Owner[int] { return <-value }
 fn Reserve(-> value: PreparedOwner[int]) PreparedOwner[int] { return <-value }
 `
	if err := os.WriteFile(path, []byte(valid), 0600); err != nil {
		t.Fatal(err)
	}
	if _, stderr, code := runCLIForDiagnostics(t, "check", path); code != 0 {
		t.Fatal(code, stderr)
	}
	for _, invalid := range []string{
		"type Bad Owner[ref int]",
		"fn Bad() void { let value := PreparedOwner[int] {} }",
		"fn Generic[T]() void { let mut value: Option[Owner[T]] }\nfn Bad() void { Generic[ref int]() }",
	} {
		if err := os.WriteFile(path, []byte("module main\n"+invalid), 0600); err != nil {
			t.Fatal(err)
		}
		stdout, stderr, code := runCLIForDiagnostics(t, "emit-ir", path, "-o", "-", "--diagnostic-format=json")
		if code != 3 || stdout != "" {
			t.Fatal(code, stdout, stderr)
		}
		found := false
		for _, d := range decodeOccurrenceDocument(t, stderr).Occurrences {
			if d.ID != nil && *d.ID == diagnostics.InvalidOwnerType && !d.Unregistered && d.Primary != nil && len(d.Help) > 0 {
				found = true
			}
		}
		if !found {
			t.Fatal(stderr)
		}
	}
}
