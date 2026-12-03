package secmlir

import (
	"strings"
	"testing"

	"sec/internal/ir/semantic"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/sema"
)

// MD-124: a fallible fixed-array element replacement reaches Sec MLIR through
// the existing vocabulary: the guarded write on the success edge and an
// IndexError result return on the failure edge, with no bounds panic.
//
// Rules:
//   - rules/compiler/semantic_ir.md — § 126.17
func TestEmitFallibleElementWrite(t *testing.T) {
	program := parser.New(lexer.New(`module main

fn Propagate(index: int) Result[int, IndexError] {
    let mut values: int[4] := [1, 2, 3, 4]
    try values[index] = 9
    return Ok(values[0])
}
`)).ParseProgram()
	a := sema.NewAnalyzer()
	if errors := a.Analyze(program); len(errors) != 0 {
		t.Fatal(errors)
	}
	module, err := semantic.Build(program, a, semantic.BuildOptions{RequestedModule: "main", MaxPackage: 17})
	if err != nil {
		t.Fatal(err)
	}
	output, err := Emit(module, testPlan(64))
	if err != nil {
		t.Fatalf("emit: %v", err)
	}
	text := string(output)
	// The guarded replacement is on the in-bounds edge; the other edge
	// returns Err(IndexError.OutOfBounds) without a bounds panic.
	guard, replace, failure := strings.Index(text, "sec.array.index_in_bounds"), strings.Index(text, "sec.array.replace"), strings.Index(text, "\"sec.result.err\"")
	if strings.Contains(text, "fail.bounds") || guard < 0 || replace < guard || failure < 0 || !strings.Contains(text, "bounds_kind = \"runtime-check\", bounds_proof = \"guarded\"") {
		t.Fatalf("fallible write did not emit a guarded replacement and an IndexError return:\n%s", text)
	}
}
