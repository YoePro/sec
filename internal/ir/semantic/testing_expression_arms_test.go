package semantic

import (
	"os"
	"strings"
	"testing"
)

// TestTestingOperationsInExpressionArms keeps invocation exits out of the
// match's value merge and reuses the ordinary test-boundary/cleanup producer.
// Rules: rules/tooling/testing.md — §§ 12–14, 21, 33.2–33.3;
// rules/control-flow/flowcontrol_match.md — §§ 18–21.
func TestTestingOperationsInExpressionArms(t *testing.T) {
	data, err := os.ReadFile("../../../testdata/tooling/testing_expression_arms/expression_test.sec")
	if err != nil {
		t.Fatal(err)
	}
	// The existing test-entry builder owns a synthetic module named entries.
	source := strings.Replace(string(data), "module expression_arms", "module entries", 1)
	module, err := buildTestEntrySource(t, source)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatalf("%v\n%s", err, Format(module))
	}
	for _, name := range []string{"terminal pass arm", "terminal fail arm", "terminal skip arm", "value match pass arm", "value match fail arm", "value match skip arm", "ordinary value arm still merges"} {
		function := testEntryNamed(t, module, name)
		// Recording defers use a wrapper with canonical child/body metadata.
		// Inspect the invocation body, without guessing its generated name.
		rootID := function.Test.ID
		for _, candidate := range module.Functions {
			if candidate.Subtest != nil && candidate.Subtest.Received && candidate.Subtest.Site == 0 && candidate.Subtest.Test == rootID {
				function = candidate
				break
			}
		}
		if countOps(function, OpReturn) == 0 {
			t.Errorf("%s lost invocation exit", name)
		}
		if len(function.Matches) != 1 {
			t.Fatalf("%s has no canonical match record", name)
		}
		record := function.Matches[0]
		for _, arm := range record.Arms {
			if arm.Flow != "returns" {
				continue
			}
			for _, block := range function.Blocks {
				for _, op := range block.Operations {
					if op.MatchID == record.ID && op.MatchArmIndex == arm.SourceIndex && op.MatchStage == "body-exit" && op.Kind == OpBranch {
						t.Errorf("%s terminal arm produced a continuation", name)
					}
				}
			}
		}
	}
}
