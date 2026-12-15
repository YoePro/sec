package sema

import (
	"os"
	"strings"
	"testing"

	"sec/internal/layout"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/platform/target"
)

// TestReferenceLayoutSelection covers P24-24: every resolved reference takes
// its representation from its P15 facts. A lexical borrow or caller-owned
// slice is proven (address-only / {data, len}), an Arena reference is
// dynamic-epoch {address, domain, epoch} with the 64-bit logical epoch on
// 32-bit too, and facts without a closed proof select nothing.
// Rules: rules/memory/layout.md — §§ 21(6), 22(6);
// rules/mlir/packages/sec-mlir-dialect_package24.md — § 19.
func TestReferenceLayoutSelection(t *testing.T) {
	arena, err := os.ReadFile("../../testdata/semantic_ir/arena_references/valid.sec")
	if err != nil {
		t.Fatal(err)
	}
	source := string(arena) + `
fn Local() int {
    let x := 5
    let r := ref x
    return *r
}
fn Sum(values: ref int[]) uint {
    let view := ref values[..]
    return view.Len
}
`
	for _, check := range []struct {
		arch                      string
		proven, slice, epochBased int64
	}{{"amd64", 8, 16, 24}, {"armv7", 4, 8, 16}} {
		t.Run(check.arch, func(t *testing.T) {
			definition, _ := target.Find(target.Target{OS: "linux", Arch: check.arch})
			plan, err := definition.ScalarPlan()
			if err != nil {
				t.Fatal(err)
			}
			p := parser.New(lexer.NewWithFile(source, "reference_layout.sec"))
			program := p.ParseProgram()
			if len(p.Errors()) != 0 {
				t.Fatal(p.Errors())
			}
			a := NewAnalyzerWithScalarPlan(plan)
			if errors := a.Analyze(program); len(errors) != 0 {
				t.Fatal(errors)
			}
			r, err := definition.LayoutResolver()
			if err != nil {
				t.Fatal(err)
			}
			seen := map[string]bool{}
			resolve := func(facts ReferenceFacts) {
				requirement, missing := a.ReferenceLayoutRequirementOf(facts)
				got := r.Resolve(requirement)
				var want int64
				switch {
				case requirement.Descriptor == "slice" && requirement.ReferencePolicy == layout.ReferencePolicyProven:
					want = check.slice
				case requirement.ReferencePolicy == layout.ReferencePolicyProven:
					want = check.proven
				case requirement.ReferencePolicy == layout.ReferencePolicyDynamicEpoch:
					want = check.epochBased
				default:
					t.Fatalf("%s %s/%s selected nothing: %s", facts.Referent.Name, facts.Validity, facts.Provenance, missing)
				}
				if !got.Complete() || got.SizeBytes.Int64() != want {
					t.Fatalf("%s %s/%s = %s size=%v %v", facts.Referent.Name, requirement.Descriptor, requirement.ReferencePolicy, got.Completeness, got.SizeBytes, got.Missing)
				}
				seen[requirement.Descriptor+"/"+requirement.ReferencePolicy] = true
			}
			for _, plan := range a.resolvedReferencePlans {
				resolve(plan.Facts)
			}
			for _, use := range a.resolvedReferenceUses {
				resolve(use.Facts)
			}
			for _, want := range []string{"reference/proven", "slice/proven", "reference/dynamic-epoch"} {
				if !seen[want] {
					t.Fatalf("no %s reference in the fixture: %v", want, seen)
				}
			}
		})
	}
}

// TestReferencePolicyRequiresClosedFacts: incomplete P15 facts never select
// the address-only form, a dynamic-epoch reference needs its protection path,
// a non-ordinary address space selects nothing, and an Arena-backed slice
// waits on MD-167.
func TestReferencePolicyRequiresClosedFacts(t *testing.T) {
	proven := ReferenceFacts{Referent: Type{Name: "int", Kind: IntType}, Validity: ReferenceValidityProven, ProofProvenance: "lexical-borrow",
		Provenance: ReferenceProvenanceLocal, AddressStability: AddressStabilityStable, AddressSpace: AddressSpaceOrdinary}
	a := NewAnalyzer()
	if requirement, missing := a.ReferenceLayoutRequirementOf(proven); requirement.ReferencePolicy != layout.ReferencePolicyProven || missing != "" {
		t.Fatalf("closed proof = %q %q", requirement.ReferencePolicy, missing)
	}
	for _, check := range []struct {
		name    string
		mutate  func(*ReferenceFacts)
		missing string
	}{
		{"no proof", func(f *ReferenceFacts) { f.ProofProvenance = "" }, "named closed proof"},
		{"unknown origin", func(f *ReferenceFacts) { f.Provenance = ReferenceProvenanceUnknown }, "unknown origin"},
		{"unknown stability", func(f *ReferenceFacts) { f.AddressStability = AddressStabilityUnknown }, "address stability"},
		{"mmio", func(f *ReferenceFacts) { f.AddressSpace = AddressSpaceMMIO }, "ordinary data address space"},
		{"no policy", func(f *ReferenceFacts) { f.Validity = "" }, "neither proven nor dynamically checkable"},
		{"epoch without protection", func(f *ReferenceFacts) { f.Validity = ReferenceValidityDynamicEpoch; f.InvalidationDomain = 3 }, "epoch dependency"},
	} {
		facts := proven
		check.mutate(&facts)
		requirement, missing := a.ReferenceLayoutRequirementOf(facts)
		if requirement.ReferencePolicy != "" || !strings.Contains(missing, check.missing) {
			t.Errorf("%s = %q %q", check.name, requirement.ReferencePolicy, missing)
		}
		definition, _ := target.Find(target.Target{OS: "linux", Arch: "amd64"})
		r, err := definition.LayoutResolver()
		if err != nil {
			t.Fatal(err)
		}
		if got := r.Resolve(requirement); got.Completeness != layout.LayoutUnsupported {
			t.Errorf("%s resolved %s", check.name, got.Completeness)
		}
	}
	slice := Type{Name: "int[]", Kind: SliceType, Element: &Type{Name: "int", Kind: IntType}}
	arenaSlice := ReferenceFacts{Referent: slice, Validity: ReferenceValidityDynamicEpoch, InvalidationDomain: 1, EpochDependency: 1,
		Provenance: ReferenceProvenanceArena, AddressStability: AddressStabilityStable, AddressSpace: AddressSpaceOrdinary}
	requirement, _ := a.ReferenceLayoutRequirementOf(arenaSlice)
	definition, _ := target.Find(target.Target{OS: "linux", Arch: "amd64"})
	r, _ := definition.LayoutResolver()
	if got := r.Resolve(requirement); requirement.Descriptor != "slice" || got.Completeness != layout.LayoutUnsupported || !strings.Contains(strings.Join(got.Missing, " "), "MD-167") {
		t.Fatalf("Arena-backed slice = %s %s %v", requirement.Descriptor, got.Completeness, got.Missing)
	}
}
