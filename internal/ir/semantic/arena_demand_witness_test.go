package semantic

import (
	"encoding/json"
	"math/big"
	"strings"
	"testing"

	"sec/internal/platform/target"
	"sec/internal/sema"
)

// TestArenaDemandWitnessVerifier keeps negative payload evidence separate from
// reservation bounds and rejects contradictory or incomplete carried facts.
// Rules: rules/memory/arena.md — §114A(3),(8),(11); dialect v15 §10.
func TestArenaDemandWitnessVerifier(t *testing.T) {
	valid := func() ArenaDemandFacts {
		return ArenaDemandFacts{Domain: 1, Kind: "constant", Expression: "constant(30)", Bytes: big.NewInt(30), CapacityBytes: big.NewInt(16), ProvenPayloadBytes: big.NewInt(24), AllocationSites: []Location{{File: "source.sec", Line: 4, Column: 9}}}
	}
	for _, test := range []struct {
		name   string
		mutate func(*ArenaDemandFacts)
		want   string
	}{
		{"valid", func(*ArenaDemandFacts) {}, ""},
		{"unknown-tail", func(f *ArenaDemandFacts) { f.Kind = "unknown"; f.Bytes = nil }, ""},
		{"no-proof", func(f *ArenaDemandFacts) { f.ProvenPayloadBytes = nil; f.AllocationSites = nil }, ""},
		{"negative-capacity", func(f *ArenaDemandFacts) { f.CapacityBytes = big.NewInt(-1) }, "negative Arena capacity"},
		{"missing-capacity", func(f *ArenaDemandFacts) { f.CapacityBytes = nil }, "must exceed known capacity"},
		{"equal-capacity", func(f *ArenaDemandFacts) { f.ProvenPayloadBytes = big.NewInt(16) }, "must exceed known capacity"},
		{"upper-bound-only", func(f *ArenaDemandFacts) { f.ProvenPayloadBytes = big.NewInt(15) }, "must exceed known capacity"},
		{"above-upper-bound", func(f *ArenaDemandFacts) { f.ProvenPayloadBytes = big.NewInt(31) }, "fit any demand upper bound"},
		{"negative-payload", func(f *ArenaDemandFacts) { f.ProvenPayloadBytes = big.NewInt(-1) }, "must exceed known capacity"},
		{"no-sites", func(f *ArenaDemandFacts) { f.AllocationSites = nil }, "carry allocation sites"},
		{"sites-without-proof", func(f *ArenaDemandFacts) { f.ProvenPayloadBytes = nil }, "need proven payload"},
		{"invalid-line", func(f *ArenaDemandFacts) { f.AllocationSites[0].Line = 0 }, "positive source positions"},
		{"invalid-column", func(f *ArenaDemandFacts) { f.AllocationSites[0].Column = -1 }, "positive source positions"},
		{"duplicate-site", func(f *ArenaDemandFacts) { f.AllocationSites = append(f.AllocationSites, f.AllocationSites[0]) }, "distinct positive"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fact := valid()
			test.mutate(&fact)
			create := Operation{Kind: OpArenaCreateBorrowed, Backing: &BackingMetadata{Domain: 1}}
			err := verifyArenaDemand(&Function{ID: "fn", ArenaDemand: []ArenaDemandFacts{fact}, Blocks: []*Block{{Operations: []Operation{create}}}})
			if test.want == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("got %v, want %s", err, test.want)
			}
		})
	}
}

// TestArenaDemandDomainRoundTrip verifies that a domain created in a defer
// survives transport and that a well-shaped summary cannot reference a
// different domain. The loader must reject it even without an MLIR verifier.
// Rules: rules/compiler/semantic_ir.md §106; rules/mlir/dialect-versions/sec_mlir_dialect_v15.md §10.
func TestArenaDemandDomainRoundTrip(t *testing.T) {
	program := sliceBoundaryProgram(t, "semantic_ir/arena_defer_local.sec")
	definition, ok := target.Find(target.Target{OS: "linux", Arch: "amd64"})
	if !ok {
		t.Fatal("missing test target")
	}
	plan, err := definition.ScalarPlan()
	if err != nil {
		t.Fatal(err)
	}
	analyzer := sema.NewAnalyzerWithScalarPlan(plan)
	if errs := analyzer.Analyze(program); len(errs) != 0 {
		t.Fatal(errs)
	}
	module, err := Build(program, analyzer, BuildOptions{RequestedModule: "main", MaxPackage: 19})
	if err != nil {
		t.Fatal(err)
	}
	assertSerializationRoundTrip(t, module)
	demand := module.Functions[0].ArenaDemand
	if len(demand) != 1 {
		t.Fatalf("want one demand summary, got %v", demand)
	}
	demand[0].Domain++
	if _, err := Serialize(module); err == nil || !strings.Contains(err.Error(), "does not create") {
		t.Fatalf("saved an orphan demand summary: %v", err)
	}

	// Encode the faulty record directly to exercise the verifier on input.
	payload, err := json.Marshal(serializedModule{
		moduleFields: (*moduleFields)(module),
		Types:        module.Types.All(),
	})
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(serializedEnvelope{serializationFormat, SerializationVersion, payload})
	if err != nil {
		t.Fatal(err)
	}
	if decoded, err := Deserialize(data); decoded != nil || err == nil || !strings.Contains(err.Error(), "does not create") {
		t.Fatalf("accepted an orphan demand summary: %v", err)
	}
}

// TestArenaCreationIdentityAcrossRegions prevents a defer creation from
// reusing its enclosing function's domain, including IR without demand metadata.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md §§11,127,130.
func TestArenaCreationIdentityAcrossRegions(t *testing.T) {
	program := sliceBoundaryProgram(t, "semantic_ir/arena_nested_creation.sec")
	definition, _ := target.Find(target.Target{OS: "linux", Arch: "amd64"})
	plan, err := definition.ScalarPlan()
	if err != nil {
		t.Fatal(err)
	}
	analyzer := sema.NewAnalyzerWithScalarPlan(plan)
	if errs := analyzer.Analyze(program); len(errs) != 0 {
		t.Fatal(errs)
	}
	module, err := Build(program, analyzer, BuildOptions{RequestedModule: "main", MaxPackage: 19})
	if err != nil {
		t.Fatal(err)
	}
	assertSerializationRoundTrip(t, module)
	fn := module.Functions[0]
	var outer uint32
	var nested *Operation
	for _, block := range fn.Blocks {
		for i := range block.Operations {
			op := &block.Operations[i]
			if op.Kind == OpArenaCreateBorrowed {
				outer = op.Backing.Domain
			}
			if op.Region != nil {
				for _, innerBlock := range op.Region.Blocks {
					for j := range innerBlock.Operations {
						if innerBlock.Operations[j].Kind == OpArenaCreateBorrowed {
							nested = &innerBlock.Operations[j]
						}
					}
				}
			}
		}
	}
	if outer == 0 || nested == nil || nested.Backing.Domain == outer {
		t.Fatal("expected distinct outer and deferred Arena creations")
	}
	backing := *nested.Backing
	backing.Domain = outer
	nested.Backing = &backing
	for _, summaries := range [][]ArenaDemandFacts{fn.ArenaDemand, nil} {
		fn.ArenaDemand = summaries
		err := verifyArenaDemand(fn)
		if err == nil || !strings.Contains(err.Error(), "twice across function regions") {
			t.Fatalf("duplicate creation was accepted: %v", err)
		}
	}
	if _, err := Serialize(module); err == nil || !strings.Contains(err.Error(), "twice across function regions") {
		t.Fatalf("serialization admitted duplicate creation: %v", err)
	}
}
