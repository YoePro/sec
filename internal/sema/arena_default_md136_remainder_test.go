package sema

import (
	"strings"
	"testing"

	"sec/internal/layout"
	"sec/internal/lexer"
	"sec/internal/parser"
)

func analyzeArenaDefaultOnPlan(t *testing.T, target, variant, source string) []string {
	t.Helper()
	p := parser.New(lexer.NewWithFile(source, "arena_default.sec"))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatal(p.Errors())
	}
	a := NewAnalyzerWithScalarPlan(layout.ResolvedScalarPlan{TargetOS: "baremetal", TargetArch: "cortex-m3", Profile: "noalloc", Allocation: layout.AssumedAllocation("noalloc"), PointerWidthBits: 32})
	a.AssumeAllocationPolicy("noalloc")
	a.SetPlanVariant(target, variant)
	var messages []string
	for _, err := range a.Analyze(program) {
		messages = append(messages, err.Error())
	}
	return messages
}

// MD-136 § 6(4), arena.md § 131(15): the positive-storage diagnostic on an
// empty default names the selected target, the project Target and Variant
// (or that none was selected), the allocation policy and the operation.
func TestArenaDefaultPositiveStorageNamesVariant(t *testing.T) {
	source := "module main\n\nfn F() Result[int64, AllocationError] {\n    let mut arena: Arena\n    let one := try arena.New[int64]()\n    return Ok(*one)\n}\n\nfn main() int {\n    return 0\n}\n"
	for _, test := range []struct{ target, variant, want string }{
		{"Firmware", "board-a", "baremetal/cortex-m3 (Target Firmware, Variant board-a) (allocation policy noalloc)"},
		{"", "board-b", "baremetal/cortex-m3 (Variant board-b) (allocation policy noalloc)"},
		{"", "", "baremetal/cortex-m3 (no project Variant selected) (allocation policy noalloc)"},
	} {
		errors := strings.Join(analyzeArenaDefaultOnPlan(t, test.target, test.variant, source), "\n")
		if !strings.Contains(errors, "Arena.New on arena needs positive backing") || !strings.Contains(errors, test.want) {
			t.Errorf("%s/%s: %s", test.target, test.variant, errors)
		}
	}
}

// MD-136 T09: a zero-length FromBuffer Arena is borrowed backing with zero
// bytes, distinct from the default's absent backing; a positive allocation
// from it is an ordinary fallible borrowed allocation (its capacity failure
// is the AllocationError path), never the default diagnostic; and
// WithCapacity/Growable keep their fallible Result.
// Rules: rules/memory/arena.md — §§ 10, 14, 131(6).
func TestArenaDefaultDistinctFromEmptyBorrowed(t *testing.T) {
	source := "module main\n\nfn F() void {\n    let mut empty: byte[0]\n    let mut borrowed := Arena.FromBuffer(ref mut empty[..])\n    let mut fresh := Arena {}\n    borrowed.Reset()\n    fresh.Reset()\n}\n\nfn main() int {\n    return 0\n}\n"
	a, errs := analyzeArenaDefaults(t, "hosted", source)
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	kinds := map[string]string{}
	for _, plan := range a.arenaOperationPlans {
		if plan.Operation == ArenaOperationReset {
			kinds[plan.BackingKind] = plan.CapacityPlan
		}
	}
	for _, plan := range a.arenaDefaultPlans {
		kinds["default:"+plan.BackingKind] = plan.CapacityPlan
	}
	if _, borrowed := kinds["borrowed"]; !borrowed || kinds["default:none"] != "empty-default" {
		t.Fatalf("zero-length borrowed and default must stay distinct: %v", kinds)
	}
	positive := "module main\n\nfn F() Result[int64, AllocationError] {\n    let mut empty: byte[0]\n    let mut arena := Arena.FromBuffer(ref mut empty[..])\n    let one := try arena.New[int64]()\n    return Ok(*one)\n}\n\nfn main() int {\n    return 0\n}\n"
	_, errs = analyzeArenaDefaults(t, "noalloc", positive)
	joined := strings.Join(errs, "\n")
	if strings.Contains(joined, "empty default Arena") || strings.Contains(joined, "needs positive backing") {
		t.Fatalf("zero-length borrowed allocation: %v", errs)
	}
	for _, constructor := range []string{"WithCapacity", "Growable"} {
		_, errs := analyzeArenaDefaults(t, "hosted", "module main\n\nfn F() void {\n    let arena: Arena := Arena."+constructor+"(64u)\n    discard arena\n}\n\nfn main() int {\n    return 0\n}\n")
		if len(errs) == 0 {
			t.Fatalf("Arena.%s lost its fallible Result", constructor)
		}
	}
}

// MD-136 T11: default creation carries no epoch-advance strategy of its own;
// a Reset of a default Arena carries the independently resolved MD-140 fact.
// Rules: rules/memory/arena.md — §§ 39, 131(7).
func TestArenaDefaultCreationHasNoEpochStrategy(t *testing.T) {
	source := "module main\n\nfn F() void {\n    let mut arena: Arena\n    arena.Reset()\n}\n\nfn main() int {\n    return 0\n}\n"
	a, errs := analyzeArenaDefaults(t, "noalloc", source)
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	for _, plan := range a.arenaDefaultPlans {
		if plan.EpochAdvance != (ArenaEpochAdvancePlan{}) {
			t.Fatalf("default creation carries an epoch strategy: %+v", plan.EpochAdvance)
		}
	}
	resets := 0
	for _, plan := range a.arenaOperationPlans {
		if plan.Operation == ArenaOperationReset {
			resets++
			if plan.BackingKind != "none" || plan.EpochAdvance.Form != ArenaEpochAdvanceChecked {
				t.Fatalf("default Reset epoch fact: %+v", plan)
			}
		}
	}
	if resets != 1 {
		t.Fatalf("want one default Reset plan, got %d", resets)
	}
}
