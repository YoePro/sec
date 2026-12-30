package diagnostics

import "testing"

// Rules: rules/tooling/diagnostics.md §§5,18,21(2a),21(7)-(9).
func TestDeadStoresRegistryAndMandatoryPolicy(t *testing.T) {
	definition, known := Lookup(DeadStore)
	if !known || definition.ID != "S3004" || definition.Name != "data-flow.dead-store" ||
		!definition.Mandatory || definition.DefaultSeverity != SeverityError || Classify(DeadStore) != ClassSource {
		t.Fatal(definition)
	}
	for _, state := range []string{"off", "info", "warning"} {
		if severity, enabled := (RulePolicy{DeadStore: state}).Effective(DeadStore); !enabled || severity != SeverityError {
			t.Fatalf("%s suppressed the mandatory error", state)
		}
	}
	if explanation, known := Explain(DeadStore); !known || explanation.Details == "" {
		t.Fatal("missing proof explanation")
	}
}
