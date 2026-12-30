package semantic

import (
	"os"
	"strings"
	"testing"

	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/sema"
)

// Integer range and infinite `for` loops lower to explicit loop CFG records
// of their own kind; each range bound is evaluated exactly once before the
// loop, and the progression lives in compiler-generated cursor/flag storage
// (flowcontrol_for.md §§ 2, 23, 29; semantic_ir.md § 65(2), § 66).
func TestForLoopsLowerToLoopCFG(t *testing.T) {
	module := buildForFixture(t, "../../../testdata/ir/for_loops_valid.sec")
	var ranges *Function
	for _, function := range module.Functions {
		if function.Name == "Ranges" {
			ranges = function
		}
	}
	if ranges == nil {
		t.Fatal("missing Ranges")
	}
	kinds := []LoopKind{}
	for _, loop := range ranges.Loops {
		kinds = append(kinds, loop.Kind)
	}
	if len(kinds) != 3 || kinds[0] != LoopForRange || kinds[1] != LoopForRange || kinds[2] != LoopForInfinite {
		t.Fatalf("loop kinds = %v", kinds)
	}
	if !ranges.Loops[2].ConditionKnown || !ranges.Loops[2].ConditionValue || !ranges.Loops[2].ContinuesAfter {
		t.Fatalf("infinite loop record = %+v", ranges.Loops[2])
	}
	text := Format(module)
	if calls := strings.Count(text, `call.direct "main::Bound(int)"`); calls != 2 {
		t.Fatalf("range bounds must be evaluated exactly once each, got %d calls:\n%s", calls, text)
	}
	for _, storage := range []string{"i.cursor", "i.more", "_.cursor", "_.more"} {
		if !strings.Contains(text, storage) {
			t.Fatalf("missing progression storage %s:\n%s", storage, text)
		}
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
}

// A step known only at run time is tested for zero once, before the loop, and
// the progression's own arithmetic is marked as unable to fail.
// Rules: rules/control-flow/flowcontrol_for.md — §§ 26, 29.
func TestForRangeRuntimeStep(t *testing.T) {
	module := buildForFixture(t, "../../../testdata/ir/runtime_for_step.sec")
	zero, checked := 0, 0
	for _, block := range module.Functions[0].Blocks {
		for _, op := range block.Operations {
			if op.Kind == OpBoundsFailure && op.ArrayOperation == "range-step" {
				zero++
			}
			if op.Kind == OpIntBinaryChecked {
				checked++
				if !op.Infallible {
					t.Fatalf("the progression can fail: %s", op.Operator)
				}
			}
		}
	}
	if zero != 1 || checked == 0 {
		t.Fatalf("zero-step failures = %d, checked operations = %d", zero, checked)
	}
}

func buildForFixture(t *testing.T, path string) *Module {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	analyzer := sema.NewAnalyzer()
	p := parser.New(lexer.NewWithFile(string(data), path))
	program := p.ParseProgram()
	if errs := p.Errors(); len(errs) != 0 {
		t.Fatal(errs)
	}
	if errs := analyzer.Analyze(program); len(errs) != 0 {
		t.Fatal(errs)
	}
	module, err := Build(program, analyzer, BuildOptions{RequestedModule: "main"})
	if err != nil {
		t.Fatal(err)
	}
	return module
}

// An array of references has no selected representation yet, so a loop over one
// stops at a named boundary and never fails verification.
// Rules: rules/control-flow/flowcontrol_for.md — §§ 4, 9; rules/memory/layout.md — § 22(6).
func TestForOverArrayOfReferencesIsNamedBoundary(t *testing.T) {
	const source = `module main

fn main() int {
    let mut total := 0
    let a := 1
    let b := 2
    let held: (ref int)[2] := [ref a, ref b]
    for x in held { total += *x }
    return total
}
`
	analyzer := sema.NewAnalyzer()
	program := parser.New(lexer.NewWithFile(source, "main.sec")).ParseProgram()
	if errs := analyzer.Analyze(program); len(errs) != 0 {
		t.Fatal(errs)
	}
	_, err := Build(program, analyzer, BuildOptions{RequestedModule: "main", SourceFiles: []string{"main.sec"}, MaxPackage: 19})
	if err == nil || !strings.Contains(err.Error(), "fixed-array for over non-trivial elements") {
		t.Fatalf("error = %v", err)
	}
}
