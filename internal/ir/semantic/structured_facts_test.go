package semantic

import (
	"os"
	"testing"

	"sec/internal/testsupport"
)

// TestStructuredOwnershipCheckpoint compares canonical facts to independent
// literals, including transfer, replacement commit, cleanup responsibility,
// Place identity and borrowed provenance. Dump formatting is never an oracle.
// Rules: rules/compiler/compiler_testing.md §§20–22,54;
// rules/compiler/semantic_ir.md §§30–33,97; rules/mlir/packages/sec-mlir-dialect_package17.md §§48–58.
func TestStructuredOwnershipCheckpoint(t *testing.T) {
	module := ownershipModule()
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	fn := module.Functions[0]
	type transfer struct {
		Kind      OpKind
		Operands  []ValueID
		Results   []Value
		Ownership *OwnershipFacts
	}
	var got []transfer
	var places []PlaceMetadata
	for _, op := range fn.Blocks[0].Operations {
		if op.Ownership != nil {
			got = append(got, transfer{op.Kind, op.Operands, op.Results, op.Ownership})
		}
		if op.Place != nil {
			places = append(places, *op.Place)
		}
	}
	want := []transfer{
		{OpOwnMove, []ValueID{1}, []Value{{ID: 3, Type: 4, Ownership: OwnershipOwned}}, &OwnershipFacts{}},
		{OpOwnMoveFromPlace, []ValueID{4}, []Value{{ID: 5, Type: 4, Ownership: OwnershipOwned}}, &OwnershipFacts{}},
		{OpOwnInitializePlace, []ValueID{4, 5}, nil, &OwnershipFacts{}},
		{OpOwnReplacePlace, []ValueID{4, 2}, nil, &OwnershipFacts{DestructionPlan: "destroy:main::Box", OldCleanup: 1, NewCleanup: 2}},
		{OpOwnDestroyPlace, []ValueID{4}, nil, &OwnershipFacts{DestructionPlan: "destroy:main::Box", Cause: "scope-exit"}},
	}
	if err := testsupport.CheckFacts(got, testsupport.FactExpectation[transfer]{Mode: testsupport.FactsExactly, Required: want}); err != nil {
		t.Fatal(err)
	}
	if err := testsupport.CheckFacts(places, testsupport.FactExpectation[PlaceMetadata]{Mode: testsupport.FactsExactly, Required: []PlaceMetadata{{Root: 1, RootKind: PlaceRootLocal, Storage: 1, AddressSpace: AddressSpaceOrdinary}}}); err != nil {
		t.Fatal(err)
	}
	borrowed := module.Functions[1].Parameters[2]
	if err := testsupport.CheckFacts([]ReferenceMetadata{*borrowed.Reference}, testsupport.FactExpectation[ReferenceMetadata]{Mode: testsupport.FactsExactly, Required: []ReferenceMetadata{{Borrow: 1, Lifetime: 1, Validity: ReferenceProven, ProofProvenance: "caller-owned-borrow", AddressSpace: AddressSpaceOrdinary, AddressStability: "Stable", Provenance: "parameter", OriginStorages: []uint32{1}}}}); err != nil {
		t.Fatal(err)
	}
	cleanup := cleanupModule()
	if err := Verify(cleanup); err != nil {
		t.Fatal(err)
	}
	var registrations []CleanupFacts
	for _, op := range cleanup.Functions[0].Blocks[0].Operations {
		if op.Kind == OpCleanupTrackOwned {
			registrations = append(registrations, *op.Cleanup)
		}
	}
	if err := testsupport.CheckFacts(registrations, testsupport.FactExpectation[CleanupFacts]{Mode: testsupport.FactsExactly, Required: []CleanupFacts{
		{Action: 1, Scope: 1, Ordinal: 1, DestructionPlan: "destroy:main::Box"},
		{Action: 3, Scope: 2, Ordinal: 3, DestructionPlan: "destroy:main::Box"},
	}}); err != nil {
		t.Fatal(err)
	}
}

// TestStructuredSourceCheckpoints asserts actual compiler-produced availability,
// effects, specialization and source provenance independently from IR printing.
// Rules: rules/compiler/compiler_testing.md §§21,54; rules/compiler/semantic_ir.md §§27A,52,55,75;
// rules/memory/ownership.md §21.2.
func TestStructuredSourceCheckpoints(t *testing.T) {
	t.Run("availability", func(t *testing.T) {
		m, err := analyzedModule(t, "module main\nfn Check(value: int) int {\n if value is available { return value } else { return 0 }\n}\n", 14)
		if err != nil {
			t.Fatal(err)
		}
		if err := Verify(m); err != nil {
			t.Fatal(err)
		}
		var constants []bool
		for _, block := range m.Functions[0].Blocks {
			for _, op := range block.Operations {
				if op.Kind == OpConstBool && op.Bool != nil {
					constants = append(constants, *op.Bool)
				}
			}
		}
		if err := testsupport.CheckFacts(constants, testsupport.FactExpectation[bool]{Mode: testsupport.FactsExactly, Required: []bool{true}, Forbidden: []bool{false}}); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("effects-and-source", func(t *testing.T) {
		m, err := analyzedModule(t, unsafeEffectsSource, 19)
		if err != nil {
			t.Fatal(err)
		}
		if err := Verify(m); err != nil {
			t.Fatal(err)
		}
		type effect struct {
			Name            string
			Unsafe, NoPanic bool
			Allocation      string
		}
		var facts []effect
		for _, fn := range m.Functions {
			facts = append(facts, effect{fn.Name, fn.Unsafe, fn.NoPanic, fn.MayAllocate})
		}
		if err := testsupport.CheckFacts(facts, testsupport.FactExpectation[effect]{Mode: testsupport.FactsExactly, Required: []effect{
			{"Pure", false, false, "allocation-free"}, {"Authorized", true, false, "allocation-free"}, {"Promised", true, true, "allocation-free"},
			{"Panicking", true, false, "allocation-free"}, {"Foreign", true, false, "unknown"}, {"Trusted", true, true, "unknown"}, {"Wrapper", false, false, "allocation-free"},
		}}); err != nil {
			t.Fatal(err)
		}
		var locations []Location
		for _, b := range loopFunction(t, m, "Wrapper").Blocks {
			for _, op := range b.Operations {
				if op.Kind == OpDirectCall {
					locations = append(locations, op.Location)
				}
			}
		}
		if err := testsupport.CheckFacts(locations, testsupport.FactExpectation[Location]{Mode: testsupport.FactsExactly, Required: []Location{{File: "sample.sec", Line: 10, Column: 45}}}); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("specialization", func(t *testing.T) {
		data, err := os.ReadFile("../../../testdata/generics/specialization/free_functions.sec")
		if err != nil {
			t.Fatal(err)
		}
		m, err := analyzedModule(t, string(data), 17)
		if err != nil {
			t.Fatal(err)
		}
		if err := Verify(m); err != nil {
			t.Fatal(err)
		}
		fn := specializationIDs(m)["main::Pair[A=bool,B=int](bool,int)"]
		if fn == nil || fn.Specialization == nil {
			t.Fatal("missing Pair specialization")
		}
		var arguments []string
		for _, arg := range fn.Specialization.Arguments {
			typ, ok := m.Types.Lookup(arg.Type)
			if !ok {
				t.Fatal("missing argument type")
			}
			arguments = append(arguments, arg.Name+"="+string(typ.Kind))
		}
		if err := testsupport.CheckFacts(arguments, testsupport.FactExpectation[string]{Mode: testsupport.FactsExactly, Required: []string{"A=bool", "B=int"}}); err != nil {
			t.Fatal(err)
		}
		if fn.Specialization.Template != "Pair" {
			t.Fatal("lost template identity")
		}
	})
}
