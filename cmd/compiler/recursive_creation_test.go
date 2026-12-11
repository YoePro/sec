package main

import (
	"sec/internal/diagnostics"
	"testing"
)

// TestRecursiveCreationCLI preserves recursive lifecycle diagnostics at the CLI boundary.
// Rules: rules/control-flow/discard.md — §§16,24; rules/tooling/diagnostics.md — §§8–9.
func TestRecursiveCreationCLI(t *testing.T) {
	_, output, code := runCLIForDiagnostics(t, "check", "../../testdata/control_flow/recursive_creation/valid.sec")
	if code != 0 {
		t.Fatal(code, output)
	}
	_, output, code = runCLIForDiagnostics(t, "check", "../../testdata/control_flow/recursive_creation/invalid.sec", "--diagnostic-format=json")
	doc := decodeOccurrenceDocument(t, output)
	if code != 3 || len(doc.Occurrences) != 7 {
		t.Fatal(code, output)
	}
	lifecycle, discard := 0, 0
	for _, d := range doc.Occurrences {
		if d.ID == nil || d.Primary == nil {
			t.Fatal(d)
		}
		switch *d.ID {
		case diagnostics.UnresolvedCreationLifecycle:
			lifecycle++
		case diagnostics.NonDiscardableValue:
			discard++
		default:
			t.Fatal(d)
		}
	}
	if lifecycle != 5 || discard != 2 {
		t.Fatal(lifecycle, discard)
	}
}
