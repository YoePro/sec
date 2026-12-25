package testsupport

import (
	"bytes"
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

// TestCompilerSelectionInspectableExecution verifies that selection output and
// actual scheduling share cells without treating excluded/blocked cells as
// execution evidence. Unselected cases retain their outstanding requirements.
// Rules: rules/compiler/compiler_testing.md §§44–46,50–54.
func TestCompilerSelectionInspectableExecution(t *testing.T) {
	suite := compilerSuiteForTest()
	a := suite.Cases[0]
	a.ID, a.Matrix = "a", compilerMatrixForTest()
	b := suite.Cases[0]
	b.ID = "b"
	suite.Cases = []CompilerTestCase{b, a}
	plan, err := PlanCompilerSelection(suite, []string{"a"})
	if err != nil || len(plan.Cases) != 2 || plan.Cases[0].CaseID != "a" || !plan.Cases[0].Selected || plan.Cases[1].Selected || plan.Cases[1].Cells[0].State != "ready" {
		t.Fatal(plan, err)
	}
	encoded, err := json.Marshal(plan)
	if err != nil || !json.Valid(encoded) || !strings.Contains(string(encoded), CompilerSelectionSchema) {
		t.Fatal(string(encoded), err)
	}
	for _, required := range []string{"selected", "excluded", "blocked", "not-applicable", "plan-a", "abi-a", "semantic-ir/sec-mlir/llvm", "capability facts unavailable", "positive", "negative", "input.txt", "independent-test-oracle"} {
		if !strings.Contains(plan.String(), required) || !strings.Contains(string(encoded), required) {
			t.Fatalf("selection omitted %q", required)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	visits := map[string]bool{}
	results, err := RunCompilerSuite(ctx, fstest.MapFS{"input.txt": {Data: []byte("concrete input")}}, suite, []string{"a"}, func(_ context.Context, invocation CompilerInvocation) (CompilerObservation, error) {
		if invocation.CaseID != "a" || invocation.Cell.State != "ready" || visits[invocation.Cell.ID] {
			t.Fatal("wrong selection executed", invocation.Cell)
		}
		visits[invocation.Cell.ID] = true
		return CompilerObservation{Completed: true, Facts: []CompilerFact{{Kind: "value", Value: "expected"}}}, nil
	})
	if err != nil || len(results) != 36 || len(visits) != 12 {
		t.Fatal(len(results), len(visits), err)
	}
	for index, result := range results {
		if !reflect.DeepEqual(result.Cell, plan.Cases[0].Cells[index]) {
			t.Fatal("preview and execution drifted")
		}
		if result.Cell.State != "ready" && (result.Completed || result.State == "passed") {
			t.Fatal("unexecuted cell became positive evidence")
		}
	}
	if RequireCompilerSuitePass(suite, []string{"a"}, results) == nil {
		t.Fatal("blocked cells certified")
	}
	slices.Reverse(suite.Cases)
	slices.Reverse(suite.Cases[0].Matrix.Plans)
	slices.Reverse(suite.Cases[0].Matrix.Requirements)
	again, err := PlanCompilerSelection(suite, []string{"a"})
	if err != nil || !reflect.DeepEqual(plan, again) {
		t.Fatal("selection depends on input order", err)
	}
	suite.Cases[0].Matrix.Plans[2].Capabilities["atomic"] = false
	after, err := json.Marshal(plan)
	if err != nil || !bytes.Equal(encoded, after) {
		t.Fatal("selection aliases source metadata")
	}
}

// TestCompilerSelectionValidation rejects bad selectors and excluded malformed
// cases transactionally; a wrong selector cannot silently execute another case.
// Rules: rules/compiler/compiler_testing.md §§52–54.
func TestCompilerSelectionValidation(t *testing.T) {
	for _, selected := range [][]string{{"missing"}, {"case-1", "case-1"}, {""}} {
		plan, err := PlanCompilerSelection(compilerSuiteForTest(), selected)
		if err == nil || len(plan.Cases) != 0 || plan.Schema != "" {
			t.Fatal("invalid selection exposed", plan, err)
		}
	}
	suite := compilerSuiteForTest()
	other := suite.Cases[0]
	other.ID, other.Fixture = "excluded", "../outside"
	suite.Cases = append(suite.Cases, other)
	if plan, err := PlanCompilerSelection(suite, []string{"case-1"}); err == nil || len(plan.Cases) != 0 {
		t.Fatal("invalid excluded case silently accepted")
	}
	// Per-matrix bounds alone do not bound an inspectable whole-suite plan.
	suite = compilerSuiteForTest()
	suite.Cases[0].Matrix.Requirements[0].Dimensions = map[string][]string{"alignment": {}, "atomic-width": {}, "optimization": {"optimized", "unoptimized"}}
	for _, key := range []string{"alignment", "atomic-width"} {
		for i := 0; i < 32; i++ {
			suite.Cases[0].Matrix.Requirements[0].Dimensions[key] = append(suite.Cases[0].Matrix.Requirements[0].Dimensions[key], string(rune('a'+i)))
		}
	}
	base := suite.Cases[0]
	for i := 0; i < 8; i++ {
		c := base
		c.ID = string(rune('a' + i))
		suite.Cases = append(suite.Cases, c)
	}
	if plan, err := PlanCompilerSelection(suite, nil); err == nil || len(plan.Cases) != 0 {
		t.Fatal("oversized selection partially exposed")
	}
}
