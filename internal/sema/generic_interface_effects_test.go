package sema

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// MD053-T27–T29: template proof uses every declared constraint-member
// guarantee and only those guarantees. An otherwise pure concrete choice
// cannot repair the universal template contract, even after specialization.
// Rules: rules/declarations/generics.md — §14 Amendment MD-053;
// rules/compiler/monomorphization.md — §§5.4,12.5.
func TestGenericInterfaceDeclaredEffects(t *testing.T) {
	guarantees := []string{"noAlloc", "noPanic", "noBlock"}
	ids := []string{diagnostics.NoAllocViolation, diagnostics.NoPanicViolation, diagnostics.NoBlockViolation}
	for _, depth := range []AnalysisDepth{AnalysisInteractive, AnalysisStandard, AnalysisDeep} {
		for mask := 0; mask < 8; mask++ {
			t.Run(fmt.Sprintf("%s/%d", depth, mask), func(t *testing.T) {
				attrs := ""
				for bit, guarantee := range guarantees {
					if mask&(1<<bit) != 0 {
						attrs += "@" + guarantee + "\n"
					}
				}
				source := "module main\ninterface Reader {\n" + attrs + "fn Read() int\n}\n" + `
type Quiet struct { value: int, }
impl Quiet implements Reader { fn Read() int { return self.value } }
@noAlloc
@noPanic
@noBlock
fn Template[T: Reader](value: ref T) int { return value.Read() }
fn Use(value: ref Quiet) int { return Template[Quiet](value) }
`
				p := parser.New(lexer.NewWithFile(source, "generic_interface_effects.sec"))
				program := p.ParseProgram()
				if len(p.Errors()) != 0 {
					t.Fatal(p.Errors())
				}
				a := NewAnalyzerWithDepth(depth)
				for pass := 0; pass < 2; pass++ {
					errors := a.Analyze(program)
					want := map[string]bool{}
					for bit, id := range ids {
						if mask&(1<<bit) == 0 {
							want[id] = true
						}
					}
					if len(errors) != len(want) {
						t.Fatalf("want %v, got %v", want, errors)
					}
					for _, err := range errors {
						if !want[err.ID] || !strings.Contains(err.Message, "Template") {
							t.Fatal(errors)
						}
						delete(want, err.ID)
					}
				}
			})
		}
	}
}

// MD053-T30: inferred template effects can be refined by a concrete body;
// the unannotated template keeps its unknown abstract effects.
// Rules: rules/compiler/monomorphization.md — §§5.4,12.5;
// rules/declarations/interfaces.md — §7 Amendment MD-053.
func TestGenericInterfaceSpecializationRefinesInferredEffects(t *testing.T) {
	a, errors := analyzeSourceWithAnalyzerRaw(t, `module main
interface Reader { fn Read() int }
type Quiet struct { value: int, }
impl Quiet implements Reader { fn Read() int { return self.value } }
fn Template[T: Reader](value: ref T) int { return value.Read() }
@noAlloc
@noPanic
@noBlock
fn Caller(value: ref Quiet) int { return Template[Quiet](value) }
`)
	if len(errors) != 0 {
		t.Fatal(errors)
	}
	root := callableID(a.functions["Template"][0])
	if !a.callGraph.ArenaSummary(root).AllocationUnknown || !a.callGraph.EffectSummary(root).MayPanic || !a.callGraph.BlockSummary(root).MayBlock {
		t.Fatal("concrete proof replaced abstract unknowns")
	}
	caller := callableID(a.functions["Caller"][0])
	if a.callGraph.ArenaSummary(caller).AllocationUnknown || a.callGraph.ArenaSummary(caller).MayAllocate || a.callGraph.EffectSummary(caller).MayPanic || a.callGraph.BlockSummary(caller).MayBlock {
		t.Fatal("concrete refinement lost")
	}
}

// MD053-T31–T32: generic interface requirements and generic implementations
// must prove declared guarantees from their contracts for every substitution,
// even when no caller currently instantiates the implementing type.
// Rules: rules/declarations/interfaces.md — §6 Amendment MD-053;
// rules/compiler/monomorphization.md — §§5.4,12.5.
func TestGenericInterfaceUniversalConformanceEffects(t *testing.T) {
	const prelude = `module main
interface Reader {
    @noAlloc
    @noPanic
    @noBlock
    fn Read() int
}
interface Plain { fn Read() int }
interface Work[T] {
    @noAlloc
    @noPanic
    @noBlock
    fn Run(value: ref T) int
}
type Box[T: Reader] struct { marker: int, }
impl Box[T] implements Work[T] {
    fn Run(value: ref T) int { return value.Read() }
}
type Quiet struct { marker: int, }
impl Quiet implements Reader, Plain { fn Read() int { return 1 } }
fn Use(value: ref Box[Quiet]) int { return value.marker }
`
	if errors := analyzeSourceRaw(t, prelude); len(errors) != 0 {
		t.Fatal(errors)
	}
	errors := analyzeSourceRaw(t, prelude+`
type Invalid[T: Plain] struct { marker: int, }
impl Invalid[T] implements Work[T] {
    fn Run(value: ref T) int { return value.Read() }
}
`)
	if len(errors) != 3 {
		t.Fatal(errors)
	}
	for _, err := range errors {
		if !strings.Contains(err.Message, "type Invalid method Run does not satisfy @") || !strings.Contains(err.Message, "required by interface Work") || err.PreviousLine == 0 {
			t.Fatal(errors)
		}
	}
}

// A consuming generic parameter may require arbitrary cleanup. A pure-looking
// method body cannot prove a universal guarantee by ignoring that unknown
// ownership obligation; no particular concrete instantiation is required.
// Rules: rules/declarations/interfaces.md — §6 Amendment MD-053;
// rules/compiler/monomorphization.md — §§5.4,12.5;
// rules/memory/destruction.md — §§6.1,9.2.
func TestGenericInterfaceUnknownOwnedCleanup(t *testing.T) {
	errors := analyzeSourceRaw(t, `module main
interface Work[T] {
    @noAlloc
    @noPanic
    @noBlock
    fn Run(-> value: T) int
}
type Box[T] struct { marker: int, }
impl Box[T] implements Work[T] {
    fn Run(-> value: T) int { return 1 }
}
`)
	if len(errors) != 3 {
		t.Fatalf("unknown generic cleanup must fail all three universal guarantees: %v", errors)
	}
	for _, err := range errors {
		if !strings.Contains(err.Message, "type Box method Run") || err.ProofState != diagnostics.ProofUnproven {
			t.Fatal(errors)
		}
	}
}

// Matching source fingerprints cannot revive summaries from a producer that
// discarded generic declared guarantees or omitted unknown ownership cleanup.
// Rules: rules/compiler/incremental_compilation.md — §§31–32;
// rules/compiler/monomorphization.md — §§5.4,12.5.
func TestGenericInterfaceEffectCheckpointCompatibility(t *testing.T) {
	var index WorkspaceCallGraphIndex
	data, err := index.Checkpoint()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := RestoreWorkspaceCallGraphIndex(data, nil); err != nil {
		t.Fatal(err)
	}
	var old graphCheckpoint
	if err := json.Unmarshal(data, &old); err != nil {
		t.Fatal(err)
	}
	old.Version = 10
	data, err = json.Marshal(old)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := RestoreWorkspaceCallGraphIndex(data, nil); err == nil {
		t.Fatal("accepted old generic effect producer")
	}
}

// Concrete cleanup must replace, not merely erase, the template's unknown
// ownership effects. int has no destructor; Guard's free still reaches the
// caller through the specialized generic function.
// Rules: rules/compiler/monomorphization.md — §§5.4,12.5;
// rules/memory/destruction.md — §§7,9.2.
func TestGenericInterfaceConcreteCleanupRefinement(t *testing.T) {
	a, errors := analyzeSourceWithAnalyzerRaw(t, `module main
type Guard struct { divisor: int, }
impl Guard { free { discard 100 / self.divisor } }
fn Drop[T](-> value: T) void {}
@noAlloc
@noPanic
@noBlock
fn Primitive() void { Drop[int](1) }
@noPanic
fn Owned(divisor: int) void { Drop[Guard](Guard { divisor: divisor }) }
`)
	if len(errors) != 1 || errors[0].ID != diagnostics.NoPanicViolation || !strings.Contains(errors[0].Message, "Owned") || !strings.Contains(errors[0].Message, "Drop") {
		t.Fatal(errors)
	}
	primitive := callableID(a.functions["Primitive"][0])
	if a.callGraph.EffectSummary(primitive).MayPanic || a.callGraph.BlockSummary(primitive).MayBlock || a.callGraph.ArenaSummary(primitive).MayAllocate || a.callGraph.ArenaSummary(primitive).AllocationUnknown {
		t.Fatal("primitive specialization retained unknown cleanup")
	}
	owned := callableID(a.functions["Owned"][0])
	if !a.callGraph.EffectSummary(owned).MayPanic {
		t.Fatal("concrete free effects were erased")
	}
}

// A forwarding template must prove its explicit promise before there is any
// concrete instantiation; inferred effects from the inner template still apply.
// Rules: rules/compiler/monomorphization.md — §§5.4,12.5;
// rules/declarations/generics.md — §14 Amendment MD-053.
func TestGenericInterfaceForwardedTemplateProof(t *testing.T) {
	for _, declared := range []bool{false, true} {
		attrs := ""
		if declared {
			attrs = "@noAlloc\n"
		}
		errors := analyzeSourceRaw(t, "module main\ninterface Reader {\n"+attrs+"fn Read() int\n}\n"+`
fn Inner[T: Reader](value: ref T) int { return value.Read() }
@noAlloc
fn Outer[U: Reader](value: ref U) int { return Inner(value) }
`)
		if declared {
			if len(errors) != 0 {
				t.Fatal(errors)
			}
		} else if len(errors) != 1 || errors[0].ID != diagnostics.NoAllocViolation || !strings.Contains(errors[0].Message, "Outer") {
			t.Fatalf("forwarding lost template uncertainty: %v", errors)
		}
	}
}

// Proving an unused forwarding template must not demand an unbounded chain of
// concrete specializations for growing recursive type arguments. The symbolic
// source graph stays finite and retains only its original instantiations.
// Rules: rules/compiler/monomorphization.md — §§5.4,6.1–6.4,12.5.
func TestGenericInterfaceSymbolicProofStaysFinite(t *testing.T) {
	a, errors := analyzeSourceWithAnalyzerRaw(t, `module main
@noAlloc
fn Left[T]() void { Right[list[T]]() }
@noAlloc
fn Right[U]() void { Left[list[U]]() }
`)
	if len(errors) != 0 {
		t.Fatal(errors)
	}
	if len(a.genericInstantiations) != 2 || len(a.callGraph.Nodes()) > 4 {
		t.Fatalf("symbolic template proof created extra specialization demands: %d calls, %d nodes", len(a.genericInstantiations), len(a.callGraph.Nodes()))
	}
}
