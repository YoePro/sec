package diagnostics

import "testing"

// TestCallableContractDiagnosticRegistry keeps source proof failures separate
// from invalid configuration and preserves existing physical-domain budgets.
// Rules: rules/tooling/diagnostics.md — §5(16); MD-045 §10(1-2), T65.
func TestCallableContractDiagnosticRegistry(t *testing.T) {
	for _, tc := range []struct {
		id, name  string
		namespace Namespace
	}{
		{"S1294", "stack.callable-bound-exceeded", NamespaceSemantic},
		{"S1295", "stack.callable-bound-proof-unavailable", NamespaceSemantic},
		{"S1296", "stack.callable-bound-unbounded-demand", NamespaceSemantic},
		{"S1297", "functions.callable-guarantee-mismatch", NamespaceSemantic},
		{"S1298", "functions.no-reentry-proof-failed", NamespaceSemantic},
		{"C1005", "configuration.analysis-contracts.invalid-metadata", NamespaceConfiguration},
		{"C1006", "configuration.analysis-contracts.incompatible", NamespaceConfiguration},
		{"C1007", "configuration.analysis-trust.invalid-list", NamespaceConfiguration},
		{"C1008", "configuration.analysis-trust.unresolved-provider", NamespaceConfiguration},
		{"C1009", "configuration.analysis-trust.ambiguous-provider", NamespaceConfiguration},
		{"S1121", "stack.budget-exceeded", NamespaceSemantic},
		{"S1122", "stack.budget-proof-unavailable", NamespaceSemantic},
		{"S1123", "stack.budget-unbounded-demand", NamespaceSemantic},
		{"S1112", "attribute.duplicate", NamespaceSemantic},
		{"S1113", "attribute.duplicate-argument", NamespaceSemantic},
		{"S1114", "attribute.invalid-argument", NamespaceSemantic},
		{"S1115", "attribute.not-allowed-on-target", NamespaceSemantic},
	} {
		t.Run(tc.id, func(t *testing.T) {
			d, ok := Lookup(tc.id)
			if !ok || d.Name != tc.name || d.Namespace != tc.namespace || d.Retired || !d.Mandatory || d.DefaultSeverity != SeverityError {
				t.Fatalf("lost stable rule classification: %+v", d)
			}
			e, ok := Explain(tc.id)
			if !ok || e.Description == "" || e.Details == "" || e.Example == "" || e.Since == "" || len(e.Causes) == 0 || len(e.Alternatives) == 0 || len(e.Related) == 0 {
				t.Fatalf("incomplete public explanation: %+v", e)
			}
		})
	}
	if err := Validate(); err != nil {
		t.Fatal(err)
	}
}
