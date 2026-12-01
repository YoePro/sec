package sema

import (
	"fmt"
	"strings"
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// MD053-T36–T38: inheritance retains declared sets, coalesces equal normalized
// contracts and rejects unequal sets instead of inventing a union/intersection.
// Generic substitution, diamonds and explicit derived declarations obey the
// same identity rule at every analysis depth and after analyzer reuse.
// Rules: rules/declarations/interfaces.md — §5 Amendment MD-053;
// rules/corrections/applied/MD-053-constraint-effect-guarantees-correction-2026-12-01-20261201.md — §4(1–3).
func TestInterfaceEffectInheritance(t *testing.T) {
	const valid = `module main
interface Root[T] {
    @noPanic
    @noBlock
    fn Value(input: T) T
}
interface Left implements Root[int] {}
interface Right implements Root[int] {}
interface Reordered {
    @noBlock
    @noPanic
    fn Value(input: int) int
}
interface Diamond implements Left, Right, Reordered {}
interface OwnSame implements Root[int] {
    @noBlock
    @noPanic
    fn Value(input: int) int
}
type Job struct { value: int, }
impl Job implements Diamond, OwnSame {
    fn Value(input: int) int { return input }
}
`
	cases := []struct{ name, source, message string }{
		{"diamond", valid, ""},
		{"missing guarantee", `interface A { @noAlloc fn Value() int }
interface B { fn Value() int }
interface Conflict implements A, B {}`, "inherited interface method Value conflicts in Conflict"},
		{"different sets", `interface A { @noAlloc fn Value() int }
interface B { @noPanic fn Value() int }
interface Conflict implements A, B {}`, "inherited interface method Value conflicts in Conflict"},
		{"subset", `interface A { @noAlloc @noBlock fn Value() int }
interface B { @noAlloc fn Value() int }
interface Conflict implements A, B {}`, "inherited interface method Value conflicts in Conflict"},
		{"derived removes", `interface A { @noAlloc fn Value() int }
interface Conflict implements A { fn Value() int }`, "inherited interface method Value conflicts in Conflict"},
		{"derived adds", `interface A { fn Value() int }
interface Conflict implements A { @noAlloc fn Value() int }`, "inherited interface method Value conflicts in Conflict"},
	}
	for _, depth := range []AnalysisDepth{AnalysisInteractive, AnalysisStandard, AnalysisDeep} {
		for _, tc := range cases {
			t.Run(fmt.Sprint(depth)+"/"+tc.name, func(t *testing.T) {
				source := tc.source
				if tc.message != "" {
					source = "module main\n" + source + "\n"
				}
				p := parser.New(lexer.NewWithFile(source, "interface_effect_inheritance.sec"))
				program := p.ParseProgram()
				if len(p.Errors()) != 0 {
					t.Fatal(p.Errors())
				}
				a := NewAnalyzerWithDepth(depth)
				for pass := 0; pass < 2; pass++ {
					errors := a.Analyze(program)
					if tc.message != "" {
						if len(errors) != 1 || !strings.Contains(errors[0].Message, tc.message) || errors[0].PreviousLine == 0 || errors[0].ID != diagnostics.InterfaceMemberIncompatible || errors[0].Severity != diagnostics.SeverityError || errors[0].Help == "" {
							t.Fatalf("want one located conflict %q, got %v", tc.message, errors)
						}
						continue
					}
					if len(errors) != 0 {
						t.Fatal(errors)
					}
					for _, name := range []string{"Left", "Right", "Diamond", "OwnSame"} {
						methods := a.types[name].InterfaceMethods
						if len(methods) != 1 || len(methods[0].EffectGuarantees) != 2 || methods[0].EffectGuarantees[0].Guarantee != GuaranteeNoPanic || methods[0].EffectGuarantees[1].Guarantee != GuaranteeNoBlock || methods[0].Parameters[0].Type.Kind != IntType {
							t.Fatalf("%s lost normalized/substituted contract: %+v", name, methods)
						}
					}
				}
			})
		}
	}
}

// MD053-T39: a shared implementation proves each interface obligation on its
// own. One failed conformance neither invalidates an independently satisfied
// one nor adds guarantees to either interface's public contract.
// Rules: rules/declarations/interfaces.md — §§5–6 Amendment MD-053;
// rules/corrections/applied/MD-053-constraint-effect-guarantees-correction-2026-12-01-20261201.md — §4(4).
func TestInterfaceEffectIndependentObligations(t *testing.T) {
	for _, body := range []string{"return input", "return 1 / input"} {
		a, errors := analyzeSourceWithAnalyzerRaw(t, `module main
interface AllocationFree { @noAlloc fn Value(input: int) int }
interface PanicFree { @noPanic fn Value(input: int) int }
type Job struct { value: int, }
impl Job implements AllocationFree, PanicFree {
    fn Value(input: int) int { `+body+` }
}
`)
		invalid := body != "return input"
		if !invalid && len(errors) != 0 {
			t.Fatal(errors)
		}
		if invalid && (len(errors) != 1 || errors[0].ID != diagnostics.NoPanicViolation || !strings.Contains(errors[0].Message, "required by interface PanicFree")) {
			t.Fatal(errors)
		}
		facts := 0
		for _, fact := range a.InterfaceConformances() {
			if fact.TypeName != "Job" {
				continue
			}
			facts++
			want := diagnostics.ProofValid
			if invalid && fact.InterfaceName == "PanicFree" {
				want = diagnostics.ProofInvalid
			}
			if fact.State != want {
				t.Fatalf("%s has state %s, want %s", fact.InterfaceName, fact.State, want)
			}
		}
		if facts != 2 {
			t.Fatalf("want two independent conformance facts, got %d", facts)
		}
		for name, guarantee := range map[string]Guarantee{"AllocationFree": GuaranteeNoAlloc, "PanicFree": GuaranteeNoPanic} {
			set := a.types[name].InterfaceMethods[0].EffectGuarantees
			if len(set) != 1 || set[0].Guarantee != guarantee {
				t.Fatalf("public contract %s was merged: %v", name, set)
			}
		}
	}
}

// MD053-T40–T41: effects do not choose a generic constraint member or create
// overloads; distinct signatures remain ordinary overloads.
// Rules: rules/declarations/interfaces.md — §5 Amendment MD-053;
// rules/corrections/applied/MD-053-constraint-effect-guarantees-correction-2026-12-01-20261201.md — §4(3),(5).
func TestInterfaceEffectNeverSelectsOverloads(t *testing.T) {
	for _, tc := range []struct{ source, want string }{
		{`interface A { @noAlloc fn Value() int }
interface B { @noPanic fn Value() int }
fn Read[T: A & B](value: ref T) int { return value.Value() }`, "ambiguous call to value.Value"},
		{`interface Invalid {
@noAlloc fn Value() int
@noPanic fn Value() int
}`, "incompatible callable contract in Invalid"},
	} {
		errors := analyzeSourceRaw(t, "module main\n"+tc.source+"\n")
		if len(errors) != 1 || !strings.Contains(errors[0].Message, tc.want) {
			t.Fatalf("want %q, got %v", tc.want, errors)
		}
	}
	if errors := analyzeSourceRaw(t, `module main
interface Overloaded {
    @noAlloc fn Value(input: int) int
    @noPanic fn Value(input: bool) int
}
`); len(errors) != 0 {
		t.Fatal(errors)
	}
}
