package main

import (
	"os"
	"path/filepath"
	"sec/internal/diagnostics"
	"testing"
)

// TestDiscardConvergenceLSP shares the ownership regression with CLI/Sema and
// checks invalid-to-valid unsaved edits without retaining discarded-state facts.
// Rules: rules/control-flow/discard.md §§5,35; rules/tooling/lsp.md — shared diagnostics.
func TestDiscardConvergenceLSP(t *testing.T) {
	uri := uriFromPath(filepath.Join(t.TempDir(), "main.sec"))
	for _, name := range []string{"valid", "unassigned_invalid", "valid"} {
		source, err := os.ReadFile("../../testdata/control_flow/discard_convergence/" + name + ".sec")
		if err != nil {
			t.Fatal(err)
		}
		errors := 0
		for _, diagnostic := range analyze(uri, string(source)) {
			if diagnostic.Severity != 1 {
				continue
			}
			errors++
			if name == "valid" || diagnostic.Code != diagnostics.UnassignedUse || diagnostic.Range.Start.Line == 0 {
				t.Fatal(name, diagnostic)
			}
		}
		if name == "unassigned_invalid" && errors != 2 {
			t.Fatal(errors)
		}
	}
}
