package diagnostics

import "testing"

// TestExecutionRequirementRegistry keeps parser, contract and invocation
// failures mandatory and queryable by CLI/LSP policy and catalogs.
// Rules: rules/tooling/diagnostics.md §§12,29(7); MD-138 §10(7).
func TestExecutionRequirementRegistry(t *testing.T) {
	for _, id := range []string{ParserExecutionRequirementEntry, ParserExecutionRequirementEmpty, ParserExecutionRequirementRepeatedEntry, ParserExecutionRequirementRepeatedClause, ParserExecutionRequirementMalformed, ExecutionRequirementContractMismatch, ExecutionRequirementErasure, CancellableExecutionContextRequired, SpawnExecutionRequirementMismatch} {
		d, known := Lookup(id)
		if !known || d.ID != id || d.Name == "" || !d.Mandatory || d.Retired || d.DefaultSeverity != SeverityError {
			t.Fatal(id, d)
		}
	}
}
