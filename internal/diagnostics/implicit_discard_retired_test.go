package diagnostics

import "testing"

// TestImplicitDiscardDiagnosticRetired keeps the historical identity reserved
// while forbidding its use as an active configurable diagnostic.
// Rules: rules/tooling/diagnostics.md — §25(8);
// rules/control-flow/discard.md — §12 (owner decision 2026-12-10).
func TestImplicitDiscardDiagnosticRetired(t *testing.T) {
	definition, ok := Lookup(ImplicitDiscardedResult)
	if !ok || definition.ID != "A3001" || definition.Name != "ownership.implicit-discarded-result" || !definition.Retired {
		t.Fatalf("historical diagnostic identity not reserved: %+v", definition)
	}
}
