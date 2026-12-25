package semantic

import (
	"strings"
	"testing"
)

// TestCanonicalDiscardProvenance checks all three origins across trivial values,
// owned values, conditional Places, borrowed holders and compiler temporaries.
// Rules: rules/control-flow/discard.md §36; rules/compiler/semantic_ir.md §39.
func TestCanonicalDiscardProvenance(t *testing.T) {
	program, analyzer := sliceBoundaryInput(t, "control_flow/discard_provenance/actions.sec")
	module, err := Build(program, analyzer, BuildOptions{RequestedModule: "main", MaxPackage: 17})
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	kinds := map[OpKind]bool{}
	origins := map[DiscardProvenance]int{}
	for _, fn := range module.Functions {
		for _, block := range fn.Blocks {
			for _, op := range block.Operations {
				origin, discard := op.TerminalDiscardProvenance()
				if !discard {
					continue
				}
				if !origin.Valid() || op.Location.Line == 0 {
					t.Fatalf("unresolved discard: %+v", op)
				}
				kinds[op.Kind] = true
				origins[origin]++
				if fn.Name == "Project" && (op.Kind != OpDiscardValue || origin != DiscardCompilerTemporary) {
					t.Fatalf("inactive trivial Result payload not a compiler discard: %+v", op)
				}
			}
		}
	}
	for _, kind := range []OpKind{OpDiscardValue, OpOwnDiscard, OpOwnDestroyPlace, OpOwnDestroyValue, OpReferenceEndBorrow} {
		if !kinds[kind] {
			t.Errorf("missing specialized discard %s", kind)
		}
	}
	for _, origin := range []DiscardProvenance{DiscardExplicit, DiscardImplicitCallResult, DiscardCompilerTemporary} {
		if origins[origin] == 0 {
			t.Errorf("missing %s", origin)
		}
	}
	project := functionNamed(t, module, "Project")
	if countOperations(project, OpDiscardValue) != 1 {
		t.Fatal("inactive trivial payload has no explicit terminal action")
	}
	for _, marker := range []string{"provenance=compiler-temporary", "discard-provenance=explicit", "discard-provenance=compiler-temporary"} {
		if !strings.Contains(Format(module), marker) {
			t.Errorf("IR dump lost %s", marker)
		}
	}
}

// TestDiscardProvenanceRejectsForgery checks the canonical origin contract across
// specialized operations without inventing terminal actions on unused results.
// Rules: rules/control-flow/discard.md §36(4–7); rules/compiler/semantic_ir.md §39.
func TestDiscardProvenanceRejectsForgery(t *testing.T) {
	for _, tc := range []struct {
		name string
		op   Operation
		want string
	}{
		{"unknown", Operation{Kind: OpDiscardValue, DiscardProvenance: "silent"}, "invalid discard provenance"},
		{"unrelated", Operation{Kind: OpReturn, DiscardProvenance: DiscardExplicit}, "not a terminal discard"},
		{"contradiction", Operation{Kind: OpOwnDiscard, DiscardProvenance: DiscardExplicit, Ownership: &OwnershipFacts{DiscardOrigin: "compiler-temporary"}}, "contradicts"},
		{"temporary", Operation{Kind: OpOwnDestroyValue, DiscardProvenance: DiscardExplicit, Ownership: &OwnershipFacts{Cause: "temporary-end"}}, "compiler-temporary"},
		{"scope", Operation{Kind: OpOwnDestroyPlace, DiscardProvenance: DiscardExplicit, Ownership: &OwnershipFacts{Cause: "scope-exit"}}, "conditional or partial explicit"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := verifyDiscardProvenance(tc.op); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want %s", err, tc.want)
			}
		})
	}
	if _, ok := (Operation{Kind: OpDirectCall}).TerminalDiscardProvenance(); ok {
		t.Fatal("unused call was inferred to be a discard")
	}
	if _, ok := (Operation{Kind: OpOwnDestroyValue, Ownership: &OwnershipFacts{Cause: "function-exit"}}).TerminalDiscardProvenance(); ok {
		t.Fatal("ordinary scope cleanup classified as source discard")
	}
}

// TestDiscardValueRejectsNontrivialClassification rejects metadata that would
// erase required destruction or omit the required origin at the IR boundary.
// Rules: rules/control-flow/discard.md §36(3); rules/compiler/semantic_ir.md §39.
func TestDiscardValueRejectsNontrivialClassification(t *testing.T) {
	for _, origin := range []DiscardProvenance{DiscardExplicit, DiscardImplicitCallResult, DiscardCompilerTemporary} {
		op := Operation{Kind: OpDiscardValue, Operands: []ValueID{1}, DiscardProvenance: origin}
		if err := verifyDiscardValue(op, nil); err == nil || !strings.Contains(err.Error(), "trivial destruction") {
			t.Fatal(err)
		}
		op.DiscardTrivial = true
		if err := verifyDiscardValue(op, nil); err != nil {
			t.Fatal(err)
		}
	}
	module := ownershipModule()
	fn := module.Functions[1]
	fn.Blocks[0].Operations[1] = Operation{Kind: OpDiscardValue, Operands: []ValueID{4}, DiscardProvenance: DiscardExplicit, DiscardTrivial: true}
	if err := Verify(module); err == nil || !strings.Contains(err.Error(), "needing destruction") {
		t.Fatalf("forged trivial classification accepted: %v", err)
	}
}
