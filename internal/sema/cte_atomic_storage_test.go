package sema

import (
	"strings"
	"testing"

	"sec/internal/lexer"
	"sec/internal/parser"
)

// TestStaticAtomicInitializers: static storage that holds atomic objects
// starts as its elements' constants, also inside aggregates and when a
// function builds the object from its argument. Compile-time execution never
// performs an atomic operation, and a value outside the element is refused.
// Rules: rules/concurrency/atomics.md — § 11(1), (4);
// rules/compiler/compile_time_evaluation.md — §§ 31–32.
func TestStaticAtomicInitializers(t *testing.T) {
	analyze := func(source string) (*Analyzer, []Error) {
		t.Helper()
		p := parser.New(lexer.NewWithFile("module main\n\n"+source+"\nfn main() int {\n    return 0\n}\n", "static_atomic.sec"))
		program := p.ParseProgram()
		if len(p.Errors()) != 0 {
			t.Fatal(p.Errors())
		}
		a := NewAnalyzer()
		return a, a.Analyze(program)
	}
	a, errors := analyze(`type Stats struct {
    Hits: Atomic[uint64],
    Ready: Atomic[bool]
}

static let Direct: Atomic[int] := Atomic(3)
static let Built: Atomic[int] := Start(21)
static let Slots: Atomic[int8][2] := [Atomic(1), Atomic(-2)]
static let Totals: Stats := Stats{Hits: Atomic(40), Ready: Atomic(true)}

fn Start(value: int) Atomic[int] {
    return Atomic(value * 2)
}
`)
	if len(errors) != 0 {
		t.Fatal(errors)
	}
	found := map[string]ResolvedStaticInitializer{}
	for _, static := range a.ResolvedStaticDeclarations() {
		found[static.Name] = static.Initializer
	}
	if found["Direct"].Integer == nil || found["Direct"].Integer.Int64() != 3 || found["Built"].Integer == nil || found["Built"].Integer.Int64() != 42 {
		t.Errorf("scalar objects: %+v %+v", found["Direct"], found["Built"])
	}
	slots, totals := found["Slots"].Components, found["Totals"].Components
	if len(slots) != 2 || slots[1].Integer.Int64() != -2 || len(totals) != 2 || totals[0].Integer.Int64() != 40 || totals[1].Bool == nil || !*totals[1].Bool {
		t.Errorf("aggregates: %+v %+v", slots, totals)
	}
	for source, want := range map[string]string{
		"static let Wide: Atomic[uint8] := Atomic(300)\n": "300 overflows uint8",
		"static let Value: int := Observe()\n\nfn Observe() int {\n    let counter: Atomic[int] := Atomic(1)\n    return counter.Load()\n}\n": "is an atomic operation",
	} {
		if _, errors := analyze(source); len(errors) != 1 || !strings.Contains(errors[0].Message, want) {
			t.Errorf("%s: %v, want %q", source, errors, want)
		}
	}
}
