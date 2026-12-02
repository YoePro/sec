package secmlir

import (
	"strings"
	"testing"

	"sec/internal/ir/semantic"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/sema"
)

// A block expression's local result continuation reaches Sec MLIR through
// the existing CFG vocabulary: result edges are branches carrying the result
// to the merge block argument, and no callable return is introduced.
//
// Rules:
//   - rules/compiler/semantic_ir.md — "Amendment block expressions"
//   - rules/foundations/grammar.md — § 67A(4)
func TestEmitBlockExpression(t *testing.T) {
	program := parser.New(lexer.New(`module main

fn Calculate(input: int) int {
    let intermediate := {
        if input == 0 {
            return 1
        }
        return input * 2
    }
    return intermediate + 2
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
	// Both block returns branch with their result to the merge block
	// argument; the only callable return is the function's own.
	if branches := strings.Count(text, "cf.br ^bb1("); branches != 2 {
		t.Fatalf("result edges = %d, want 2:\n%s", branches, text)
	}
	if !strings.Contains(text, "^bb1(%v1: !sec.int):") {
		t.Fatalf("merge block lost its result argument:\n%s", text)
	}
	if returns := strings.Count(text, " return %"); returns != 1 {
		t.Fatalf("callable returns = %d, want 1:\n%s", returns, text)
	}
}
