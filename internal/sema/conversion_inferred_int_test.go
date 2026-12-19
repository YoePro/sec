package sema

import (
	"strings"
	"testing"
)

// An inferred `int` local carries no domain of its own until a plan width is
// known, so its conversion is compared at every supported width: after a
// loop the value is a runtime one and uint(i) or byte(i) requires try, while
// a current constant value (5) still proves the conversion exact.
// Rules: rules/types/types.md — § 25(5) "Explicit conversions", "Exact integer conversion proof".
func TestInferredIntConversionAfterLoopRequiresTry(t *testing.T) {
	errors := analyzeSourceRaw(t, `
module main

fn main() int {
    let mut i := 24
    while i > 3 {
        i = i - 1
    }
    let k := uint(i)
    discard k
    let mut j := 0
    while j < 30 {
        j = j + 7
    }
    let b := byte(j)
    discard b
    let mut c := 5
    let e := uint(c)
    discard e
    c = 6
    discard c
    return 0
}
`)
	if len(errors) != 2 || !strings.Contains(errors[0].Error(), "converting int to uint may fail") || !strings.Contains(errors[1].Error(), "converting int to byte may fail") {
		t.Fatalf("the two conversions after loops should require try, got: %v", errors)
	}
}

// A mutable local's current constant value proves a fixed-array index safe,
// but Semantic IR loads the local, so the proof is the analysis's rather
// than a constant-operand proof.
// Rules: rules/compiler/semantic_ir.md — § 126.17.
func TestMutableConstantIndexIsAnalysisProof(t *testing.T) {
	analyzer, errors := analyzeSourceWithAnalyzer(t, `
module main

fn main() int {
    let mut buffer: byte[4]
    let mut i := 4
    i = i - 1
    buffer[i] = byte(1u)
    buffer[2] = byte(2u)
    return int(buffer[3])
}
`)
	if len(errors) != 0 {
		t.Fatalf("unexpected diagnostics: %v", errors)
	}
	kinds := map[string]ArrayIndexProofKind{}
	for expr, plan := range analyzer.resolvedArrayIndexPlans {
		kinds[expr.Index.String()] = plan.ProofKind
	}
	if kinds["i"] != ArrayIndexProofOther || kinds["2"] != ArrayIndexProofConstant {
		t.Fatalf("proof kinds = %v, want i analysis and 2 constant", kinds)
	}
}
