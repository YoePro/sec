package main

import (
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

// TestDiscardAvailabilityProvenanceCLI transports certainty and mixed ownership
// causes through the public structured diagnostic without a conditional label.
// Rules: rules/control-flow/discard.md — §5; rules/memory/ownership.md — §§5-6;
// rules/tooling/diagnostics.md — Structured diagnostics.
func TestDiscardAvailabilityProvenanceCLI(t *testing.T) {
	_, stderr, code := runCLIForDiagnostics(t, "check", "../../testdata/sema/discard_availability_provenance.sec", "--diagnostic-format=json")
	if code != 3 {
		t.Fatal(code, stderr)
	}
	found := false
	for _, d := range decodeOccurrenceDocument(t, stderr).Occurrences {
		if d.ID != nil && *d.ID == diagnostics.UseAfterMove && !d.Unregistered && d.Primary != nil && len(d.Help) != 0 && strings.Contains(stderr, "discarded or moved") {
			found = true
		}
	}
	if !found {
		t.Fatal(stderr)
	}
}
