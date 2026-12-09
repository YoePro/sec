package main

import (
	"testing"

	"sec/internal/diagnostics"
)

// TestCallableGuaranteeArgumentsCLI preserves compiler-owned argument identities
// and the first evaluated measurement claim without capability cascades.
// Rules: rules/foundations/attributes.md — §§72(6),96(3); diagnostics.md §9.
func TestCallableGuaranteeArgumentsCLI(t *testing.T) {
	_, output, code := runCLIForDiagnostics(t, "check", "../../testdata/sema/callable_guarantee_arguments_invalid.sec", "--diagnostic-format=json")
	doc := decodeOccurrenceDocument(t, output)
	if code != 3 || doc.Summary.Errors != 2 || len(doc.Occurrences) != 2 {
		t.Fatal(code, output)
	}
	seen := map[string]bool{}
	for _, occurrence := range doc.Occurrences {
		if occurrence.ID == nil {
			t.Fatal(output)
		}
		id := *occurrence.ID
		seen[id] = true
		if id == diagnostics.AttributeDuplicate && len(occurrence.Related) != 1 {
			t.Fatal("lost first measurement claim", output)
		}
	}
	if !seen[diagnostics.AttributeInvalidArgument] || !seen[diagnostics.AttributeDuplicate] {
		t.Fatal(output)
	}
}
