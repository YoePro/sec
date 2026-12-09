package abi

import "testing"

// conventionSelections supplies synthetic resolved models, not target support.
// Rules: rules/platform/abi.md — §§3–5.
func conventionSelections() []ConventionIdentity {
	return []ConventionIdentity{
		{Family: ConventionSec, Model: "test-sec-model", NativeSchema: NativeSchemaIdentity{Schema: "test-schema", CompilerABIVersion: "test-compiler"}},
		{Family: ConventionC, Model: "test-c-model"},
		{Family: ConventionSystem, Model: "test-system-model"},
	}
}

// TestIndependentConventionResolution retains each explicit family and rejects
// name-based C/system reuse, including identical selected model spellings.
// Rules: rules/platform/abi.md — §§3–4.
func TestIndependentConventionResolution(t *testing.T) {
	for _, sameName := range []bool{false, true} {
		inputs := conventionSelections()
		if sameName {
			inputs[2].Model = inputs[1].Model
		}
		plan, err := ResolveConventions("test-plan", inputs, nil)
		if err != nil {
			t.Fatal(err)
		}
		if plan.PlanIdentity() != "test-plan" {
			t.Fatal("plan identity lost")
		}
		for _, want := range inputs {
			identity, err := plan.Identity(want.Family)
			if err != nil || identity != want {
				t.Fatalf("family changed: %#v %v", identity, err)
			}
			physical, err := plan.PhysicalConvention(want.Family)
			if err != nil || physical != want {
				t.Fatalf("physical family inferred from name: %#v %v", physical, err)
			}
		}
		if _, ok := plan.Equivalence(); ok {
			t.Fatal("equivalence fabricated")
		}
	}
}

// TestExplicitSystemCReuse binds reuse to exactly one plan and both models,
// while keeping system's semantic identity separate from physical C transport.
// Rules: rules/platform/abi.md — §§3,4.3,31.
func TestExplicitSystemCReuse(t *testing.T) {
	inputs := conventionSelections()
	declaration := SystemCEquivalence{PlanIdentity: "test-plan", CModel: inputs[1].Model, SystemModel: inputs[2].Model, Provenance: "synthetic plan declaration"}
	plan, err := ResolveConventions("test-plan", inputs, &declaration)
	if err != nil {
		t.Fatal(err)
	}
	semantic, _ := plan.Identity(ConventionSystem)
	physical, _ := plan.PhysicalConvention(ConventionSystem)
	if semantic != inputs[2] || physical != inputs[1] {
		t.Fatalf("system identity or physical reuse lost: %#v / %#v", semantic, physical)
	}
	evidence, ok := plan.Equivalence()
	if !ok || evidence != declaration {
		t.Fatal("equivalence provenance lost")
	}
	for _, family := range []ConventionFamily{ConventionSec, ConventionC} {
		semantic, _ := plan.Identity(family)
		physical, _ := plan.PhysicalConvention(family)
		if semantic != physical {
			t.Fatal("system reuse changed another family")
		}
	}
	// No caller-owned input or returned value can mutate the frozen selection.
	inputs[1].Model = "mutated"
	declaration.Provenance = "mutated"
	evidence.PlanIdentity = "mutated"
	physical.Model = "mutated"
	again, _ := plan.PhysicalConvention(ConventionSystem)
	retained, _ := plan.Equivalence()
	if again.Model != "test-c-model" || retained.Provenance != "synthetic plan declaration" || retained.PlanIdentity != "test-plan" {
		t.Fatal("resolved plan was mutated")
	}
}

// TestConventionResolutionRejectsIncompletePlans permits neither defaulting
// nor partial publication on malformed/missing/duplicate family input.
// Rules: rules/platform/abi.md — §§3–4,31.
func TestConventionResolutionRejectsIncompletePlans(t *testing.T) {
	inputs := conventionSelections()
	cases := [][]ConventionIdentity{nil, inputs[:1], inputs[:2], inputs[1:], append(append([]ConventionIdentity{}, inputs...), inputs[0])}
	invalid := conventionSelections()
	invalid[0].NativeSchema = NativeSchemaIdentity{}
	cases = append(cases, invalid)
	invalid = conventionSelections()
	invalid[2].Family = "default"
	cases = append(cases, invalid)
	for _, selections := range cases {
		plan, err := ResolveConventions("test-plan", selections, nil)
		if err == nil || plan != (ResolvedConventions{}) {
			t.Fatalf("incomplete selection published: %#v %v", plan, err)
		}
	}
	for _, id := range []string{"", " plan", "plan\n"} {
		if plan, err := ResolveConventions(id, inputs, nil); err == nil || plan != (ResolvedConventions{}) {
			t.Fatal("invalid plan identity accepted")
		}
	}
	var zero ResolvedConventions
	for _, family := range []ConventionFamily{ConventionSec, ConventionC, ConventionSystem, "unknown"} {
		if _, err := zero.Identity(family); err == nil {
			t.Fatal("zero selection queried")
		}
		if _, err := zero.PhysicalConvention(family); err == nil {
			t.Fatal("zero physical selection queried")
		}
	}
	valid, _ := ResolveConventions("test-plan", inputs, nil)
	if _, err := valid.Identity("unknown"); err == nil {
		t.Fatal("unknown family queried")
	}
	if _, err := valid.PhysicalConvention("unknown"); err == nil {
		t.Fatal("unknown physical family queried")
	}
}

// TestConventionEquivalenceCannotCrossPlans rejects stale declarations and
// model changes even when one side's name still matches a previously valid plan.
// Rules: rules/platform/abi.md — §§3,4.3,31.
func TestConventionEquivalenceCannotCrossPlans(t *testing.T) {
	inputs := conventionSelections()
	valid := SystemCEquivalence{PlanIdentity: "test-plan", CModel: inputs[1].Model, SystemModel: inputs[2].Model, Provenance: "synthetic evidence"}
	cases := []SystemCEquivalence{valid, valid, valid, valid, valid}
	cases[0].PlanIdentity = "other-plan"
	cases[1].CModel = "other-c"
	cases[2].SystemModel = "other-system"
	cases[3].Provenance = ""
	cases[4].Provenance = " evidence "
	for _, declaration := range cases {
		if plan, err := ResolveConventions("test-plan", inputs, &declaration); err == nil || plan != (ResolvedConventions{}) {
			t.Fatalf("invalid equivalence published: %#v", declaration)
		}
	}
	// Physical reuse remains independent per selected Variant/plan.
	a, err := ResolveConventions("test-plan", inputs, &valid)
	if err != nil {
		t.Fatal(err)
	}
	b, err := ResolveConventions("other-plan", inputs, nil)
	if err != nil {
		t.Fatal(err)
	}
	pa, _ := a.PhysicalConvention(ConventionSystem)
	pb, _ := b.PhysicalConvention(ConventionSystem)
	if pa.Family != ConventionC || pb.Family != ConventionSystem {
		t.Fatal("plan-specific reuse leaked")
	}
}

// TestConventionResolutionIgnoresInputOrder keeps valid resolution independent
// of registry traversal order without requiring an arbitrary map iteration order.
// Rules: rules/platform/abi.md — §§3–5,31.
func TestConventionResolutionIgnoresInputOrder(t *testing.T) {
	inputs := conventionSelections()
	want, err := ResolveConventions("test-plan", inputs, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, order := range [][3]int{{0, 1, 2}, {0, 2, 1}, {1, 0, 2}, {1, 2, 0}, {2, 0, 1}, {2, 1, 0}} {
		got, err := ResolveConventions("test-plan", []ConventionIdentity{inputs[order[0]], inputs[order[1]], inputs[order[2]]}, nil)
		if err != nil || got != want {
			t.Fatalf("order changed resolution: %v", err)
		}
	}
}
