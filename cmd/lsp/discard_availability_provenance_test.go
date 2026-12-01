package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

// TestDiscardAvailabilityProvenanceLSP presents the same definite unavailable
// state and incoming-path causes for an unsaved document as the compiler.
// Rules: rules/control-flow/discard.md — §5; rules/memory/ownership.md — §§5-6;
// rules/tooling/lsp.md — Diagnostics.
func TestDiscardAvailabilityProvenanceLSP(t *testing.T) {
	data, err := os.ReadFile("../../testdata/sema/discard_availability_provenance.sec")
	if err != nil {
		t.Fatal(err)
	}
	uri := uriFromPath(filepath.Join(t.TempDir(), "main.sec"))
	found := false
	for _, d := range analyze(uri, string(data)) {
		if d.Severity == 1 {
			if d.Code != diagnostics.UseAfterMove || !strings.Contains(d.Message, "discarded or moved") {
				t.Fatal(d)
			}
			found = true
		}
	}
	if !found {
		t.Fatal("missing definite unavailable diagnostic")
	}
}
