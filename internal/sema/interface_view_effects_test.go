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

// Every subset of declared guarantees is independently usable through a view;
// missing guarantees stay unknown even with a stronger known implementation.
// This also verifies fully open dispatch (no known implementation).
// Rules: rules/declarations/interfaces.md — §7 Amendment MD-053, §7.1;
// rules/corrections/applied/MD-053-constraint-effect-guarantees-correction-2026-12-01-20261201.md — §5(1–3), MD053-T33–T34.
func TestInterfaceViewDeclaredEffects(t *testing.T) {
	ids := []string{diagnostics.NoAllocViolation, diagnostics.NoPanicViolation, diagnostics.NoBlockViolation}
	guarantees := []string{"noAlloc", "noPanic", "noBlock"}
	for _, depth := range []AnalysisDepth{AnalysisInteractive, AnalysisStandard, AnalysisDeep} {
		for mask := 0; mask < 8; mask++ {
			for _, known := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/%d/known=%t", depth, mask, known), func(t *testing.T) {
					attrs := ""
					for bit, guarantee := range guarantees {
						if mask&(1<<bit) != 0 {
							attrs += "@" + guarantee + "\n"
						}
					}
					source := "module main\ninterface Reader {\n" + attrs + "fn Read(value: int) int\n}\n"
					if known {
						source += "type Job struct { value: int, }\nimpl Job implements Reader { fn Read(value: int) int { return value } }\n"
					}
					source += "@noAlloc\n@noPanic\n@noBlock\nfn Caller(value: ref Reader) int { return value.Read(1) }\n"
					p := parser.New(lexer.NewWithFile(source, "interface_view_effects.sec"))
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
							t.Fatalf("declared mask %d: want %v, got %v", mask, want, errors)
						}
						for _, err := range errors {
							if !want[err.ID] {
								t.Fatalf("unexpected/duplicate violation: %+v", err)
							}
							delete(want, err.ID)
						}
						id := callableID(a.functions["Caller"][0])
						allocation := a.callGraph.ArenaSummary(id)
						if allocation.MayAllocate || allocation.AllocationUnknown != (mask&1 == 0) || a.callGraph.EffectSummary(id).MayPanic != (mask&2 == 0) || a.callGraph.BlockSummary(id).MayBlock != (mask&4 == 0) {
							t.Fatal("summaries do not reflect exactly the declared contract", allocation, a.callGraph.EffectSummary(id), a.callGraph.BlockSummary(id))
						}
					}
				})
			}
		}
	}
}

// Inherited, generic, mutable and overloaded interface requirements use the
// selected member's declaration; no requirement is recovered from a method's
// spelling or a currently visible concrete body.
// Rules: rules/declarations/interfaces.md — §§5,7,7.1,9 Amendment MD-053;
// rules/corrections/applied/MD-053-constraint-effect-guarantees-correction-2026-12-01-20261201.md — §5(1), §6(1).
func TestInterfaceViewResolvedMemberEffects(t *testing.T) {
	const source = `module main
interface Reader[T] {
    @noAlloc
    @noPanic
    @noBlock
    fn Read(value: T) T
}
interface Derived implements Reader[int] {}
interface Mutable {
    @noAlloc
    @noPanic
    @noBlock
    mut fn Read(value: int) int
}
interface Overloaded {
    @noAlloc
    @noPanic
    @noBlock
    fn Read(value: int) int
    fn Read(value: bool) int
}
@noAlloc
@noPanic
@noBlock
fn Inherited(value: ref Derived) int { return value.Read(1) }
@noAlloc
@noPanic
@noBlock
fn Generic(value: ref Reader[int]) int { return value.Read(1) }
@noAlloc
@noPanic
@noBlock
fn Exclusive(value: ref mut Mutable) int { return value.Read(1) }
@noAlloc
@noPanic
@noBlock
fn SharedOnExclusive(value: ref mut Reader[int]) int { return value.Read(1) }
@noAlloc
@noPanic
@noBlock
fn Selected(value: ref Overloaded) int { return value.Read(1) }
`
	if errors := analyzeSourceRaw(t, source); len(errors) != 0 {
		t.Fatal(errors)
	}
	errors := analyzeSourceRaw(t, source+"\n@noPanic\nfn Missing(value: ref Overloaded) int { return value.Read(true) }\n")
	if len(errors) != 1 || errors[0].ID != diagnostics.NoPanicViolation || !strings.Contains(errors[0].Message, "Missing") {
		t.Fatal(errors)
	}
}

// Guarantees cover the invocation only: caller-side argument evaluation and
// generated cleanup still contribute their own effects (MD053-T35).
// Rules: rules/declarations/interfaces.md — §7 Amendment MD-053;
// rules/corrections/applied/MD-053-constraint-effect-guarantees-correction-2026-12-01-20261201.md — §5(2).
func TestInterfaceViewCallerEffectsRemain(t *testing.T) {
	for _, tc := range []struct{ name, source, id string }{
		{"argument panic", `interface Reader { @noPanic fn Read(value: int) int }
@noPanic
fn Caller(value: ref Reader, divisor: int) int { defer { discard divisor } return value.Read(100 / divisor) }
`, diagnostics.NoPanicViolation},
		{"argument allocation", `interface Reader { @noAlloc fn Read(value: string) int }
@noAlloc
fn Caller(value: ref Reader, left: string, right: string) int { return value.Read(left + right) }
`, diagnostics.NoAllocViolation},
		{"argument blocking", `interface Reader { @noBlock fn Read(value: int32) int32 }
extern "C" fn Blocking() int32
@noBlock
fn Caller(value: ref Reader) int32 { return value.Read(unsafe Blocking()) }
`, diagnostics.NoBlockViolation},
		{"caller cleanup", `interface Reader { @noPanic fn Read(value: int) int }
type Guard struct { divisor: int, }
impl Guard { free { discard 100 / self.divisor } }
@noPanic
fn Caller(value: ref Reader, divisor: int) int { defer { discard divisor }
    let guard := Guard { divisor: divisor }
    return value.Read(guard.divisor)
}
`, diagnostics.NoPanicViolation},
	} {
		t.Run(tc.name, func(t *testing.T) {
			errors := analyzeSourceRaw(t, "module main\n"+tc.source)
			if len(errors) != 1 || errors[0].ID != tc.id || !strings.Contains(errors[0].Message, "Caller") {
				t.Fatal(errors)
			}
		})
	}
}

// Owned cleanup contributes all three effect domains even when the interface
// invocation is fully guaranteed. Trivial/reference ownership is not guessed
// from type arguments, and an effect-free free body remains usable.
// Rules: rules/declarations/interfaces.md — §7 Amendment MD-053;
// rules/memory/destruction.md — §§6.1,7,15.4–15.5.
func TestInterfaceViewCleanupEffects(t *testing.T) {
	for _, tc := range []struct{ name, guarantee, fields, body, args, init, id string }{
		{"allocation", "noAlloc", "left: string, right: string,", "let joined := self.left + self.right\n discard joined", "left: string, right: string", "left: left, right: right", diagnostics.NoAllocViolation},
		{"blocking", "noBlock", "value: int,", "unsafe { discard Blocking() }", "", "value: 1", diagnostics.NoBlockViolation},
		{"safe cleanup", "noPanic", "value: int,", "let copied := self.value\n discard copied", "", "value: 1", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := ""
			if tc.args != "" {
				args = ", " + tc.args
			}
			source := "module main\nextern \"C\" fn Blocking() int32\n" +
				"interface Reader { @noAlloc @noPanic @noBlock fn Read() int }\n" +
				"type Guard struct { " + tc.fields + " }\nimpl Guard { free { " + tc.body + " } }\n" +
				"@" + tc.guarantee + "\nfn Caller(value: ref Reader" + args + ") int {\n let guard := Guard { " + tc.init + " }\n return value.Read()\n}\n"
			errors := analyzeSourceRaw(t, source)
			if tc.id == "" {
				if len(errors) != 0 {
					t.Fatal(errors)
				}
			} else if len(errors) != 1 || errors[0].ID != tc.id || !strings.Contains(errors[0].Message, "Caller") {
				t.Fatal(errors)
			}
		})
	}
}

// Older producer snapshots omit automatic cleanup effects and cannot prove a
// guarantee under the new invocation model, even with matching source hashes.
// Rules: rules/compiler/incremental_compilation.md — §§31–32;
// rules/declarations/interfaces.md — §7 Amendment MD-053.
func TestInterfaceViewEffectCheckpointCompatibility(t *testing.T) {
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
	old.Version = 9
	data, err = json.Marshal(old)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := RestoreWorkspaceCallGraphIndex(data, nil); err == nil {
		t.Fatal("accepted graph from before owned cleanup effect producer")
	}
}

// Cleanup effects follow actual owned plan components, rather than all types
// mentioned in the source. Arrays, fields and variant payloads own their free;
// references, phantom arguments and a fixed extent of zero do not.
// Rules: rules/memory/destruction.md — §§3,7.2–7.4,10;
// rules/declarations/interfaces.md — §7 Amendment MD-053.
func TestInterfaceViewCleanupPlanComponents(t *testing.T) {
	const prelude = `module main
interface Reader { @noPanic fn Read() int }
type Guard struct { divisor: int, }
impl Guard { free { discard 100 / self.divisor } }
type Holder struct { guard: Guard, }
type Phantom[T] struct { value: int, }
@noPanic
fn Caller(value: ref Reader, borrowed: ref Guard, divisor: int) int { defer { discard borrowed discard divisor }
`
	for _, tc := range []struct {
		name, body string
		panic      bool
	}{
		{"borrowed", "let copied := borrowed.divisor\n discard copied", false},
		{"phantom", "let phantom := Phantom[Guard] { value: 1 }\n discard phantom", false},
		{"zero extent", "let empty: Guard[0] := []", false},
		{"array", "let guards := [Guard { divisor: divisor }]", true},
		{"field", "let holder := Holder { guard: Guard { divisor: divisor } }", true},
		{"variant", "let option: Option[Guard] := Some(Guard { divisor: divisor })", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			errors := analyzeSourceRaw(t, prelude+tc.body+"\nreturn value.Read()\n}\n")
			if !tc.panic {
				if len(errors) != 0 {
					t.Fatal(errors)
				}
			} else if len(errors) != 1 || errors[0].ID != diagnostics.NoPanicViolation {
				t.Fatal(errors)
			}
		})
	}
}
