package semantic

import (
	"context"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"sec/internal/testsupport"
)

// negativeVerifierModule is a minimal valid executable-IR control, independent
// of source acceptance and physical target representation.
// Rules: rules/compiler/compiler_testing.md §§21–22,54; rules/compiler/semantic_ir.md §§7–8.
func negativeVerifierModule() *Module {
	types := NewTypeTable()
	void := types.Intern(Type{Kind: TypeVoid, Name: "void"})
	types.Intern(Type{Kind: TypeInt, Name: "int", BitWidth: 64})
	types.Intern(Type{Kind: TypeBool, Name: "bool"})
	return &Module{Version: Version, Identity: "main", Types: types, Functions: []*Function{{ID: "main::Main()", Name: "Main", ReturnType: void, Blocks: []*Block{{Operations: []Operation{{Kind: OpReturn}}}}}}}
}

// TestNegativeVerifierContract starts every case from a proved valid control,
// violates a named verifier invariant and checks both Verify and the publication
// gate. A crash, generic unrelated error or leaked serialized output fails.
// Rules: rules/compiler/compiler_testing.md §§8,21–22,54;
// rules/compiler/semantic_ir.md §§7–8,97,106.
func TestNegativeVerifierContract(t *testing.T) {
	for _, test := range []struct {
		name      string
		base      func() *Module
		change    func(*Module) *Module
		invariant string
	}{
		{"nil-module", negativeVerifierModule, func(m *Module) *Module { return nil }, "module is nil"},
		{"schema", negativeVerifierModule, func(m *Module) *Module { m.Version++; return m }, "unsupported semantic IR version"},
		{"nil-type-table", negativeVerifierModule, func(m *Module) *Module { m.Types = nil; return m }, "type table is nil"},
		{"unrepresented-type", negativeVerifierModule, func(m *Module) *Module { m.Types.types[0].Kind = "unrepresented"; return m }, "unresolved or unrepresented kind"},
		{"type-cycle", negativeVerifierModule, func(m *Module) *Module {
			m.Types.Intern(Type{Kind: TypeNamed, Identity: "main::Cycle", Base: 4})
			return m
		}, "cyclic named type"},
		{"nil-function", negativeVerifierModule, func(m *Module) *Module { m.Functions[0] = nil; return m }, "nil function"},
		{"nil-block", negativeVerifierModule, func(m *Module) *Module { m.Functions[0].Blocks[0] = nil; return m }, "nil block"},
		{"missing-terminator", negativeVerifierModule, func(m *Module) *Module { m.Functions[0].Blocks[0].Operations = nil; return m }, "has no terminator"},
		{"unknown-operation", negativeVerifierModule, func(m *Module) *Module {
			m.Functions[0].Blocks[0].Operations = []Operation{{Kind: "invented"}, {Kind: OpReturn}}
			return m
		}, "unknown operation"},
		{"missing-successor", negativeVerifierModule, func(m *Module) *Module {
			m.Functions[0].Blocks[0].Operations = []Operation{{Kind: OpBranch, Successors: []BranchTarget{{Block: 999}}}}
			return m
		}, "missing successor"},
		{"undefined-ssa", negativeVerifierModule, func(m *Module) *Module {
			m.Functions[0].ReturnType = 2
			m.Functions[0].Blocks[0].Operations = []Operation{{Kind: OpReturn, Operands: []ValueID{999}}}
			return m
		}, "undefined operand"},
		{"operand-type", negativeVerifierModule, func(m *Module) *Module {
			m.Functions[0].Blocks[0].Operations = []Operation{{Kind: OpConstInt, Integer: big.NewInt(1), Results: []Value{{ID: 1, Type: 2, Ownership: OwnershipImmediate}}}, {Kind: OpCondBranch, Operands: []ValueID{1}, Successors: []BranchTarget{{Block: 0}, {Block: 0}}}}
			return m
		}, "conditional branch condition is not bool"},
		{"specialization-identity", negativeVerifierModule, func(m *Module) *Module {
			m.Functions[0].Specialization = &SpecializationFacts{Template: "Main", Arguments: []SpecializationArgument{{Name: "T", Type: 2}}, Identity: "foreign"}
			m.Functions[0].SpecializationOrigin = &SpecializationOrigin{Name: "Main[int]", Requests: []SpecializationRequest{{}}}
			return m
		}, "inconsistent method specialization identity"},
		{"specialization-without-origin", negativeVerifierModule, func(m *Module) *Module {
			m.Functions[0].Specialization = &SpecializationFacts{Template: "Main", Arguments: []SpecializationArgument{{Name: "T", Type: 2}}}
			return m
		}, "specialization facts and origin that disagree"},
		{"specialization-without-request", negativeVerifierModule, func(m *Module) *Module {
			m.Functions[0].Specialization = &SpecializationFacts{Template: "Main", Arguments: []SpecializationArgument{{Name: "T", Type: 2}}}
			m.Functions[0].SpecializationOrigin = &SpecializationOrigin{Name: "Main[int]"}
			return m
		}, "incomplete specialization origin"},
		{"use-after-move", ownershipModule, func(m *Module) *Module { m.Functions[0].Blocks[0].Operations[6].Operands[1] = 1; return m }, "after own.move consumed it"},
		{"missing-cleanup-responsibility", cleanupModule, func(m *Module) *Module { m.Functions[0].Blocks[0].Operations[3].Cleanup.DestructionPlan = ""; return m }, "cleanup.track-owned: missing destruction plan"},
		{"inactive-cleanup-transition", cleanupModule, func(m *Module) *Module { m.Functions[0].Blocks[0].Operations[10].Cleanup.Action = 99; return m }, "cleanup.cancel of unregistered action"},
	} {
		t.Run(test.name, func(t *testing.T) {
			module := test.base()
			if err := Verify(module); err != nil {
				t.Fatalf("invalid positive control: %v", err)
			}
			if data, err := Serialize(module); err != nil || len(data) == 0 {
				t.Fatalf("positive control publication: %v", err)
			}
			module = test.change(module)
			for attempt := 0; attempt < 2; attempt++ {
				err := Verify(module)
				if err == nil || !strings.Contains(err.Error(), test.invariant) {
					t.Fatalf("expected controlled %q rejection, got %v", test.invariant, err)
				}
				if data, err := Serialize(module); err == nil || data != nil || !strings.Contains(err.Error(), test.invariant) {
					t.Fatalf("invalid IR publication: %q, %v", data, err)
				}
			}
		})
	}
}

// TestNegativeVerifierProvenanceContract corrupts detached slice provenance
// from actual compiler-built IR; it must not be re-inferred or silently dropped.
// Rules: rules/compiler/compiler_testing.md §§21–22; rules/compiler/semantic_ir.md §126.2–4.
func TestNegativeVerifierProvenanceContract(t *testing.T) {
	program, analyzer := sliceBoundaryInput(t, "semantic_ir/slice_source_reborrow.sec")
	module, err := Build(program, analyzer, BuildOptions{RequestedModule: "main", MaxPackage: 16})
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	changed := false
	for _, fn := range module.Functions {
		for _, block := range fn.Blocks {
			for index := range block.Operations {
				facts := block.Operations[index].Slice
				if !changed && facts != nil && len(facts.OriginPlaces) > 0 {
					facts.OriginPlaces[0]++
					changed = true
				}
			}
		}
	}
	if !changed {
		t.Fatal("missing provenance control")
	}
	if err := Verify(module); err == nil || !strings.Contains(err.Error(), "slice value facts") {
		t.Fatal(err)
	}
	if data, err := Serialize(module); err == nil || data != nil {
		t.Fatal("stale provenance published", err)
	}
}

// TestNegativeSecMLIRVerifierContract exercises actual Sec, CFG, borrow/cleanup
// pass and later lowering-precondition verifiers, never treating a process crash
// or an unconfigured tool as passing negative conformance evidence.
// Rules: rules/compiler/compiler_testing.md §§22,23,43,53–54.
func TestNegativeSecMLIRVerifierContract(t *testing.T) {
	tool := testsupport.RequireSecMLIROptPath(t)
	t.Run("valid-companion", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := testsupport.CheckVerifierAcceptance(ctx, tool, []string{"../../../mlir/test/Dialect/Sec/verifier-contract-control.mlir", "-o", os.DevNull}); err != nil {
			t.Fatal(err)
		}
	})
	for _, test := range []struct{ name, file, pass, invariant string }{
		{"sec-result-type", "Dialect/Sec/invalid-verifier-result-type.mlir", "", "result must have a Sec integer semantic type"},
		{"standard-ssa-dominance", "Dialect/Sec/invalid-verifier-ssa-dominance.mlir", "", "operand #0 does not dominate this use"},
		{"call-ownership", "Dialect/Sec/invalid-call-action.mlir", "", "argument action must be copy-trivial"},
		{"reference-validity", "Dialect/Sec/invalid-reference-transfer-validity.mlir", "--sec-verify-reference-guards", "reference copy/move must preserve dynamic-epoch validity"},
		{"reference-provenance", "Dialect/Sec/invalid-reference-metadata-consistency.mlir", "", "sec.reference field 'provenance' conflicts"},
		{"union-guard-cfg", "Dialect/Sec/invalid-union-guard-dominance.mlir", "--sec-verify-union-guards", "must be in the true successor of a matching union.is_variant guard"},
		{"cleanup-responsibility", "Analysis/invalid-schema13-cleanups.mlir", "--sec-verify-cleanups", "no sec.cleanup.run_function"},
		{"lowering-precondition", "Conversion/SecIntegerToArith/invalid-preconditions.mlir", "--sec-lower-checked-integers", "target-sized !sec.int/!sec.uint must be resolved"},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			arguments := []string{filepath.Join("../../../mlir/test", test.file), "--split-input-file", "-o", os.DevNull}
			if test.pass != "" {
				arguments = append(arguments, test.pass)
			}
			if err := testsupport.CheckVerifierRejection(ctx, tool, arguments, test.invariant); err != nil {
				t.Fatal(err)
			}
		})
	}
}
