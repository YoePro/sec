package sema

import (
	"strings"
	"testing"
)

// A dynamic list owns growable backing: a slice of it and its growth obey the
// same borrow rules as `T[]`, also behind a reference, where the owner is the
// referent.
//
// Rules:
//   - rules/collections/collections.md — §§ 7.2–7.3, 13.1, 13.12
//   - rules/memory/borrowing.md — §§ 5–8
func TestListSlicesAndGrowthThroughReferences(t *testing.T) {
	for _, test := range []struct{ name, body, want string }{
		{"slice", "fn F(xs: ref list[int]) int {\n let v := ref xs[1..<3]\n return v[0]\n}", ""},
		{"mutable slice", "fn F() void {\n let mut xs: list[int]\n let v := ref mut xs[..]\n v[0] = 1\n}", ""},
		{"bounded slice", "fn F(xs: ref list[int, 4]) int {\n let v := ref xs[..]\n return v[0]\n}", ""},
		{"grow", "fn F(xs: ref mut list[int]) Result[void, CollectionError] {\n return xs.Append(1)\n}", ""},
		{"grow while sliced", "fn F(xs: ref mut list[int]) Result[int, CollectionError] {\n let v := ref xs[..]\n try xs.Append(1)\n return Ok(v[0])\n}", "borrowed"},
		{"grow shared", "fn F(xs: ref list[int]) Result[void, CollectionError] {\n return xs.Append(1)\n}", "not mutable"},
		{"mutable slice of immutable", "fn F(xs: ref list[int]) void {\n let v := ref mut xs[..]\n v[0] = 1\n}", "mutable"},
		{"map", "fn F(m: ref map[int, int]) void {\n let v := ref m[0..<1]\n discard v\n}", "cannot be sliced"},
	} {
		t.Run(test.name, func(t *testing.T) {
			errors := analyzeSourceRaw(t, "module main\n"+test.body+"\n")
			if test.want == "" {
				if len(errors) != 0 {
					t.Fatalf("errors = %v", errors)
				}
			} else if len(errors) != 1 || !strings.Contains(errors[0].Message, test.want) {
				t.Fatalf("errors = %v, want %q", errors, test.want)
			}
		})
	}
}

// Every growth through a list reference names a backing domain, and a bounded
// list has no growable-backing plan.
// Rules: rules/collections/collections.md — §§ 13.2, 13.5;
// rules/mlir/packages/sec-mlir-dialect_package18.md — §§ 24, 57.
func TestListAppendAllocationPlan(t *testing.T) {
	analyzer, errors := analyzeSourceWithAnalyzerRaw(t, "module main\nfn F(xs: ref mut list[int]) Result[void, CollectionError] {\n return xs.Append(1)\n}\n")
	if len(errors) != 0 || len(analyzer.allocationOperationPlans) != 1 {
		t.Fatalf("errors = %v, plans = %d", errors, len(analyzer.allocationOperationPlans))
	}
	var plan ResolvedAllocationOperationPlan
	for call := range analyzer.allocationOperationPlans {
		plan, _ = analyzer.ResolvedAllocationPlanOf(call)
	}
	if plan.Receiver == nil || plan.Receiver.BackingDomain == 0 || plan.Transition.Domain != plan.Receiver.BackingDomain {
		t.Fatalf("plan = %+v", plan)
	}
	list := plan.ArrayType
	if !isCompilerKnownListType(list) {
		t.Fatalf("array type = %v", list)
	}
	list.ConstArgs = []int64{4}
	if _, growable := ResolveDynamicArrayPlan(list); growable {
		t.Fatal("a bounded list has a growable-backing plan")
	}
}
