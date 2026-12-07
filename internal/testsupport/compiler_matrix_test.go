package testsupport

import (
	"reflect"
	"slices"
	"testing"
)

func compilerMatrixForTest() MatrixSpec {
	return MatrixSpec{Plans: []MatrixPlan{{ID: "plan-a", Target: "target-a", Variant: "release", ABI: "abi-a", Capabilities: map[string]bool{"atomic": true}, Facts: map[string]string{"pointer-width": "64"}}, {ID: "plan-b", Target: "target-b", Variant: "debug", ABI: "abi-b", Capabilities: map[string]bool{"atomic": false}, Facts: map[string]string{"pointer-width": "32"}}, {ID: "plan-c", Target: "target-c", Variant: "debug", ABI: "abi-c"}}, Requirements: []MatrixRequirement{{ID: "positive", Intent: "execute", Capabilities: []string{"atomic"}, Dimensions: map[string][]string{"debug": {"Full", "None", "LineTables"}, "optimization": {"optimized", "unoptimized"}, "implementation-path": {"semantic-ir/sec-mlir/llvm"}}}, {ID: "negative", Intent: "reject-unavailable", Capabilities: []string{"atomic"}, Dimensions: map[string][]string{"debug": {"Full", "None", "LineTables"}, "optimization": {"optimized", "unoptimized"}, "implementation-path": {"semantic-ir/sec-mlir/llvm"}}}}}
}

func TestCompilerMatrixRelevantClassesAndDeterminism(t *testing.T) {
	spec := compilerMatrixForTest()
	cells, err := ExpandCompilerMatrix("semantic-case", spec)
	if err != nil || len(cells) != 36 {
		t.Fatal(len(cells), err)
	}
	counts := map[string]int{}
	for _, c := range cells {
		counts[c.State]++
		if c.CaseID != "semantic-case" || c.PlanID == "" || c.Target == "" || c.Variant == "" || c.ABI == "" || c.Reason == "" || len(c.Obligations) != 1 {
			t.Fatal(c)
		}
	}
	if !reflect.DeepEqual(counts, map[string]int{"ready": 12, "blocked": 12, "not-applicable": 12}) {
		t.Fatal(counts)
	}
	permuted := compilerMatrixForTest()
	slices.Reverse(permuted.Plans)
	slices.Reverse(permuted.Requirements)
	for i := range permuted.Requirements {
		for _, values := range permuted.Requirements[i].Dimensions {
			slices.Reverse(values)
		}
	}
	repeated, err := ExpandCompilerMatrix("semantic-case", permuted)
	if err != nil || !reflect.DeepEqual(cells, repeated) {
		t.Fatal("order-dependent matrix", err)
	}
	spec.Plans[0].Capabilities["atomic"] = false
	if cells[0].Capabilities["atomic"] == "" {
		t.Fatal("lost detached evidence")
	}
	simple := MatrixSpec{Requirements: []MatrixRequirement{{ID: "one", Intent: "execute", Dimensions: map[string][]string{"analysis-depth": {"interactive", "standard", "deep"}}}, {ID: "two", Intent: "execute", Dimensions: map[string][]string{"analysis-depth": {"interactive", "standard", "deep"}}}}}
	frontend, err := ExpandCompilerMatrix("frontend", simple)
	if err != nil || len(frontend) != 3 {
		t.Fatal(frontend, err)
	}
	for _, c := range frontend {
		if c.PlanID != "" || c.Target != "" || c.ABI != "" || len(c.Obligations) != 2 {
			t.Fatal("host target leaked into frontend-only case", c)
		}
	}
}

func TestCompilerMatrixFixedPlanFactsAndSelectors(t *testing.T) {
	spec := compilerMatrixForTest()
	spec.Requirements = []MatrixRequirement{{ID: "width-boundary", Intent: "execute", Dimensions: map[string][]string{"pointer-width": {"32", "64"}}}}
	cells, err := ExpandCompilerMatrix("width", spec)
	if err != nil || len(cells) != 6 {
		t.Fatal(cells, err)
	}
	counts := map[string]int{}
	for _, c := range cells {
		counts[c.State]++
	}
	if !reflect.DeepEqual(counts, map[string]int{"ready": 2, "blocked": 2, "not-applicable": 2}) {
		t.Fatal(counts)
	}
	spec.Requirements[0].Plans = []string{"plan-a"}
	cells, err = ExpandCompilerMatrix("width", spec)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cells {
		if c.PlanID != "plan-a" && c.Reason != "plan excluded by obligation selector" {
			t.Fatal("exclusion reason lost", c)
		}
	}
}

func TestCompilerMatrixFailsClosed(t *testing.T) {
	for _, mutate := range []func(*MatrixSpec){func(s *MatrixSpec) { s.Requirements = nil }, func(s *MatrixSpec) { s.Plans[1].ID = s.Plans[0].ID }, func(s *MatrixSpec) { s.Requirements[0].Plans = []string{"absent"} }, func(s *MatrixSpec) { s.Requirements[0].Intent = "guess" }, func(s *MatrixSpec) { s.Requirements[1].ID = s.Requirements[0].ID }, func(s *MatrixSpec) { s.Requirements[1].Capabilities = nil }, func(s *MatrixSpec) { s.Requirements[0].Dimensions = map[string][]string{"bogus": {"1"}} }, func(s *MatrixSpec) { s.Requirements[0].Dimensions = map[string][]string{"debug": {"max"}} }, func(s *MatrixSpec) { s.Requirements[0].Dimensions = map[string][]string{"debug": {"Full", "Full"}} }, func(s *MatrixSpec) { s.Requirements[0].Dimensions = map[string][]string{"debug": {}} }} {
		spec := compilerMatrixForTest()
		mutate(&spec)
		if cells, err := ExpandCompilerMatrix("case", spec); err == nil || cells != nil {
			t.Fatal("invalid matrix partially published", cells, err)
		}
	}
	spec := MatrixSpec{Requirements: []MatrixRequirement{{ID: "too-large", Intent: "execute", Dimensions: map[string][]string{}}}}
	for _, key := range []string{"optimization", "analysis-depth", "atomic-width", "alignment"} {
		for i := 0; i < 16; i++ {
			spec.Requirements[0].Dimensions[key] = append(spec.Requirements[0].Dimensions[key], string(rune('a'+i)))
		}
	}
	if cells, err := ExpandCompilerMatrix("case", spec); err == nil || cells != nil {
		t.Fatal("required cells truncated instead of rejected", len(cells), err)
	}
}
