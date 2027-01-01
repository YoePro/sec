package semantic

import (
	"strings"
	"testing"

	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/platform/target"
	"sec/internal/sema"
)

// An Arena reference passed to a function is validated at the call and
// becomes a reference proven for that call alone; a later argument that may
// end the epoch validates it again. The Arena itself may go along when the
// callee only allocates from it; a callee that could end the epoch or return the reference is refused.
// Rules: rules/memory/reference_model.md — § 45(6); rules/memory/arena.md — § 132(7).
func TestArenaReferencesAreValidatedForOneCall(t *testing.T) {
	definition, _ := target.Find(target.Target{OS: "linux", Arch: "amd64"})
	plan, err := definition.ScalarPlan()
	if err != nil {
		t.Fatal(err)
	}
	build := func(call string) (*Function, error) {
		source := `module main
fn Add(target: ref mut int, amount: int) void { *target = *target + amount }
fn Same(target: ref mut int) ref mut int { return target }
fn One() int { return 1 }
fn Second(first: ref mut int, second: ref mut int) ref mut int {
    *first = 1
    return second
}
fn Either(first: ref mut int, second: ref mut int) ref mut int {
    if *first == 0 { return second }
    return first
}
fn Wrap(target: ref mut int) Result[ref mut int, AllocationError] { return Ok(target) }
fn Both(target: ref mut int, arena: ref mut Arena) void {
    arena.Reset()
    *target = 1
}
fn Grow(target: ref mut int, arena: ref mut Arena) Result[void, AllocationError] {
    let more := try arena.New[int]()
    *target = *more
    return Ok()
}
fn Look(target: ref mut int, arena: ref Arena) void {
    discard arena.HasResetHeadroom
    *target = 1
}
fn Make() Result[int, AllocationError] {
    let mut arena := try Arena.WithCapacity(64)
    let mut other := try Arena.WithCapacity(64)
    let mut local := 1
    let cell := try arena.New[int]()
    local = local + 1
    ` + call + `
    return Ok(0)
}
`
		parsed := parser.New(lexer.NewWithFile(source, "call.sec")).Parse()
		a := sema.NewAnalyzerWithScalarPlan(plan)
		a.AssumeAllocationPolicy("hosted")
		if errs := a.Analyze(parsed.Program); len(errs) != 0 {
			t.Fatal(errs)
		}
		module, err := Build(parsed.Program, a, BuildOptions{RequestedModule: "main", SourceFiles: []string{"call.sec"}, MaxPackage: 19, NativeOwnedArena: true})
		if err != nil {
			return nil, err
		}
		if err := Verify(module); err != nil {
			t.Fatal(err)
		}
		for _, function := range module.Functions {
			if strings.HasPrefix(string(function.ID), "main::Make") {
				return function, nil
			}
		}
		t.Fatal("no Make")
		return nil, nil
	}
	for call, checks := range map[string]int{
		"Add(cell, 1)":                   1,
		"Add(cell, One())":               2,
		"Add(ref mut *cell, 1)":          1,
		"Look(cell, ref arena)":          1,
		"try Grow(cell, ref mut arena)":  1,
		"Add(cell, 1)\n    Add(cell, 2)": 2,
		// The returned reference keeps its epoch: its own use is checked too.
		"discard *Same(cell)":                  2,
		"discard *Same(Same(cell))":            3,
		"discard *Second(cell, ref mut local)": 1,
	} {
		function, err := build(call)
		if err != nil {
			t.Fatalf("%s: %v", call, err)
		}
		seen, bounded := 0, 0
		for _, block := range function.Blocks {
			for _, op := range block.Operations {
				if op.Kind == OpReferenceIsValid {
					seen++
				}
				if op.Kind == OpReferenceReborrowMutable && op.Reference.ProofProvenance == sema.ReferenceProofCallBounded && op.Reference.Validity == ReferenceProven {
					bounded++
				}
			}
		}
		if seen != checks || bounded != strings.Count(call, "Add(")+strings.Count(call, "Look(")+strings.Count(call, "Grow(")+strings.Count(call, "Same(")+strings.Count(call, "Second(") {
			t.Fatalf("%s: %d checks and %d call-bounded references, want %d checks", call, seen, bounded, checks)
		}
	}
	for call, want := range map[string]string{
		"Both(cell, ref mut other)":            "together with an Arena it could reset",
		"discard *Either(cell, ref mut local)": "may return an Arena reference or another one",
		"discard *(try Wrap(cell))":            "returns a value that may hold it",
	} {
		if _, err := build(call); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("%s: %v, want %q", call, err, want)
		}
	}
}
